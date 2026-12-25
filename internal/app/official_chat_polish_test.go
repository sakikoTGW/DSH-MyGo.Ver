package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// One turn with text on both sides of two calls and a two-block final answer.
func readingReport(t *testing.T) []dsh.Message {
	t.Helper()
	var messages []dsh.Message
	start := time.Now().Add(-time.Minute).UnixMilli()
	add := func(kind, data string) {
		seq := int64(len(messages) + 1)
		messages = append(messages, dsh.Message{ID: fmt.Sprint(seq), Type: kind, Raw: json.RawMessage(streamEventFrame(t, kind, seq, start+seq*1000, data))})
	}
	add("user/message", `{"source":{"kind":"user"},"content":[{"type":"text","text":"帮我核对导出记录，告诉我哪一项还没通过。"}]}`)
	add("turn/start", `{"turn":1}`)
	add("assistant/message", `{"turn":1,"step":1,"message":{"id":"a1","role":"assistant","content":[{"type":"text","text":"我先检查导出清单。"}]}}`)
	add("tool/call", `{"turn":1,"step":1,"callId":"read1","name":"read","arguments":"{\"file_path\":\"exports.json\"}"}`)
	add("tool/result", `{"message":{"source":{"kind":"tool","callId":"read1"},"content":[{"type":"text","text":"ok"}]}}`)
	add("assistant/message", `{"turn":1,"step":2,"message":{"id":"a2","role":"assistant","content":[{"type":"text","text":"清单里有三项，我再核对一次尺寸。"}]}}`)
	add("tool/call", `{"turn":1,"step":2,"callId":"read2","name":"read","arguments":"{\"file_path\":\"report.txt\"}"}`)
	add("tool/result", `{"message":{"source":{"kind":"tool","callId":"read2"},"content":[{"type":"text","text":"ok"}]}}`)
	add("assistant/message", `{"turn":1,"step":3,"message":{"id":"a3","role":"assistant","content":[{"type":"text","text":"**封面尺寸还没通过。** 其余两项已通过。"},{"type":"text","text":"| 文件 | 结果 |\n| --- | --- |\n| 封面 | 尺寸不符 |\n| 海报 | 通过 |\n| 预览图 | 通过 |"}]}}`)
	add("turn/end", `{"turn":1,"reason":{"kind":"stop"}}`)
	return messages
}

func TestChatPolishTurnDisclosure(t *testing.T) {
	a := readingDesktop(t, readingReport(t))
	prefs := map[string]any{"transcriptView": "standard", "foldedReplies": "all"}
	a.settings.drafts = map[string]map[string]any{"ui-chat": prefs}
	view := readingView(a, 1080, 840)
	check := func(phase string, progress, tools bool) {
		t.Helper()
		view.Frame()
		view.Frame()
		readingShot(t, view, "polish-"+phase)
		if view.HasText("先检查导出清单") != progress || view.HasText("再核对一次尺寸") != progress || view.HasText("exports.json") != tools || view.HasText("report.txt") != tools || !view.HasText("封面尺寸还没通过") || !view.HasText("预览图") {
			t.Errorf("%s: incorrect visible replies or lost final block: %q", phase, view.Texts())
		}
		count := 0
		for _, n := range view.AccessAll() {
			if n.Role == ui.RoleButton && strings.Contains(n.Name, "已完成") {
				count++
			}
		}
		if count != 1 || !strings.Contains(strings.Join(view.Texts(), ""), "8秒") {
			t.Errorf("%s: expected a single elapsed time, got %d controls, %q", phase, count, view.Texts())
		}
		if view.HasText("已读取文件") != (phase == "expanded") {
			t.Errorf("%s: work-step title visibility is wrong: %q", phase, view.Texts())
		}
	}
	check("folded-all", true, false)
	prefs["foldedReplies"] = "final"
	check("folded-final", false, false)
	for i := range 2 {
		var clicked bool
		for _, n := range view.AccessAll() {
			if n.Role == ui.RoleButton && strings.Contains(n.Name, "已完成") {
				view.ClickAt(n.Bounds.X+30, n.Bounds.Y+n.Bounds.H/2)
				clicked = true
				break
			}
		}
		if !clicked {
			t.Fatal("missing turn disclosure")
		}
		if i == 0 {
			view.Frame()
			view.Frame()
			type groupButton struct{ x, y float32 }
			var groups []groupButton
			for _, n := range view.AccessAll() {
				if n.Role == ui.RoleButton && n.Name == "已读取文件" {
					groups = append(groups, groupButton{n.Bounds.X + n.Bounds.W/2, n.Bounds.Y + n.Bounds.H/2})
				}
			}
			if len(groups) != 2 {
				t.Fatalf("expected two process groups, got %d: %q", len(groups), view.Texts())
			}
			// Open from the bottom up so each higher body's growth cannot move
			// a group header that is still waiting to be clicked.
			for j := len(groups) - 1; j >= 0; j-- {
				view.ClickAt(groups[j].x, groups[j].y)
				view.Frame()
				view.Frame()
			}
		}
		check([]string{"expanded", "reclosed"}[i], i == 0, i == 0)
	}
	prefs["transcriptView"] = "verbose"
	view.Frame()
	view.Frame()
	if !view.HasText("再核对一次尺寸") || !view.HasText("exports.json") || !view.HasText("预览图") {
		t.Fatalf("verbose transcript lost history: %q", view.Texts())
	}
}

func TestChatPolishDeferredAndUnfinished(t *testing.T) {
	msgs := readingReport(t)
	for _, tc := range []struct{ name, reason string }{{"running", ""}, {"stopped", "aborted"}, {"failed", "error"}, {"truncated", "max-tokens"}, {"next-input", "stop"}} {
		t.Run(tc.name, func(t *testing.T) {
			m := append([]dsh.Message(nil), msgs[:9]...)
			if tc.reason != "" {
				m = append(m, dsh.Message{ID: "10", Type: "turn/end", Raw: json.RawMessage(streamEventFrame(t, "turn/end", 10, time.Now().UnixMilli(), fmt.Sprintf(`{"turn":1,"reason":{"kind":%q}}`, tc.reason)))})
			}
			a := readingDesktop(t, m)
			a.running[a.sessionID] = tc.reason == ""
			p := map[string]any{"transcriptView": "standard", "foldedReplies": "final"}
			if tc.name == "next-input" {
				p["collapseTiming"] = "next-input"
			}
			a.settings.drafts = map[string]map[string]any{"ui-chat": p}
			v := readingView(a, 1050, 920)
			if !v.HasText("再核对一次尺寸") || !v.HasText("预览图") {
				t.Fatalf("lost pending or partial content %q", v.Texts())
			}
			if tc.name == "next-input" {
				a.addMessage("more", "user", "重新导出封面。", "", "")
				v.Frame()
				v.Frame()
				if v.HasText("再核对一次尺寸") || !v.HasText("预览图") || !v.HasText("重新导出封面") {
					t.Fatalf("collapse timing ignored: %q", v.Texts())
				}
			}
		})
	}
}

func TestChatPolishBusyControls(t *testing.T) {
	a := readingDesktop(t, readingReport(t)[:8])
	client, log := composerWireBridge(t)
	a.client, a.runtimes[a.project.Path].client = client, client
	updates := composerAsync65(t, a)
	a.running[a.sessionID] = true
	a.settings.drafts = map[string]map[string]any{"ui-conversation": {"busyEnter": "queue"}}
	a.setComposerDraftText("再看一下原图。")
	for _, width := range []int{860, 540, 390, 320} {
		view := readingView(a, width, 650)
		readingShot(t, view, fmt.Sprintf("queue-%d", width))
		stop, ok := view.AccessByRole(ui.RoleButton, "中断当前会话")
		send, found := view.AccessByRole(ui.RoleButton, "排队发送")
		if !ok || !found || send.Disabled || stop.Disabled || stop.Bounds.W < 28 || send.Bounds.W < 28 || stop.Bounds.X+stop.Bounds.W > send.Bounds.X || send.Bounds.X+send.Bounds.W > float32(width)-12 {
			t.Errorf("at %d draft hides stop or send: stop=%+v send=%+v", width, stop.Bounds, send.Bounds)
		}
	}
	a.settings.drafts["ui-conversation"]["busyEnter"] = "steer"
	v := readingView(a, 820, 660)
	readingShot(t, v, "steer")
	if _, ok := v.AccessByRole(ui.RoleButton, "插话发送"); !ok {
		t.Error("missing steer option")
	}
	if err := v.Click("中断当前会话"); err != nil {
		t.Fatal(err)
	}
	composerWireRequest(t, log, "cancel")
	for a.stopping {
		select {
		case apply := <-updates:
			apply()
		case <-time.After(8 * time.Second):
			t.Fatal("stop did not settle")
		}
	}
	v.Frame()
	if a.composerDraftText() != "再看一下原图。" || len(a.transcript.echoes) != 0 {
		t.Fatal("stop submitted or consumed the unsent draft")
	}
	a.setComposerDraftText("")
	a.composerFiles = map[string][]*composerAttachment{a.sessionID: {{Name: "清单.txt", Uploading: true}}}
	v.Frame()
	v.Frame()
	send, found := v.AccessByRole(ui.RoleButton, "插话发送")
	stop, ok := v.AccessByRole(ui.RoleButton, "中断当前会话")
	if !ok || stop.Disabled || !found || !send.Disabled {
		t.Fatalf("pending upload changed cancellation or send eligibility: %q", v.Texts())
	}
}

func TestChatPolishNarrowTurnNavigationAndUnreadReply(t *testing.T) {
	a := readingDesktop(t, readingMessages(12))
	view := readingView(a, 540, 640)
	readingShot(t, view, "narrow-rail")
	first, ok := view.AccessByRole(ui.RoleButton, "第 1 轮")
	if !ok || first.Bounds.H < 14 || first.Bounds.W < 20 {
		t.Fatalf("narrow rail lost an accessible turn target: %+v", first.Bounds)
	}
	if err := view.Click("第 1 轮"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.timeline.AtEnd() || !view.HasText("第 1 版已核对") {
		t.Fatalf("narrow rail did not jump to its turn: %q", view.Texts())
	}
	scrollReading(t, view, 100000)
	scrollReading(t, view, -1000)
	if a.timeline.AtEnd() {
		t.Fatal("could not leave the tail before streaming a new reply")
	}
	a.applyEvent(dsh.Event{SessionID: a.sessionID, Type: "assistant-stream", Raw: json.RawMessage(`{"type":"start","attemptId":"narrow","turn":13,"step":1,"revision":1}`)})
	a.applyEvent(dsh.Event{SessionID: a.sessionID, Type: "assistant-stream", Raw: json.RawMessage(`{"type":"chunk","attemptId":"narrow","revision":2,"index":0,"chunk":{"type":"text-delta","index":0,"text":"后台新增的回复。"}}`)})
	view.Frame()
	view.Frame()
	readingShot(t, view, "narrow-unread")
	jump, ok := view.AccessByRole(ui.RoleButton, "回到底部")
	if !ok || !strings.Contains(jump.Description, "新回复") || !a.chatTailUnread {
		t.Fatalf("new reply was not signalled on the return control: control=%+v unread=%v texts=%q", jump, a.chatTailUnread, view.Texts())
	}
	if err := view.Click("回到底部"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Frame()
	if a.chatTailUnread || !a.timeline.AtEnd() {
		t.Fatalf("returning to the tail did not clear the reply notice: unread=%v end=%v", a.chatTailUnread, a.timeline.AtEnd())
	}

	w := readingDesktop(t, readingMessages(140))
	wide := readingView(w, 1100, 720)
	scrollReading(t, wide, -1000)
	w.applyEvent(dsh.Event{SessionID: w.sessionID, Type: "assistant-stream", Raw: json.RawMessage(`{"type":"start","attemptId":"wide","turn":13,"step":1,"revision":1}`)})
	w.applyEvent(dsh.Event{SessionID: w.sessionID, Type: "assistant-stream", Raw: json.RawMessage(`{"type":"chunk","attemptId":"wide","revision":2,"index":0,"chunk":{"type":"text-delta","index":0,"text":"宽栏新增的回复。"}}`)})
	wide.Frame()
	wide.Frame()
	readingShot(t, wide, "wide-unread")
	if !wide.HasText("有新回复") {
		t.Fatalf("wide gutter did not show the new-reply label: %q", wide.Texts())
	}
	labelRect, found := wide.Find("有新回复")
	fonts := w.chatFonts()
	wantWidth, _ := ui.ShapeText("有新回复", ui.Font{Family: fonts.textFamily, Size: 12, LineHeight: 20.0 / 12}, 1_000_000).Size()
	if !found || labelRect.W+1 < wantWidth {
		t.Fatalf("new-reply label was clipped: rect=%+v wanted=%v", labelRect, wantWidth)
	}
	// Collapsing or opening process rows and prepending history do not create
	// a reply notice while the reader remains away from the tail.
	before := w.latestChatTailStamp()
	w.loadOlderHistory()
	wide.Frame()
	if w.latestChatTailStamp() != before || !w.chatTailUnread {
		t.Fatal("history paging changed the reply stamp")
	}
}

func TestChatPolishContextGroupingAndReadOnlyUpdate(t *testing.T) {
	var messages []dsh.Message
	start := time.Now().UnixMilli()
	add := func(kind, data string) {
		seq := int64(len(messages) + 1)
		messages = append(messages, dsh.Message{ID: fmt.Sprint(seq), Type: kind, Raw: json.RawMessage(streamEventFrame(t, kind, seq, start+seq*1000, data))})
	}
	add("system/message", `{"turn":1,"step":1,"message":{"role":"system","content":[{"type":"text","text":"系统指令正文"}]}}`)
	add("user/message", `{"source":{"kind":"agent-instructions","changes":[{"path":"AGENTS.md"},{"path":"app/AGENTS.md"},{"path":"AGENTS.md"}]},"content":[{"type":"text","text":"工作区指令正文"}]}`)
	add("user/message", `{"source":{"kind":"skill-invocation","name":"导出检查","summary":"非通知摘要"},"content":[{"type":"text","text":"技能上下文正文"}]}`)
	add("user/message", `{"source":{"kind":"session-reference","references":[{"label":"上次核对"},{"label":"上次核对"}]},"content":[{"type":"text","text":"回忆会话正文"}]}`)
	add("user/message", `{"source":{"kind":"user"},"content":[{"type":"text","text":"真正的问题"}]}`)
	add("turn/start", `{"turn":1}`)
	add("assistant/message", `{"turn":1,"step":1,"message":{"id":"a1","content":[{"type":"text","text":"真正的回答"}]}}`)
	add("turn/end", `{"turn":1,"reason":{"kind":"stop"}}`)

	a := readingDesktop(t, messages)
	v := readingView(a, 900, 720)
	readingShot(t, v, "context-sources")
	for _, want := range []string{"上下文注入", "AGENTS.md, app/AGENTS.md", "导出检查", "跨会话召回", "上次核对", "真正的问题"} {
		if !v.HasText(want) {
			t.Errorf("missing source %q: %q", want, v.Texts())
		}
	}
	for _, hidden := range []string{"正文", "非通知摘要", "系统提示", "已注入上下文", "上次核对, 上次核对", "app/AGENTS.md, AGENTS.md"} {
		if v.HasText(hidden) {
			t.Errorf("unexpected text %q: %q", hidden, v.Texts())
		}
	}
	if err := v.Click("跨会话召回"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	readingShot(t, v, "context-expanded")
	if !v.HasText("回忆会话正文") || v.HasText("工作区指令正文") || v.HasText("技能上下文正文") || v.HasText("系统提示") {
		t.Fatalf("opening one disclosure exposed other content: %q", v.Texts())
	}

	a.readOnlySession = true
	// Avoid a release network request in this UI test; the click still proves
	// the destination and recovery control are wired.
	a.settings.updateStatus = "installing"
	ro := readingView(a, 740, 640)
	readingShot(t, ro, "read-only-update")
	if _, ok := ro.AccessByRole(ui.RoleButton, "检查更新"); !ok {
		t.Fatalf("read-only history has no recovery action: %q", ro.Texts())
	}
	if err := ro.Click("检查更新"); err != nil {
		t.Fatal(err)
	}
	if a.panel != "settings" || a.settings.active != "updates" {
		t.Fatalf("read-only update action did not open updates: panel=%q active=%q", a.panel, a.settings.active)
	}
}
