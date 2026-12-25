package app

import (
	"errors"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/features/rightbar/dockkit"
	"github.com/egoist/mygo"
)

// This page records navigation only. Native WebView2 state and controller
// movement remain covered by the separate GUI round trip.
type browserHostTestPage struct{ loads []string }

func (p *browserHostTestPage) LoadURL(url string) error { p.loads = append(p.loads, url); return nil }
func (*browserHostTestPage) GoBack()                    {}
func (*browserHostTestPage) GoForward()                 {}
func (*browserHostTestPage) Reload()                    {}
func (*browserHostTestPage) CanGoBack() bool            { return false }
func (*browserHostTestPage) CanGoForward() bool         { return false }
func (p *browserHostTestPage) URL() string {
	if len(p.loads) == 0 {
		return ""
	}
	return p.loads[len(p.loads)-1]
}

// FindInPage and the zoom controls are UI-only in these tests: navigation is
// what the host cases assert.
func (*browserHostTestPage) FindInPage(string, mygo.FindOptions) (mygo.FindResult, error) {
	return mygo.FindResult{}, nil
}
func (*browserHostTestPage) StopFindInPage()       {}
func (*browserHostTestPage) SetZoomFactor(float64) {}

func browserHostTestState(t *testing.T, a *desktop) *browserPanelState {
	t.Helper()
	for _, tab := range a.rightbarPanelOwner().tabs {
		if tab.kind == "browser" {
			return &tab.browser
		}
	}
	t.Fatal("fixture has no browser")
	return nil
}

func TestBrowserStorageReadyNavigatesLatestHostAfterMove(t *testing.T) {
	a := rightbarFixture(t)
	s := browserHostTestState(t, a)
	owner := a.rightbarPanelOwner()
	cache, created := storageTestCache()
	previous := browserSessions
	browserSessions = *cache
	t.Cleanup(func() {
		s.dispose()
		browserSessions.dispose(a)
		browserSessions = previous
	})
	// A sentinel opens only the existing storage-test keeper. It never invokes
	// native window operations; clear it before the completion invalidation.
	a.window = &mygo.Window{}
	s.navigate(a, "https://first.example/")
	s.navigate(a, "https://latest.example/path")
	if !s.storageWaiting || len(*created) != 1 {
		t.Fatal("navigation did not wait for one storage keeper")
	}
	partition := s.session
	w := &rightbarNativeWindow{app: a, owner: owner}
	host := a.newRightbarWindowHost(w)
	s.setHost(host)
	a.project = workspace.Project{Path: t.TempDir(), Name: "Other"}
	a.sessionID = "another-session"
	a.window = nil
	page := &browserHostTestPage{}
	s.page = page
	(*created)[0].ready(nil)
	if page.URL() != "https://latest.example/path" || len(page.loads) != 1 {
		t.Fatalf("storage completion navigation = %v", page.loads)
	}
	if s.currentHost != host || s.owner != owner || s.session != partition {
		t.Fatal("storage completion returned to the original carrier or changed owner/partition")
	}
	if s.storageWaiting || !s.storageReady {
		t.Fatal("storage completion did not settle")
	}
}

func TestBrowserStorageFailureCanRetryAfterHostChanges(t *testing.T) {
	a := rightbarFixture(t)
	s := browserHostTestState(t, a)
	owner := a.rightbarPanelOwner()
	cache, created := storageTestCache()
	previous := browserSessions
	browserSessions = *cache
	t.Cleanup(func() {
		s.dispose()
		browserSessions.dispose(a)
		browserSessions = previous
	})
	a.window = &mygo.Window{}
	s.navigate(a, "https://retry.example/")
	a.window = nil
	(*created)[0].ready(errors.New("keeper failed"))
	w := &rightbarNativeWindow{app: a, owner: owner}
	host := a.newRightbarWindowHost(w)
	a.window, host.window = &mygo.Window{}, &mygo.Window{}
	s.setHost(host)
	a.project = workspace.Project{Path: t.TempDir(), Name: "Other"}
	a.sessionID = "another-session"
	s.navigate(host, "https://retry.example/")
	if len(*created) != 2 || !s.storageWaiting || s.storageReady {
		t.Fatal("explicit retry did not acquire a replacement storage keeper")
	}
	if s.owner != owner || s.currentHost != host {
		t.Fatal("retry changed the original owner or carrier")
	}
	a.window, host.window = nil, nil
}

func TestBrowserPopupStaysInOwnerDockAfterMainSelectionChanges(t *testing.T) {
	a := rightbarFixture(t)
	s := browserHostTestState(t, a)
	s.setHost(a)
	owner := a.rightbarPanelOwner()
	w := &rightbarNativeWindow{app: a, owner: owner}
	host := a.newRightbarWindowHost(w)
	mainWindow, floatWindow := &mygo.Window{}, &mygo.Window{}
	a.window, host.window = mainWindow, floatWindow
	s.setHost(host)
	a.project = workspace.Project{Path: t.TempDir(), Name: "Other"}
	a.sessionID = "another-session"
	other := a.rightbarPanelOwner()
	popupHost, popupOwner := s.popupOwner()
	if popupOwner != owner || popupHost.rightbarPanelOwner() != owner || popupHost.window != mainWindow || popupHost.window == floatWindow {
		t.Fatal("popup did not resolve its original owner on the main native carrier")
	}
	// Test tab placement without creating a native page.
	a.window = nil
	beforeOwner, beforeOther := len(owner.tabs), len(other.tabs)
	tab := s.openPopup("https://popup.example/path")
	if tab == nil || owner.record(tab.id) != tab || len(owner.tabs) != beforeOwner+1 || len(other.tabs) != beforeOther {
		t.Fatal("popup was lost or opened in the newly selected Session")
	}
	pane, err := dockkit.FindTabPane(owner.dock.Layout(), dockkit.TabID(tab.id))
	if err != nil || pane.Host != dockkit.HostDock {
		t.Fatalf("popup is not in its owner dock: %+v, %v", pane, err)
	}
	if tab.browser.owner != owner || tab.browser.currentHost == nil || tab.browser.currentHost.window != nil {
		t.Fatal("new popup retained the floating carrier or lost its owner")
	}
	if a.sessionID != "another-session" || a.project.Path != other.project {
		t.Fatal("popup changed the main selection")
	}
}

func TestBrowserPopupRefusesInvalidAddressAndDisposedOccurrence(t *testing.T) {
	a := rightbarFixture(t)
	s := browserHostTestState(t, a)
	s.setHost(a)
	owner := a.rightbarPanelOwner()
	before := len(owner.tabs)
	if tab := s.openPopup("file:///private/file"); tab != nil || len(owner.tabs) != before || s.notice.address != browserFailureProtocol {
		t.Fatal("invalid popup opened a tab or lost the address refusal")
	}
	s.dispose()
	s.setHost(a)
	if tab := s.openPopup("https://closed.example/"); tab != nil || len(owner.tabs) != before || s.currentHost != nil {
		t.Fatal("disposed occurrence reacquired a host or opened a popup")
	}
}
