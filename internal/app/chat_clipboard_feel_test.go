package app

import (
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// All clipboard reads and writes below belong to ui.Tester.
func chatClipboardView(t *testing.T, m transcriptMessage, code bool) *ui.Tester {
	t.Helper()
	a := shelfSourceDesktop(t)
	return shelfSourceView("zh-CN", func(c *ui.Context) {
		if code {
			options := a.markdownStyle()
			options.CodeBlock = func(c *ui.Context, block *markdown.CodeBlockView) {
				a.messageCodeBlock(c, block, m)
			}
			markdown.View(c, m.Text, options)
			return
		}
		ui.Row(c).Children(func() { a.copyMessageAction(c, m, 16) })
	})
}

func TestChatClipboardVisibleReply(t *testing.T) {
	const prose = "**公开说明**\n\n"
	const hidden = "```ACTION-CARD\n{\"action\":\"hidden-payload\"}\n```\n"
	const example = "````markdown\n```action-card\n示例围栏\n```\n````\n\n"
	const tail = "```go\nprintln(42)\n```"
	m := transcriptMessage{ID: "12:3", Role: "assistant", Kind: "text", Text: tail, replyCopy: prose + hidden + example + tail}
	v := chatClipboardView(t, m, false)
	if err := v.Click("复制"); err != nil {
		t.Fatal(err)
	}
	if got, want := v.Clipboard(), prose+example+tail; got != want {
		t.Fatalf("copied %q, want visible Markdown %q", got, want)
	}
}

func TestChatClipboardEmptyMessageKeepsPreviousText(t *testing.T) {
	for _, m := range []transcriptMessage{
		{ID: "empty", Role: "user", Kind: "text"},
		{ID: "hidden", Role: "assistant", Kind: "text", Text: "~~~action-card\nprivate\n~~~"},
	} {
		t.Run(m.ID, func(t *testing.T) {
			v := chatClipboardView(t, m, false)
			v.SetClipboard("保留原内容")
			if button, ok := v.AccessByRole(ui.RoleButton, "复制"); ok && !button.Disabled {
				if err := v.Click("复制"); err != nil {
					t.Fatal(err)
				}
			}
			if v.Clipboard() != "保留原内容" || v.HasText("已复制") {
				t.Fatal("empty message overwrote the clipboard or claimed success")
			}
		})
	}
}

func TestChatClipboardFailureAndRetry(t *testing.T) {
	const retry = "复制失败，点击重试"
	const body = "println(42)\n"
	for _, tc := range []struct {
		name, label, text, want string
		code                    bool
	}{
		{"message", "复制", "**保留格式**", "**保留格式**", false},
		{"code", "复制代码", "```go\n" + body + "```", body, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := chatClipboardView(t, transcriptMessage{ID: "reply", Role: "assistant", Kind: "text", Text: tc.text}, tc.code)
			v.SetClipboard("旧内容")
			v.FailClipboard(errors.New("busy"))
			if err := v.Click(tc.label); err != nil {
				t.Fatal(err)
			}
			if v.Clipboard() != "旧内容" || v.HasText("已复制") {
				t.Fatal("failed write replaced the clipboard or claimed success")
			}
			if button, ok := v.AccessByRole(ui.RoleButton, retry); !ok || button.Disabled {
				t.Fatalf("missing accessible retry action: %v", v.Texts())
			}
			v.FailClipboard(nil)
			if err := v.Click(retry); err != nil {
				t.Fatal(err)
			}
			if v.Clipboard() != tc.want || !v.HasText("已复制") || v.HasText(retry) {
				t.Fatalf("retry copied %q, labels %v", v.Clipboard(), v.Texts())
			}
		})
	}
}
