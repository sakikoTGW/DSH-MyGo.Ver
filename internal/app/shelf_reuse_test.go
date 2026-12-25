package app

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func TestShelfReuseSourcePersistenceAndTitle(t *testing.T) {
	s := shelfDesktopFixture(t)
	a := s.app
	const title = "说明 https://a:secret@host/path"
	a.sessionTitle = title
	a.sessionNames = map[string]string{"other": title}
	d := a.shelfFilePayload(fileActionSource{SessionID: "other", Path: filepath.Join(a.project.Path, "note.txt")})
	if len(d.items) != 1 || strings.Contains(d.items[0].Origin.Conversation, "secret") {
		t.Fatal("file origin leaked a password")
	}
	m := a.shelfMessageItem(transcriptMessage{ID: "7", Role: "user"}, shelf.Message, "正常片段", "")
	if strings.Contains(m.Origin.Conversation, "secret") || !strings.Contains(m.Origin.Conversation, "******") {
		t.Fatal(m.Origin.Conversation)
	}
	a.sessionTitle = "改名"
	if a.shelfOrigin().Conversation != "改名" {
		t.Fatal("stale title after rename")
	}
	m.ID = "ref"
	if !s.saveEntry(shelf.Item{Kind: shelf.Prompt, Name: "复查", Text: "请核对"}.WithSources(shelf.Collection{m})) {
		t.Fatal(s.status)
	}
	p := s.book.Items[0]
	data, err := os.ReadFile(filepath.Join(s.files.dir, "library.json"))
	if err != nil || strings.Contains(string(data), "secret") {
		t.Fatal("unsafe metadata on disk", err)
	}
	s.take(shelfDrag{items: p.Sources()}, shelfIntent{})
	if len(s.selected()) != 1 || s.selected()[0].Pinned || !p.Sources()[0].Pinned {
		t.Fatal("implicit pin or modified recipe")
	}
	s.remove([]string{p.ID})
	s.dispose()
	a.shelf = nil
	restored := a.localShelf()
	defer restored.dispose()
	if restored.loadErr != nil || len(restored.book.Items) != 0 {
		t.Fatal("standalone source was saved", restored.book.Items, restored.loadErr)
	}
	m.Origin.Conversation = title
	restored.writeDraft(shelf.Collection{m}, shelfIntent{insert: true, quote: true})
	if strings.Contains(a.draft, "secret") || !strings.Contains(a.draft, "******") {
		t.Fatal("unmasked metadata in draft")
	}
}

func TestShelfReuseImageAfterLocalOverwrite(t *testing.T) {
	s := shelfDesktopFixture(t)
	path := filepath.Join(s.app.project.Path, "preview.png")
	add := func(w int) *ui.Bitmap {
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, image.NewNRGBA(image.Rect(0, 0, w, 30))); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		s.take(shelfDrag{paths: []string{path}}, shelfIntent{})
		if len(s.book.Items) != 1 {
			t.Fatal(s.status)
		}
		return s.picture(s.book.Items[0], false)
	}
	if p := add(60); p == nil {
		t.Fatal("missing first image")
	}
	s.pin(s.book.Items[0])
	second := add(30)
	if second == nil || !s.book.Items[0].Pinned {
		t.Fatal("lost image or pin on second drop")
	}
	if w, h := second.Size(); w != 30 || h != 30 {
		t.Fatalf("stale image size %dx%d after replacing the file", w, h)
	}
}

func TestShelfReuseHiddenSelection(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.collect(shelf.Collection{shelf.Plain("旧要求"), shelf.Plain("新要求")}, false)
	s.search = "新"
	v := ui.NewTester(s.view, shelfWidth, shelfHeight)
	v.Key(0, ui.KeyDelete)
	if !s.review || len(s.book.Items) != 2 {
		t.Fatal("Delete removed hidden items without review", s.book.Items)
	}
	v.Key(0, ui.KeyDelete)
	if len(s.book.Items) != 0 {
		t.Fatal("review couldn't remove selection", s.book.Items)
	}
	v.Key(ui.Cmd, ui.KeyZ)
	if len(s.book.Items) != 2 {
		t.Fatal("undo lost selection", s.book.Items)
	}
}

func TestShelfReusePromptHeader(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.collect(shelf.Collection{shelf.Plain("对照原文")}, false)
	before := slices.Clone(s.selection)
	if !s.saveEntry(shelf.Item{Kind: shelf.Prompt, Name: "复查", Text: "检查下面这段文字"}) {
		t.Fatal(s.status)
	}
	p := s.book.Items[0]
	s.take(shelfDrag{items: shelf.Collection{p}}, shelfIntent{})
	if s.tab != shelfPrompts || !slices.Equal(before, s.selection) || s.app.draft != "" {
		t.Error("dragging a prompt back lost the active material selection")
	}
	s.remove([]string{p.ID})
	s.history(false)
	if s.tab != shelfPrompts || len(s.visibleItems()) != 1 || s.visibleItems()[0].ID != p.ID {
		t.Error("restored prompt stays hidden")
	}
}
