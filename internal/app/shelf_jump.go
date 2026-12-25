package app

import (
	"time"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

// This is a one-shot reader action. It must not turn an ordinary open into
// an eager replay of a large session. Use the normal history pager once per
// frame with an explicit work limit and stop on any subsequent navigation.
type shelfJump struct {
	dest   shelfDestination
	origin shelf.Origin
	pages  int
	until  time.Time
}

func (s *shelfController) locate(origin shelf.Origin) {
	a := s.app
	s.jump = nil
	if origin.Message == "" || origin.Project != a.project.Path || origin.Session != a.sessionID {
		return
	}
	s.jump = &shelfJump{dest: a.shelfDestination(), origin: origin}
	s.refresh()
}

func (a *desktop) shelfHistoryFrame(c *ui.Context) {
	s := a.shelf
	if s == nil || s.jump == nil {
		return
	}
	j := s.jump
	if !a.shelfDestinationMatches(j.dest) || !j.until.IsZero() && !c.Now().Before(j.until) {
		s.jump = nil
		return
	}
	if !j.until.IsZero() {
		c.After(j.until.Sub(c.Now()))
		return
	}
	if _, ok := a.transcript.index[j.origin.Message]; !ok && a.hasOlderHistory() && !a.historyPageError && a.historyCancel == nil && j.pages < 12 {
		j.pages++
		a.loadOlderHistory()
	}
	if a.historyCancel != nil {
		return // the page completion invalidates this window
	}
	if _, ok := a.transcript.index[j.origin.Message]; !ok && a.hasOlderHistory() && !a.historyPageError && j.pages < 12 {
		c.AnimationFrame()
		return
	}
	for i, row := range a.chatRows() {
		if j.matches(row) {
			a.timeline.ScrollTo(i, ui.Start)
			j.until = c.Now().Add(1700 * time.Millisecond)
			c.After(j.until.Sub(c.Now()))
			return
		}
	}
	s.jump = nil
	s.report(s.tr("已打开会话，未定位到原消息", "Conversation open. Original message unavailable."), false)
}

func (j *shelfJump) matches(row flowRow) bool {
	for _, m := range row.messages {
		if m.ID == j.origin.Message && (j.origin.Role == "" || m.Role == j.origin.Role) {
			return true
		}
	}
	return false
}

func (a *desktop) markShelfOrigin(c *ui.Context, box ui.Element, row flowRow) {
	if s := a.shelf; s != nil && s.jump != nil && !s.jump.until.IsZero() && s.jump.matches(row) {
		box.Radius(10).Background(shelfTint(c))
	}
}
