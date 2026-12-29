package app

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestSidebarStatusPendingGlow(t *testing.T) {
	state, builds := "warning", 0
	var cycle, rise int64 = 1500, 600
	v := ui.NewTester(func(c *ui.Context) {
		builds++
		ui.Box(c).Size(32, 32).Center().Background(hoverCardSurface).Children(func() {
			sessionStatusMark(c, hoverCardStatus{state: state}, true)
		})
	}, 32, 32)
	check := func(moving bool) {
		t.Helper()
		// Begin at the quiet end of this status's shared cycle.
		v.Advance(time.Duration(cycle-v.Now().UnixMilli()%cycle) * time.Millisecond)
		v.Frame()
		n := builds
		dim := bytes.Clone(v.Image().Pix)
		center := v.Image().RGBAAt(16, 16)
		v.Advance(time.Duration(rise) * time.Millisecond)
		peak := v.Image()
		if changed := !bytes.Equal(dim, peak.Pix); changed != moving || n != builds {
			t.Fatalf("%s: want motion=%t, pixels changed=%t, extra layouts=%d", state, moving, changed, builds-n)
		}
		if moving && (center != peak.RGBAAt(16, 16) || center == peak.RGBAAt(0, 0) || peak.RGBAAt(21, 16) == peak.RGBAAt(0, 0)) {
			t.Fatal("expected a steady core with a visible outer glow")
		}
		v.Advance(time.Duration(cycle-rise) * time.Millisecond)
		if !bytes.Equal(dim, v.Image().Pix) {
			t.Fatal("glow did not return to rest")
		}
	}
	check(true)
	for _, pref := range []ui.Preferences{{ReduceMotion: true}, {ReduceTransparency: true}, {HighContrast: true}} {
		v.SetPreferences(pref)
		check(false)
	}
	v.SetPreferences(ui.Preferences{})
	v.SetWindowActive(false)
	check(false)
	v.SetWindowActive(true)
	v.SetWindowHidden(true)
	check(false)
	v.SetWindowHidden(false)
	check(true)
	for _, pulse := range []struct {
		state       string
		cycle, rise int64
	}{{"error", 1200, 400}, {"done", 2000, 800}} {
		state, cycle, rise = pulse.state, pulse.cycle, pulse.rise
		v.Frame()
		check(true)
		v.SetPreferences(ui.Preferences{ReduceMotion: true})
		check(false)
		v.SetPreferences(ui.Preferences{})
	}
	for _, state = range []string{"stopped", "idle"} {
		v.Frame()
		check(false)
	}
}

func TestSidebarStatusUnreadGlowClearsOnRead(t *testing.T) {
	a, rt, _ := testSessionNotification(t)
	const id = "other-session"
	a.dispatchHostEvent(rt, notificationEnd(id, 1, "completed"))
	v := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Size(32, 32).Center().Background(hoverCardSurface).Children(func() {
			if status := a.sessionUnreadStatus(id); status.state != "" {
				sessionStatusMark(c, status, true)
			}
		})
	}, 32, 32)
	if a.sessionUnreadStatus(id).state != "done" || v.Image().RGBAAt(16, 16) == v.Image().RGBAAt(0, 0) {
		t.Fatal("missing unread marker after background completion")
	}
	a.markSessionRead(id)
	v.Frame()
	read := bytes.Clone(v.Image().Pix)
	v.Advance(800 * time.Millisecond)
	if v.Image().RGBAAt(16, 16) != v.Image().RGBAAt(0, 0) || !bytes.Equal(read, v.Image().Pix) {
		t.Fatal("acknowledged completion left a visible or animated marker")
	}
}

func TestSidebarStatusStopGlowsOnlyOnce(t *testing.T) {
	a, rt, _ := testSessionNotification(t)
	const id = "other-session"
	renderSidebar(a)
	end := notificationEnd(id, 1, "aborted")
	a.dispatchHostEvent(rt, end)
	status := a.sessionUnreadStatus(id)
	if status.state != "stopped" || status.stopAt == 0 {
		t.Fatalf("missing live stop: %+v", status)
	}
	// Move the clock to a fixed origin before testing the actual painter.
	v := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Size(32, 32).Center().Background(hoverCardSurface).Children(func() {
			sessionStatusMark(c, status, true)
		})
	}, 32, 32)
	status.stopAt = v.Now().UnixMilli()
	v.Frame()
	lit := bytes.Clone(v.Image().Pix)
	v.Advance(240 * time.Millisecond)
	fading := bytes.Clone(v.Image().Pix)
	v.Advance(240 * time.Millisecond)
	dim := bytes.Clone(v.Image().Pix)
	if bytes.Equal(lit, fading) || bytes.Equal(fading, dim) {
		t.Fatal("stopped marker did not fade")
	}
	v.Advance(3 * time.Second)
	v.Frame()
	if !bytes.Equal(dim, v.Image().Pix) {
		t.Fatal("rebuilding the stopped marker restarted its glow")
	}
	// A duplicate event must not refresh the timestamp, including after
	// the row was removed and then rendered again.
	a.sidebarMotion.rows = sidebarListMotion{}
	renderSidebar(a)
	a.dispatchHostEvent(rt, end)
	if restored := a.sessionUnreadStatus(id); restored.state != "stopped" || restored.stopAt != 0 {
		t.Fatalf("history replay refreshed the stop: %+v", restored)
	}
}

func TestSidebarStatusCompactLabels(t *testing.T) {
	a, r, _ := testSessionNotification(t)
	const id = "other-session"
	a.dispatchHostEvent(r, notificationEnd(id, 1, "aborted"))
	a.dispatchHostEvent(r, dsh.Event{Type: "turn/start", SessionID: id})
	a.dispatchHostEvent(r, dsh.Event{Type: "approval", SessionID: id, CallID: "permission"})
	a.dispatchHostEvent(r, dsh.Event{Type: "question", SessionID: id, CallID: "size", Questions: json.RawMessage(`[{"question":"需要哪种尺寸？"}]`)})
	a.dispatchHostEvent(r, dsh.Event{Type: "question", SessionID: id, CallID: "plan", Questions: json.RawMessage(`[{"question":"审阅计划","intent":{"kind":"plan-review","approve":"同意"},"options":[{"label":"同意"}],"detail":"核对后再写入"}]`)})
	a.sidebarSetWidth(sidebarMinWidth)
	v := renderSidebar(a)
	check := func(zh, en string) {
		t.Helper()
		for _, pair := range [][2]string{{"zh-CN", zh}, {"en", en}} {
			v.SetLocale(pair[0])
			v.Frame()
			row, found := v.AccessByRole(ui.RoleTreeItem, a.sessions[1].Title)
			label, ok := v.Find(pair[1])
			if !found || !ok || label.Y < row.Bounds.Y || label.Y+label.H > row.Bounds.Y+row.Bounds.H || label.X+label.W > row.Bounds.X+row.Bounds.W || row.Description == "" || v.HasText("待处理") {
				t.Fatalf("expected %q inside the session row, got %+v, %+v, %q", pair[1], row, label, v.Texts())
			}
		}
	}
	check("计划待审", "Plan review")
	if a.pending[id].ID != "permission" {
		t.Fatal("status priority changed the first actionable request")
	}
	a.resolveInteraction(id, "plan")
	check("待回答", "Answer")
	a.resolveInteraction(id, "size")
	check("待审批", "Approval")
	a.pending[id].Hidden = true
	v.SetLocale("zh-CN")
	v.Frame()
	if row, found := v.AccessByRole(ui.RoleTreeItem, a.sessions[1].Title); !found || row.Description != "进行中" || v.HasText("待审批") {
		t.Fatalf("hidden request masked the running turn: %+v", row)
	}
	a.resolveInteraction(id, "permission")
	a.dispatchHostEvent(r, notificationEnd(id, 2, "interrupted"))
	check("已停止", "Stopped")
	a.markSessionRead(id)
	v.Frame()
	if v.HasText("Stopped") {
		t.Fatal("acknowledged stop retained a reminder")
	}
}

func TestSidebarStatusTimeBesideResult(t *testing.T) {
	resetHoverCardRest()
	t.Cleanup(resetHoverCardRest)
	a, r, _ := testSessionNotification(t)
	row := &a.sessions[1]
	row.UpdatedAt = time.Now().Add(-64 * 24 * time.Hour).UnixMilli()
	row.Title = "核对发布材料与不同尺寸封面，确认导出的附件清单"
	a.dispatchHostEvent(r, notificationEnd(row.ID, 1, "aborted"))
	v := renderSidebar(a)
	box, ok := v.Find(row.Title)
	if !ok {
		t.Fatal(v.Texts())
	}
	v.Move(box.X+90, box.Y+16)
	v.Frame()
	v.Advance(hoverCardDelay)
	v.Frame()
	status, ok := v.Find("已停止 · 未读")
	age, found := v.Find("2个月前")
	if !ok || !found || status.X+status.W > age.X || status.Y+status.H/2 != age.Y+age.H/2 || age.X+age.W > box.X+box.W+8+244 {
		t.Fatalf("incorrect elapsed time or status layout %+v %+v %q", status, age, v.Texts())
	}
}
