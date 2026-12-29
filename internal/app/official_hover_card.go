package app

import (
	"fmt"
	"time"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/shared/primitives"
	"github.com/egoist/mygo/ui"
)

// The session row's hover card: one implementation for every row of the
// sidebar. Rows.tsx wraps each row in a HoverCard that waits for a pointer
// dwell, and renders SessionHoverContent on the card's own dark surface.

// hoverCardDelay is the pointer rest before a row's card appears; without it a
// row would open its card on entry, before the pointer had settled. The official
// rows pass their own dwell to HoverCard (Rows.tsx openDelayMs).
const hoverCardDelay = 800 * time.Millisecond

// hoverCardLinger is how long an open card waits after the pointer leaves both
// the row and the card before it closes. It covers the 8px gap between them and
// a pointer that comes back, as the official portal card does; a press outside
// still closes the card at once.
const hoverCardLinger = 200 * time.Millisecond

// The official card keeps a dark surface in both themes, so its labels are the
// hover-card aliases rather than theme text colors
// (ui-theme design-platform.css, Rows.module.css .hoverContent).
var (
	hoverCardSurface        = ui.Hex("#2c2c2e") // --dsw-alias-hovercard-bg
	hoverCardLabelPrimary   = ui.Hex("#ffffff") // --dsw-alias-hovercard-label-primary
	hoverCardLabelSecondary = ui.Hex("#cfd3d6") // --dsw-alias-hovercard-label-secondary
	hoverCardLabelTertiary  = ui.Hex("#adb2b8") // --dsw-alias-hovercard-label-tertiary
	sessionDarkPalette      = primitives.DarkPalette()
	sessionLightPalette     = primitives.LightPalette()
	sessionDarkGlow         = sessionGlows(sessionDarkPalette)
	sessionLightGlow        = sessionGlows(sessionLightPalette)
)

// hoverRest is the row whose card is waiting out hoverCardDelay, and when the
// pointer started resting on it. open keeps the card rendered while the pointer
// is on the card itself or lingers; the window is a singleton, as the subagent
// activity cache already assumes, so the rest state has no second owner.
type hoverCardRestState struct {
	session string
	since   time.Time
	open    bool
}

var hoverRest hoverCardRestState

// resetHoverCardRest puts the session card back in its closed state, for tests
// that start from no pointer.
func resetHoverCardRest() { hoverRest = hoverCardRestState{} }

// Grouped rows inherit their directory from the workspace, so the card only
// shows an independently selected Session directory (tree.ts selectSessionDirectory).
func hoverCardPath(projectPath string, session dsh.Session) string {
	if session.CWD == projectPath {
		return ""
	}
	return session.CWD
}

// workspaceHoverDelay is the workspace row's pointer rest before its card
// appears; Rows.tsx ProjectRow passes openDelayMs 800, longer than a Session
// row's because the header row is also the collapse target.
const workspaceHoverDelay = 800 * time.Millisecond

// workspaceHoverRest is the workspace row whose card is waiting out
// workspaceHoverDelay, the same singleton the Session card keeps. open keeps
// that card rendered while the pointer is on it or lingers.
type workspaceHoverRestState struct {
	key   string
	since time.Time
	open  bool
}

var workspaceHoverRest workspaceHoverRestState

// resetWorkspaceHoverCardRest puts the workspace card back in its closed state,
// for tests that start from no pointer.
func resetWorkspaceHoverCardRest() { workspaceHoverRest = workspaceHoverRestState{} }

// workspaceHoverCard is the header row's card: Rows.tsx ProjectRow wraps the
// row in a HoverCard whose body is WorkspaceHoverContent — the full title and
// the display directory and recorded creation time on the same dark surface
// as a Session card. Older local workspace records have no creation time.
func (a *desktop) workspaceHoverCard(c *ui.Context, row ui.Element, key, label, path string) {
	if a.nativeWorkspace.sidebar.workspaceMenu != "" || a.sessionMenu != "" {
		resetWorkspaceHoverCardRest()
		return
	}
	if !row.Hovered() {
		if workspaceHoverRest.key != key || !workspaceHoverRest.open {
			if workspaceHoverRest.key == key {
				workspaceHoverRest = workspaceHoverRestState{}
			}
			return
		}
	} else if workspaceHoverRest.key != key {
		immediate := workspaceHoverRest.open || hoverRest.open
		resetHoverCardRest()
		workspaceHoverRest = workspaceHoverRestState{key: key, since: c.Now(), open: immediate}
		if !immediate {
			c.After(workspaceHoverDelay)
			return
		}
		c.Invalidate()
	} else if !workspaceHoverRest.open {
		if waited := c.Now().Sub(workspaceHoverRest.since); waited < workspaceHoverDelay {
			c.After(workspaceHoverDelay - waited)
			return
		}
		workspaceHoverRest.open = true
	}
	if !workspaceHoverRest.open {
		return
	}
	open := true
	ui.PopoverBaseHover(c, row, &open, hoverCardLinger, func(panel ui.Element) {
		// The official card sits beside the row (HoverCard's compact placement);
		// the 8px gap matches its inset from the anchor. Selectable keeps the
		// title and path copyable while the card is held open.
		panel.AttachTo(row, ui.AnchorTopEnd, ui.AnchorTopStart).MarginStart(8)
		panel.Column().Width(244).Padding(12, 16).Gap(8).Radius(16).Background(hoverCardSurface).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, .08)).Selectable().Children(func() {
			appText(c, label).FontSize(14).FixedLineHeight(20).TextColor(hoverCardLabelPrimary)
			if path != "" {
				appText(c, path).FontSize(12).FixedLineHeight(16).TextColor(hoverCardLabelSecondary)
			}
			for _, project := range a.projects {
				if project.Path == key && project.CreatedAt > 0 {
					created := time.UnixMilli(project.CreatedAt).Format("2006年1月2日 15:04")
					appText(c, nativeWorkspaceText(c, "创建于 ", "Created ")+created).FontSize(12).FixedLineHeight(16).TextColor(hoverCardLabelSecondary)
					break
				}
			}
		})
	})
	workspaceHoverRest.open = open
	if !open {
		workspaceHoverRest = workspaceHoverRestState{}
	}
}

// sessionHoverCard shows one row's card once the pointer has rested on it for
// hoverCardDelay, and not while the row's menu is open. The body follows
// Rows.tsx SessionHoverContent: full title 14/20, working directory 12/16.
// The update time shares the primary status line. Long titles and custom
// directories still get the entire content width.
func (a *desktop) sessionHoverCard(c *ui.Context, row ui.Element, session dsh.Session, title, path string, subagents int, archived bool) {
	if a.sessionMenu != "" || a.nativeWorkspace.sidebar.workspaceMenu != "" {
		if hoverRest.session == session.ID {
			hoverRest = hoverCardRestState{}
		}
		return
	}
	if row.Hovered() {
		if hoverRest.session != session.ID {
			immediate := hoverRest.open || workspaceHoverRest.open
			resetWorkspaceHoverCardRest()
			hoverRest = hoverCardRestState{session: session.ID, since: c.Now(), open: immediate}
			if !immediate {
				c.After(hoverCardDelay)
				return
			}
			c.Invalidate()
		}
		if !hoverRest.open {
			if waited := c.Now().Sub(hoverRest.since); waited < hoverCardDelay {
				c.After(hoverCardDelay - waited)
				return
			}
			hoverRest.open = true
		}
	} else if hoverRest.session != session.ID || !hoverRest.open {
		if hoverRest.session == session.ID {
			hoverRest = hoverCardRestState{}
		}
		return
	}
	if !hoverRest.open {
		return
	}
	open := true
	// PopoverBaseHover keeps the card while the pointer is on the card itself,
	// so the title and path can be selected and copied, and for a short grace
	// after it leaves both; the official HoverCard is a portal with the same
	// pointer grace.
	ui.PopoverBaseHover(c, row, &open, hoverCardLinger, func(panel ui.Element) {
		panel.AttachTo(row, ui.AnchorTopEnd, ui.AnchorTopStart).MarginStart(8)
		panel.Column().Width(244).Padding(12, 16).Gap(8).Radius(16).Background(hoverCardSurface).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, .08)).Selectable().Children(func() {
			appText(c, title).FontSize(14).FontWeight(500).FixedLineHeight(20).FillWidth().Wrap().TextColor(hoverCardLabelPrimary)
			if path != "" {
				appText(c, path).FontSize(12).FixedLineHeight(16).FillWidth().Wrap().TextColor(hoverCardLabelSecondary)
			}
			age := ""
			if session.UpdatedAt > 0 {
				age = relativeSessionTime(c, session.UpdatedAt, true)
			}
			for _, status := range a.sessionHoverStatuses(session, subagents, archived) {
				if status.children > 0 {
					status.label = sessionSubagentLabel(c, status.children)
				}
				hoverCardStatusLine(c, status, age)
				age = ""
			}
			if archived {
				hoverCardStatusLine(c, hoverCardStatus{state: "archived", label: "已归档"}, age)
			}
		})
	})
	hoverRest.open = open
	if !open {
		hoverRest = hoverCardRestState{}
	}
}

// hoverCardStatus is one status line: an official state dot plus its label.
type hoverCardStatus struct {
	state    string
	label    string
	compact  string // Rows.tsx trailingLabel, in place of the timestamp.
	children int
	stopAt   int64
}

func sessionSubagentLabel(c *ui.Context, n int) string {
	if n == 1 {
		return nativeWorkspaceText(c, "1 个子智能体运行中", "1 subagent running")
	}
	return fmt.Sprintf(nativeWorkspaceText(c, "%d 个子智能体运行中", "%d subagents running"), n)
}

func (a *desktop) sessionUnreadStatus(id string) hoverCardStatus {
	unread, failed := a.sidebarSessionReading(id)
	switch {
	case failed:
		return hoverCardStatus{state: "error", label: "运行出错"}
	case unread && a.sessionEndStopped(id):
		return hoverCardStatus{state: "stopped", label: "已停止 · 未读", compact: "已停止",
			stopAt: a.sidebarMotion.rows.items["session:"+id].stopAt}
	case unread:
		return hoverCardStatus{state: "done", label: "未读"}
	default:
		return hoverCardStatus{}
	}
}

// sessionHoverStatuses is Rows.tsx sessionStatuses for one listed Session: a
// pending interaction outranks the Session's own activity, which outranks the
// running children and the unread completion reminder. An archived row keeps
// live activity only, so it shows neither the unread reminder nor the idle line.
func (a *desktop) sessionHoverStatuses(session dsh.Session, subagents int, archived bool) []hoverCardStatus {
	statuses := make([]hoverCardStatus, 0, 3)
	if pending := a.sessionPendingStatus(session.ID); pending.state != "" {
		statuses = append(statuses, pending)
	} else if a.sessionRowRunning(session) {
		statuses = append(statuses, hoverCardStatus{state: "ongoing", label: "进行中"})
	}
	if subagents > 0 {
		statuses = append(statuses, hoverCardStatus{state: "ongoing", children: subagents})
	}
	if archived {
		return statuses
	}
	if unread := a.sessionUnreadStatus(session.ID); unread.state != "" {
		statuses = append(statuses, unread)
	}
	if len(statuses) == 0 {
		statuses = append(statuses, hoverCardStatus{state: "idle", label: "空闲"})
	}
	return statuses
}

// The official status indicator picks the highest priority visible request.
// The composer still owns the actual order and drafts.
func (a *desktop) sessionPendingIndicator(id string) (*interaction, string) {
	var selected *interaction
	priority := -1
	consider := func(p *interaction) {
		if p == nil || p.Hidden {
			return
		}
		rank := 0
		if planReviewQuestion(p) != nil {
			rank = 2
		} else if len(p.Questions) > 0 {
			rank = 1
		}
		if rank >= priority {
			selected, priority = p, rank
		}
	}
	consider(a.pending[id])
	for _, p := range a.pendingQueue[id] {
		consider(p)
	}
	switch priority {
	case 2:
		return selected, "plan-review"
	case 1:
		return selected, "question"
	default:
		return selected, "approval"
	}
}

func (a *desktop) sessionPendingStatus(id string) hoverCardStatus {
	p, kind := a.sessionPendingIndicator(id)
	if p == nil {
		return hoverCardStatus{}
	}
	switch kind {
	case "plan-review":
		return hoverCardStatus{state: "warning", label: "等待审阅计划", compact: "计划待审"}
	case "question":
		return hoverCardStatus{state: "warning", label: "等待回答", compact: "待回答"}
	}
	return hoverCardStatus{state: "warning", label: "等待审批", compact: "待审批"}
}

func sessionStatusText(c *ui.Context, text string) string {
	switch text {
	case "计划待审":
		return localizedText(c, text, "Plan review")
	case "等待审阅计划":
		return localizedText(c, text, "Plan awaiting review")
	case "已停止 · 未读":
		return localizedText(c, text, "Stopped · Unread")
	case "运行出错":
		return localizedText(c, text, "Run failed")
	case "未读":
		return localizedText(c, text, "Unread")
	case "空闲":
		return localizedText(c, text, "Idle")
	default:
		return officialTextFrom(c, "dsh-client-ui-workspace", text)
	}
}

// Use the same marks on the rail and in its card. A stopped turn keeps
// its unread position, but has a square rather than a green success dot.
func sessionStatusMark(c *ui.Context, status hoverCardStatus, dark bool) {
	pal, glow := &sessionLightPalette, sessionLightGlow
	if dark {
		pal, glow = &sessionDarkPalette, sessionDarkGlow
	}
	switch status.state {
	case "stopped":
		mark := ui.Box(c).Size(10, 10).Shrink(0).Center()
		if status.stopAt > 0 && c.Now().UnixMilli()-status.stopAt < sessionStopFade && sessionGlowEnabled(c) {
			mark.Draw(sessionStopGlow(pal.LabelTertiary, status.stopAt))
		}
		mark.Children(func() {
			ui.Box(c).Size(7, 7).Radius(2).Background(pal.LabelTertiary)
		})
	case "archived":
		glyph(c, "archive-outline-regular", 14).TextColor(pal.LabelTertiary)
	default:
		dot := primitives.StateDot(c, *pal, primitives.StateDotProps{State: primitives.StateDotState(status.state)})
		var pulse func(*ui.Painter, ui.Rect)
		switch status.state {
		case "done":
			pulse = glow.unread
		case "warning":
			pulse = glow.pending
		case "error":
			pulse = glow.failed
		}
		if pulse != nil && sessionGlowEnabled(c) {
			dot.Draw(pulse)
		}
	}
}

func sessionGlowEnabled(c *ui.Context) bool {
	prefs := c.Preferences()
	return !prefs.ReduceMotion && !prefs.ReduceTransparency && !prefs.HighContrast && c.WindowActive() && !c.WindowHidden()
}

type sessionGlowSet struct {
	unread, pending, failed func(*ui.Painter, ui.Rect)
}

func sessionGlows(pal primitives.Palette) sessionGlowSet {
	return sessionGlowSet{
		unread:  sessionPulse(pal.StateSuccessPrimary, 2000, 800, .32),
		pending: sessionPulse(pal.StateWarnPrimary, 1500, 600, .44),
		failed:  sessionPulse(pal.StateErrorPrimary, 1200, 400, .44),
	}
}

// Keep the solid 6 px dot and its layout intact. A shared paint clock lets
// nearby requests breathe together and keeps the phase when a card opens.
func sessionPulse(color ui.Color, cycle, rise int64, peakAlpha float32) func(*ui.Painter, ui.Rect) {
	return func(p *ui.Painter, r ui.Rect) {
		ms := p.Now().UnixMilli() % cycle
		level := ui.EaseInOut(min(float32(ms)/float32(rise), float32(cycle-ms)/float32(cycle-rise)))
		paintSessionGlow(p, r, color, 5+3*level, .08+(peakAlpha-.08)*level)
		p.After(40 * time.Millisecond)
	}
}

const sessionStopFade = 480 // milliseconds

func sessionStopGlow(color ui.Color, at int64) func(*ui.Painter, ui.Rect) {
	return func(p *ui.Painter, r ui.Rect) {
		elapsed := p.Now().UnixMilli() - at
		if elapsed < 0 || elapsed >= sessionStopFade {
			return
		}
		remaining := 1 - ui.EaseInOut(float32(elapsed)/sessionStopFade)
		paintSessionGlow(p, r, color, 4+4*remaining, .5*remaining)
		p.After(40 * time.Millisecond)
	}
}

func paintSessionGlow(p *ui.Painter, r ui.Rect, color ui.Color, radius, alpha float32) {
	halo := ui.Rect{X: r.X + r.W/2 - 8, Y: r.Y + r.H/2 - 8, W: 16, H: 16}
	p.FillRadialGradient(halo, ui.RadialGradient{
		Radius: radius,
		Stops: []ui.GradientStop{
			{Color: color.Alpha(alpha), At: .38},
			{Color: color.Alpha(.4 * alpha), At: .70},
			{Color: color.Alpha(0), At: 1},
		},
	}, 8)
}

func hoverCardStatusLine(c *ui.Context, status hoverCardStatus, age string) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		sessionStatusMark(c, status, true)
		appText(c, sessionStatusText(c, status.label)).FontSize(12).FixedLineHeight(20).
			MinWidth(0).Grow(1).Wrap().TextColor(hoverCardLabelSecondary)
		if age != "" {
			appText(c, age).FontSize(12).FixedLineHeight(16).Shrink(0).TextColor(hoverCardLabelTertiary)
		}
	})
}
