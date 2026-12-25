package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func chatFixtureEvents(t *testing.T, events ...[2]string) []dsh.Message {
	t.Helper()
	var messages []dsh.Message
	for i, event := range events {
		seq := int64(i + 1)
		messages = append(messages, dsh.Message{ID: fmt.Sprint(seq), Type: event[0], Raw: json.RawMessage(streamEventFrame(t, event[0], seq, 1750000000000+seq*1000, event[1]))})
	}
	return messages
}

func TestChatContextVisibility(t *testing.T) {
	a := readingDesktop(t, chatFixtureEvents(t,
		[2]string{"system/message", `{"message":{"content":[{"type":"text","text":"系统正文"}]}}`},
		[2]string{"system/message", `{"message":{"content":[{"type":"text","text":"系统更新正文"}]}}`},
		[2]string{"command/run", `{"commandId":"p","name":"permission"}`},
		[2]string{"command/run", `{"commandId":"ok","name":"team","args":" on "}`},
		[2]string{"command/run", `{"commandId":"bad","name":"team","args":"off"}`},
		[2]string{"command/done", `{"commandId":"bad","kind":"error","text":"切换失败"}`},
		[2]string{"command/run", `{"commandId":"other","name":"team","args":"list"}`},
		[2]string{"developer/message", `{"message":{"source":{"kind":"notifier","form":"notice","summary":"新通知"},"content":[{"type":"text","text":"通知正文"}]}}`},
		[2]string{"user/message", `{"source":{"kind":"user","name":123},"content":[{"type":"text","text":"<system-reminder>保留原文</system-reminder>"}]}`},
	))
	for _, mode := range []string{"compact", "standard", "detailed", "verbose"} {
		a.settings.drafts = map[string]map[string]any{"ui-chat": {"transcriptView": mode}}
		v := readingView(a, 980, 800)
		if rows := a.chatRows(); len(rows) != 4 || !v.HasText("切换失败") || !v.HasText("保留原文") || !v.HasText("新通知") || !v.HasText("notifier") || v.HasText("系统提示") || v.HasText("通知正文") {
			t.Errorf("%s: %d rows, got %q", mode, len(rows), v.Texts())
		}
	}
	if len(a.transcript.rows) != 8 || a.transcript.rows[0].System.Text != "系统正文" || !a.transcript.rows[1].System.Update || len(chatFlow(a.transcript.rows, true)) != 8 {
		t.Fatal("chat filtering modified the recorded history")
	}
}

func TestChatContextTurnBoundary(t *testing.T) {
	messages := chatFixtureEvents(t,
		[2]string{"turn/start", `{"turn":1}`},
		[2]string{"user/message", `{"source":{"kind":"skill-invocation","name":"导出检查"},"content":[{"type":"text","text":"技能正文"}]}`},
		[2]string{"assistant/message", `{"turn":1,"step":1,"message":{"id":"a1","content":[{"type":"text","text":"核对完成"}]}}`},
		[2]string{"turn/end", `{"turn":1,"reason":{"kind":"stop"}}`},
		[2]string{"user/message", `{"source":{"kind":"skill-invocation","name":"轮外"},"content":[{"type":"text","text":"不公开"}]}`},
	)
	for _, tc := range []struct {
		mode, timing string
		length       int
		group        bool
	}{
		{"compact", "completion", 3, true}, {"standard", "completion", 3, true}, {"detailed", "completion", 3, false},
		{"detailed", "completion", 5, true}, {"detailed", "next-input", 4, false}, {"verbose", "completion", 5, false},
	} {
		a := readingDesktop(t, messages[:tc.length])
		a.settings.drafts = map[string]map[string]any{"ui-chat": {"transcriptView": tc.mode, "collapseTiming": tc.timing}}
		v := readingView(a, 940, 700)
		readingShot(t, v, "context-turn-"+tc.mode+"-"+tc.timing)
		if v.HasText("已注入上下文") != tc.group || v.HasText("导出检查") == tc.group || v.HasText("技能正文") || v.HasText("轮外") != (tc.length == 5) {
			t.Errorf("%+v: wrong grouping %q", tc, v.Texts())
			continue
		}
		if tc.group {
			if err := v.Click("已注入上下文"); err != nil {
				t.Fatal(err)
			}
			v.Frame()
			readingShot(t, v, "context-turn-"+tc.mode+"-"+tc.timing+"-open")
			if !v.HasText("导出检查") || v.HasText("技能正文") {
				t.Fatalf("bad expansion %q", v.Texts())
			}
		}
	}
}

func TestChatContextBodyTruncatesLongText(t *testing.T) {
	a := &desktop{}
	text := strings.Repeat("长", 20_010)
	m := transcriptMessage{ID: "context:9", Context: &contextMessageRecord{Kind: "agent-instructions", Text: text}}
	v := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { a.contextInjectionView(c, m) })
	}, 560, 260)
	v.SetLocale("zh-CN")
	v.Frame()
	if err := v.Click("上下文注入"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !v.HasText("… 已截断，共 20010 字符") {
		t.Fatalf("missing bounded context notice: %q", v.Texts())
	}
}

func TestChatContextLongBodyScroll(t *testing.T) {
	a := &desktop{}
	text := strings.Repeat("内容换行\n", 32) + "末尾可读"
	m := transcriptMessage{ID: "context:42", Context: &contextMessageRecord{Kind: "agent-instructions", Text: text}}
	v := ui.NewTester(func(c *ui.Context) { ui.Column(c).Fill().Children(func() { a.contextInjectionView(c, m) }) }, 560, 260)
	v.SetLocale("zh-CN")
	v.Frame()
	if err := v.Click("上下文注入"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	before, ok := v.Find(text)
	if !ok {
		t.Fatal("missing context body")
	}
	v.Scroll(80, 95, 0, 1900)
	v.Frame()
	after, ok := v.Find(text)
	if !ok || after.Y >= before.Y || after.Y+after.H > 166 || after.Y+after.H < 24 {
		t.Fatalf("last line not reachable: %+v => %+v", before, after)
	}
	readingShot(t, v, "context-scroll")
}
