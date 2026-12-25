package dsh

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestInstalledRuntimeRootAcceptsTheFoldersAUserMayName(t *testing.T) {
	prefix := t.TempDir()
	pkg := filepath.Join(prefix, "node_modules", "@deepseek-ai", "dsh")
	if err := os.MkdirAll(filepath.Join(pkg, "lib"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "lib", "profile-boot.js"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	for _, test := range []struct{ name, dir, want string }{
		{"install root", prefix, prefix},
		{"node_modules", filepath.Join(prefix, "node_modules"), prefix},
		{"global package folder", pkg, prefix},
		{"unrelated folder", other, other},
		{"empty", "", ""},
	} {
		if got := InstalledRuntimeRoot(test.dir); got != test.want {
			t.Errorf("%s: InstalledRuntimeRoot(%q) = %q, want %q", test.name, test.dir, got, test.want)
		}
	}
	cfg, err := normalizeConfig(Config{RuntimeRoot: pkg, StateDir: t.TempDir()})
	if err != nil {
		t.Fatalf("normalizeConfig with the package folder: %v", err)
	}
	if cfg.RuntimeRoot != prefix {
		t.Fatalf("RuntimeRoot = %q, want %q", cfg.RuntimeRoot, prefix)
	}
}

func TestNormalizeConfigResolvesRelativeNodeBeforeChangingWorkingDirectory(t *testing.T) {
	workingDirectory := t.TempDir()
	runtimeRoot := t.TempDir()
	pkg := filepath.Join(runtimeRoot, "node_modules", "@deepseek-ai", "dsh", "lib")
	if err := os.MkdirAll(pkg, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "profile-boot.js"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	probeDir, err := os.MkdirTemp(cwd, ".relative-node-path-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(probeDir) })
	probeExecutable := filepath.Join(probeDir, filepath.Base(executable))
	source, err := os.Open(executable)
	if err != nil {
		t.Fatal(err)
	}
	destination, err := os.Create(probeExecutable)
	if err != nil {
		_ = source.Close()
		t.Fatal(err)
	}
	if _, err := io.Copy(destination, source); err != nil {
		_ = source.Close()
		_ = destination.Close()
		t.Fatal(err)
	}
	if err := source.Close(); err != nil {
		t.Fatal(err)
	}
	if err := destination.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(probeExecutable, 0o700); err != nil {
		t.Fatal(err)
	}
	nodePath, err := filepath.Rel(cwd, probeExecutable)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := normalizeConfig(Config{
		NodePath:         nodePath,
		RuntimeRoot:      runtimeRoot,
		StateDir:         t.TempDir(),
		WorkingDirectory: workingDirectory,
	})
	if err != nil {
		t.Fatalf("normalizeConfig: %v", err)
	}
	if !filepath.IsAbs(cfg.NodePath) {
		t.Fatalf("explicit relative NodePath stayed relative: %q", cfg.NodePath)
	}

	cmd := exec.Command(cfg.NodePath, "-test.run=^TestRelativeNodePathChildProbe$")
	cmd.Dir = cfg.WorkingDirectory
	cmd.Env = append(os.Environ(), "DSH_MYGO_RELATIVE_NODE_PROBE=1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("start the normalized executable from the configured working directory: %v\n%s", err, output)
	}
}

func TestRelativeNodePathChildProbe(t *testing.T) {
	if os.Getenv("DSH_MYGO_RELATIVE_NODE_PROBE") != "1" {
		return
	}
}
