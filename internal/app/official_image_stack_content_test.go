package app

import (
	"image"
	"image/color"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func stackContentImage(id, messageID, name string) transcriptMessage {
	return transcriptMessage{ID: id, MessageID: messageID, Role: "assistant", Kind: "text",
		Attachments: []attachmentRecord{{Type: "image", Name: name, Path: name, MediaType: "image/png"}}}
}

func TestAssistantStackContentKeepsOrderInputAndTurnTail(t *testing.T) {
	first := stackContentImage("41", "answer-41", "first.png")
	// Spare capacity catches an append that mutates the original backing array.
	first.Attachments = append(first.Attachments, attachmentRecord{Name: "unused-capacity"})[:1]
	messages := []transcriptMessage{first, stackContentImage("41:1", "answer-41", "second.png"), stackContentImage("41:2", "answer-41", "third.png")}
	original := append([]transcriptMessage(nil), messages...)
	for i := range original {
		original[i].Attachments = append([]attachmentRecord(nil), original[i].Attachments...)
	}
	rows := assistantStackContent(messages)
	if len(rows) != 1 || rows[0].key != "41" || rows[0].message.ID != "41:2" {
		t.Fatalf("view group must keep the first key and final message identity: %+v", rows)
	}
	var names []string
	for _, attachment := range rows[0].message.Attachments {
		names = append(names, attachment.Name)
	}
	if !reflect.DeepEqual(names, []string{"first.png", "second.png", "third.png"}) {
		t.Fatalf("attachment order changed: %v", names)
	}
	if !reflect.DeepEqual(messages, original) || messages[0].Attachments[:cap(messages[0].Attachments)][1].Name != "unused-capacity" {
		t.Fatal("view grouping changed the transcript or an attachment backing array")
	}
	rows[0].message.Attachments[0].Name = "view-only change"
	if messages[0].Attachments[0].Name != "first.png" {
		t.Fatal("merged attachments still alias the input")
	}
	a := &desktop{}
	a.transcript.rows = messages
	if _, tail := a.turnTailTurn(rows[0].message); !tail {
		t.Fatal("merging the last reply lost the original final-row turn tail")
	}
}

func TestAssistantStackContentRespectsMessageAndContentBoundaries(t *testing.T) {
	cases := []struct {
		name   string
		change func(*transcriptMessage)
	}{
		{"another message", func(m *transcriptMessage) { m.MessageID = "another" }},
		{"another event", func(m *transcriptMessage) { m.ID = "42:1" }},
		{"unknown message", func(m *transcriptMessage) { m.MessageID = "" }},
		{"unknown event", func(m *transcriptMessage) { m.ID = "live:1" }},
		{"live image", func(m *transcriptMessage) { m.Live = true }},
		{"user image", func(m *transcriptMessage) { m.Role = "user" }},
		{"reasoning", func(m *transcriptMessage) { m.Kind = "reasoning" }},
		{"caption", func(m *transcriptMessage) { m.Text = "caption" }},
		{"whitespace text", func(m *transcriptMessage) { m.Text = " " }},
		{"tool", func(m *transcriptMessage) { m.Tool = &toolRecord{} }},
		{"file", func(m *transcriptMessage) {
			m.Attachments = []attachmentRecord{{Name: "notes.txt", MediaType: "text/plain"}}
		}},
		{"mixed attachments", func(m *transcriptMessage) {
			m.Attachments = append(m.Attachments, attachmentRecord{Name: "notes.txt", MediaType: "text/plain"})
		}},
		{"empty", func(m *transcriptMessage) { m.Attachments = nil }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			middle := stackContentImage("41:1", "answer-41", "middle.png")
			tc.change(&middle)
			messages := []transcriptMessage{stackContentImage("41", "answer-41", "first.png"), middle, stackContentImage("41:2", "answer-41", "last.png")}
			rows := assistantStackContent(messages)
			if len(rows) != 3 {
				t.Fatalf("group crossed %s: %+v", tc.name, rows)
			}
			for i, row := range rows {
				if row.key != messages[i].ID || !reflect.DeepEqual(row.message, messages[i]) {
					t.Fatalf("boundary row %d changed: %+v", i, row)
				}
			}
		})
	}
}

func TestAssistantStackMarkdownJoinsOnlyCompleteAdjacentImageParagraphs(t *testing.T) {
	cases := []struct {
		name, source, want string
	}{
		{"two paragraphs", "![first](a.png)\n\n![second](b.png)", "![first](a.png)\n![second](b.png)"},
		{"three with whitespace", "![first](a.png)\n \t\n\n![second](b.png)\n\n![third](c.png)\n", "![first](a.png)\n![second](b.png)\n![third](c.png)\n"},
		{"CRLF", "![first](a.png)\r\n\r\n![second](b.png)\r\n", "![first](a.png)\r\n![second](b.png)\r\n"},
		{"body separates", "![first](a.png)\n\ncaption\n\n![second](b.png)", "![first](a.png)\n\ncaption\n\n![second](b.png)"},
		{"mixed paragraph", "![first](a.png) caption\n\n![second](b.png)", "![first](a.png) caption\n\n![second](b.png)"},
		{"fence", "```markdown\n![first](a.png)\n\n![second](b.png)\n```", "```markdown\n![first](a.png)\n\n![second](b.png)\n```"},
		{"indented code", "    ![first](a.png)\n\n    ![second](b.png)", "    ![first](a.png)\n\n    ![second](b.png)"},
		{"quote", "> ![first](a.png)\n>\n> ![second](b.png)", "> ![first](a.png)\n>\n> ![second](b.png)"},
		{"remote fallback", "![first](a.png)\n\n![second](https://example.com/b.png)", "![first](a.png)\n\n![second](https://example.com/b.png)"},
		{"incomplete destination", "![first](a.png)\n\n![second](b.png", "![first](a.png)\n\n![second](b.png"},
		{"unresolved reference", "![first](a.png)\n\n![second][missing]", "![first](a.png)\n\n![second][missing]"},
		{"definition barrier", "![first](a.png)\n\n[link]: target.md\n\n![second](b.png)", "![first](a.png)\n\n[link]: target.md\n\n![second](b.png)"},
		{"HTML barrier", "![first](a.png)\n\n<!-- keep -->\n\n![second](b.png)", "![first](a.png)\n\n<!-- keep -->\n\n![second](b.png)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := assistantStackMarkdown(tc.source); got != tc.want {
				t.Fatalf("rendering text = %q; want %q", got, tc.want)
			}
		})
	}
}

func TestAssistantStackMarkdownRetainsReferenceAndFootnoteContext(t *testing.T) {
	source := "See [notes][note] and [^proof].\n\n![first][one]\n\n![second][two]\n\n[note]: notes.md\n[one]: first.png\n[two]: second.png\n\n[^proof]: untouched footnote\n"
	want := strings.Replace(source, "![first][one]\n\n![second][two]", "![first][one]\n![second][two]", 1)
	got := assistantStackMarkdown(source)
	if got != want {
		t.Fatalf("reference/footnote context changed: %q", got)
	}
	document := parser.Parse(got)
	if _, exists := document.Footnote("proof"); !exists {
		t.Fatal("footnote definition disappeared")
	}
	var destinations []string
	for i := range document.Children(0) {
		if images, ok := assistantStackParagraphImages(document, i); ok {
			for _, image := range images {
				destinations = append(destinations, image.inline.Dest)
			}
		}
	}
	if !reflect.DeepEqual(destinations, []string{"first.png", "second.png"}) {
		t.Fatalf("image references no longer resolve in the whole document: %v", destinations)
	}
}

func TestAssistantStackImagePathKeepsLocalPathsAndRejectsRemoteSources(t *testing.T) {
	project := t.TempDir()
	absolute := filepath.Join(project, "absolute image.png")
	fileURL := (&url.URL{Scheme: "file", Path: filepath.ToSlash(absolute)}).String()
	cases := []struct {
		name, destination, want string
		local                   bool
	}{
		{"relative spaces", "images/a picture.png", filepath.Join(project, "images", "a picture.png"), true},
		{"URL escaped spaces", "images/a%20picture.png", filepath.Join(project, "images", "a picture.png"), true},
		{"absolute", absolute, absolute, true},
		{"file URL", fileURL, absolute, true},
		{"opaque relative file", "file:images/a%20picture.png", filepath.Join(project, "images", "a picture.png"), true},
		{"https", "https://example.com/a.png", "", false},
		{"http", "http://example.com/a.png", "", false},
		{"data", "data:image/png;base64,aaaa", "", false},
		{"other scheme", "blob:some-image", "", false},
		{"empty", "", "", false},
		{"NUL", "a\x00.png", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, local := assistantStackImagePath(project, tc.destination)
			if got != tc.want || local != tc.local {
				t.Fatalf("resolved %q = %q, %v; want %q, %v", tc.destination, got, local, tc.want, tc.local)
			}
		})
	}
}

func TestAssistantStackMarkdownBlockDeclinesMixedRemoteAndPendingImages(t *testing.T) {
	cases := []struct {
		name, source string
		streaming    bool
	}{
		{"single", "![first](a.png)", false},
		{"body", "![first](a.png) caption ![second](b.png)", false},
		{"remote", "![first](a.png) ![second](https://example.com/b.png)", false},
		{"data", "![first](a.png) ![second](data:image/png;base64,aaaa)", false},
		{"pending", "![first](a.png) ![second](b.png", true},
		{"code", "```markdown\n![first](a.png) ![second](b.png)\n```", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			document := parser.New(parser.Default)
			document.SetStreaming(tc.streaming)
			document.Set(tc.source)
			a := &desktop{}
			a.project.Path = t.TempDir()
			handled := false
			ui.NewTester(func(c *ui.Context) { handled = a.assistantImageStackBlock(c, document, 1) }, 600, 350)
			if handled {
				t.Fatal("the stack renderer consumed content meant for Markdown fallback")
			}
		})
	}
}

func TestAssistantStackMarkdownBlockPaintsNativeImages(t *testing.T) {
	a := &desktop{images: map[string]ui.ImageSource{}}
	a.project.Path = t.TempDir()
	for _, name := range []string{"first image.png", "second image.png"} {
		picture := image.NewRGBA(image.Rect(0, 0, 160, 100))
		for y := 0; y < 100; y++ {
			for x := 0; x < 160; x++ {
				picture.SetRGBA(x, y, color.RGBA{R: 29, G: 193, B: 77, A: 255})
			}
		}
		a.images[filepath.Join(a.project.Path, name)] = ui.NewBitmap(picture)
	}
	source := "![first](first%20image.png)\n\n![second](second%20image.png)"
	handled := false
	opts := *a.markdownStyle()
	opts.Block = func(c *ui.Context, d *parser.Document, i int) bool {
		ok := a.assistantImageStackBlock(c, d, i)
		handled = handled || ok
		return ok
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(ui.LightTheme())
		markdown.View(c, assistantStackMarkdown(source), &opts)
	}, 640, 400)
	if !handled {
		t.Fatal("adjacent local image paragraphs never reached the native gallery")
	}
	pixels := view.Image()
	painted := 0
	for y := 0; y < pixels.Bounds().Dy(); y++ {
		for x := 0; x < pixels.Bounds().Dx(); x++ {
			pixel := pixels.RGBAAt(x, y)
			if pixel.R == 29 && pixel.G == 193 && pixel.B == 77 && pixel.A == 255 {
				painted++
			}
		}
	}
	if painted < 100 {
		t.Fatalf("native gallery painted only %d source-image pixels", painted)
	}
}

func TestAssistantStackChatFlowGroupsChatButPreservesTrajectory(t *testing.T) {
	messages := []transcriptMessage{
		stackContentImage("81", "answer-81", "first.png"),
		stackContentImage("81:1", "answer-81", "second.png"),
		stackContentImage("81:2", "answer-81", "third.png"),
	}
	a := &desktop{}
	a.transcript.rows = messages
	chat := chatFlow(a.transcript.rows, false)
	if len(chat) != 1 || len(chat[0].messages) != 1 {
		t.Fatalf("chat entry did not group the assistant image run: %+v", chat)
	}
	group := chat[0]
	if group.key != "81" || group.messages[0].ID != "81:2" || !group.response || group.process {
		t.Fatalf("grouped chat lost its stable key, closing identity or reply kind: %+v", group)
	}
	var names []string
	for _, attachment := range group.messages[0].Attachments {
		names = append(names, attachment.Name)
	}
	if !reflect.DeepEqual(names, []string{"first.png", "second.png", "third.png"}) {
		t.Fatalf("chat entry reordered the images: %v", names)
	}
	if _, tail := a.turnTailTurn(group.messages[0]); !tail {
		t.Fatal("actual grouped chat entry lost the closing message's turn tail")
	}
	trajectory := chatFlow(a.transcript.rows, true)
	if len(trajectory) != len(messages) {
		t.Fatalf("trajectory merged recorded content rows: %+v", trajectory)
	}
	for i, row := range trajectory {
		if row.key != messages[i].ID || len(row.messages) != 1 || !reflect.DeepEqual(row.messages[0], messages[i]) {
			t.Fatalf("trajectory row %d changed its original identity or content: %+v", i, row)
		}
	}
}

func TestAssistantStackRepeatedFilesKeepSeparateDeckState(t *testing.T) {
	a := &desktop{images: map[string]ui.ImageSource{}}
	a.project.Path = t.TempDir()
	var images []attachmentRecord
	for _, name := range []string{"first.png", "second.png", "third.png"} {
		path := filepath.Join(a.project.Path, name)
		a.images[path] = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 320, 160)))
		images = append(images, attachmentRecord{Path: path, Name: name, Type: "image", MediaType: "image/png"})
	}
	attachments := append([]attachmentRecord{}, images[:2]...)
	attachments = append(attachments, attachmentRecord{Path: filepath.Join(a.project.Path, "notes.txt"), Name: "notes.txt", MediaType: "text/plain"})
	attachments = append(attachments, images...)
	view := ui.NewTester(func(c *ui.Context) { a.attachmentsView(c, attachments, ui.Start) }, 900, 800)
	view.SetLocale("zh-CN")
	if err := view.Click("展开 2 张"); err != nil {
		t.Fatal(err)
	}
	view.Advance(400 * time.Millisecond)
	if !view.HasText("收起 2 张") || !view.HasText("展开 3 张") {
		t.Fatalf("repeated files shared deck state across a file boundary: %v", view.Texts())
	}
	if err := view.Click("展开 3 张"); err != nil {
		t.Fatal(err)
	}
	view.Advance(400 * time.Millisecond)
	if err := view.Click("收起 2 张"); err != nil {
		t.Fatal(err)
	}
	view.Advance(400 * time.Millisecond)
	if !view.HasText("展开 2 张") || !view.HasText("收起 3 张") {
		t.Fatalf("collapsing one deck changed the other: %v", view.Texts())
	}
}

func TestAssistantStackAssistantNodeExpandsMarkdownAndOpensOriginal(t *testing.T) {
	a := &desktop{images: map[string]ui.ImageSource{}}
	a.project.Path = t.TempDir()
	for _, name := range []string{"front view.png", "side view.png"} {
		picture := image.NewRGBA(image.Rect(0, 0, 320, 160))
		for y := 0; y < 160; y++ {
			for x := 0; x < 320; x++ {
				picture.SetRGBA(x, y, color.RGBA{R: 47, G: 119, B: 211, A: 255})
			}
		}
		a.images[filepath.Join(a.project.Path, name)] = ui.NewBitmap(picture)
	}
	const source = "图片如下。\n\n![正面](front%20view.png)\n\n![侧面](side%20view.png)\n\n保留图片之后的正文。"
	message := transcriptMessage{ID: "91", MessageID: "answer-91", Role: "assistant", Kind: "text", Text: source}
	a.transcript.rows = []transcriptMessage{message}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(ui.LightTheme())
		a.assistantNodeView(c, a.transcript.rows[0], false)
	}, 900, 700)
	view.SetLocale("zh-CN")
	if !view.HasText("展开 2 张") || !view.HasText("图片如下。") || !view.HasText("保留图片之后的正文。") {
		t.Fatalf("actual assistant entry did not render its Markdown group and surrounding text: %v", view.Texts())
	}
	if err := view.Click("展开 2 张"); err != nil {
		t.Fatal(err)
	}
	view.Advance(400 * time.Millisecond)
	if !view.HasText("收起 2 张") {
		t.Fatalf("assistant Markdown image deck did not expand: %v", view.Texts())
	}
	if err := view.Click("查看图片 · 正面"); err != nil {
		t.Fatal(err)
	}
	if !view.HasText("320x160px") || !view.HasText("原始尺寸") {
		t.Fatalf("expanded Markdown image did not open the decoded original: %v", view.Texts())
	}
	if err := view.Click("原始尺寸"); err != nil {
		t.Fatal(err)
	}
	if !view.HasText("适应窗口") {
		t.Fatal("original-size action did not reach the shared image viewer")
	}
	if err := view.Click("关闭图片预览"); err != nil {
		t.Fatal(err)
	}
	if view.HasText("适应窗口") || !view.HasText("收起 2 张") {
		t.Fatalf("closing the original did not return to the expanded deck: %v", view.Texts())
	}
	if err := view.Click("收起 2 张"); err != nil {
		t.Fatal(err)
	}
	view.Advance(300 * time.Millisecond)
	if !view.HasText("展开 2 张") {
		t.Fatal("the assistant Markdown deck could not collapse again")
	}
	if message.Text != source || a.transcript.rows[0].Text != source {
		t.Fatal("rendering or interacting changed the original assistant Markdown")
	}
}
