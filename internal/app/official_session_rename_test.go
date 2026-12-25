package app

import "testing"

// TestSessionRenameWithoutRuntimeKeepsDesktopLabel keeps the previous offline
// behavior: with no runtime the dialog still records the desktop label.
func TestSessionRenameWithoutRuntimeKeepsDesktopLabel(t *testing.T) {
	a := &desktop{}
	a.renameSessionID = "s1"
	a.commitSessionRename("新名字")
	if a.sessionNames["s1"] != "新名字" {
		t.Fatalf("label = %q, want the draft", a.sessionNames["s1"])
	}
	if a.renameSessionID != "" {
		t.Fatalf("dialog stayed open after an offline save")
	}
}

// TestSessionRenameIgnoresBlankDraft keeps an empty title from reaching the Host.
func TestSessionRenameIgnoresBlankDraft(t *testing.T) {
	a := &desktop{}
	a.renameSessionID = "s1"
	a.commitSessionRename("   ")
	if a.renameSessionID != "s1" {
		t.Fatalf("a blank draft closed the dialog")
	}
	if _, ok := a.sessionNames["s1"]; ok {
		t.Fatalf("a blank draft stored a label")
	}
}
