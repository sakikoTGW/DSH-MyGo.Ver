package app

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRealAppShellArchiveReplacesShellAndKeepsInstallation applies a published
// shell package to a copy of a real installation. It runs only when a test
// harness points at the two paths, so ordinary runs stay hermetic:
//
//	DSH_MYGO_TEST_SHELL_ARCHIVE=<DSH-MyGo-<version>-windows-amd64.zip>
//	DSH_MYGO_TEST_SHELL_INSTALL=<installation directory to copy>
func TestRealAppShellArchiveReplacesShellAndKeepsInstallation(t *testing.T) {
	archive := os.Getenv("DSH_MYGO_TEST_SHELL_ARCHIVE")
	install := os.Getenv("DSH_MYGO_TEST_SHELL_INSTALL")
	if archive == "" || install == "" {
		t.Skip("set DSH_MYGO_TEST_SHELL_ARCHIVE and DSH_MYGO_TEST_SHELL_INSTALL for the published-artifact check")
	}
	root := t.TempDir()
	target := filepath.Join(root, "install")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(install)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		source := filepath.Join(install, entry.Name())
		destination := filepath.Join(target, entry.Name())
		if entry.IsDir() {
			if err := os.CopyFS(destination, os.DirFS(source)); err != nil {
				t.Fatalf("copy %s: %v", entry.Name(), err)
			}
			continue
		}
		if err := copyFileContents(source, destination); err != nil {
			t.Fatalf("copy %s: %v", entry.Name(), err)
		}
	}
	// An installed bundle also carries the runtime, portable data and the
	// installer's uninstaller; a shell update must leave all three alone.
	for relative, content := range map[string]string{
		filepath.Join("runtime", "mygo-runtime.json"):   `{"product":"DSH-MyGo"}`,
		filepath.Join("DSH-MyGo-data", "workspace.txt"): "portable data",
		"Uninstall.exe": "uninstaller",
	} {
		path := filepath.Join(target, relative)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before := fileSHA256(t, filepath.Join(target, "DSH-MyGo.exe"))

	payload, err := prepareAppShellPayload(archive, filepath.Join(root, "state"), "0.0.0-test")
	if err != nil {
		t.Fatalf("prepare published shell package: %v", err)
	}
	if err := installAppShellPayload(payload, target); err != nil {
		t.Fatalf("install published shell package: %v", err)
	}

	after := fileSHA256(t, filepath.Join(target, "DSH-MyGo.exe"))
	if after == before {
		t.Fatal("the published package did not replace the shell")
	}
	if err := validateAppShell(filepath.Join(target, "DSH-MyGo.exe"), "windows", "amd64"); err != nil {
		t.Fatalf("installed shell is not a windows/amd64 DSH-MyGo binary: %v", err)
	}
	if info, err := os.Stat(filepath.Join(target, "ghostty-vt.dll")); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("terminal renderer was not installed: %v", err)
	}
	for relative, want := range map[string]string{
		filepath.Join("runtime", "mygo-runtime.json"):   `{"product":"DSH-MyGo"}`,
		filepath.Join("DSH-MyGo-data", "workspace.txt"): "portable data",
		"Uninstall.exe": "uninstaller",
	} {
		data, err := os.ReadFile(filepath.Join(target, relative))
		if err != nil {
			t.Fatalf("kept entry %s: %v", relative, err)
		}
		if string(data) != want {
			t.Fatalf("kept entry %s changed: %q", relative, data)
		}
	}
	entries, err = os.ReadDir(target)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if len(entry.Name()) > len(".dsh-mygo-update-") && entry.Name()[:len(".dsh-mygo-update-")] == ".dsh-mygo-update-" {
			t.Fatalf("staging file left in the installation: %s", entry.Name())
		}
	}
	t.Logf("published shell replaced; runtime, portable data and uninstaller preserved")
}
