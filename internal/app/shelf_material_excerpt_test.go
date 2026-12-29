package app

import (
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func TestShelfNoteExcerptMarkdown(t *testing.T) {
	var p shelfNoteExcerpt
	for _, tc := range []struct{ raw, want string }{
		{"*111*", "111"},
		{"#123#", "#123#"},
		{"# 标题\n\n- **核对** [手册](https://example.org/private)\n- 第二项", "标题 核对 手册 第二项"},
		{"使用 `*原样*`", "使用 *原样*"},
		{"```txt\n**示例**\n```", "**示例**"},
	} {
		if got := p.preview(tc.raw); got != tc.want {
			t.Errorf("%q rendered as %q, want %q", tc.raw, got, tc.want)
		}
	}
	raw := strings.Repeat("中", 1<<16)
	if got := p.preview(raw); got != strings.Repeat("中", 80)+"…" || !utf8.ValidString(p.source) || len(p.source) > 1024 {
		t.Fatalf("unbounded or invalid excerpt (%d bytes): %q", len(p.source), got)
	}
	if allocs := testing.AllocsPerRun(10, func() { p.preview(raw) }); allocs != 0 {
		t.Fatalf("unchanged visible note allocated %.1f times per frame", allocs)
	}
}

func TestShelfMaterialNoteSummaryAndAttachments(t *testing.T) {
	s := &shelfController{app: &desktop{}}
	s.app.settings.locale = "zh-CN"
	root := t.TempDir()
	note := shelf.Item{ID: "note", Kind: shelf.Text, Text: "*111*"}.WithSources(shelf.Collection{
		{ID: "file", Kind: shelf.File, Path: filepath.Join(root, "说明.pdf")},
		{ID: "image", Kind: shelf.Image, Path: filepath.Join(root, "示意图.png")},
	})
	s.book.Items = shelf.Collection{
		note,
		{ID: "code", Kind: shelf.Code, Text: "*代码*"},
		{ID: "job", Kind: shelf.Text, Text: "*日志*", Origin: shelf.Origin{Job: "task", Session: "s", Project: root, Role: "tool"}},
		{ID: "tool", Kind: shelf.Text, Text: "*工具输出*", Origin: shelf.Origin{Role: "tool"}},
	}
	v := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			for _, item := range s.book.Items {
				s.itemRow(c.Key(item.ID), item)
			}
		})
	}, 320, shelfMinHeight)
	button, ok := v.AccessByRole(ui.RoleCheckBox, "选择 111")
	if !ok || !strings.Contains(button.Description, "2 个附件") || v.HasText("*111*") || s.book.Items[0] != note {
		t.Fatalf("bad note preview or changed source: %+v, %v", button, v.Texts())
	}
	for _, label := range []string{"*代码*", "*日志*", "*工具输出*", "2"} {
		if r, ok := v.Find(label); !ok || r.W <= 0 || r.X+r.W > 320 {
			t.Fatalf("missing or clipped %q: %+v, %v", label, r, v.Texts())
		}
	}
	s.book.Items[0].Name = "阅读笔记"
	s.book.Items[0].Text = "**更新** 摘要"
	s.app.settings.locale = "en"
	v.SetSize(shelfWidth, shelfMinHeight)
	v.Frame()
	button, ok = v.AccessByRole(ui.RoleCheckBox, "Select 阅读笔记")
	if !ok || !strings.Contains(button.Description, "2 attachments") || !v.HasText("更新 摘要") || v.HasText("**更新**") {
		t.Fatalf("stale named note or attachment count: %+v, %v", button, v.Texts())
	}
}
