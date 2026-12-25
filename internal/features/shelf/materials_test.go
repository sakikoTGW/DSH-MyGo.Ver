package shelf

import (
	"bytes"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestShelfMaterialsSnapshotAndRestart(t *testing.T) {
	asset := strings.Repeat("d", 32) + ".png"
	loose := Collection{
		{ID: "note", Kind: Text, Text: "Project Nimbus", Origin: Origin{Conversation: "初稿讨论"}},
		{ID: "photo", Kind: Image, Name: "参考图.png", Asset: asset},
	}
	p := Item{ID: "p", Kind: Prompt, Name: "复核", Text: "检查 " + Placeholder}.WithSources(loose)
	if loose[0].Pinned || loose[1].Pinned || len(p.Sources()) != 2 || !p.Sources()[0].Pinned || !p.Sources()[1].Pinned {
		t.Fatal("only the saved copies should be pinned")
	}
	loose[0].Text = "changed"
	if !p.Matches(" nimbus ") || !p.Matches("初稿讨论") || !p.Matches("参考图") || p.Matches("changed") {
		t.Fatal("search did not use the original material snapshot")
	}
	var disk []byte
	write := func(data []byte) error { disk = bytes.Clone(data); return nil }
	book := Book{Snapshot: Default(), Write: write}
	if err := book.Change(append(loose, p)); err != nil {
		t.Fatal(err)
	}
	if err := book.Change(book.Items.Remove([]string{"note", "photo"})); err != nil || !book.Assets(true)[asset] {
		t.Fatalf("removing loose originals lost the saved attachment: %v", err)
	}
	state, err := Read(bytes.NewReader(disk))
	if err != nil || len(state.Items) != 1 || state.Items[0].ID != p.ID || !slices.Equal(state.Items[0].Sources(), p.Sources()) {
		t.Fatalf("prompt and ordered materials did not survive restart: %+v, %v", state, err)
	}
	reopened := Book{Snapshot: state, Write: write}
	if !reopened.Assets(false)[asset] || !reopened.Assets(true)[asset] {
		t.Fatal("reopened prompt no longer owns its attachment")
	}
}

func TestShelfMaterialsHistoryAndIdentity(t *testing.T) {
	image := Item{ID: "img", Kind: Image, Name: "a.png", Asset: strings.Repeat("c", 32) + ".png"}
	plain := Item{Kind: Prompt, Name: "解释", Text: "解释图片"}
	with := plain.WithSources(Collection{image})
	items, ids, err := (Collection{}).Add(Collection{plain, with, plain.WithSources(Collection{image})})
	if err != nil || len(items) != 2 || len(ids) != 2 || items[0].Sources() != nil || !slices.Equal(items[1].Sources(), with.Sources()) {
		t.Fatalf("incorrect deduplication: %+v, %v", items, err)
	}
	book := Book{Snapshot: Default(), Write: func([]byte) error { return nil }}
	check := func(err error, saved bool) {
		t.Helper()
		if err != nil || !book.Assets(false)[image.Asset] || book.Assets(true)[image.Asset] != saved {
			t.Fatalf("live %v, closing %v: %v", book.Assets(false), book.Assets(true), err)
		}
	}
	check(book.Change(items), true)
	check(book.Undo(), false) // Only redo still owns the image.
	check(book.Redo(), true)
	check(book.Change(Collection{items[1].WithSources(nil)}), false) // Only undo owns it.
	check(book.Undo(), true)
	check(book.Redo(), false)
}

func TestShelfMaterialsValidation(t *testing.T) {
	p := Item{ID: "p", Kind: Prompt, Name: "n", Text: "t"}
	n := Item{ID: "note", Kind: Text, Text: "note"}
	for _, invalid := range []Item{
		n.WithSources(Collection{n}),
		p.WithSources(Collection{n, n}),
		p.WithSources(Collection{p}),
		p.WithSources(Collection{n.WithSources(Collection{n})}),
	} {
		if err := (Collection{invalid}).Validate(); !errors.Is(err, ErrItem) {
			t.Errorf("invalid materials accepted: %+v, %v", invalid, err)
		}
	}
	if err := (Collection{p.WithSources(make(Collection, MaxBatch+1))}).Validate(); !errors.Is(err, ErrBatch) {
		t.Fatalf("oversized batch: %v", err)
	}
	parts := make(Collection, MaxBatch)
	text := strings.Repeat("x", MaxMetadataBytes/MaxBatch/4)
	for i := range parts {
		parts[i] = Item{ID: strconv.Itoa(i), Kind: Text, Text: text,
			Origin: Origin{Project: text, Conversation: text, Message: text, Session: text}}
	}
	parts[0].Origin.Session = text[:len(text)-len(p.Name)]
	items := Collection{p.WithSources(parts)}
	if err := items.Validate(); err != nil {
		t.Fatalf("exactly 4 MiB: %v", err)
	}
	items[0].Name += "!"
	if err := items.Validate(); !errors.Is(err, ErrFull) {
		t.Fatalf("materials not counted toward total limit: %v", err)
	}
}
