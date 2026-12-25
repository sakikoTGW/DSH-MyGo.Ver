package app

import (
	"context"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func documentHTMLAwait64(t *testing.T, queue <-chan func(), condition func() bool) {
	t.Helper()
	guard := time.NewTimer(30 * time.Second)
	defer guard.Stop()
	for !condition() {
		select {
		case callback := <-queue:
			callback()
		case <-guard.C:
			t.Fatal("HTML operation did not reach its observed settlement")
		}
	}
}

func TestHTMLModeReloadAndCloseLifecycleParity64(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	queue := make(chan func(), 32)
	type dependency struct {
		ctx     context.Context
		release chan struct{}
	}
	pending := make(chan dependency, 4)
	type observation struct {
		ctx      context.Context
		resource documentHTMLResource
		changed  func()
	}
	watched := make(chan observation, 8)
	reads := make(chan string, 16)
	files := documentHTMLFiles{
		Read: func(ctx context.Context, session, path, base string) (documentHTMLFile, error) {
			if session != "original-session" {
				return documentHTMLFile{}, errors.New("wrong session authority")
			}
			reads <- path
			if base == "" {
				return documentHTMLFile{Data: []byte(`<h1>Fixture</h1><script src="app.js"></script>`), AbsolutePath: "root.html", Version: "root-v1"}, nil
			}
			if base != "root.html" || path != "app.js" {
				return documentHTMLFile{}, errors.New("wrong relative base")
			}
			operation := dependency{ctx: ctx, release: make(chan struct{})}
			pending <- operation
			<-operation.release // Deliberately settle after cancellation.
			return documentHTMLFile{Data: []byte("late script"), AbsolutePath: "app.js", Version: "asset-v1"}, nil
		},
		Watch: func(ctx context.Context, session string, resource documentHTMLResource, changed func()) error {
			watched <- observation{ctx, resource, changed}
			<-ctx.Done()
			return ctx.Err()
		},
	}
	state := &documentHTMLState{path: "root.html", session: "original-session", tabID: "isolated", interactive: true, mounted: true, parent: ctx, files: files, dispatch: func(fn func()) { queue <- fn }, invalidate: func() {}}
	t.Cleanup(state.close)
	state.reload()
	first := <-pending
	state.syncMode(false)
	if first.ctx.Err() == nil {
		t.Fatal("turning Coding Tools off did not cancel the pending JS read")
	}
	close(first.release)
	documentHTMLAwait64(t, queue, func() bool { return !state.loading })
	if state.err != nil || !strings.Contains(state.document, `sandbox=""`) || strings.Contains(state.document, `sandbox="allow-scripts"`) {
		t.Fatalf("static replacement was not published: %v", state.err)
	}
	root := <-watched
	if root.resource.Path != "root.html" {
		t.Fatalf("static mode watched dependencies instead of root: %+v", root.resource)
	}
	select {
	case extra := <-watched:
		t.Fatalf("static mode retained a dependency watch: %+v", extra.resource)
	default:
	}
	root.changed()
	documentHTMLAwait64(t, queue, func() bool { return state.loading })
	documentHTMLAwait64(t, queue, func() bool { return !state.loading })
	if root.ctx.Err() != nil {
		t.Fatal("manual/automatic reload released the root watch")
	}
	state.syncMode(true)
	second := <-pending
	close(second.release)
	documentHTMLAwait64(t, queue, func() bool { return !state.loading })
	if state.err != nil || !strings.Contains(state.document, `sandbox="allow-scripts"`) {
		t.Fatalf("interactive replacement failed: %v", state.err)
	}
	asset := <-watched
	if asset.resource.Path != "app.js" || root.ctx.Err() != nil {
		t.Fatalf("script mode lost root watch or failed to watch the asset: %+v", asset.resource)
	}
	state.syncMode(false)
	if asset.ctx.Err() == nil {
		t.Fatal("switching to static mode retained a JS/CSS watch")
	}
	documentHTMLAwait64(t, queue, func() bool { return !state.loading })
	// A queued watcher callback after retirement must not restart this state.
	before := state.generation
	state.close()
	root.changed()
	documentHTMLAwait64(t, queue, func() bool { return len(queue) == 0 })
	if root.ctx.Err() == nil || state.mounted || state.document != "" || state.loading || state.generation != before+1 {
		t.Fatal("close retained a reader, root watch, document or late publication")
	}
}

func TestHTMLUnmountAndTabReplacementParity64(t *testing.T) {
	cancelled, off := false, false
	s := &documentHTMLState{mounted: true, mount: 2, document: "retained", cancel: func() { cancelled = true }, off: []func(){func() { off = true }}}
	old := documentHTMLMount{state: s, id: 1}
	_ = old.Close()
	if cancelled || off || !s.mounted {
		t.Fatal("an old mount retired its successor")
	}
	current := documentHTMLMount{state: s, id: 2}
	_ = current.Close()
	if !cancelled || !off || s.mounted {
		t.Fatal("unmount did not retire its work")
	}
	a := rightbarFixture(t)
	tab := a.openRightbarRecord("text", "page.html", false)
	a.rightbarPanel().selectTab(tab.id)
	a.documentPreviewSync(a.documentPreviewAbsolute("page.html"))
	tab.document.html = s
	a.documentPreviewSync(a.documentPreviewAbsolute("notes.md"))
	if tab.document.html != nil || s.document != "" {
		t.Fatal("file replacement retained HTML work")
	}
	if documentPreviewShowsWrap("page.html") || !documentPreviewIsHTML("page.HTM") {
		t.Fatal("HTML renderer metadata differs from html/index.ts")
	}
}

func documentHTMLSave64(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("DSH_HTML64_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(filepath.Join(dir, name+".png"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

// This real Host test never starts App.Run or creates a native window. ui.Tester
// paints the production shell; authored HTML/WebView2 pixels remain unverified.
func TestHTMLInstalledHostAndNativeShellParity64(t *testing.T) {
	runtime := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if runtime == "" {
		t.Skip("DSH_MYGO_RUNTIME_ROOT is required for isolated Host HTML reads/watch")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	stateDir, project := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "page.html"), []byte(`<h1>真实原生外壳</h1><script src="./app.js"></script><link rel="stylesheet" href="./main.css">`), 0o600); err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{"app.js": "globalThis.fixture='native-host';", "main.css": "h1{color:green}"} {
		if err := os.WriteFile(filepath.Join(project, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	client, err := dsh.New(ctx, dsh.Config{RuntimeRoot: runtime, StateDir: stateDir, ManagementStateDir: stateDir, WorkingDirectory: project})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Error(err)
		}
	})
	session, err := client.Create(ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	a := rightbarFixture(t)
	a.ctx, a.client, a.sessionID, a.project.Path = ctx, client, session.ID, project
	queue := make(chan func(), 64)
	a.runtimeUI = func(fn func()) {
		select {
		case queue <- fn:
		case <-ctx.Done():
		}
	}
	tab := a.openRightbarRecord("text", "page.html", false)
	a.rightbarPanel().selectTab(tab.id)
	a.settings.developerTools = false
	t.Cleanup(a.disposeRightbar)
	shown := true
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() {
			if shown {
				documentPreviewBody(a, c)
			}
		})
	}, 960, 540)
	view.SetLocale("zh-CN")
	documentHTMLAwait64(t, queue, func() bool { return tab.document.html != nil && !tab.document.html.loading })
	if tab.document.html.err != nil {
		t.Fatalf("real complete-file HTML read failed: %v", tab.document.html.err)
	}
	view.Frame()
	if !view.HasText("HTML 已准备；无窗口模式不绘制原生 WebView。") {
		t.Fatalf("native shell did not report its honest headless limit: %v", view.Texts())
	}
	if _, ok := view.AccessByRole(ui.RoleButton, "自动换行"); ok {
		t.Fatal("HTML incorrectly exposes text wrapping")
	}
	documentHTMLSave64(t, view, "html-static-native-shell")
	a.settings.developerTools = true
	view.Frame()
	documentHTMLAwait64(t, queue, func() bool { return !tab.document.html.loading })
	if tab.document.html.err != nil || !strings.Contains(tab.document.html.document, `sandbox="allow-scripts"`) {
		t.Fatalf("real Host relative JS/CSS packing failed: %v", tab.document.html.err)
	}
	t.Logf("real Host runtime %s; Session-bound bytes, relative JS/CSS, opaque script package; no native window", runtime)
	view.Frame()
	documentHTMLSave64(t, view, "html-scripts-native-shell")
	// Read the real dependency, then observe a real change after the ready frame.
	files := a.documentHTMLFileService()
	root, err := files.Read(ctx, session.ID, filepath.Join(project, "page.html"), "")
	if err != nil {
		t.Fatal(err)
	}
	asset, err := files.Read(ctx, session.ID, "app.js", root.AbsolutePath)
	if err != nil || string(asset.Data) != "globalThis.fixture='native-host';" {
		t.Fatalf("Host baseFile-relative bytes differ: %+v %v", asset, err)
	}
	if _, err := files.Read(ctx, "missing-html-session", "app.js", root.AbsolutePath); err == nil {
		t.Fatal("HTML file service accepted another/missing Session authority")
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if _, err := files.Read(cancelled, session.ID, "app.js", root.AbsolutePath); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Host read survived: %v", err)
	}
	// Production header reload re-reads, clears old package and preserves mode.
	if err := view.Click("重新读取文件"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	documentHTMLAwait64(t, queue, func() bool { return tab.document.html != nil && !tab.document.html.loading })
	view.Frame()
	if tab.document.html.err != nil {
		t.Fatalf("native header reload failed: %v", tab.document.html.err)
	}
	shown = false
	view.Frame()
	if tab.document.html.mounted || tab.document.html.cancel != nil || tab.document.html.rootCancel != nil || tab.document.html.depCancel != nil {
		t.Fatal("leaving the native renderer retained a read/watch")
	}
}
