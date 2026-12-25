package app

import (
	"fmt"
	"time"

	"dsh-mygo/internal/host/dsh"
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

// hoverCardTime renders the hover card's relative time the way the official
// label does: "刚刚" stays bare, other buckets read "<n>分钟前".
func hoverCardTime(updatedAt int64) string {
	label := relativeSessionTime(updatedAt)
	if label == "刚刚" {
		return label
	}
	return label + "前"
}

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
// Rows.tsx SessionHoverContent: full title 14/20, working directory 12/16,
// relative time 12/16, every status line 12/20 behind a 6px dot, and the
// archived note last.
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
			appText(c, title).FontSize(14).FixedLineHeight(20).TextColor(hoverCardLabelPrimary)
			if path != "" {
				appText(c, path).FontSize(12).FixedLineHeight(16).TextColor(hoverCardLabelSecondary)
			}
			if session.UpdatedAt > 0 {
				appText(c, hoverCardTime(session.UpdatedAt)).FontSize(12).FixedLineHeight(16).TextColor(hoverCardLabelSecondary)
			}
			for _, status := range a.sessionHoverStatuses(session, subagents, archived) {
				hoverCardStatusLine(c, status)
			}
			if archived {
				ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
					glyph(c, "archive-outline-regular", 14).TextColor(hoverCardLabelTertiary)
					appText(c, officialText(c, "已归档")).FontSize(12).FixedLineHeight(20).TextColor(hoverCardLabelTertiary)
				})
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
	// state is the StateDot state: ongoing, warning, done, error, or idle.
	state string
	label string
}

// sessionHoverStatuses is Rows.tsx sessionStatuses for one listed Session: a
// pending interaction outranks the Session's own activity, which outranks the
// running children and the unread completion reminder. An archived row keeps
// live activity only, so it shows neither the unread reminder nor the idle line.
func (a *desktop) sessionHoverStatuses(session dsh.Session, subagents int, archived bool) []hoverCardStatus {
	var children []hoverCardStatus
	if subagents > 0 {
		children = []hoverCardStatus{{state: "ongoing", label: fmt.Sprintf("%d 个子智能体运行中", subagents)}}
	}
	var unread []hoverCardStatus
	completed, failed := a.sidebarSessionReading(session.ID)
	if !archived {
		switch {
		case failed:
			unread = []hoverCardStatus{{state: "error", label: "运行出错"}}
		case completed:
			unread = []hoverCardStatus{{state: "done", label: "未读"}}
		}
	}
	pending := a.pending[session.ID] != nil
	running := a.sessionRowRunning(session)
	var statuses []hoverCardStatus
	switch {
	case pending, running, len(children) > 0:
		if pending {
			statuses = append(statuses, a.sessionPendingStatus(session.ID))
		} else if running {
			statuses = append(statuses, hoverCardStatus{state: "ongoing", label: "进行中"})
		}
		statuses = append(statuses, children...)
		return append(statuses, unread...)
	case len(unread) > 0:
		return unread
	case archived:
		return nil
	default:
		return []hoverCardStatus{{state: "idle", label: "空闲"}}
	}
}

// sessionPendingStatus labels one pending interaction. The interaction carries
// the questions a queued approval lacks, which is the only kind distinction this
// client keeps; the official labels also cover plan review.
func (a *desktop) sessionPendingStatus(id string) hoverCardStatus {
	if p := a.pending[id]; p != nil && len(p.Questions) > 0 {
		return hoverCardStatus{state: "warning", label: "等待回答"}
	}
	return hoverCardStatus{state: "warning", label: "等待审批"}
}

// hoverCardStatusLine is one 12/20 status line behind its 6px state dot. The
// dots use the official state colors, which stay readable on the card's dark
// surface in both themes.
func hoverCardStatusLine(c *ui.Context, status hoverCardStatus) {
	color := ui.Hex("#81858c") // idle: the neutral caption grey
	switch status.state {
	case "ongoing":
		color = ui.Hex("#adb2b8") // label-tertiary, the ongoing spinner's color
	case "warning":
		color = ui.Hex("#f59e0b") // amber-500
	case "done":
		color = ui.Hex("#22c55e") // green-500
	case "error":
		color = ui.Hex("#f25a5a") // red-400
	}
	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(color)
		appText(c, status.label).FontSize(12).FixedLineHeight(20).TextColor(hoverCardLabelTertiary)
	})
}
