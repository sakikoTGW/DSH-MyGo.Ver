package app

import (
	"testing"
	"time"
)

func TestChangedFileHoverPreviewSize(t *testing.T) {
	if got, want := changedFileHoverWidth(680), float32(632); got != want {
		t.Fatalf("preview width = %v, want card width minus 48 = %v", got, want)
	}
	if got := changedFileHoverHeight(900); got != 420 {
		t.Fatalf("preview height = %v, want the 420px cap", got)
	}
	if got := changedFileHoverHeight(300); got > 420 || got > 300 || got != 268 {
		t.Fatalf("preview height = %v, must fit the viewport and remain at most 420", got)
	}
}

func TestChangedFileHoverDoesNotOpenBefore500ms(t *testing.T) {
	start := time.Date(2026, time.January, 2, 3, 4, 5, 0, time.UTC)
	state := changedFileHoverState{}
	if changedFileHoverDwell(&state, start, true) {
		t.Fatal("preview opened on pointer entry")
	}
	if changedFileHoverDwell(&state, start.Add(499*time.Millisecond), true) {
		t.Fatal("preview opened before 500ms")
	}
	if state.open {
		t.Fatal("dwell state marked the preview open before 500ms")
	}
	if !changedFileHoverDwell(&state, start.Add(500*time.Millisecond), true) {
		t.Fatal("preview did not open after the full 500ms dwell")
	}
	if !state.open {
		t.Fatal("dwell transition did not persist the open state")
	}
}
