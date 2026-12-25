package app

import (
	"strings"
	"testing"
	"unicode/utf8"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func TestShelfLongTextClipboardPreviewEditAndReopen(t *testing.T) {
	s := shelfDesktopFixture(t)
	view := ui.NewTester(s.view, shelfWidth, shelfHeight)
	body := strings.Repeat("一行🎶", 100000) + "SearchableTail"
	view.SetClipboard(body)
	view.Key(ui.Cmd, ui.KeyV)
	if len(s.book.Items) != 1 || s.book.Items[0].Text != body {
		t.Fatal("large clipboard text was rejected or changed", s.status)
	}
	s.search = "searchabletail"
	if len(s.visibleItems()) != 1 {
		t.Fatal("could not find text after the former limit")
	}
	s.search = ""
	s.pin(s.book.Items[0])
	s.previewID = s.book.Items[0].ID
	view.Frame()
	if !view.HasText("编辑") || view.HasText(body) {
		t.Fatal("preview must render only visible portions")
	}
	shelfClick(t, view, "编辑")
	view.Frame()
	shelfClick(t, view, "末页")
	if s.editPages.at == 0 || s.editPages.at != len(s.editPages.parts)-1 {
		t.Fatal("last page was inaccessible")
	}
	before, _ := strings.CutSuffix(body, s.editPages.parts[s.editPages.at])
	view.Key(ui.Cmd, ui.KeyA)
	view.Type("保留前面的所有页")
	want := before + "保留前面的所有页"
	if got := s.editedEntry().Text; got != want {
		t.Fatalf("page edit produced %d bytes, want %d", len(got), len(want))
	}
	at := s.editPages.at
	s.selectPocketPage("prompts")
	if s.entry != nil || len(s.editPages.parts) != 0 {
		t.Fatal("shelf pages leaked into the prompt editor")
	}
	s.selectPocketPage("shelf")
	if s.entry == nil || s.editPages.at != at || s.editedEntry().Text != want {
		t.Fatal("switching pages dropped a pending edit")
	}
	view.Frame()
	shelfClick(t, view, "保存")
	reopened := shelfStoreFixture(t, s.app.stateDir)
	if len(reopened.book.Items) != 1 || reopened.book.Items[0].Text != want {
		t.Fatal("reopened text differs from saved pages")
	}
	if err := s.book.Undo(); err != nil || s.book.Items[0].Text != body {
		t.Fatal("undo lost the initial text", err)
	}
	if err := s.book.Redo(); err != nil || s.book.Items[0].Text != want {
		t.Fatal("redo lost the edit", err)
	}
}

func TestShelfLongTextBoundariesAndMerge(t *testing.T) {
	body := strings.Repeat("x", shelfLongLine-1) + "\r\n" + strings.Repeat("😀段落\n", 60000) + strings.Repeat("尾", shelfLongLine)
	for _, span := range []int{1024, shelfLongLine} {
		chunks := shelfTextChunks(body, span, 1<<18)
		if len(chunks) < 2 || strings.Join(chunks, "") != body {
			t.Fatal("page boundary changed the original text")
		}
		for _, chunk := range chunks {
			if !utf8.ValidString(chunk) || strings.HasSuffix(chunk, "\r") {
				t.Fatal("page split a rune or CRLF")
			}
		}
	}
	s := shelfDesktopFixture(t)
	s.mergeNote(shelf.Collection{shelf.Plain(body), shelf.Plain("附录")})
	if s.entry == nil || !strings.Contains(s.entry.Text, strings.ReplaceAll(body, "\n", "\n> ")) ||
		!strings.HasSuffix(s.entry.Text, "附录") {
		t.Fatal("merge lost data", s.status)
	}
}
