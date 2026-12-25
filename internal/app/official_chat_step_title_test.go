package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func stepTitleFor(t *testing.T, locale string, messages []transcriptMessage, closed, detail bool) (string, string) {
	t.Helper()
	var title, icon string
	view := ui.NewTester(func(c *ui.Context) {
		title, icon = chatStepTitle(c, messages, closed, detail)
	}, 640, 200)
	view.SetLocale(locale)
	view.Frame()
	return title, icon
}

func stepToolMessage(id, name, status, args string) transcriptMessage {
	return transcriptMessage{ID: id, Role: "tool", Kind: "tool", Tool: &toolRecord{
		CallID: id, Name: name, Status: status, Args: []byte(args),
	}}
}

func TestChatStepTitleRanksAndJoinsCompletedActivities(t *testing.T) {
	contextOnly := []transcriptMessage{{ID: "c1", Role: "event", Kind: "context", Context: &contextMessageRecord{Kind: "agent-instructions"}}}
	if title, icon := stepTitleFor(t, "zh-CN", contextOnly, true, true); title != "已注入上下文" || icon != "context-injection-outline-regular" {
		t.Fatalf("context-only title = %q, icon %q", title, icon)
	}
	two := []transcriptMessage{
		stepToolMessage("r1", "read", "done", `{"file_path":"a.go"}`),
		stepToolMessage("r2", "read", "done", `{"file_path":"b.go"}`),
		stepToolMessage("w1", "write", "done", `{"file_path":"b.go"}`),
	}
	if title, icon := stepTitleFor(t, "zh-CN", two, true, true); title != "已读取文件并写入文件" || icon != "browse-outline-regular" {
		t.Fatalf("two-category title = %q, icon %q", title, icon)
	}
	if title, _ := stepTitleFor(t, "en", two, true, true); title != "Read files and wrote files" {
		t.Fatalf("English two-category title = %q", title)
	}
	three := append(two,
		stepToolMessage("s1", "grep", "done", `{"pattern":"needle"}`),
		stepToolMessage("c1", "pwsh", "done", `{"command":"go test"}`),
	)
	if title, _ := stepTitleFor(t, "zh-CN", three, true, true); title != "已读取文件，已写入文件，已搜索代码等" {
		t.Fatalf("four-category title = %q", title)
	}
	// A group with a real tool and context does not claim pure context.
	mixed := append(two[:1], contextOnly...)
	if title, _ := stepTitleFor(t, "zh-CN", mixed, true, true); title != "已读取文件" {
		t.Fatalf("mixed title = %q", title)
	}
}

func TestChatStepTitleUsesLatestRunningToolAndDetail(t *testing.T) {
	msg := []transcriptMessage{
		stepToolMessage("r1", "read", "running", `{"file_path":"internal/app/richview.go"}`),
		stepToolMessage("p1", "pwsh", "preparing", `{"command":"go test ./internal/app"}`),
	}
	if title, _ := stepTitleFor(t, "zh-CN", msg, false, true); title != "准备运行命令 · go test ./internal/app" {
		t.Fatalf("preparing title = %q", title)
	}
	if title, _ := stepTitleFor(t, "zh-CN", msg, false, false); title != "准备运行命令" {
		t.Fatalf("title without detail = %q", title)
	}
	reasoning := []transcriptMessage{{ID: "r", Role: "assistant", Kind: "reasoning", Text: "检查上下文来源\n更多细节", Live: true}}
	if title, icon := stepTitleFor(t, "zh-CN", reasoning, false, true); title != "正在分析请求 · 检查上下文来源" || icon != "think-outline-regular" {
		t.Fatalf("live reasoning title = %q, icon %q", title, icon)
	}
	if title, icon := stepTitleFor(t, "zh-CN", reasoning, true, true); title != "已完成分析" || icon != "think-outline-regular" {
		t.Fatalf("settled reasoning title = %q, icon %q", title, icon)
	}
}
