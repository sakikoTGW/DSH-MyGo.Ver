package app

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/features/shelf"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func shelfTestCenter(t *testing.T, v *ui.Tester, label string) (float32, float32) {
	t.Helper()
	r, ok := v.Find(label)
	if !ok || r.W == 0 || r.H == 0 {
		t.Fatalf("missing %q in %v", label, v.Texts())
	}
	return r.X + r.W/2, r.Y + r.H/2
}

func shelfTestDrag(t *testing.T, v *ui.Tester, source, target string) {
	t.Helper()
	x, y := shelfTestCenter(t, v, source)
	v.Press(x, y)
	v.Move(x+7, y)
	tx, ty := shelfTestCenter(t, v, target)
	v.Move(tx, ty)
	v.Move(tx+1, ty)
	v.Release(tx+1, ty)
	v.Frame()
}

func TestShelfViewDragsReviewAndUndo(t *testing.T) {
	s := shelfDesktopFixture(t)
	a := s.app
	if !s.collect(shelf.Collection{shelf.Plain("第一项"), shelf.Plain("第二项")}, false) {
		t.Fatal(s.status)
	}
	v := ui.NewTester(s.view, shelfWidth, shelfHeight)
	shelfClick(t, v, "已选 2")
	if !s.review {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "下移")
	if got := s.selected(); len(got) != 2 || got[0].Text != "第二项" {
		t.Fatal(got)
	}
	shelfTestImage(t, v, "review")
	shelfTestDrag(t, v, "拖动排序", "第一项")
	if got := s.selected(); len(got) != 2 || got[0].Text != "第一项" {
		t.Fatal(got)
	}
	shelfClick(t, v, "返回暂存板")
	s.question = "不要丢我的问题"
	v.Frame()
	shelfTestDrag(t, v, "第一项", "对比")
	if strings.Count(a.draft, "第一项") != 1 || strings.Count(a.draft, "第二项") != 1 || strings.Index(a.draft, "第二项") < strings.Index(a.draft, "第一项") || s.question != "不要丢我的问题" || len(s.selection) != 2 {
		t.Fatalf("drop duplicated, clicked or lost content: draft=%q, selection=%v, pending=%q, status=%q", a.draft, s.selection, s.question, s.status)
	}
	if v.HasText("撤销") {
		t.Fatal("misleading library undo after draft insertion")
	}
	shelfClick(t, v, "放入草稿")
	if s.question != "" || !strings.Contains(a.draft, "不要丢我的问题") {
		t.Fatal(a.draft, s.question)
	}
	s.remove(s.selection)
	v.Frame()
	shelfClick(t, v, "撤销")
	if len(s.book.Items) != 2 {
		t.Fatal(s.book.Items)
	}
}

func TestShelfViewCaptionTargetsAndInvalidDrop(t *testing.T) {
	s := shelfDesktopFixture(t)
	a := s.app
	msg := transcriptMessage{Role: "assistant", ID: "112", Text: "两栏在窄屏下自动堆叠。"}
	v := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.applyClientPreferences(c)
		ui.Column(c).Fill().Background(c.Theme().Background).Children(func() {
			a.titleStripFrame(c, c.Theme().Background, true)
			a.composerAttachmentIntake(c, c.Root())
			ui.Column(c).Padding(24).FillWidth().Children(func() {
				a.renderAssistantMarkdown(c, msg, msg.Text, false)
				a.copyMessageAction(c, msg, 16)
			})
			card := ui.Box(c).Margin(24).FillWidth().Height(84).Label("草稿区").Background(c.Theme().Surface)
			a.shelfComposerTarget(c, card)
			ui.Box(c).Label("对话空白").FillWidth().Height(48)
		})
	}, 920, 360)
	x, y := shelfTestCenter(t, v, "暂存消息")
	v.Press(x, y)
	v.Move(x+8, y)
	v.Move(400, 75)
	v.Move(410, 80)
	v.Frame()
	shelfTestImage(t, v, "quick-targets")
	tx, ty := shelfTestCenter(t, v, "引用到草稿")
	v.Move(tx, ty)
	v.Advance(time.Second)
	v.Move(tx+2, ty)
	v.Release(tx+2, ty)
	v.Frame()
	if !strings.Contains(a.draft, msg.Text) || !strings.Contains(a.draft, a.sessionTitle) || len(s.book.Items) > 0 {
		t.Fatal(a.draft, s.book.Items, s.status)
	}
	v.Advance(time.Second)
	if _, ok := v.Find("引用到草稿"); ok {
		t.Fatal("targets did not go away")
	}
	before := a.draft
	shelfTestDrag(t, v, "暂存消息", "草稿区")
	if strings.Count(a.draft, msg.Text) != 2 || strings.Count(a.draft, a.sessionTitle) != 1 || len(s.book.Items) != 0 {
		t.Fatal(before, a.draft, s.book.Items, s.status)
	}
	shelfTestDrag(t, v, "暂存消息", "Pocket")
	if len(s.book.Items) != 1 || s.book.Items[0].Origin.Message != msg.ID || strings.Count(a.draft, msg.Text) != 2 {
		t.Fatal(a.draft, s.book.Items)
	}
	shelfTestDrag(t, v, "暂存消息", "对话空白")
	if strings.Count(a.draft, msg.Text) != 3 || len(s.book.Items) != 1 || a.composerDrag.Active() {
		t.Fatal("root drop was lost or uploaded twice", a.draft, s.book.Items)
	}
}

func TestShelfViewPromptDropDoesNotSelfApply(t *testing.T) {
	s := shelfDesktopFixture(t)
	if !s.saveEntry(shelf.Item{Kind: shelf.Prompt, Text: "检查 {{内容}} 后列出结论。", Name: "检查"}) {
		t.Fatal(s.status)
	}
	v := ui.NewTester(s.view, shelfWidth, shelfHeight)
	shelfTestDrag(t, v, "检查", "检查")
	if s.app.draft != "" || s.entry != nil || len(s.book.Items) != 1 || s.problem {
		t.Fatal(s.status, s.app.draft)
	}
	path := filepath.Join(s.app.project.Path, "报表 1.txt")
	if err := os.WriteFile(path, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	x, y := shelfTestCenter(t, v, "检查")
	if !v.DropFiles(x, y, path) || !strings.Contains(s.app.draft, "检查") || !strings.Contains(s.app.draft, "报表 1.txt") || strings.Contains(s.app.draft, shelf.Placeholder) || len(s.book.Items) != 1 {
		t.Fatal(s.status, s.app.draft, s.book.Items)
	}
}

func TestShelfViewExplicitPasteSearchAndCompact(t *testing.T) {
	s := shelfDesktopFixture(t)
	v := ui.NewTester(s.view, shelfWidth, shelfHeight)
	v.SetClipboard("https://example.org/test")
	v.Frame()
	if len(s.book.Items) != 0 {
		t.Fatal("passive clipboard collection")
	}
	v.Key(ui.Cmd, ui.KeyV)
	if len(s.book.Items) != 1 || s.book.Items[0].Kind != shelf.Link {
		t.Fatal(s.book.Items, s.status)
	}
	v.Key(ui.Cmd, ui.KeyF)
	v.SetClipboard("查询")
	v.Key(ui.Cmd, ui.KeyV)
	if len(s.book.Items) != 1 || s.search != "查询" {
		t.Fatal(s.book.Items, s.search)
	}
	v.Key(0, ui.KeyEscape)
	if s.search != "" {
		t.Fatal(s.search)
	}
	s.compact = true
	v.SetSize(shelfWidth, shelfBarHeight)
	v.Frame()
	path := filepath.Join(s.app.project.Path, "剪藏.txt")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if !v.DropFiles(70, 24, path) || len(s.book.Items) != 2 {
		t.Fatal(s.status, s.book.Items)
	}
}

func TestShelfViewPictureAndRetentionLimits(t *testing.T) {
	s := shelfDesktopFixture(t)
	page := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Padding(24).Gap(20).Background(ui.Hex("#eef6f1")).TextColor(ui.Hex("#155448")).Children(func() {
			ui.Text(c, "会议室预约").FontSize(26).Bold()
			ui.Row(c).FillWidth().Grow(1).Gap(14).Children(func() {
				for _, label := range []string{"已选时间", "预约信息"} {
					ui.Column(c).Padding(20).Grow(1).Background(ui.Hex("#ffffff")).Radius(12).Gap(12).Children(func() {
						ui.Text(c, label).FontSize(18).Bold()
						for i := 0; i < 3; i++ {
							ui.Box(c).Height(15).FillWidth().Radius(7).Background(ui.Hex("#e0efe9"))
						}
					})
				}
			})
		})
	}, 540, 260)
	var buf bytes.Buffer
	if err := png.Encode(&buf, page.Image()); err != nil {
		t.Fatal(err)
	}
	raw := transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, buf.Bytes())))
	s.take(shelfDrag{external: raw}, shelfIntent{})
	if len(s.book.Items) != 1 || s.book.Items[0].Kind != shelf.Image {
		t.Fatal(s.status)
	}
	v := ui.NewTester(s.view, shelfWidth, shelfHeight)
	s.collect(shelf.Collection{
		{Kind: shelf.Message, Text: "让两个面板在窄屏上自动堆叠。", Origin: shelf.Origin{Conversation: "预约页布局", Role: "user"}},
		{Kind: shelf.Code, Text: "grid-template-columns: 280px 1fr;", Language: "css", Origin: shelf.Origin{Conversation: "响应式样式", Role: "assistant"}},
		{Kind: shelf.Link, Text: "https://example.org/design", Pinned: true},
	}, false)
	s.selection = s.selection[:1]
	item := s.book.Items[3]
	s.toggle(item.ID)
	v.Frame()
	if thumb := s.picture(item, false); thumb == nil {
		t.Fatal("missing image")
	} else if w, h := thumb.Size(); w != 80 || h > 80 {
		t.Fatal(w, h)
	}
	shelfTestImage(t, v, "images")
	shelfClick(t, v, "已选 2")
	shelfTestImage(t, v, "order")
	shelfClick(t, v, "预览 image.png")
	shelfTestImage(t, v, "preview")
	if s.pictures.preview.bitmap == nil {
		t.Fatal("missing preview")
	}
	if data, err := s.app.shelfData(s.selected()); err != nil {
		t.Fatal(err)
	} else if text, err := data.Read(transfer.Text); err != nil || !bytes.Contains(text, []byte("image.png")) || bytes.Contains(text, []byte(s.app.stateDir)) {
		t.Fatal(err, string(text))
	}
	for i := 0; i < 55; i++ {
		s.pictures.remember(shelfPicture{id: fmt.Sprint(i)}, false)
	}
	if len(s.pictures.rows) > 24 {
		t.Fatal("unbounded cache")
	}
	s.releaseViews()
	if len(s.pictures.rows) > 0 || s.pictures.preview.bitmap != nil {
		t.Fatal("pictures retained after closing")
	}
}

func TestShelfJumpFindsEarlierOrStopsOnSwitch(t *testing.T) {
	s := shelfDesktopFixture(t)
	a := s.app
	a.transcript.set([]transcriptMessage{{ID: "later", Text: "新对话", Role: "user", Kind: "text"}})
	a.historyBacklog = []dsh.Message{{ID: "older", Text: "原消息", Role: "user"}}
	origin := a.shelfOrigin()
	origin.Role, origin.Message = "user", "older"
	s.locate(origin)
	v := ui.NewTester(func(c *ui.Context) { a.shelfHistoryFrame(c) }, 760, 480)
	v.Frame()
	if s.jump == nil || s.jump.until.IsZero() || len(a.historyBacklog) != 0 {
		t.Fatal("did not locate the source", s.jump)
	}
	v.Advance(2 * time.Second)
	if s.jump != nil {
		t.Fatal("highlight did not expire")
	}
	a.historyBacklog = []dsh.Message{{ID: "unrelated", Role: "user", Text: "其他"}}
	s.locate(origin)
	a.selectRevision++
	v.Frame()
	if s.jump != nil || len(a.historyBacklog) != 1 {
		t.Fatal("jump consumed wrong conversation")
	}
}
