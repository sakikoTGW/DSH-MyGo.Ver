package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func TestPocketFavoriteLocation(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.selectPocketPage("favorites")
	item := shelf.Item{ID: "a", Kind: shelf.Message, Pinned: true, Text: "核对附件和发布日期", Origin: shelf.Origin{
		Session: "private-id", Conversation: "新版本发布前的最后一轮交叉核对", Role: "assistant", Turn: 29,
	}}
	s.book.Items = shelf.Collection{item}
	v := ui.NewTester(s.view, 320, 435)
	for _, locale := range []string{"zh-CN", "en"} {
		s.app.settings.locale = locale
		v.Frame()
		title, ok := v.Find(item.Origin.Conversation)
		turn, shown := v.Find(s.tr("第 29 轮", "Turn 29"))
		text, found := v.Find(item.Text)
		if !ok || !shown || !found || title.W < 32 || title.X+title.W > turn.X || turn.X+turn.W > 320 || text.Y < title.Y+title.H || v.HasText("private-id") {
			t.Fatalf("lost destination: %v %v %v in %v", title, turn, text, v.Texts())
		}
	}
	s.app.settings.locale = "zh-CN"
	v.Frame()
	shelfClick(t, v, "回到来源对话 "+item.Text)
	if !s.problem || len(s.selection) != 0 || s.book.Items[0] != item {
		t.Fatal("unavailable source became a selection or changed the bookmark")
	}
	s.selectPocketPage("shelf")
	v.Frame()
	shelfClick(t, v, "选择 "+item.Text)
	if !slices.Equal(s.selection, []string{item.ID}) {
		t.Fatal("shelf must still select the same item")
	}
}

func TestPocketPromptLibraryMarkdownAndDrag(t *testing.T) {
	s := shelfDesktopFixture(t)
	const src = "## 规则\n- **核对** [手册](https://example.org/private)\n{{内容}}"
	p := shelf.Item{ID: "p", Kind: shelf.Prompt, Name: "校对活动通知", Text: src}
	var labels promptLibraryLabels
	if _, preview := labels.resolve(p); preview != "规则 核对 手册 {{内容}}" {
		t.Fatalf("raw template leaked into list: %q", preview)
	}
	if allocs := testing.AllocsPerRun(10, func() { labels.resolve(p) }); allocs != 0 {
		t.Fatalf("unchanged prompt allocated %.1f times per frame", allocs)
	}
	v := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(12).Gap(8).Children(func() {
			s.promptLibraryRow(c, p)
			s.app.shelfSource(ui.Box(c).FillWidth().Height(44).Label("材料"), shelf.Collection{shelf.Plain("示例")})
		})
	}, 320, 200)
	before, _ := v.Find(p.Name)
	x, y := shelfTestCenter(t, v, "材料")
	tx, ty := shelfTestCenter(t, v, p.Name)
	for _, cancel := range []bool{true, false} {
		v.Press(x, y)
		v.Advance(16 * time.Millisecond)
		v.Move(x, y-9)
		v.Advance(16 * time.Millisecond)
		v.Move(tx, ty)
		v.Advance(16 * time.Millisecond)
		if now, ok := v.Find(p.Name); !ok || before != now || !v.HasText("松开以生成草稿") || s.app.draft != "" {
			t.Fatalf("moved or committed before drop: %v %v %v", before, now, v.Texts())
		}
		if cancel {
			v.Move(-1, -1)
			v.Advance(16 * time.Millisecond)
			v.Release(-1, -1)
			v.Frame()
			if v.HasText("松开以生成草稿") || s.app.draft != "" {
				t.Fatal("cancel changed draft or retained drop feedback")
			}
		} else {
			v.Release(tx, ty)
			v.Frame()
		}
	}
	if !strings.Contains(s.app.draft, "**核对**") || strings.Count(s.app.draft, "示例") != 1 || s.app.sending[s.app.sessionID] {
		t.Fatalf("lost original Markdown or sent draft: %q", s.app.draft)
	}
}

func TestPocketQueueResumeLabel(t *testing.T) {
	s := shelfDesktopFixture(t)
	p := &s.pocket
	p.current = pocketLocalTrack(filepath.Join(t.TempDir(), "排练室现场.mp3"))
	p.current.Artist = "林间"
	p.tracks = []pocketTrack{p.current}
	p.position, p.duration = 78000, 216000
	v := ui.NewTester(s.musicControls, 320, 160)
	if !v.HasText("继续播放") || !v.HasText("林间 · "+p.current.Source) || strings.Count(strings.Join(v.Texts(), " "), "1:18") != 1 {
		t.Fatalf("artist or progress obscured on resume: %v", v.Texts())
	}
	p.position = p.duration
	v.Frame()
	if v.HasText("继续播放") || !v.HasText("播放") {
		t.Fatal("finished track marked resumable")
	}
}
