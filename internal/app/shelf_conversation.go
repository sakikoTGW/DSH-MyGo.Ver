package app

import (
	"errors"
	"strings"

	"dsh-mygo/internal/features/shelf"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Targets that accept both kinds of drag must distinguish sidebar reordering
// from dropping content. A node can register only one local drop type.
type shelfDirectSource interface {
	directShelfValue() shelfDrag
}

func (d shelfDrag) directShelfValue() shelfDrag { return d }
func (d sidebarSessionDrag) directShelfValue() shelfDrag {
	return shelfSessionDrag(d.path, d.id, d.title)
}

func shelfSessionDrag(path, id, title string) shelfDrag {
	if title == "" || strings.TrimSpace(title) == id {
		title = sessionTitle("")
	}
	title = shelf.Preview(shelf.SourceTitle(title), 90)
	return shelfDrag{items: shelf.Collection{{
		Kind: shelf.Session, Text: title, Origin: shelf.Origin{Project: path, Session: id, Conversation: title},
	}}}
}

// The status slot is already reserved. Use it as the explicit cross-window
// handle on hover, keeping the rest of the row local for manual ordering.
func (a *desktop) shelfSessionHandle(c *ui.Context, path, id, title string) {
	b := shelfIcon(c, "layers-outline-regular", localizedText(c, "暂存会话引用", "Collect conversation reference"), false).
		Size(18, 20).KeepFocus().TabStop(false).Tooltip(localizedText(c, "点击暂存，或拖出会话引用", "Click to collect or drag this conversation reference"))
	d := shelfSessionDrag(path, id, title)
	a.shelfSource(b, d.items)
	if b.Clicked() {
		a.localShelf().gather(d)
	}
}

func shelfDirectDrop(e ui.Element, external bool) (shelfDrag, bool, bool) {
	if v, ok := ui.Drop[shelfDirectSource](e); ok {
		return v.directShelfValue(), false, true
	}
	if v, ok := ui.DragOver[shelfDirectSource](e); ok {
		return v.directShelfValue(), true, false
	}
	return shelfExternalDrop(e, external)
}

// Keep a sidebar session as a link, never an implicit transcript capture.
// Resolve with the same local roster the sidebar uses, without opening a Host.
func (a *desktop) shelfSession(o shelf.Origin) (dsh.Session, bool) {
	if o.Session == "" || o.Project == "" || a.archivedSessions[o.Session] || hasMentionControlRune(o.Session) {
		return dsh.Session{}, false
	}
	if a.project.Path == o.Project && a.sessionID == o.Session {
		return dsh.Session{ID: o.Session, Title: a.sessionTitle}, true
	}
	for _, r := range a.sidebarProjectSessions(o.Project) {
		if r.ID == o.Session {
			return r, true
		}
	}
	return dsh.Session{}, false
}

func (s *shelfController) sessionDetail(v shelf.Item) (string, string) {
	a, o := s.app, v.Origin
	label := s.tr("会话引用", "Conversation reference")
	icon := "queue-outline-regular"
	row, ok := a.shelfSession(o)
	switch {
	case a.archivedSessions[o.Session]:
		return icon, s.tr("会话已归档", "Archived conversation")
	case !ok:
		return icon, s.tr("会话暂不可用", "Conversation unavailable")
	case a.pending[o.Session] != nil:
		return icon, s.tr("等待你处理", "Needs your input")
	case a.sessionRowRunning(row):
		return "refresh-outline-regular", s.tr("会话进行中", "Conversation running")
	case o.Session == a.sessionID && o.Project == a.project.Path:
		return icon, s.tr("当前会话", "Current conversation")
	case a.failedSessions[o.Session]:
		return icon, s.tr("运行出错", "Run failed")
	case a.completedSessions[o.Session] && a.sessionEndStopped(o.Session):
		return icon, s.tr("已停止", "Stopped")
	case a.completedSessions[o.Session] && a.sessionMetas[o.Session] != nil && a.sessionMetas[o.Session].lastEndReason == "completed":
		return icon, s.tr("回复已完成", "Reply complete")
	case a.completedSessions[o.Session]:
		return icon, s.tr("未读", "Unread")
	}
	return icon, label
}

// Validate the entire batch before a navigation and again at the actual
// destination. Don't silently replace missing references with ordinary text.
func (s *shelfController) checkSessions(items shelf.Collection, path, id string) error {
	for _, item := range items {
		if item.Kind != shelf.Session {
			continue
		}
		o := item.Origin
		if _, ok := s.app.shelfSession(o); !ok || strings.TrimSpace(item.Text) == "" {
			return errors.New(s.tr("来源会话暂不可用，请重新选择", "Select an available source conversation"))
		}
		if o.Session == id {
			return errors.New(s.tr("不能引用会话自身，请换一个目标会话", "Choose a different destination conversation"))
		}
		if s.app.isolateWorkspaces && o.Project != path {
			return errors.New(s.tr("工作区已隔离，无法跨区引用会话", "Conversation references cannot cross isolated workspaces"))
		}
	}
	return nil
}
