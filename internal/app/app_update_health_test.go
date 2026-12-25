package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// This is a real child process, so a process that starts but exits before the
// first window can acknowledge readiness must fail the update handshake.
func TestAppUpdateHealthChild(t *testing.T) {
	mode := os.Getenv("DSH_MYGO_HEALTH_TEST_MODE")
	if mode == "" {
		return
	}
	if mode == "exit" {
		os.Exit(23)
	}
	if mode == "ready" {
		data, _ := json.Marshal(appUpdateHealth{Version: os.Getenv(appUpdateHealthVersionEnv), PID: os.Getpid()})
		if err := os.WriteFile(os.Getenv(appUpdateHealthEnv), data, 0600); err != nil {
			os.Exit(24)
		}
	}
	// The parent either accepts the acknowledgement and stops this fixture,
	// or kills it on the bounded startup deadline.
	select {}
}

func updateHealthChild(t *testing.T, mode string) *exec.Cmd {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(executable, "-test.run=^TestAppUpdateHealthChild$")
	command.Env = []string{"DSH_MYGO_HEALTH_TEST_MODE=" + mode}
	command.SysProcAttr = hiddenCommandAttr()
	return command
}

func TestUpdatedAppMustAcknowledgeReadiness(t *testing.T) {
	for _, mode := range []string{"ready", "exit", "silent"} {
		t.Run(mode, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "healthy.json")
			command := updateHealthChild(t, mode)
			err := startAndConfirmUpdatedApp(command, path, "0.1.0-beta.4", 2*time.Second)
			if mode == "ready" {
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = command.Process.Kill() })
			} else if err == nil {
				t.Fatal("a replacement that never became ready was accepted")
			}
		})
	}
}

func TestShellEntriesMatchDesktopPackage(t *testing.T) {
	payload := t.TempDir()
	for _, name := range []string{"DSH-MyGo.exe", "ghostty-vt.dll", "THIRD-PARTY-NOTICES.txt", "THIRD-PARTY-LICENSES.json", "Uninstall.exe", "extra.dll", "THIRD-PARTY-other.txt", "dsh-mygo-portable"} {
		writeTestFile(t, filepath.Join(payload, name), "fixture")
	}
	entries, err := os.ReadDir(payload)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		want := entry.Name() == "DSH-MyGo.exe" || entry.Name() == "ghostty-vt.dll" ||
			entry.Name() == "THIRD-PARTY-NOTICES.txt" || entry.Name() == "THIRD-PARTY-LICENSES.json"
		if validAppShellEntry(entry) != want {
			t.Errorf("unexpected validation for %s, want allowed=%t", entry.Name(), want)
		}
	}
	other := t.TempDir()
	if err := os.Mkdir(filepath.Join(other, "THIRD-PARTY-NOTICES.txt"), 0700); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(other); err != nil || len(entries) != 1 || validAppShellEntry(entries[0]) {
		t.Fatalf("expected a directory to be rejected: %v", err)
	}
}

func TestShellRollbackRestoresOldFilesAndRemovesNewFiles(t *testing.T) {
	root, payload := t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(root, "DSH-MyGo.exe"), "old application")
	writeTestFile(t, filepath.Join(root, "runtime", "marker"), "kernel stays")
	writeTestFile(t, filepath.Join(root, dataDirName, "workspace.json"), "user data stays")
	writeTestFile(t, filepath.Join(root, "Uninstall.exe"), "uninstaller stays")
	writeTestFile(t, filepath.Join(payload, "DSH-MyGo.exe"), "new application")
	writeTestFile(t, filepath.Join(payload, "ghostty-vt.dll"), "new renderer")
	writeTestFile(t, filepath.Join(root, "THIRD-PARTY-NOTICES.txt"), "old notices")
	writeTestFile(t, filepath.Join(payload, "THIRD-PARTY-NOTICES.txt"), "new notices")
	writeTestFile(t, filepath.Join(payload, "THIRD-PARTY-LICENSES.json"), "new licenses")
	backup := filepath.Join(t.TempDir(), "previous")
	files, err := replaceAppShellFiles(payload, root, backup)
	if err != nil {
		t.Fatal(err)
	}
	command := updateHealthChild(t, "exit")
	if err := startAndConfirmUpdatedApp(command, filepath.Join(t.TempDir(), "health"), "0.1.0-beta.4", 5*time.Second); err == nil {
		t.Fatal("crashing replacement was accepted")
	}
	if err := rollbackAppBundleUpdate(&appBundleUpdatePlan{Format: "app", Root: root, Backup: backup, ShellFiles: files}); err != nil {
		t.Fatal(err)
	}
	for relative, want := range map[string]string{
		"DSH-MyGo.exe": "old application", "runtime/marker": "kernel stays",
		"THIRD-PARTY-NOTICES.txt":       "old notices",
		dataDirName + "/workspace.json": "user data stays", "Uninstall.exe": "uninstaller stays",
	} {
		if got := readTestFile(t, filepath.Join(root, filepath.FromSlash(relative))); got != want {
			t.Fatalf("rollback changed %s: %q", relative, got)
		}
	}
	for _, name := range []string{"ghostty-vt.dll", "THIRD-PARTY-LICENSES.json"} {
		if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("rollback left a newly added %s: %v", name, err)
		}
	}
}

func TestShellPartialFailureUndoesAllChanges(t *testing.T) {
	root, payload := t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(root, "DSH-MyGo.exe"), "old application")
	writeTestFile(t, filepath.Join(payload, "DSH-MyGo.exe"), "new application")
	writeTestFile(t, filepath.Join(payload, "a-new-file"), "new file")
	writeTestFile(t, filepath.Join(payload, "z-blocked", "preserve"), "directory is not a shell file")
	if err := installAppShellPayload(payload, root); err == nil {
		t.Fatal("invalid shell payload was accepted")
	}
	if got := readTestFile(t, filepath.Join(root, "DSH-MyGo.exe")); got != "old application" {
		t.Fatalf("partial installation did not restore old application: %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, "a-new-file")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed installation left a new file: %v", err)
	}
}

func TestDownloadIdleTimeoutCleansUpAndAllowsRetry(t *testing.T) {
	var attempts atomic.Int32
	body := []byte("complete release")
	hash := sha256.Sum256(body)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if attempts.Add(1) == 1 {
			_, _ = w.Write([]byte("partial"))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		_, _ = w.Write(body)
	}))
	defer server.Close()
	target := filepath.Join(t.TempDir(), "release.zip")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := downloadAppUpdateWithIdleTimeout(ctx, server.URL, target, hex.EncodeToString(hash[:]), nil, 150*time.Millisecond)
	if !errors.Is(err, errAppUpdateDownloadIdle) {
		t.Fatalf("stalled download: %v", err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stalled download left partial release: %v", err)
	}
	if err := downloadAppUpdateWithIdleTimeout(ctx, server.URL, target, hex.EncodeToString(hash[:]), nil, time.Second); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, target); got != string(body) {
		t.Fatalf("retry did not save the complete release: %q", got)
	}
}

func TestDownloadWithExpectedSizeChecksChunkedBodyLength(t *testing.T) {
	body := []byte("runtime archive bytes")
	hash := sha256.Sum256(body)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.(http.Flusher).Flush() // Force a chunked response without Content-Length.
		_, _ = w.Write(body)
	}))
	defer server.Close()

	for _, want := range []int64{int64(len(body) - 1), int64(len(body) + 1)} {
		dest := filepath.Join(t.TempDir(), "runtime.zip")
		err := downloadAppUpdateWithExpectedSize(context.Background(), server.URL, dest, hex.EncodeToString(hash[:]), want, nil)
		if err == nil || !strings.Contains(err.Error(), "size mismatch") && !strings.Contains(err.Error(), "exceeds expected size") {
			t.Fatalf("chunked body with expected size %d returned %v", want, err)
		}
		if _, statErr := os.Stat(dest); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("size-mismatched stream left a staged archive: %v", statErr)
		}
	}
}

func TestDownloadReportsHTTPFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer server.Close()
	err := downloadAppUpdate(context.Background(), server.URL, filepath.Join(t.TempDir(), "release.zip"), strings.Repeat("0", 64), nil)
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Fatalf("server failure gave no actionable status: %v", err)
	}
}
