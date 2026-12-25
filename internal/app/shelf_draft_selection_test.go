package app

import (
	"os"
	"path/filepath"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func TestShelfRichSelectionKeepsFilesAndSessions(t *testing.T) {
	s := shelfDesktopFixture(t)
	a := s.app
	// No Host is needed to render the menu. The fixture client is only a
	// draft-eligibility stub and cannot handle real settings requests.
	client := a.client
	a.client = nil
	a.sessions = []dsh.Session{{ID: "other", Title: "评审"}}
	p := filepath.Join(a.project.Path, "海报.png")
	if err := os.WriteFile(p, composerClipboardTestPNG(t), 0600); err != nil {
		t.Fatal(err)
	}
	doc := a.composerDraftDocument()
	session := composerReference{Kind: composerReferenceSession, ID: "other", Title: "评审"}
	file := composerLocalFileReference(p, false)
	atom := string(richtext.ObjectReplacement)
	text := richtext.NewText("前文🐋参考\n").Append(atom, a.composerReferenceAttributes(session)).Append(" 的要求 ", richtext.Attributes{}).Append(atom, a.composerReferenceAttributes(file)).Append("后文", richtext.Attributes{})
	doc.Edit(func(e *richtext.Edit) { e.Replace(0, 0, text); e.Select(text.Len()-2, 2) })
	a.syncComposerDraftFromDocument()
	a.focusInput = true
	v := shelfSourceView("zh-CN", a.composerCard)
	doc.SetSelection(text.Len()-2, 2)
	v.Frame()
	r, ok := v.Find("消息")
	if !ok {
		t.Fatal(v.Texts())
	}
	v.RightClickAt(r.X+50, r.Y+12)
	if err := v.ChooseMenuItem("暂存选区和引用"); err != nil {
		t.Fatal(err, v.Menu())
	}
	got := s.selected()
	if len(got) != 4 || got[0].Text != "🐋参考\n" || got[1].Kind != shelf.Session || got[1].Origin.Session != "other" || got[2].Text != " 的要求 " || got[3].Kind != shelf.File || got[3].Path != p {
		t.Fatal(got, s.status)
	}
	if anchor, caret := doc.Selection(); anchor != text.Len()-2 || caret != 2 || doc.Text().String() != text.String() {
		t.Fatal("draft or selection modified")
	}
	a.client = client
	a.setComposerDraftText("")
	s.applySelection(shelfIntent{insert: true})
	snapshot := a.composerDraftSnapshot()
	if len(snapshot.References) != 2 || snapshot.References[0].ID != "other" || snapshot.References[1].ID != p || len(a.composerFiles[a.sessionID]) != 0 {
		t.Fatal(snapshot, s.status)
	}
	a.sessions = nil
	if items, rich := a.shelfRichSelection(text, 0, text.Len()); !rich || len(items) != 0 {
		t.Fatal("silently dropped an unavailable chip", items)
	}
}

func TestShelfSessionHandleCollectsWithoutSelectingRow(t *testing.T) {
	s := shelfDesktopFixture(t)
	a := s.app
	src := dsh.Session{ID: "another", Title: "跨窗会话"}
	a.sessions = []dsh.Session{src}
	v := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			a.titleStripFrame(c, c.Theme().Background, true)
			ui.Column(c).Width(304).Children(func() { a.workspaceSession(c, a.project.Path, src) })
		})
	}, 900, 215)
	x, y := shelfTestCenter(t, v, src.Title)
	v.Move(x, y)
	v.Frame()
	shelfClick(t, v, "暂存会话引用")
	if len(s.selected()) != 1 || s.selected()[0].Origin.Session != src.ID || a.opening || a.sessionID == src.ID || a.draft != "" {
		t.Fatal(s.selected(), a.sessionID, s.status)
	}
}
