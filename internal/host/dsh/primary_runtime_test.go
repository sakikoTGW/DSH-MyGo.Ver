package dsh

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPrimaryRuntimeSourceAndChildEnvironment(t *testing.T) {
	const key = "DSH_PRIMARY_RUNTIME"
	t.Setenv(key, "")
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
	app, sdk := t.TempDir(), t.TempDir()
	exe := filepath.Join(app, "app.exe")
	makePayload := func(dir string) string {
		path := filepath.Join(dir, "primary-runtime")
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "runtime.json"), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if got := primaryRuntimeSource(sdk, exe); got != "" {
		t.Fatal(got)
	}
	packaged := makePayload(filepath.Join(app, "runtime"))
	if got := primaryRuntimeSource(sdk, exe); got != packaged {
		t.Fatalf("updated SDK did not find the app payload: %q", got)
	}
	payload := makePayload(sdk)
	cfg := Config{RuntimeRoot: sdk, StateDir: t.TempDir(), ManagementStateDir: t.TempDir(), Unified: true}
	check := func(want string) {
		t.Helper()
		if got, ok := environmentValue(childEnvironment(cfg), key); got != want || ok != (want != "") {
			t.Fatalf("primary runtime = %q (present %t), want %q", got, ok, want)
		}
	}
	check(payload)
	t.Setenv(key, packaged)
	check(packaged)
	t.Setenv(key, "relative-to-project")
	check("")
	t.Setenv(key, "")
	check("")
	t.Setenv(key, payload)
	cfg.ManagementStateDir = ""
	check("")
}
