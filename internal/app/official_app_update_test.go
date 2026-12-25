package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestCompareAppVersions(t *testing.T) {
	for _, tc := range []struct {
		left, right string
		want        int
	}{
		{"0.2.4", "0.2.3", 1},
		{"0.2.3", "0.2.4", -1},
		{"v0.2.3", "0.2.3", 0},
		{"0.2", "0.2.0", 0},
		{"1.0", "0.9.9", 1},
		{"dev", "0.0.1", -1},
		{"0.2.1-rc.5", "0.2.1", -1},
		{"0.2.1-rc.10", "0.2.1-rc.9", 1},
		{"0.2.1+build.2", "0.2.1+build.1", 0},
		{"", "0.1", -1},
	} {
		if got := compareAppVersions(tc.left, tc.right); got != tc.want {
			t.Errorf("compare(%q,%q) = %d, want %d", tc.left, tc.right, got, tc.want)
		}
	}
}

func TestCheckAppUpdateManifestAndDownload(t *testing.T) {
	payload := []byte("new shell binary")
	sum := sha256.Sum256(payload)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manifest.json":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"product": desktopProductName,
				"version": "0.2.4",
				"url":     server.URL + "/DSH-MyGo.exe",
				"sha256":  hex.EncodeToString(sum[:]),
				"notes":   "test release",
				"mandatory": map[string]any{
					"minVersion": "0.2.0", "message": "required",
				},
			})
		case "/DSH-MyGo.exe":
			_, _ = w.Write(payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	manifest, err := fetchAppUpdateManifest(context.Background(), server.URL+"/manifest.json")
	if err != nil {
		t.Fatalf("fetch manifest: %v", err)
	}
	if manifest.Version != "0.2.4" || manifest.Notes != "test release" || manifest.Mandatory == nil {
		t.Fatalf("manifest = %+v", manifest)
	}
	if compareAppVersions(manifest.Mandatory.MinVersion, "0.1.9") <= 0 {
		t.Fatal("mandatory minimum did not compare as newer")
	}
	dest := filepath.Join(t.TempDir(), "updates", "DSH-MyGo.exe")
	if err := downloadAppUpdate(context.Background(), manifest.URL, dest, manifest.SHA256, nil); err != nil {
		t.Fatalf("download: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("downloaded = %q, %v", got, err)
	}
	bad := filepath.Join(t.TempDir(), "bad.exe")
	if err := downloadAppUpdate(context.Background(), manifest.URL, bad, string(make([]byte, 64)), nil); err == nil {
		t.Fatal("a mismatched SHA-256 was accepted")
	}
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatal("a failed download left its staging file behind")
	}
}

func TestInstallAppUpdateSwapsAndRestores(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "DSH-MyGo.exe")
	staged := filepath.Join(dir, "new.exe")
	if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := installAppUpdate(staged, target); err != nil {
		t.Fatalf("install: %v", err)
	}
	got, _ := os.ReadFile(target)
	if string(got) != "new" {
		t.Fatalf("target = %q, want new", got)
	}
	backup, _ := os.ReadFile(target + ".old")
	if string(backup) != "old" {
		t.Fatalf("backup = %q, want old", backup)
	}

	failing := filepath.Join(dir, "missing.exe")
	if err := installAppUpdate(failing, target); err == nil {
		t.Fatal("installing a missing file succeeded")
	}
	got, _ = os.ReadFile(target)
	if string(got) != "new" {
		t.Fatalf("failed install lost the target: %q", got)
	}
}

func TestAppUpdateDialogMandatoryHasNoDismiss(t *testing.T) {
	a := &desktop{}
	a.appUpdate = appUpdateState{show: true, mandatory: true, version: "0.2.4", message: "必须更新"}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.appUpdateDialog(c)
	}, 640, 420)
	view.SetLocale("zh-CN")
	if !view.HasText("请更新后继续使用") || !view.HasText("必须更新") {
		t.Fatalf("mandatory dialog copy missing: %v", view.Texts())
	}
	if _, ok := view.AccessByRole(ui.RoleButton, "稍后"); ok {
		t.Fatal("mandatory update offered a dismiss button")
	}
	if _, ok := view.AccessByRole(ui.RoleButton, "下载更新"); !ok {
		t.Fatalf("mandatory update has no download action: %v", view.AccessAll())
	}

	a.appUpdate = appUpdateState{show: true, version: "0.2.4"}
	view = ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.appUpdateDialog(c)
	}, 640, 420)
	view.SetLocale("zh-CN")
	if _, ok := view.AccessByRole(ui.RoleButton, "稍后"); !ok {
		t.Fatalf("ordinary update has no later action: %v", view.AccessAll())
	}
}

func TestManualAppUpdateCheckReopensReadyPromptAfterLater(t *testing.T) {
	t.Setenv("DSH_MYGO_APP_UPDATE_URL", "https://updates.example.invalid/latest.json")
	a := &desktop{}
	a.appUpdate = appUpdateState{show: true, ready: true, version: "0.2.4", staged: "staged.zip"}
	a.settings.updateStatus = "ready"
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() {
			a.titleStrip(c)
			a.appUpdateDialog(c)
		})
	}, 1024, 768)
	view.SetLocale("zh-CN")
	click := func(label string) {
		t.Helper()
		if err := view.Click(label); err != nil {
			t.Fatal(err)
		}
		view.Frame()
	}

	click("稍后")
	if a.appUpdate.show {
		t.Fatal("Later did not hide the ready update prompt")
	}
	click("应用")
	click("检查更新")
	if !a.appUpdate.show {
		t.Fatal("manual update check did not reopen the ready update prompt")
	}
	if _, ok := view.AccessByRole(ui.RoleButton, "安装并重启"); !ok {
		t.Fatalf("reopened ready prompt omitted the install action: %v", view.AccessAll())
	}
}
