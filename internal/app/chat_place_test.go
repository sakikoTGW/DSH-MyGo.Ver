package app

import (
	"fmt"
	"math"
	"testing"

	"dsh-mygo/internal/host/dsh"
)

func TestChatPlaceRestoreAfterQuoting(t *testing.T) {
	a := readingDesktop(t, readingMessages(25))
	view := readingView(a, 1080, 720)
	scrollReading(t, view, -1050)
	key, inset, ok := a.timeline.VisibleAnchor()
	if !ok || a.timeline.AtEnd() || inset == 0 {
		t.Fatalf("not positioned inside a row: %v %v", key, inset)
	}
	readingShot(t, view, "place-before")
	open := func(id string, n int) {
		t.Helper()
		a.showSession(dsh.Session{ID: id, Title: "核对版本记录", Messages: readingMessages(n)})
		view.Frame()
		view.Frame()
	}
	open("destination", 12)
	if !a.timeline.AtEnd() || a.chatTailUnread {
		t.Fatal("a fresh chat inherited an old position")
	}
	open("reading", 26)
	got, dy, ok := a.timeline.VisibleAnchor()
	if !ok || got != key || math.Abs(dy-inset) > 1 || a.timeline.AtEnd() || !a.chatTailUnread {
		t.Fatalf("restored %v at %.1f, want %v at %.1f. End=%v unread=%v", got, dy, key, inset, a.timeline.AtEnd(), a.chatTailUnread)
	}
	readingShot(t, view, "place-after")
	a.timeline.ScrollToEnd()
	view.Frame()
	view.Frame()
	open("destination", 12)
	open("reading", 26)
	if !a.timeline.AtEnd() || a.chatTailUnread {
		t.Fatal("going back to the bottom must retire the place")
	}
}

func TestChatPlaceIgnoresOtherProjectsAndMissingRows(t *testing.T) {
	a := readingDesktop(t, readingMessages(25))
	v := readingView(a, 960, 600)
	scrollReading(t, v, -1000)
	path := a.project.Path
	a.project.Path = path + "-other"
	a.showSession(dsh.Session{ID: "reading", Messages: readingMessages(25)})
	v.Frame()
	v.Frame()
	if !a.timeline.AtEnd() {
		t.Fatal("reused another workspace's row with the same ID")
	}
	a.project.Path = path
	messages := readingMessages(25)
	for i := range messages {
		messages[i].ID = fmt.Sprint(150 + i)
	}
	a.showSession(dsh.Session{ID: "reading", Messages: messages, HistoryBefore: 149})
	v.Frame()
	v.Frame()
	if !a.timeline.AtEnd() || a.historyCancel != nil || a.historyBefore != 149 {
		t.Fatal("a missing key should not trigger paging")
	}
}
