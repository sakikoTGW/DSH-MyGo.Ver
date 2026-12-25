package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Exercise the PowerShell producer and the actual desktop reader together.
// A first release has exactly one entry, which PowerShell can unwrap.
func TestFirstReleaseRuntimeCatalog(t *testing.T) {
	const version = "9999.0.0-beta.1"
	const kernel = "0.3.0-rc.4"
	out := t.TempDir()
	dir := filepath.Join(out, "nightly", version)
	writeTestFile(t, filepath.Join(dir, "payload", "runtime", "mygo-runtime.json"), `{"runtimeVersion":"`+kernel+`"}`)
	for _, name := range []string{version, version + "+dsh-" + kernel, "runtime-dsh-" + kernel} {
		writeTestFile(t, filepath.Join(dir, "DSH-MyGo-"+name+"-windows-amd64.zip"), "catalog fixture")
	}
	script := filepath.Join("scripts", "release.ps1")
	cmd := exec.Command("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script,
		"-Channel", "nightly", "-Version", version, "-OutputDir", out, "-SkipBuild")
	cmd.SysProcAttr = hiddenCommandAttr()
	if log, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("generate catalog: %v\n%s", err, log)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "runtime.json"))
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(raw)
	}))
	defer server.Close()
	index, err := fetchRuntimeIndex(context.Background(), server.URL)
	if err != nil || len(index.Versions) != 1 {
		t.Fatalf("read first catalog: %v\n%s", err, raw)
	}
	entry, err := selectRuntimeEntry(index, "windows-amd64", version)
	if err != nil || entry.Kernel != kernel {
		t.Fatalf("select kernel: %+v / %v", entry, err)
	}
}
