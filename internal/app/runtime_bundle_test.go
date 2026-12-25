package app

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// runtimeIndexURL must sit beside latest.json, so a channel publishes both
// feeds as neighbouring release assets.
func TestRuntimeIndexURLFollowsTheApplicationFeed(t *testing.T) {
	a := &desktop{}
	t.Setenv("DSH_MYGO_APP_UPDATE_URL", "https://example.test/nightly/latest.json")
	if got := a.runtimeIndexURL(); got != "https://example.test/nightly/runtime.json" {
		t.Fatalf("runtime feed = %q", got)
	}
	t.Setenv("DSH_MYGO_APP_UPDATE_URL", "https://example.test/nightly/latest")
	if got := a.runtimeIndexURL(); got != "https://example.test/nightly/runtime.json" {
		t.Fatalf("runtime feed without extension = %q", got)
	}
	t.Setenv("DSH_MYGO_APP_UPDATE_URL", "")
	if got := a.runtimeIndexURL(); got != "" {
		t.Fatalf("a build without a feed must not provision a runtime: %q", got)
	}
}

func TestSelectRuntimeEntryPicksTheNewestCompatibleKernel(t *testing.T) {
	target := runtime.GOOS + "-" + runtime.GOARCH
	index := runtimeIndex{Product: desktopProductName, Format: "runtime-index", Target: target, Versions: []runtimeIndexEntry{
		{Kernel: "0.2.1-rc.4", URL: "https://example.test/a.zip", SHA256: strings.Repeat("a", 64), Size: 1},
		{Kernel: "0.2.3-alpha.3", URL: "https://example.test/b.zip", SHA256: strings.Repeat("b", 64), Size: 10},
		{Kernel: "0.2.2-rc.5", URL: "https://example.test/c.zip", SHA256: strings.Repeat("c", 64), Size: 1},
	}}
	entry, err := selectRuntimeEntry(index, target, "0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if entry.Kernel != "0.2.3-alpha.3" {
		t.Fatalf("newest kernel = %q", entry.Kernel)
	}
	// A kernel that needs a newer shell is skipped, not installed.
	index.Versions[1].MinApp = "0.2.0"
	entry, err = selectRuntimeEntry(index, target, "0.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if entry.Kernel != "0.2.2-rc.5" {
		t.Fatalf("kernel newer than the shell = %q", entry.Kernel)
	}
}

func TestSelectRuntimeEntryRejectsAMismatchedCatalog(t *testing.T) {
	if _, err := selectRuntimeEntry(runtimeIndex{Product: "Other", Format: "runtime-index", Target: runtimeTarget()}, runtimeTarget(), "0.1.0"); err == nil {
		t.Fatal("a foreign catalog must be rejected")
	}
	index := runtimeIndex{Product: desktopProductName, Format: "runtime-index", Target: "linux-arm64"}
	if _, err := selectRuntimeEntry(index, runtimeTarget(), "0.1.0"); err == nil {
		t.Fatal("a catalog for another target must be rejected")
	}
	// Entries without a usable digest or URL never reach a download.
	index = runtimeIndex{Product: desktopProductName, Format: "runtime-index", Target: runtimeTarget(), Versions: []runtimeIndexEntry{
		{Kernel: "0.2.3", URL: "http://example.test/x.zip", SHA256: "short"},
		{Kernel: "0.2.4", URL: "ftp://example.test/x.zip", SHA256: strings.Repeat("d", 64)},
		{Kernel: "0.2.5", URL: "http://example.test/x.zip", SHA256: strings.Repeat("e", 64), Size: maxRuntimeArchiveSize + 1},
		{Kernel: "0.2.6", URL: "http://example.test/x.zip", SHA256: strings.Repeat("f", 64)},
		{Kernel: "..", URL: "http://example.test/x.zip", SHA256: strings.Repeat("a", 64), Size: 1},
	}}
	if _, err := selectRuntimeEntry(index, runtimeTarget(), "0.1.0"); err == nil {
		t.Fatal("unverifiable entries must not be selected")
	}
}

// A kernel installed outside the installation directory still provides the
// Node the Host must run on; without this the desktop-only package falls back
// to a system Node, or to none on a clean machine.
func TestRuntimeNodeForUsesTheKernelNode(t *testing.T) {
	dir := t.TempDir()
	if got := runtimeNodeFor(dir); got != "" {
		t.Fatalf("a runtime without Node reported %q", got)
	}
	writeTestRuntime(t, dir, runtimeTarget(), "0.2.3-alpha.3")
	node := filepath.Join(dir, "node", "bin", "node")
	if strings.HasPrefix(runtimeTarget(), "windows") {
		node += ".exe"
	}
	if got := runtimeNodeFor(dir); got != node {
		t.Fatalf("runtime node = %q, want %q", got, node)
	}
	if got := runtimeNodeFor(""); got != "" {
		t.Fatalf("an empty runtime reported %q", got)
	}
}

// A shell update replaces the desktop files it ships and leaves the runtime,
// portable data and the installer's uninstaller untouched.
func TestInstallAppShellPayloadKeepsTheRestOfTheInstallation(t *testing.T) {
	install := t.TempDir()
	write := func(relative, content string) {
		path := filepath.Join(install, relative)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("DSH-MyGo.exe", "old shell")
	write("ghostty-vt.dll", "old renderer")
	write(filepath.Join("runtime", "mygo-runtime.json"), "runtime stays")
	write(filepath.Join("DSH-MyGo-data", "workspace.txt"), "data stays")
	write("Uninstall.exe", "uninstaller stays")

	payload := t.TempDir()
	if err := os.WriteFile(filepath.Join(payload, "DSH-MyGo.exe"), []byte("new shell"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payload, "ghostty-vt.dll"), []byte("new renderer"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := installAppShellPayload(payload, install); err != nil {
		t.Fatal(err)
	}
	read := func(relative string) string {
		data, err := os.ReadFile(filepath.Join(install, relative))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if got := read("DSH-MyGo.exe"); got != "new shell" {
		t.Fatalf("shell = %q", got)
	}
	if got := read("ghostty-vt.dll"); got != "new renderer" {
		t.Fatalf("renderer = %q", got)
	}
	for relative, want := range map[string]string{
		filepath.Join("runtime", "mygo-runtime.json"):   "runtime stays",
		filepath.Join("DSH-MyGo-data", "workspace.txt"): "data stays",
		"Uninstall.exe": "uninstaller stays",
	} {
		if got := read(relative); got != want {
			t.Fatalf("%s = %q", relative, got)
		}
	}
	entries, err := os.ReadDir(install)
	if err != nil {
		t.Fatal(err)
	}
	// The replaced image stays as a .old backup (Windows keeps the running
	// binary mapped until exit); only staging files must be gone.
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".dsh-mygo-update-") {
			t.Fatalf("update left a staging file behind: %s", entry.Name())
		}
		if strings.HasSuffix(entry.Name(), ".old") && entry.Name() != "DSH-MyGo.exe.old" && entry.Name() != "ghostty-vt.dll.old" {
			t.Fatalf("update left an unexpected backup: %s", entry.Name())
		}
	}
}

// A shell release that is not a DSH-MyGo binary is rejected before any Host is
// stopped.
func TestPrepareAppShellPayloadRejectsAForeignArchive(t *testing.T) {
	state := t.TempDir()
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "DSH-MyGo.exe"), []byte("not a Go binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "DSH-MyGo.zip")
	writeZip(t, archive, source)
	if _, err := prepareAppShellPayload(archive, state, "9.9.9"); err == nil {
		t.Fatal("a non-Go binary must not be installed as a shell update")
	}
}

// writeZip archives the contents of source at the archive root.
func writeZip(t *testing.T, archive, source string) {
	t.Helper()
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	walkErr := filepath.Walk(source, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		entry, err := writer.Create(filepath.ToSlash(relative))
		if err != nil {
			return err
		}
		input, err := os.Open(path)
		if err != nil {
			return err
		}
		defer input.Close()
		_, err = io.Copy(entry, input)
		return err
	})
	closeErr := errors.Join(writer.Close(), file.Close())
	if walkErr != nil || closeErr != nil {
		t.Fatal(errors.Join(walkErr, closeErr))
	}
}

func fileSHA256(t *testing.T, path string) string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func archiveSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

func writeTestRuntime(t *testing.T, dir, target, kernel string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "node_modules", "@deepseek-ai", "dsh", "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "node", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	node := filepath.Join(dir, "node", "bin", "node")
	if strings.HasPrefix(target, "windows") {
		node += ".exe"
	}
	for path, content := range map[string]string{
		filepath.Join(dir, "package.json"):                                                  "{}",
		filepath.Join(dir, "node_modules", "@deepseek-ai", "dsh", "lib", "profile-boot.js"): "",
	} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if strings.HasPrefix(target, "windows-") {
		writeTestWindowsPE(t, node, pe.IMAGE_FILE_MACHINE_AMD64)
	} else if err := os.WriteFile(node, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	metadata, _ := json.Marshal(map[string]string{"product": desktopProductName, "target": target, "runtimeVersion": kernel})
	if err := os.WriteFile(filepath.Join(dir, "mygo-runtime.json"), metadata, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeTestWindowsPE(t *testing.T, path string, machine uint16) {
	t.Helper()
	const (
		peOffset         = 0x80
		optionalSize     = 0xf0
		rawSectionOffset = 0x200
		rawSectionSize   = 0x200
	)
	data := make([]byte, rawSectionOffset+rawSectionSize)
	copy(data[:2], "MZ")
	binary.LittleEndian.PutUint32(data[0x3c:], peOffset)
	copy(data[peOffset:], []byte("PE\x00\x00"))
	fileHeader := peOffset + 4
	binary.LittleEndian.PutUint16(data[fileHeader:], machine)
	binary.LittleEndian.PutUint16(data[fileHeader+2:], 1)
	binary.LittleEndian.PutUint16(data[fileHeader+16:], optionalSize)
	binary.LittleEndian.PutUint16(data[fileHeader+18:], 0x22)
	optional := fileHeader + 20
	binary.LittleEndian.PutUint16(data[optional:], 0x20b)
	binary.LittleEndian.PutUint32(data[optional+4:], rawSectionSize)
	binary.LittleEndian.PutUint32(data[optional+16:], 0x1000)
	binary.LittleEndian.PutUint32(data[optional+20:], 0x1000)
	binary.LittleEndian.PutUint64(data[optional+24:], 0x140000000)
	binary.LittleEndian.PutUint32(data[optional+32:], 0x1000)
	binary.LittleEndian.PutUint32(data[optional+36:], rawSectionSize)
	binary.LittleEndian.PutUint32(data[optional+56:], 0x2000)
	binary.LittleEndian.PutUint32(data[optional+60:], rawSectionOffset)
	binary.LittleEndian.PutUint16(data[optional+68:], 3)
	binary.LittleEndian.PutUint16(data[optional+70:], 0x8160)
	binary.LittleEndian.PutUint64(data[optional+72:], 1<<20)
	binary.LittleEndian.PutUint64(data[optional+80:], 1<<12)
	binary.LittleEndian.PutUint64(data[optional+88:], 1<<20)
	binary.LittleEndian.PutUint64(data[optional+96:], 1<<12)
	binary.LittleEndian.PutUint32(data[optional+108:], 16)
	section := optional + optionalSize
	copy(data[section:], ".text")
	binary.LittleEndian.PutUint32(data[section+8:], 1)
	binary.LittleEndian.PutUint32(data[section+12:], 0x1000)
	binary.LittleEndian.PutUint32(data[section+16:], rawSectionSize)
	binary.LittleEndian.PutUint32(data[section+20:], rawSectionOffset)
	binary.LittleEndian.PutUint32(data[section+36:], 0x60000020)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRuntimeDirRequiresACompletePackagerRuntime(t *testing.T) {
	target := runtimeTarget()
	dir := t.TempDir()
	writeTestRuntime(t, dir, target, "0.2.3-alpha.3")
	if err := validateRuntimeDir(dir, target, "0.2.3-alpha.3"); err != nil {
		t.Fatal(err)
	}
	if err := validateRuntimeDir(dir, target, "0.2.2-rc.5"); err == nil {
		t.Fatal("a different kernel must not pass as the requested one")
	}
	node := filepath.Join(dir, "node", "bin", "node")
	if strings.HasPrefix(target, "windows") {
		node += ".exe"
	}
	if err := os.Remove(node); err != nil {
		t.Fatal(err)
	}
	if err := validateRuntimeDir(dir, target, "0.2.3-alpha.3"); err == nil {
		t.Fatal("a runtime without Node must be rejected")
	}
}

func TestValidateRuntimeDirRejectsInvalidWindowsNode(t *testing.T) {
	target := runtimeTarget()
	if !strings.HasPrefix(target, "windows-") {
		t.Skip("Windows PE validation applies only to Windows runtimes")
	}
	dir := t.TempDir()
	writeTestRuntime(t, dir, target, "0.2.3-alpha.3")
	node := runtimeNodeFor(dir)
	if err := os.WriteFile(node, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := validateRuntimeDir(dir, target, "0.2.3-alpha.3"); err == nil {
		t.Fatal("an empty, non-PE node.exe must not be accepted as a usable runtime")
	}
	writeTestWindowsPE(t, node, pe.IMAGE_FILE_MACHINE_ARM64)
	if err := validateRuntimeDir(dir, target, "0.2.3-alpha.3"); err == nil {
		t.Fatal("a Windows Node for another architecture must not be accepted")
	}
}

func TestNewestInstalledRuntimeSlotRanksKernels(t *testing.T) {
	state := t.TempDir()
	target := runtimeTarget()
	for _, kernel := range []string{"0.2.1-rc.4", "0.2.3-alpha.3", "0.2.2-rc.5"} {
		writeTestRuntime(t, installedRuntimeDir(state, kernel), target, kernel)
	}
	if got := newestInstalledRuntimeSlot(state, target); got != installedRuntimeDir(state, "0.2.3-alpha.3") {
		t.Fatalf("newest slot = %q", got)
	}
	// A half-written slot is ignored instead of being handed to the Host.
	broken := installedRuntimeDir(state, "0.2.4")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, "mygo-runtime.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := newestInstalledRuntimeSlot(state, target); got != installedRuntimeDir(state, "0.2.3-alpha.3") {
		t.Fatalf("incomplete slot chosen: %q", got)
	}
	if got := newestInstalledRuntimeSlot(t.TempDir(), target); got != "" {
		t.Fatalf("empty state must report no slot: %q", got)
	}
}

// installRuntimeEntry downloads once, verifies the digest and reuses the
// unpacked slot the next time.
func TestInstallRuntimeEntryDownloadsVerifiesAndReuses(t *testing.T) {
	target := runtimeTarget()
	payload := t.TempDir()
	writeTestRuntime(t, payload, target, "0.2.3-alpha.3")
	archive := filepath.Join(t.TempDir(), "runtime.zip")
	writeZip(t, archive, payload)
	digest := fileSHA256(t, archive)
	archiveInfo, err := os.Stat(archive)
	if err != nil {
		t.Fatal(err)
	}

	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.ServeFile(w, r, archive)
	}))
	defer server.Close()

	a := &desktop{stateDir: t.TempDir()}
	entry := runtimeIndexEntry{Kernel: "0.2.3-alpha.3", URL: server.URL, SHA256: digest, Size: archiveInfo.Size()}
	dir, err := a.installRuntimeEntry(context.Background(), entry, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateRuntimeDir(dir, target, "0.2.3-alpha.3"); err != nil {
		t.Fatal(err)
	}
	if requests != 1 {
		t.Fatalf("downloads = %d", requests)
	}
	if _, err := a.installRuntimeEntry(context.Background(), entry, nil); err != nil {
		t.Fatal(err)
	}
	if requests != 1 {
		t.Fatalf("an installed kernel must be reused, downloads = %d", requests)
	}
	// A digest mismatch never becomes a usable slot.
	bad := runtimeIndexEntry{Kernel: "0.2.4", URL: server.URL, SHA256: strings.Repeat("0", 64), Size: archiveInfo.Size()}
	if _, err := a.installRuntimeEntry(context.Background(), bad, nil); err == nil {
		t.Fatal("a runtime with the wrong digest must be rejected")
	}
	if _, err := os.Stat(installedRuntimeDir(a.stateDir, "0.2.4")); !os.IsNotExist(err) {
		t.Fatal("a rejected runtime must not be installed")
	}
}

func TestInstallRuntimeEntryRejectsInvalidKernelVersion(t *testing.T) {
	state := t.TempDir()
	a := &desktop{stateDir: state}
	entry := runtimeIndexEntry{Kernel: "..", URL: "http://example.test/runtime.zip", SHA256: strings.Repeat("a", 64), Size: 1}
	if _, err := a.installRuntimeEntry(context.Background(), entry, nil); err == nil {
		t.Fatal("a path-traversal kernel version was accepted")
	}
	if _, err := os.Stat(filepath.Join(state, "runtimes")); !os.IsNotExist(err) {
		t.Fatalf("invalid kernel version created a runtime path: %v", err)
	}
}

func TestInstallRuntimeEntryRejectsSizeMismatch(t *testing.T) {
	payload := t.TempDir()
	writeTestRuntime(t, payload, runtimeTarget(), "0.2.3")
	archive := filepath.Join(t.TempDir(), "runtime.zip")
	writeZip(t, archive, payload)
	archiveInfo, err := os.Stat(archive)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, archive)
	}))
	defer server.Close()
	a := &desktop{stateDir: t.TempDir()}
	entry := runtimeIndexEntry{Kernel: "0.2.3", URL: server.URL, SHA256: fileSHA256(t, archive), Size: archiveInfo.Size() + 1}
	if _, err := a.installRuntimeEntry(context.Background(), entry, nil); err == nil {
		t.Fatal("runtime with a catalog size that differs from the downloaded archive was accepted")
	}
	if _, err := os.Stat(installedRuntimeDir(a.stateDir, entry.Kernel)); !os.IsNotExist(err) {
		t.Fatalf("size-mismatched runtime was installed: %v", err)
	}
}

func TestRuntimeDiscoverySkipsBrokenAndForeignPackagedCopies(t *testing.T) {
	for _, failure := range []string{"missing Node", "foreign architecture", "malformed metadata", "directory instead of boot"} {
		t.Run(failure, func(t *testing.T) {
			exeDir, state := t.TempDir(), t.TempDir()
			packaged := filepath.Join(exeDir, "runtime")
			writeTestRuntime(t, packaged, runtimeTarget(), "0.2.4")
			switch failure {
			case "missing Node":
				if err := os.Remove(runtimeNodeFor(packaged)); err != nil {
					t.Fatal(err)
				}
			case "foreign architecture":
				foreign := "windows-arm64"
				if foreign == runtimeTarget() {
					foreign = "windows-amd64"
				}
				writeTestRuntime(t, packaged, foreign, "0.2.4")
			case "malformed metadata":
				writeTestFile(t, filepath.Join(packaged, "mygo-runtime.json"), "{interrupted write")
			case "directory instead of boot":
				boot := filepath.Join(packaged, "node_modules", "@deepseek-ai", "dsh", "lib", "profile-boot.js")
				if err := os.Remove(boot); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(boot, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if usableRuntimeDir(packaged, runtimeTarget()) || packagedRuntimeFor(exeDir) != "" {
				t.Fatal("a broken packaged runtime was accepted as installed")
			}
			good := installedRuntimeDir(state, "0.2.3")
			writeTestRuntime(t, good, runtimeTarget(), "0.2.3")
			if got := firstInstalledRuntime([]string{packaged, good}); got != good {
				t.Fatalf("discovery did not skip the broken runtime: %q", got)
			}
			a := &desktop{stateDir: state}
			if got := a.startupRuntimeDir(exeDir); got != good {
				t.Fatalf("startup chose %q instead of its usable downloaded kernel", got)
			}
		})
	}
	// Metadata-free npm installations retain their supported discovery path.
	npm := t.TempDir()
	writeTestFile(t, filepath.Join(npm, "node_modules", "@deepseek-ai", "dsh", "lib", "profile-boot.js"), "")
	if !usableRuntimeDir(npm, runtimeTarget()) {
		t.Fatal("a normal global npm installation was rejected")
	}
}

func TestInstallRuntimeEntryCanRetryAfterCancellationAndRepairTheSameVersion(t *testing.T) {
	const kernel = "0.2.3-alpha.3"
	payload := t.TempDir()
	writeTestRuntime(t, payload, runtimeTarget(), kernel)
	padding := make([]byte, 2<<20)
	if _, err := rand.Read(padding); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(payload, "padding.bin"), padding, 0o644); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "runtime.zip")
	writeZip(t, archive, payload)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			// The first request is a still-running download when the user quits.
			for range 16 {
				if _, err := w.Write(make([]byte, 256<<10)); err != nil {
					return
				}
			}
			return
		}
		http.ServeFile(w, r, archive)
	}))
	defer server.Close()
	a := &desktop{stateDir: t.TempDir()}
	broken := installedRuntimeDir(a.stateDir, kernel)
	writeTestRuntime(t, broken, runtimeTarget(), kernel)
	if err := os.Remove(runtimeNodeFor(broken)); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(broken, "previous-partial-install"), "keep until replacement is verified")
	entry := runtimeIndexEntry{Kernel: kernel, URL: server.URL, SHA256: fileSHA256(t, archive), Size: archiveSize(t, archive)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := a.installRuntimeEntry(ctx, entry, func(int64) { cancel() }); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled install returned %v", err)
	}
	if got := newestInstalledRuntimeSlot(a.stateDir, runtimeTarget()); got != "" {
		t.Fatalf("cancelled download became available: %q", got)
	}
	if _, err := os.Stat(filepath.Join(broken, "previous-partial-install")); err != nil {
		t.Fatalf("cancellation touched the old slot: %v", err)
	}
	dir, err := a.installRuntimeEntry(context.Background(), entry, nil)
	if err != nil {
		t.Fatal(err)
	}
	if dir != broken || validateRuntimeDir(dir, runtimeTarget(), kernel) != nil {
		t.Fatal("retry did not repair the existing version")
	}
	if _, err := os.Stat(filepath.Join(dir, "previous-partial-install")); !os.IsNotExist(err) {
		t.Fatal("the verified retry retained files from the partial install")
	}
	entries, err := os.ReadDir(filepath.Join(a.stateDir, "runtimes"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("retry left staging directories: %v / %v", entries, err)
	}
	for _, name := range []string{runtimeSlotName(kernel) + ".zip", runtimeSlotName(kernel) + ".zip.part"} {
		if _, err := os.Stat(filepath.Join(a.stateDir, "updates", "runtime", name)); !os.IsNotExist(err) {
			t.Fatalf("retry retained the archive %s: %v", name, err)
		}
	}
	// A full disk or preference write failure must not make a successful
	// install disappear on the next launch or require another large download.
	if err := os.Mkdir(a.preferencesPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	a.saveRuntimePreference(dir)
	if a.settings.error == "" {
		t.Fatal("the preference write unexpectedly succeeded")
	}
	reopened := &desktop{stateDir: a.stateDir}
	if got := reopened.startupRuntimeDir(t.TempDir()); got != dir {
		t.Fatalf("restart lost a verified runtime after preference failure: %q", got)
	}
	if _, err := reopened.installRuntimeEntry(context.Background(), entry, nil); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 2 {
		t.Fatalf("retry/restart made %d downloads, want exactly 2", requests.Load())
	}
}

func TestInstallRuntimeEntryRejectsAnInvalidArchiveBeforeReplacingItsSlot(t *testing.T) {
	for _, failure := range []string{"foreign target", "damaged zip"} {
		t.Run(failure, func(t *testing.T) {
			const kernel = "0.2.3"
			goodSource := t.TempDir()
			writeTestRuntime(t, goodSource, runtimeTarget(), kernel)
			goodArchive := filepath.Join(t.TempDir(), "runtime.zip")
			writeZip(t, goodArchive, goodSource)
			badArchive := filepath.Join(t.TempDir(), "runtime.zip")
			if failure == "foreign target" {
				badSource := t.TempDir()
				writeTestRuntime(t, badSource, "another-platform", kernel)
				writeZip(t, badArchive, badSource)
			} else if err := os.WriteFile(badArchive, []byte("interrupted archive"), 0o600); err != nil {
				t.Fatal(err)
			}
			var retry atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				archive := badArchive
				if retry.Load() {
					archive = goodArchive
				}
				http.ServeFile(w, r, archive)
			}))
			defer server.Close()
			a := &desktop{stateDir: t.TempDir()}
			final := installedRuntimeDir(a.stateDir, kernel)
			marker := filepath.Join(final, "previous-partial-install")
			writeTestFile(t, marker, "do not remove before validation")
			entry := runtimeIndexEntry{Kernel: kernel, URL: server.URL, SHA256: fileSHA256(t, badArchive), Size: archiveSize(t, badArchive)}
			if _, err := a.installRuntimeEntry(context.Background(), entry, nil); err == nil {
				t.Fatal("an invalid archive became an installed kernel")
			}
			if _, err := os.Stat(marker); err != nil {
				t.Fatalf("a failed verification touched the existing slot: %v", err)
			}
			if got := newestInstalledRuntimeSlot(a.stateDir, runtimeTarget()); got != "" {
				t.Fatalf("a failed verification exposed %q", got)
			}
			retry.Store(true)
			entry.SHA256 = fileSHA256(t, goodArchive)
			entry.Size = archiveSize(t, goodArchive)
			if _, err := a.installRuntimeEntry(context.Background(), entry, nil); err != nil {
				t.Fatalf("a corrected download could not be retried: %v", err)
			}
			if err := validateRuntimeDir(final, runtimeTarget(), kernel); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRuntimeMinimumAppSurvivesInstallationAndShellRollback(t *testing.T) {
	previousVersion := appVersion
	defer func() { appVersion = previousVersion }()
	for _, tc := range []struct{ name, catalogMinimum, archiveMinimum string }{
		{"catalog requirement", "0.2.0", ""},
		{"stricter archive requirement", "0.1.0", "0.2.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			appVersion = "0.2.0"
			source := t.TempDir()
			writeTestRuntime(t, source, runtimeTarget(), "0.2.3")
			path := filepath.Join(source, "mygo-runtime.json")
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var metadata map[string]any
			if err := json.Unmarshal(data, &metadata); err != nil {
				t.Fatal(err)
			}
			metadata["nodeSHA256"] = "keep the packager digest"
			metadata["futureMetadata"] = map[string]any{"enabled": true}
			if tc.archiveMinimum != "" {
				metadata["minApp"] = tc.archiveMinimum
			}
			data, err = json.Marshal(metadata)
			if err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, path, string(data))
			archive := filepath.Join(t.TempDir(), "runtime.zip")
			writeZip(t, archive, source)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.ServeFile(w, r, archive)
			}))
			defer server.Close()
			a := &desktop{stateDir: t.TempDir()}
			entry := runtimeIndexEntry{Kernel: "0.2.3", URL: server.URL, SHA256: fileSHA256(t, archive), Size: archiveSize(t, archive), MinApp: tc.catalogMinimum}
			dir, err := a.installRuntimeEntry(context.Background(), entry, nil)
			if err != nil {
				t.Fatal(err)
			}
			persisted, err := readRuntimeMetadata(dir)
			if err != nil || persisted.MinApp != "0.2.0" {
				t.Fatalf("installed requirement was lost: %+v / %v", persisted, err)
			}
			data, err = os.ReadFile(filepath.Join(dir, "mygo-runtime.json"))
			if err != nil {
				t.Fatal(err)
			}
			var saved map[string]json.RawMessage
			if err := json.Unmarshal(data, &saved); err != nil {
				t.Fatal(err)
			}
			if string(saved["nodeSHA256"]) != `"keep the packager digest"` || !strings.Contains(string(saved["futureMetadata"]), "true") {
				t.Fatalf("installation discarded packager metadata: %s", data)
			}
			older := installedRuntimeDir(a.stateDir, "0.2.2")
			writeTestRuntime(t, older, runtimeTarget(), "0.2.2")
			appVersion = "0.1.0"
			if err := validateRuntimeDir(dir, runtimeTarget(), ""); err == nil {
				t.Fatal("rolling the shell back accepted an incompatible kernel")
			}
			if got := a.startupRuntimeDir(t.TempDir()); got != older {
				t.Fatalf("older shell did not reuse its compatible slot: %q", got)
			}
			appVersion = "dev"
			if err := validateRuntimeDir(dir, runtimeTarget(), ""); err != nil {
				t.Fatalf("an unversioned development build was treated as a released 0.0.0: %v", err)
			}
		})
	}
}

func TestRuntimeProvisioningFailureSurvivesLateStartupAndTheUserCanRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	release := make(chan struct{})
	requested := make(chan struct{}, 4)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempt := requests.Add(1)
		requested <- struct{}{}
		if attempt == 1 {
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		http.Error(w, "temporarily offline", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	t.Setenv("DSH_MYGO_APP_UPDATE_URL", server.URL+"/latest.json")
	a := &desktop{ctx: ctx, stateDir: t.TempDir()}
	defer func() {
		cancel()
		a.hostStarts.Wait()
	}()
	a.project.Path = t.TempDir()
	calls := make(chan func())
	a.runtimeUI = nativeCarrierTestDispatcher(ctx, calls)
	nextUI := func() func() {
		t.Helper()
		select {
		case fn := <-calls:
			return fn
		case <-time.After(5 * time.Second):
			t.Fatal("runtime operation did not return to the UI")
			return nil
		}
	}
	a.reconnect()
	// Hold the project startup completion, then fail the real HTTP catalog
	// request first. The old future must not replace that failure with progress.
	startupCompletion := nextUI()
	select {
	case <-requested:
	case <-time.After(5 * time.Second):
		t.Fatal("the missing kernel never requested its catalog")
	}
	if !a.startRuntimeProvisioning() || requests.Load() != 1 {
		t.Fatal("a repeated click started another provisioning operation")
	}
	view := ui.NewTester(a.startupView, 800, 600)
	view.SetLocale("zh-CN")
	if err := view.Click("重试"); err == nil {
		// Disabled buttons may be reported as found by the tester, but a
		// premature click must never erase the active download notice.
		if a.notice == "" {
			t.Fatal("clicking retry before startup settled erased its progress")
		}
	}
	close(release)
	nextUI()()
	failure := a.notice
	if a.runtimeProvisioning || !strings.HasPrefix(failure, nativeDesktopText(a.nativeLocale(), "runtimePrepareFailed")) {
		t.Fatalf("catalog failure did not become retryable: provisioning=%v notice=%q", a.runtimeProvisioning, failure)
	}
	startupCompletion()
	if a.connecting || a.notice != failure {
		t.Fatalf("late startup hid the download failure: connecting=%v notice=%q", a.connecting, a.notice)
	}
	view = ui.NewTester(a.startupView, 800, 600)
	view.SetLocale("zh-CN")
	if !view.HasText(failure) || !view.HasText("重试") {
		t.Fatalf("the failure screen lost its retry action: %v", view.Texts())
	}
	if err := view.Click("重试"); err != nil {
		t.Fatalf("the user could not retry a failed download: %v", err)
	}
	// The second real request also fails, exercising the complete retry rather
	// than replacing the installer with a test double.
	for range 2 {
		nextUI()()
	}
	if requests.Load() != 2 || a.runtimeProvisioning || a.connecting {
		t.Fatalf("retry did not settle: requests=%d provisioning=%v connecting=%v", requests.Load(), a.runtimeProvisioning, a.connecting)
	}
	if !strings.HasPrefix(a.notice, nativeDesktopText(a.nativeLocale(), "runtimePrepareFailed")) {
		t.Fatalf("retry remained on a spinner: %q", a.notice)
	}
	a.hostStarts.Wait()
}

func TestRuntimeRelaunchPreservesArgumentsAndOnlyReplacesStaleNode(t *testing.T) {
	dir := t.TempDir()
	writeTestRuntime(t, dir, runtimeTarget(), "0.2.3")
	bundled := runtimeNodeFor(dir)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, selected, replacement string
	}{
		{"valid explicit Node", executable, ""},
		{"deleted explicit Node", filepath.Join(t.TempDir(), "deleted-runtime", "node.exe"), bundled},
		{"first launch without Node", "", bundled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			replacement := runtimeReplacementNode(tc.selected, dir)
			if replacement != tc.replacement {
				t.Fatalf("replacement Node = %q, want %q", replacement, tc.replacement)
			}
			for _, oldRuntime := range [][]string{{"-runtime", "old"}, {"--runtime=old"}} {
				previous := append([]string{"-state", `C:\用户数据`, "-project", `C:\项目甲`, "-read-only", "-use-provider-env", "-check-update", "--node=" + tc.selected}, oldRuntime...)
				args := runtimeRelaunchArgs(previous, dir, replacement)
				parser := flag.NewFlagSet("relaunch", flag.ContinueOnError)
				parser.SetOutput(io.Discard)
				state, project := parser.String("state", "", ""), parser.String("project", "", "")
				kernel, node := parser.String("runtime", "", ""), parser.String("node", "", "")
				readOnly, provider, check := parser.Bool("read-only", false, ""), parser.Bool("use-provider-env", false, ""), parser.Bool("check-update", false, "")
				if err := parser.Parse(args); err != nil {
					t.Fatalf("restart arguments cannot be parsed: %v", err)
				}
				wantNode := tc.selected
				if replacement != "" {
					wantNode = replacement
				}
				if *state != `C:\用户数据` || *project != `C:\项目甲` || *kernel != dir || *node != wantNode || !*readOnly || !*provider || !*check {
					t.Fatalf("restart lost its launch configuration: %v", args)
				}
			}
		})
	}
}
