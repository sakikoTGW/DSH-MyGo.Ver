package app

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func contextFormTester(t *testing.T, source any, content []map[string]any) *ui.Tester {
	t.Helper()
	sourceRaw, err := json.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	contentRaw, err := json.Marshal(content)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"message": map[string]any{
		"source": json.RawMessage(sourceRaw), "content": json.RawMessage(contentRaw),
	}})
	if err != nil {
		t.Fatal(err)
	}
	a := readingDesktop(t, chatFixtureEvents(t, [2]string{"developer/message", string(data)}))
	return readingView(a, 900, 700)
}

func contextFormText(parts ...string) []map[string]any {
	content := make([]map[string]any, 0, len(parts))
	for _, part := range parts {
		content = append(content, map[string]any{"type": "text", "text": part})
	}
	return content
}

func TestChatContextFormBodies(t *testing.T) {
	t.Run("instructions", func(t *testing.T) {
		source := map[string]any{
			"kind": "agent-instructions", "form": "instructions", "baseline": false,
			"changes": []map[string]any{
				{"action": "set", "path": "AGENTS.md"},
				{"action": "replace", "path": "app/AGENTS.md", "digest": "sha256:abc123"},
				{"action": "remove", "path": "old/AGENTS.md"},
				{"action": "set", "path": "AGENTS.md"},
			},
		}
		v := contextFormTester(t, source, contextFormText("工作区规则正文"))
		if err := v.Click("上下文注入"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		for _, want := range []string{"AGENTS.md", "app/AGENTS.md", "old/AGENTS.md", "已新增", "已更新", "已移除", "工作区规则正文"} {
			if !v.HasText(want) {
				t.Fatalf("instructions body lacks %q: %q", want, v.Texts())
			}
		}
		if v.HasText("changes") || v.HasText("baseline") {
			t.Fatalf("recognized instructions leaked source fields: %q", v.Texts())
		}
		if v.HasText("sha256:abc123") {
			t.Fatalf("digest tooltip started visible: %q", v.Texts())
		}
		rect, ok := v.Find("app/AGENTS.md")
		if !ok {
			t.Fatal("missing instruction file row")
		}
		v.Move(rect.X+rect.W/2, rect.Y+rect.H/2)
		v.Advance(time.Minute)
		v.Frame()
		if !v.HasText("sha256:abc123") {
			t.Fatalf("digest tooltip did not appear: %q", v.Texts())
		}
		readingShot(t, v, "context-form-instructions")
	})

	t.Run("instructions baseline", func(t *testing.T) {
		source := map[string]any{
			"kind": "agent-instructions", "form": "instructions", "baseline": true,
			"changes": []map[string]any{{"action": "set", "path": "AGENTS.md"}},
		}
		v := contextFormTester(t, source, contextFormText("基线规则"))
		if err := v.Click("上下文注入"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if !v.HasText("已载入") {
			t.Fatalf("baseline instructions lack loaded label: %q", v.Texts())
		}
	})

	t.Run("catalog", func(t *testing.T) {
		entries := make([]map[string]any, 0, 202)
		for i := 1; i <= 202; i++ {
			entries = append(entries, map[string]any{
				"name": fmt.Sprintf("skill-%03d", i), "description": fmt.Sprintf("第 %d 个技能", i),
			})
		}
		source := map[string]any{"kind": "skill-catalog", "form": "catalog", "update": true, "entries": entries}
		v := contextFormTester(t, source, contextFormText("目录原始正文"))
		if err := v.Click("上下文注入"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		for _, want := range []string{"替换目录", "skill-001", "第 1 个技能", "skill-200", "…还有 2 条"} {
			if !v.HasText(want) {
				t.Fatalf("catalog body lacks %q", want)
			}
		}
		if v.HasText("skill-201") || v.HasText("目录原始正文") {
			t.Fatalf("catalog body exceeded its bound or leaked text: %q", v.Texts())
		}
		readingShot(t, v, "context-form-catalog")
	})

	t.Run("snapshot", func(t *testing.T) {
		source := map[string]any{"kind": "runtime-snapshot", "form": "snapshot", "sections": []map[string]any{
			{"name": "工具", "text": "当前工具列表"},
			{"name": "工作区", "text": "/tmp/project"},
		}}
		v := contextFormTester(t, source, contextFormText("不应显示的快照正文"))
		if err := v.Click("上下文注入"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		for _, want := range []string{"取代先前的快照", "工具", "当前工具列表", "工作区", "/tmp/project"} {
			if !v.HasText(want) {
				t.Fatalf("snapshot body lacks %q", want)
			}
		}
		if v.HasText("不应显示的快照正文") {
			t.Fatalf("snapshot body printed the model-facing prose: %q", v.Texts())
		}
		readingShot(t, v, "context-form-snapshot")
	})

	t.Run("notice", func(t *testing.T) {
		source := map[string]any{"kind": "notifier", "form": "notice", "summary": "新通知"}
		v := contextFormTester(t, source, []map[string]any{
			{"type": "text", "text": "通"}, {"type": "text", "text": "知正文"},
		})
		if v.HasText("通知正文") {
			t.Fatalf("collapsed notice leaked its body: %q", v.Texts())
		}
		if err := v.Click("上下文注入"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if !v.HasText("通知正文") || v.HasText("通知正文\n通知正文") {
			t.Fatalf("notice body did not join adjacent text blocks: %q", v.Texts())
		}
		readingShot(t, v, "context-form-notice")
	})

	t.Run("relay", func(t *testing.T) {
		source := map[string]any{"kind": "agent-relay", "form": "relay", "senderSessionId": "session-123"}
		v := contextFormTester(t, source, contextFormText("子智能体消息"))
		if err := v.Click("上下文注入"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if !v.HasText("来自会话 session-123") || !v.HasText("子智能体消息") {
			t.Fatalf("relay body is incomplete: %q", v.Texts())
		}
		readingShot(t, v, "context-form-relay")
	})

	t.Run("recall", func(t *testing.T) {
		source := map[string]any{"kind": "session-reference", "form": "recall", "references": []map[string]any{
			{"label": "上次核对", "retainedMessages": 12, "omittedMessages": 3, "truncated": true},
			{"label": "历史记录", "retainedMessages": 5, "omittedMessages": 0, "truncated": false},
		}}
		v := contextFormTester(t, source, contextFormText("回忆会话正文"))
		if err := v.Click("跨会话召回"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		for _, want := range []string{"上次核对", "保留 12 条 · 省略 3 条", "已截断", "历史记录", "保留 5 条 · 省略 0 条", "回忆会话正文"} {
			if !v.HasText(want) {
				t.Fatalf("recall body lacks %q: %q", want, v.Texts())
			}
		}
		readingShot(t, v, "context-form-recall")
	})

	t.Run("opaque fallback", func(t *testing.T) {
		source := map[string]any{
			"kind": "agent-instructions", "form": "instructions", "baseline": true,
			"changes": []map[string]any{{"action": "unknown", "path": "AGENTS.md"}},
		}
		v := contextFormTester(t, source, contextFormText("回退正文"))
		if err := v.Click("上下文注入"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		for _, want := range []string{"回退正文", "form", "instructions", "baseline", "changes"} {
			if !v.HasText(want) {
				t.Fatalf("opaque fallback lacks %q: %q", want, v.Texts())
			}
		}
		readingShot(t, v, "context-form-opaque")
	})

	t.Run("unknown block", func(t *testing.T) {
		source := map[string]any{"kind": "notifier", "form": "notice", "summary": "混合通知"}
		v := contextFormTester(t, source, []map[string]any{
			{"type": "text", "text": "前"},
			{"type": "future", "payload": 7},
			{"type": "text", "text": "后"},
		})
		if err := v.Click("上下文注入"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		for _, want := range []string{"前", "后", "未知内容块"} {
			if !v.HasText(want) {
				t.Fatalf("unknown block body lacks %q: %q", want, v.Texts())
			}
		}
		if v.HasText(`"payload": 7`) {
			t.Fatalf("unknown JSON block started open: %q", v.Texts())
		}
		if err := v.Click("▸ 未知内容块"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if !v.HasText(`"payload": 7`) || !v.HasText("▾ 未知内容块") {
			t.Fatalf("opened JSON block is incomplete: %q", v.Texts())
		}
		readingShot(t, v, "context-form-unknown-block")
	})

	t.Run("tool changes", func(t *testing.T) {
		source := map[string]any{"kind": "tool-update"}
		v := contextFormTester(t, source, []map[string]any{
			{"type": "tool-addition", "toolName": "web_search"},
			{"type": "tool-addition", "toolName": "read_image"},
			{"type": "tool-removal", "toolName": "bash"},
		})
		if !v.HasText("工具已更新") || !v.HasText("新增 2 个，移除 1 个") {
			t.Fatalf("tool change header is incomplete: %q", v.Texts())
		}
		if err := v.Click("工具已更新"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if !v.HasText("新增：web_search, read_image") || !v.HasText("移除：bash") {
			t.Fatalf("tool change body is incomplete: %q", v.Texts())
		}
		readingShot(t, v, "context-form-tool-changes")
	})

	t.Run("single tool change", func(t *testing.T) {
		source := map[string]any{"kind": "tool-update"}
		v := contextFormTester(t, source, []map[string]any{{"type": "tool-addition", "toolName": "web_search"}})
		if !v.HasText("已添加工具：web_search") || v.HasText("工具已更新") {
			t.Fatalf("single tool change header is wrong: %q", v.Texts())
		}
		if err := v.Click("已添加工具：web_search"); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		if !v.HasText("已添加工具：web_search") || v.HasText("新增：web_search") {
			t.Fatalf("single tool change opened a body: %q", v.Texts())
		}
	})
}
