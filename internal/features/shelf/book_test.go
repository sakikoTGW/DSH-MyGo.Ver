package shelf

import (
	"bytes"
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestShelfBookPersistence(t *testing.T) {
	var disk []byte
	book := Book{Snapshot: Default(), Write: func(data []byte) error {
		disk = bytes.Clone(data)
		return nil
	}}
	items := Collection{
		{ID: "temp", Kind: Text, Text: "scratch-only"},
		{ID: "keep", Kind: Text, Text: "pinned", Pinned: true},
		{ID: "prompt", Kind: Prompt, Name: "总结", Text: "总结 " + Placeholder},
	}
	if err := book.Change(items[:1]); err != nil || disk != nil {
		t.Fatalf("temporary change wrote %q: %v", disk, err)
	}
	check := func(keepAll, topmost, hotkey bool, want Collection) {
		t.Helper()
		got, err := Read(bytes.NewReader(disk))
		if err != nil || got.KeepAll != keepAll || got.Topmost != topmost || got.Hotkey != hotkey ||
			!slices.Equal(got.Items, want) || !slices.Equal(book.Items, items) {
			t.Fatalf("stored %q, live %v: %v", disk, book.Items, err)
		}
		if !keepAll && bytes.Contains(disk, []byte(items[0].Text)) {
			t.Fatal("temporary text persisted")
		}
	}
	if err := book.Change(items); err != nil {
		t.Fatal(err)
	}
	check(false, true, false, items[1:])
	if err := book.Preferences(true, false, true); err != nil {
		t.Fatal(err)
	}
	check(true, false, true, items)
	if err := book.Preferences(false, false, true); err != nil {
		t.Fatal(err)
	}
	check(false, false, true, items[1:])
}

func TestShelfLongTextRoundTrip(t *testing.T) {
	// Valid control bytes become six-byte JSON escapes. Exercise both the
	// former whole-library limit and the old ceiling on encoded storage.
	body := strings.Repeat("甲", (32<<10)/3) + "ÖpEN中文" + strings.Repeat("\x01", 5<<20) + "\r\n最后一段"
	v := Plain(body)
	v.Pinned = true
	items, _, err := (Collection{}).Add(Collection{v})
	if err != nil {
		t.Fatal(err)
	}
	var disk []byte
	b := Book{Snapshot: Default(), Write: func(data []byte) error { disk = data; return nil }}
	if err := b.Change(items); err != nil {
		t.Fatal(err)
	}
	loaded, err := Read(bytes.NewReader(disk))
	if err != nil || len(loaded.Items) != 1 || loaded.Items[0].Text != body {
		t.Fatal("large item failed to reopen intact", err)
	}
	got := loaded.Items[0]
	if !got.Matches("甲öpEn中文") || !got.Matches("最后一段") || got.Matches("missing") {
		t.Fatal("search lost a match across the scan boundary or near the end")
	}
}

func TestShelfBookWriteFailureRollsBack(t *testing.T) {
	full := errors.New("disk full")
	var failure error
	book := Book{Snapshot: Default(), Write: func([]byte) error { return failure }}
	items := Collection{{Kind: Text, ID: "p", Text: "original", Pinned: true}}
	if err := book.Change(items); err != nil {
		t.Fatal(err)
	}
	items[0].Text = "changed"
	failure = full
	for _, err := range []error{book.Change(items), book.Preferences(true, false, true), book.Undo()} {
		if !errors.Is(err, full) {
			t.Fatalf("write error lost: %v", err)
		}
	}
	if book.Items[0].Text != "original" || book.KeepAll || !book.Topmost || book.Hotkey || !book.CanUndo() || book.CanRedo() {
		t.Fatalf("failed transaction changed state: %+v", book.Snapshot)
	}
	failure = nil
	if err := book.Undo(); err != nil || len(book.Items) != 0 || book.CanUndo() || !book.CanRedo() {
		t.Fatalf("undo retry failed: %v", err)
	}
	failure = full
	if err := book.Redo(); !errors.Is(err, full) || !book.CanRedo() || len(book.Items) != 0 {
		t.Fatalf("redo failure corrupted history: %v", err)
	}
}

func TestShelfBookRejectsDamagedStorage(t *testing.T) {
	for _, raw := range []string{
		`{"version":1`, `{"version":2}`, `{"version":1,"unknown":true}`, `{"version":1}{}`, `{"version":1}null`, `{"version":1}???`,
		`{"version":1,"items":[{"id":"t","kind":"text","text":"not saved"}]}`,
		`{"version":1,"items":[{"id":"x","kind":"image","name":"x","asset":"../x","pinned":true}]}`,
	} {
		if _, err := Read(strings.NewReader(raw)); !errors.Is(err, ErrStorage) {
			t.Errorf("invalid storage %q returned %v", raw, err)
		}
	}
}

func TestShelfBookAssetLifetime(t *testing.T) {
	pinned := Item{ID: "p", Kind: Image, Name: "p.png", Asset: strings.Repeat("a", 32) + ".png", Pinned: true}
	temp := Item{ID: "t", Kind: Image, Name: "t.png", Asset: strings.Repeat("b", 32) + ".png"}
	book := Book{Snapshot: Default(), Write: func([]byte) error { return nil }}
	check := func(err error, live, closing map[string]bool) {
		t.Helper()
		if err != nil || !maps.Equal(book.Assets(false), live) || !maps.Equal(book.Assets(true), closing) {
			t.Fatalf("live %v, closing %v: %v", book.Assets(false), book.Assets(true), err)
		}
	}
	both := map[string]bool{pinned.Asset: true, temp.Asset: true}
	saved := map[string]bool{pinned.Asset: true}
	check(book.Change(Collection{pinned, temp}), both, saved)
	check(book.Change(nil), both, nil)
	check(book.Undo(), both, saved)
	check(book.Undo(), both, nil)
	check(book.Redo(), both, saved)
	check(book.Undo(), both, nil)
	check(book.Change(Collection{pinned}), saved, saved)
	if book.CanRedo() {
		t.Fatal("new edit retained the discarded redo branch")
	}
}
