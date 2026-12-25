package app

import (
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

type fakeComputerThumbnail struct {
	closed   bool
	released int
}

func (s *fakeComputerThumbnail) alive() bool                                     { return !s.closed }
func (s *fakeComputerThumbnail) release()                                        { s.released++ }
func (s *fakeComputerThumbnail) present(uintptr, ui.Rect, float32, float32) bool { return true }

func TestComputerPreviewControls(t *testing.T) {
	a := &desktop{sessionID: "active"}
	v := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { a.computerPreviewView(c) })
	}, 1150, 720)
	v.SetLocale("zh-CN")
	s := &fakeComputerThumbnail{}
	p := &computerPreview{session: "active", source: 123, name: "绘图板", surface: s, deadline: v.Now().Add(time.Minute)}
	a.computerPreview = p
	v.Frame()
	v.Frame()
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatalf("click %s: %v %v", label, err, v.Texts())
		}
		v.Frame()
	}
	click("放大预览")
	if !p.large {
		t.Fatal("failed to enlarge")
	}
	click("还原预览")
	before := s.released
	click("收起预览")
	if !p.collapsed || p.large || s.released == before {
		t.Fatal("collapse did not release surface")
	}
	click("展开预览")
	if p.collapsed {
		t.Fatal("failed to reopen")
	}
	click("关闭预览")
	a.handleComputerPreview(dsh.Event{SessionID: "active", Status: "show", WindowID: "123", Text: p.name})
	v.Frame()
	_, dismissed := a.dismissedPreviews["active"][p.source]
	if !dismissed || v.HasText(p.name) || a.computerPreview != nil {
		t.Fatal("same source reopened dismissed preview")
	}
	a.handleComputerPreview(dsh.Event{SessionID: "active", Status: "clear"})
	if len(a.dismissedPreviews) != 0 {
		t.Fatal("disposed agent retained dismissal")
	}
}

func TestComputerPreviewLifetime(t *testing.T) {
	for _, reason := range []string{"session", "workspace", "expiry", "window", "blocked", "readOnly"} {
		t.Run(reason, func(t *testing.T) {
			a := &desktop{sessionID: "active", client: &dsh.Client{}}
			s := &fakeComputerThumbnail{}
			v := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { a.computerPreviewView(c) }) }, 1150, 720)
			p := &computerPreview{session: "active", source: 123, name: "测试", surface: s, deadline: v.Now().Add(time.Minute)}
			a.computerPreview = p
			v.Frame()
			if !v.HasText(p.name) {
				t.Fatal("preview not visible")
			}
			clear := dsh.Event{Type: "native/cua-preview", Status: "clear"}
			a.dispatchHostEvent(&projectRuntime{client: &dsh.Client{}}, clear)
			a.handleComputerPreview(dsh.Event{SessionID: "other", Status: "clear"})
			a.handleComputerPreview(dsh.Event{SessionID: "other", Status: "show", WindowID: "124", Text: "other"})
			a.handleComputerPreview(dsh.Event{SessionID: "active", Status: "show", WindowID: "4294967296", Text: "invalid"})
			if a.computerPreview != p {
				t.Fatal("unrelated event removed preview")
			}
			before := s.released
			switch reason {
			case "session":
				a.sessionID = "another"
			case "workspace":
				a.workspaceGeneration++
			case "expiry":
				p.finish(v.Now())
				if p.deadline.Sub(v.Now()) != 10*time.Second {
					t.Fatal("wrong grace period")
				}
				v.Advance(11 * time.Second)
			case "window":
				s.closed = true
			case "blocked":
				a.dispatchHostEvent(&projectRuntime{client: a.client}, clear)
			case "readOnly":
				a.readOnlySession = true
			}
			v.Frame()
			if a.computerPreview != nil || v.HasText(p.name) || s.released == before {
				t.Fatal("stale preview retained")
			}
		})
	}
}

func TestPreviewFit(t *testing.T) {
	slot := ui.Rect{X: 10, Y: 10, W: 200, H: 100}
	client := previewRect{right: 1500, bottom: 900}
	if got := previewFit(slot, 1000, 600, client, 100, 100); got != (previewRect{90, 15, 240, 165}) {
		t.Fatal(got)
	}
	if got := previewFit(slot, 1000, 600, client, 0, 100); got != (previewRect{}) {
		t.Fatal(got)
	}
}
