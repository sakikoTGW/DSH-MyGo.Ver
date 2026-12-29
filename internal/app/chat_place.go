package app

import "slices"

// Only keep a row key and small tail metadata. Reopening a conversation
// should never page through old history or retain message bodies to find it.
type chatPlace struct {
	path, session, row string
	inset              float64
	tail               chatTailStamp
	unread             bool
}

func (a *desktop) rememberChatPlace() {
	// The navigation transaction may already have assigned the next project
	// and session. Use the owner of the last drawn list.
	path, id := a.chatTailProject, a.chatTailSession
	if !a.chatLaidOut || id == "" || path == "" {
		return
	}
	a.chatPlaces = slices.DeleteFunc(a.chatPlaces, func(p chatPlace) bool {
		return p.path == path && p.session == id
	})
	if a.timeline.AtEnd() {
		return
	}
	key, inset, ok := a.timeline.VisibleAnchor()
	row, stable := key.(string)
	if !ok || !stable || row == "" {
		return
	}
	const maxPlaces = 24
	if len(a.chatPlaces) >= maxPlaces {
		a.chatPlaces = slices.Delete(a.chatPlaces, 0, 1)
	}
	a.chatPlaces = append(a.chatPlaces, chatPlace{
		path: path, session: id, row: row, inset: inset,
		tail: a.chatTailSeen, unread: a.chatTailUnread,
	})
}

func (a *desktop) restoreChatPlace() {
	for i := len(a.chatPlaces) - 1; i >= 0; i-- {
		p := a.chatPlaces[i]
		if p.path != a.project.Path || p.session != a.sessionID {
			continue
		}
		for index, row := range a.chatRows() {
			if row.key == p.row {
				a.timeline.ScrollToInset(index, p.inset)
				a.chatTailProject, a.chatTailSession = p.path, p.session
				tail := a.latestChatTailStamp()
				a.chatTailSeen, a.chatTailUnread = tail, p.unread || tail.id != "" && tail != p.tail
				return
			}
		}
		// The anchor was folded, deleted, or outside the first Host page.
		// Leave the normal scroll-to-end request in effect.
		return
	}
}
