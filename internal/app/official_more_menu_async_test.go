package app

import (
	"context"
	"image"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type sessionDirectoryProbe struct {
	unavailableBridge
	lists, icons atomic.Int32
	listAnswer   chan []openApp
	iconAnswer   chan ui.ImageSource
	updates      chan func()
}

func (p *sessionDirectoryProbe) List(ctx context.Context) ([]openApp, error) {
	p.lists.Add(1)
	select {
	case apps := <-p.listAnswer:
		if apps == nil {
			return nil, ErrBridgeNotConnected
		}
		return apps, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p *sessionDirectoryProbe) Icon(ctx context.Context, id string) (ui.ImageSource, error) {
	p.icons.Add(1)
	select {
	case icon := <-p.iconAnswer:
		if icon == nil || id != "editor" {
			return nil, ErrBridgeNotConnected
		}
		return icon, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (p *sessionDirectoryProbe) next(t *testing.T) func() {
	t.Helper()
	select {
	case apply := <-p.updates:
		return apply
	case <-time.After(3 * time.Second):
		t.Fatal("directory lookup did not schedule a UI update")
		return nil
	}
}

func newSessionDirectoryProbe(t *testing.T) (*desktop, *sessionDirectoryProbe) {
	p := &sessionDirectoryProbe{listAnswer: make(chan []openApp, 1), iconAnswer: make(chan ui.ImageSource, 1), updates: make(chan func(), 8)}
	a := &desktop{ctx: t.Context(), window: &mygo.Window{}, bridge: &shellBridge{OpenIn: p},
		runtimeUI: func(apply func()) { p.updates <- apply }}
	return a, p
}

func TestSessionDirectoryMenuUsesAsyncCatalog(t *testing.T) {
	a, probe := newSessionDirectoryProbe(t)
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(44).Children(func() { a.conversationMoreActions(c) })
	}, 620, 440)
	if err := view.Click("更多操作"); err != nil {
		t.Fatal(err)
	}
	if a.fileActions.directories != nil || probe.lists.Load() != 0 {
		t.Fatal("opening the top-level menu started application discovery")
	}
	if err := view.Click("在应用中打开"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("在文件夹中显示") || !a.fileHeaderDirectoryApplications().pending {
		t.Fatalf("missing fallback during pending discovery: %v", view.Texts())
	}
	registry := a.contextMenus
	probe.listAnswer <- []openApp{{ID: "editor", Label: "Fixture Editor"}}
	probe.next(t)()
	view.Frame()
	if !view.HasText("Fixture Editor") || !a.openAppIconLoading["editor"] {
		t.Fatalf("app did not appear before icon completion: %v", view.Texts())
	}
	view.Frame()
	probe.iconAnswer <- ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	probe.next(t)()
	view.Frame()
	if a.openAppIcons["editor"] == nil || a.contextMenus != registry || probe.lists.Load() != 1 || probe.icons.Load() != 1 {
		t.Fatal("icon failed or the catalog was rebuilt for an icon")
	}
}

func TestSessionDirectoryMenuFailureAndLifecycle(t *testing.T) {
	a, probe := newSessionDirectoryProbe(t)
	state := a.fileHeaderDirectoryApplications()
	state.openAfterLoad = &fileActionSource{}
	probe.listAnswer <- nil
	probe.next(t)()
	for range 5 {
		a.fileHeaderDirectoryApplications()
	}
	if state.pending || !state.ready || state.openAfterLoad != nil || a.notice == "" || probe.lists.Load() != 1 {
		t.Fatal("failed discovery retried without a gesture or lost the deferred command")
	}
	a.retryDirectoryDiscovery()
	a.fileHeaderDirectoryApplications()
	probe.listAnswer <- []openApp{{ID: "editor", Label: "Fixture Editor"}}
	probe.next(t)()
	if !state.ready || len(state.apps) != 1 || probe.lists.Load() != 2 {
		t.Fatal("a fresh gesture did not recover discovery")
	}
	a.loadOpenAppIcon("editor")
	probe.iconAnswer <- nil
	probe.next(t)()
	a.loadOpenAppIcon("editor")
	if a.openAppIconLoading["editor"] || probe.icons.Load() != 1 {
		t.Fatal("failed icon triggered an unbounded retry")
	}
	a.retryDirectoryDiscovery()
	a.loadOpenAppIcon("editor")
	probe.iconAnswer <- ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 8, 8)))
	apply := probe.next(t)
	a.window = nil
	apply()
	if a.openAppIcons["editor"] != nil {
		t.Fatal("stale icon was installed after the window closed")
	}
}
