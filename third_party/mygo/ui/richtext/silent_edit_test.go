package richtext

import "testing"

// SilentEdit colors runs without becoming a step of undo, and it leaves the
// redo steps a person could still take alone.
func TestSilentEditFormatsWithoutUndoOrRedoLoss(t *testing.T) {
	var doc Document
	doc.SetText(NewText("hello @ann"))
	doc.SilentEdit(func(e *Edit) {
		e.Format(6, 10, func(a *Attributes) { a.Link = "dsh:ann" })
	})
	if doc.CanUndo() {
		t.Fatal("a silent decoration became a step of undo")
	}
	if link := doc.Text().AttributesAt(6).Link; link != "dsh:ann" {
		t.Fatalf("silent link = %q, want dsh:ann", link)
	}
	doc.Edit(func(e *Edit) { e.ReplaceString(10, 10, "!", Attributes{}) })
	if !doc.CanUndo() {
		t.Fatal("typing did not record a step of undo")
	}
	doc.Undo()
	if got := doc.Text().String(); got != "hello @ann" {
		t.Fatalf("undo = %q, want the text before typing", got)
	}
	if link := doc.Text().AttributesAt(6).Link; link != "dsh:ann" {
		t.Fatalf("undo dropped the silent decoration: %q", link)
	}
	if !doc.CanRedo() {
		t.Fatal("typing's redo step was lost")
	}
	doc.SilentEdit(func(e *Edit) {
		e.Format(0, 5, func(a *Attributes) { a.Weight = 700 })
	})
	if !doc.CanRedo() {
		t.Fatal("a silent decoration consumed the redo step")
	}
	if !doc.Text().AttributesAt(0).Bold() {
		t.Fatal("silent bold was not applied")
	}
}
