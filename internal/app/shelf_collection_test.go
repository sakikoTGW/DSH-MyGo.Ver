package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestShelfSelectionLiveSearch(t *testing.T) {
	s := shelfDesktopFixture(t)
	if !s.collect(shelf.Collection{{Kind: shelf.Text, Text: "Alpha"}}, false) {
		t.Fatal(s.status)
	}
	s.search = "ALP"
	rows := s.visibleItems()
	if len(rows) != 1 || &rows[0] != &s.visibleItems()[0] {
		t.Fatal("unchanged search rebuilt or lost a result")
	}
	s.tab = shelfPinned
	if len(s.visibleItems()) != 0 {
		t.Fatal("unchanged query ignored tab")
	}
	s.pin(rows[0])
	if len(s.visibleItems()) != 1 {
		t.Fatal("lost pin change")
	}
	newItem := s.visibleItems()[0]
	newItem.Text = "Beta"
	if !s.change(shelf.Collection{newItem}) || len(s.visibleItems()) != 0 {
		t.Fatal("same length edit did not invalidate")
	}
	s.search = "beta"
	if len(s.visibleItems()) != 1 {
		t.Fatal("query change did not invalidate")
	}
	s.history(false)
	if got := s.visibleItems(); len(got) != 1 || got[0].Text != "Alpha" {
		t.Fatal("stale result after undo", got)
	}
	s.releaseViews()
	if s.filter.rows != nil || s.filter.first != nil {
		t.Fatal("retained results after close")
	}
}

func TestShelfSelectionAppendAndMerge(t *testing.T) {
	s := shelfDesktopFixture(t)
	first := shelf.Item{Kind: shelf.Message, Text: "让标题更醒目", Origin: shelf.Origin{Role: "user", Conversation: "样式讨论"}}
	second := shelf.Item{Kind: shelf.Text, Text: "不改变字号", Origin: shelf.Origin{Role: "assistant", Conversation: "评审"}}
	if !s.collect(shelf.Collection{first}, false) {
		t.Fatal(s.status)
	}
	if !s.collectInto(shelf.Collection{second, first}, false, true) {
		t.Fatal(s.status)
	}
	selected := s.selected()
	if !s.review || len(selected) != 2 || selected[0].Text != first.Text || selected[1].Text != second.Text {
		t.Fatal(selected)
	}
	v := ui.NewTester(s.view, shelfWidth, shelfHeight)
	v.SetClipboard("保留间距")
	v.Key(ui.Cmd, ui.KeyV)
	if len(s.selection) != 3 || s.selected()[2].Text != "保留间距" {
		t.Fatal(s.selection, s.status)
	}
	shelfClick(t, v, "合并为带来源的便签")
	if s.entry == nil || !strings.Contains(s.entry.Text, "评审") || !strings.Contains(s.entry.Text, "样式讨论") || strings.Index(s.entry.Text, first.Text) > strings.Index(s.entry.Text, second.Text) {
		t.Fatal(s.entry, s.status)
	}
	s.entry.Name = "样式验收要点"
	shelfClick(t, v, "保存")
	if s.review || len(s.book.Items) != 4 || s.book.Items[0].Name != "样式验收要点" || s.app.draft != "" {
		t.Fatal(s.book.Items)
	}
	items := slices.Clone(s.book.Items)
	var full shelf.Collection
	for i := 0; i < shelf.MaxBatch; i++ {
		full = append(full, shelf.Plain(fmt.Sprintf("note %d", i)))
	}
	if s.collectInto(full, false, true) || !slices.Equal(items, s.book.Items) || len(s.selection) != 3 {
		t.Fatal("partial append accepted")
	}
}

func TestShelfSelectionPreflightsEntireComparison(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.app.draft = "已经写好的草稿"
	s.take(shelfDrag{items: shelf.Collection{shelf.Plain("新材料")}}, shelfIntent{insert: true, prepend: shelf.Collection{{Kind: shelf.File, Path: filepath.Join(t.TempDir(), "不存在.txt")}}})
	if !s.problem || !strings.Contains(s.status, "不存在.txt") || s.app.draft != "已经写好的草稿" {
		t.Fatal(s.status, s.app.draft)
	}
}

func TestShelfStorageLanguageAndLinkSafety(t *testing.T) {
	s := shelfDesktopFixture(t)
	for _, locale := range []string{"en", "ja", "fr"} {
		s.app.settings.locale = locale
		for _, err := range []error{errShelfImage, errShelfObjectSize, shelf.ErrStorage, shelf.ErrText, shelf.ErrSelect} {
			if got := s.errorText(err); got == "" || got == err.Error() {
				t.Fatal(locale, got)
			}
		}
	}
	if err := os.MkdirAll(s.files.dir, 0700); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("b", 32) + ".png"
	objects := filepath.Join(s.files.dir, "objects")
	elsewhere := filepath.Join(s.app.stateDir, "elsewhere")
	if err := os.Mkdir(elsewhere, 0700); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(elsewhere, id)
	if err := os.WriteFile(original, []byte("not owned"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, objects); err != nil {
		if runtime.GOOS != "windows" {
			t.Skipf("symlink unavailable: %v", err)
		}
		// Junctions need no symlink privilege. Keep the temporary profile
		// path out of the command line, even if it contains shell characters.
		cmd := exec.CommandContext(t.Context(), "cmd.exe", "/d", "/c", "mklink", "/J", "objects", "..\\elsewhere")
		cmd.Dir = s.files.dir
		if out, linkErr := cmd.CombinedOutput(); linkErr != nil {
			t.Fatalf("symlink unavailable (%v), creating junction: %v: %s", err, linkErr, out)
		}
		t.Logf("testing with a junction because symlink creation failed: %v", err)
	}
	t.Cleanup(func() {
		// Unlink only the redirection before TempDir removes the fixture.
		if err := os.Remove(objects); err != nil {
			t.Error(err)
		}
		if data, err := os.ReadFile(original); err != nil || string(data) != "not owned" {
			t.Error("unowned object removed or changed")
		}
	})
	if data, err := os.ReadFile(filepath.Join(objects, id)); err != nil || string(data) != "not owned" {
		t.Fatalf("object directory did not redirect to the test file: %v", err)
	}
	s.files.owned[id] = 9
	if s.files.path(shelf.Item{Asset: id}) != "" || s.files.safeLayout() {
		t.Fatal("accepted redirected object storage")
	}
	s.files.collect(nil, false)
}

func TestShelfWindowOpensBesideConversationWhenPossible(t *testing.T) {
	work := mygo.Rectangle{X: -1920, Y: 0, Width: 1920, Height: 1080}
	main := mygo.Rectangle{X: -1880, Y: 28, Width: 1080, Height: 980}
	if b := shelfPlacement(mygo.Rectangle{}, main, work, false); b.X <= main.X+main.Width {
		t.Fatal("covered conversation with space at right", b)
	}
	main.X = -1180
	if b := shelfPlacement(mygo.Rectangle{}, main, work, false); b.X+b.Width >= main.X {
		t.Fatal("covered conversation with space at left", b)
	}
}
