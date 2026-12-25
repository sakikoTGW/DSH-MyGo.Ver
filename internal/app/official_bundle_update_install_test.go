package app

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// A bundle update deletes the old root after the new one launches, so the
// installer's uninstaller and a portable data directory must move into the new
// root, and a rollback must return them to the old one.
func TestReleaseBundleUpdateKeepsEntriesTheBundleDoesNotShip(t *testing.T) {
	plan := releaseFixturePlan(t)
	writeTestFile(t, filepath.Join(plan.Root, "Uninstall.exe"), "uninstaller")
	writeTestFile(t, filepath.Join(plan.Root, dataDirName, "workspace.json"), "user data")
	if err := applyAppBundleUpdate(plan); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, filepath.Join(plan.Root, "runtime", "marker.txt")); got != "new" {
		t.Fatalf("new runtime not installed: %q", got)
	}
	if got := readTestFile(t, filepath.Join(plan.Root, "Uninstall.exe")); got != "uninstaller" {
		t.Fatalf("uninstaller not kept: %q", got)
	}
	if got := readTestFile(t, filepath.Join(plan.Root, dataDirName, "workspace.json")); got != "user data" {
		t.Fatalf("portable data not kept: %q", got)
	}
	if want := []string{dataDirName, "Uninstall.exe"}; !reflect.DeepEqual(plan.Carried, want) {
		t.Fatalf("carried %v, want %v", plan.Carried, want)
	}
	if err := rollbackAppBundleUpdate(plan); err != nil {
		t.Fatal(err)
	}
	if got := readTestFile(t, filepath.Join(plan.Root, "runtime", "marker.txt")); got != "old" {
		t.Fatalf("old runtime not restored: %q", got)
	}
	if got := readTestFile(t, filepath.Join(plan.Root, dataDirName, "workspace.json")); got != "user data" {
		t.Fatalf("rollback lost portable data: %q", got)
	}
	if _, err := os.Stat(filepath.Join(plan.Prepared, dataDirName)); !os.IsNotExist(err) {
		t.Fatalf("rollback left portable data in the rejected bundle: %v", err)
	}
}

func TestInstallEntriesMissingFromListsOnlyUnshippedEntries(t *testing.T) {
	old, bundle := t.TempDir(), t.TempDir()
	for _, path := range []string{"DSH-MyGo.exe", "Uninstall.exe", filepath.Join("runtime", "package.json"), filepath.Join(dataDirName, "workspace.json")} {
		writeTestFile(t, filepath.Join(old, path), "old")
	}
	for _, path := range []string{"DSH-MyGo.exe", "ghostty-vt.dll", filepath.Join("runtime", "package.json")} {
		writeTestFile(t, filepath.Join(bundle, path), "new")
	}
	missing, err := installEntriesMissingFrom(old, bundle)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{dataDirName, "Uninstall.exe"}; !reflect.DeepEqual(missing, want) {
		t.Fatalf("missing %v, want %v", missing, want)
	}
}

func TestMoveInstallEntriesUndoesAPartialMove(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(from, "Uninstall.exe"), "uninstaller")
	if err := moveInstallEntries(from, to, []string{"Uninstall.exe", "absent"}); err == nil {
		t.Fatal("moving an absent entry succeeded")
	}
	if got := readTestFile(t, filepath.Join(from, "Uninstall.exe")); got != "uninstaller" {
		t.Fatalf("moved entry was not returned: %q", got)
	}
	if _, err := os.Stat(filepath.Join(to, "Uninstall.exe")); !os.IsNotExist(err) {
		t.Fatalf("partial move left a copy behind: %v", err)
	}
}

// A portable install keeps the staged download inside the root the helper
// renames, so the helper must start from somewhere else.
func TestUpdateHelperDirLeavesTheInstallRoot(t *testing.T) {
	parent := t.TempDir()
	t.Setenv("TMP", t.TempDir())
	t.Setenv("TEMP", os.Getenv("TMP"))
	root := filepath.Join(parent, "DSH-MyGo")
	portable := filepath.Join(root, dataDirName, "updates", "0.1.0-beta.2", "DSH-MyGo.zip")
	dir, err := updateHelperDir(portable, root)
	if err != nil {
		t.Fatal(err)
	}
	if relative, err := filepath.Rel(root, dir); err == nil && filepath.IsLocal(relative) {
		t.Fatalf("helper directory %s is inside the install root", dir)
	}
	installed := filepath.Join(parent, "AppData", "DSH-MyGo", "updates", "0.1.0-beta.2", "DSH-MyGo.zip")
	installedHelper, err := updateHelperDir(installed, root)
	if err != nil {
		t.Fatal(err)
	}
	if relative, err := filepath.Rel(filepath.Dir(installed), installedHelper); err == nil && filepath.IsLocal(relative) {
		t.Fatalf("helper will be deleted when the replacement prunes downloads: %s", installedHelper)
	}
	if dir, err := updateHelperDir(filepath.Join(root, "DSH-MyGo.zip"), root); err != nil || strings.EqualFold(dir, root) {
		t.Fatalf("download at the root kept the helper there: %s, %v", dir, err)
	}
}

func TestPruneAppUpdateDownloadsKeepsNewerVersions(t *testing.T) {
	state := t.TempDir()
	for _, version := range []string{"0.1.0-beta.1", "0.1.0-beta.2", "0.1.0-beta.3", "0.1.0"} {
		writeTestFile(t, filepath.Join(state, "updates", version, "DSH-MyGo.zip"), version)
	}
	pruneAppUpdateDownloads(state, "dev")
	if _, err := os.Stat(filepath.Join(state, "updates", "0.1.0-beta.1")); err != nil {
		t.Fatalf("an unversioned build pruned downloads: %v", err)
	}
	pruneAppUpdateDownloads(state, "0.1.0-beta.2")
	for version, kept := range map[string]bool{"0.1.0-beta.1": false, "0.1.0-beta.2": false, "0.1.0-beta.3": true, "0.1.0": true} {
		_, err := os.Stat(filepath.Join(state, "updates", version))
		if kept && err != nil || !kept && !os.IsNotExist(err) {
			t.Fatalf("%s kept=%v: %v", version, kept, err)
		}
	}
}

// A complete packaged runtime wins in both release and development builds.
// Without it, an existing compatible preference remains reusable.
func TestStartupRuntimePrefersThePackagedRuntimeInReleaseBuilds(t *testing.T) {
	exeDir, preferred := t.TempDir(), t.TempDir()
	packaged := filepath.Join(exeDir, "runtime")
	writeTestRuntime(t, packaged, runtimeTarget(), "0.2.3-alpha.3")
	writeTestRuntime(t, preferred, runtimeTarget(), "0.2.3-alpha.2")
	withPreference := func() *desktop {
		a := &desktop{stateDir: t.TempDir()}
		data, err := json.Marshal(map[string]string{"runtimeDir": preferred})
		if err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, a.preferencesPath(), string(data))
		return a
	}

	t.Setenv("DSH_MYGO_APP_UPDATE_URL", "https://example.invalid/{channel}/latest.json")
	if got := withPreference().startupRuntimeDir(exeDir); got != packaged {
		t.Fatalf("release build started %q, want the packaged runtime %q", got, packaged)
	}
	t.Setenv("DSH_MYGO_APP_UPDATE_URL", "")
	if defaultAppUpdateURL != "" {
		t.Skip("this test binary was built with a release feed")
	}
	if got := withPreference().startupRuntimeDir(exeDir); got != packaged {
		t.Fatalf("build without a feed started %q, want the complete packaged runtime %q", got, packaged)
	}
	if err := os.RemoveAll(packaged); err != nil {
		t.Fatal(err)
	}
	if got := withPreference().startupRuntimeDir(exeDir); got != preferred {
		t.Fatalf("build without a packaged runtime started %q, want preference %q", got, preferred)
	}
}

// A portable install downloads into DSH-MyGo-data inside the root the helper
// renames. With the real built helper this pins both halves of that layout:
// the helper starts outside the root (Windows refuses the rename otherwise)
// and the data directory survives in the new root.
func TestReleasePortableBundleUpdateRunsHelperOutsideRootAndKeepsData(t *testing.T) {
	current := os.Getenv("DSH_MYGO_TEST_UPDATE_HELPER")
	if current == "" {
		t.Skip("set DSH_MYGO_TEST_UPDATE_HELPER to the built desktop binary")
	}
	plan := releaseFixturePlan(t)
	staged := filepath.Join(plan.Root, dataDirName, "updates", "0.1.0-beta.2", "DSH-MyGo.zip")
	writeTestFile(t, staged, "downloaded bundle")
	writeTestFile(t, filepath.Join(plan.Root, dataDirName, "workspace.json"), "user data")
	gate := filepath.Join(t.TempDir(), "release")
	held := exec.Command(os.Getenv("DSH_MYGO_TEST_RELEASE_FIXTURE"), "--hold", gate)
	held.SysProcAttr = hiddenCommandAttr()
	if err := held.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Process.Kill(); _, _ = held.Process.Wait() }()
	marker := filepath.Join(filepath.Dir(gate), "restarted")
	plan.ParentPID, plan.WorkingDirectory, plan.Args = held.Process.Pid, filepath.Dir(gate), []string{"--marker", marker}
	if err := startAppBundleUpdateHelper(current, staged, plan); err != nil {
		t.Fatal(err)
	}
	helperDir := filepath.Dir(plan.ResultPath)
	t.Cleanup(func() {
		for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(100 * time.Millisecond) {
			if err := os.RemoveAll(helperDir); err == nil || time.Now().After(deadline) {
				return
			}
		}
	})
	if relative, err := filepath.Rel(plan.Root, helperDir); err == nil && filepath.IsLocal(relative) {
		t.Fatalf("helper started inside the install root: %s", helperDir)
	}
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := held.Wait(); err != nil {
		t.Fatal(err)
	}
	waitForReleaseFile(t, plan.ResultPath)
	var result struct {
		Installed bool
		Error     string
	}
	if err := json.Unmarshal([]byte(readTestFile(t, plan.ResultPath)), &result); err != nil || !result.Installed {
		t.Fatalf("helper result: %+v / %v", result, err)
	}
	waitForReleaseFile(t, marker)
	if got := readTestFile(t, filepath.Join(plan.Root, "runtime", "marker.txt")); got != "new" {
		t.Fatalf("portable update did not replace the runtime: %q", got)
	}
	if got := readTestFile(t, filepath.Join(plan.Root, dataDirName, "workspace.json")); got != "user data" {
		t.Fatalf("portable data lost: %q", got)
	}
	if _, err := os.Stat(plan.Backup); !os.IsNotExist(err) {
		t.Fatalf("backup of the replaced bundle remains: %v", err)
	}
}

func TestReleaseBuildNeverInstallsAnNpmRuntime(t *testing.T) {
	t.Setenv("DSH_MYGO_APP_UPDATE_URL", "https://example.invalid/{channel}/latest.json")
	a := &desktop{stateDir: t.TempDir()}
	a.settings.updateStatus, a.settings.updateLatest = "available", "0.2.3-alpha.3"
	a.installRuntimeUpdate()
	if a.settings.updateStatus != "available" {
		t.Fatalf("release build started an npm runtime install: %q", a.settings.updateStatus)
	}
	if _, err := os.Stat(filepath.Join(a.stateDir, "runtimes")); !os.IsNotExist(err) {
		t.Fatalf("release build created an npm runtime directory: %v", err)
	}
}
