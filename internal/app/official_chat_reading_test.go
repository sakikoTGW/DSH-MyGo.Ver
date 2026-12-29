package app

import (
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func readingDesktop(t *testing.T, messages []dsh.Message) *desktop {
	t.Helper()
	a, _, _ := workspaceSwitchFixture(t)
	a.window = nil
	a.sidebarCollapsed = true
	a.running, a.sending = map[string]bool{}, map[string]bool{}
	a.showSession(dsh.Session{ID: "reading", Title: "核对版本记录", Messages: messages})
	return a
}

func readingView(a *desktop, width, height int) *ui.Tester {
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		c.Root().Background(c.Theme().Background)
		a.mainPane(c)
	}, width, height)
	view.SetLocale("zh-CN")
	view.Frame()
	view.Frame()
	return view
}

func readingShot(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("MYGO_CHAT_READING_ARTIFACTS")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, view.Image()); err != nil {
		t.Fatal(err)
	}
}

func readingMessages(turns int) []dsh.Message {
	var messages []dsh.Message
	for i := 1; i <= turns; i++ {
		messages = append(messages,
			dsh.Message{ID: fmt.Sprint(2*i - 1), Role: "user", Text: fmt.Sprintf("帮我核对第 %d 版的导出记录。", i)},
			dsh.Message{ID: fmt.Sprint(2 * i), Role: "assistant", Text: fmt.Sprintf("第 %d 版已核对。\n\n导出文件的名称和记录一致，附件可以打开。", i)})
	}
	return messages
}

func TestChatReadingRestingLayout(t *testing.T) {
	resetHoverCardRest()
	resetWorkspaceHoverCardRest()
	t.Cleanup(resetHoverCardRest)
	t.Cleanup(resetWorkspaceHoverCardRest)
	for _, width := range []int{1150, 420} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			messages := dragExampleMessages()
			a := readingDesktop(t, messages)
			a.sidebarCollapsed, a.welcomeDismissed = width < 1024, true
			a.sessionTitle = "核对发布材料"
			a.sessions = []dsh.Session{{ID: a.sessionID, Title: a.sessionTitle}, {ID: "other", Title: "准备发布文案"}}
			a.workspaceSessions[a.project.Path] = a.sessions
			a.setComposerDraftText("按这条建议改一下封面。")
			view := ui.NewTester(a.view, width, 720)
			view.SetLocale("zh-CN")
			defer func() {
				a.settings.theme = "dark"
				view.Frame()
			}()
			for _, theme := range []string{"dark", "light"} {
				a.settings.theme = theme
				view.Frame()
				view.Frame()
				readingShot(t, view, fmt.Sprintf("chat-%s-%d", theme, width))
				question, ok := view.Find(messages[0].Text)
				reply, found := view.Find(messages[1].Text)
				editor, mounted := view.Find("消息")
				if !ok || !found || !mounted {
					t.Fatalf("missing question, reply or draft: %v %v %v", ok, found, mounted)
				}
				// The question's right inset is 16. Measure the card center
				// from the editor's two different insets.
				center := editor.X + (editor.W+composerDraftRightPad-composerDraftLeftPad)/2
				if offset := (reply.X+question.X+question.W+16)/2 - center; offset < -1 || offset > 1 {
					t.Errorf("%s: transcript offset %.1fpx, question %+v, reply %+v, draft %+v", theme, offset, question, reply, editor)
				}
				next, ok := view.Find(messages[2].Text)
				if !ok || next.Y-10-(reply.Y+reply.H) < reply.Y-(question.Y+question.H+10) {
					t.Errorf("reply is grouped with the following question: %+v, %+v, %+v", question, reply, next)
				}
				if theme == "light" {
					img := view.Image()
					x, y := int(question.X+question.W+6), int(question.Y+question.H/2)
					if img.RGBAAt(x, y) == img.RGBAAt(x+16, y) {
						t.Error("light question bubble blends into the canvas")
					}
				}
			}
		})
	}
}

func scrollReading(t *testing.T, view *ui.Tester, dy float32) {
	t.Helper()
	area, ok := view.AccessByRole(ui.RoleList, "会话内容")
	if !ok {
		t.Fatalf("missing chat scrollport: %q", view.Texts())
	}
	view.Scroll(area.Bounds.X+area.Bounds.W/2, area.Bounds.Y+area.Bounds.H/2, 0, dy)
	view.Frame()
	view.Frame()
}

func TestChatReadingSendFromHistory(t *testing.T) {
	a := readingDesktop(t, readingMessages(20))
	client, log := composerWireBridge(t)
	a.client, a.runtimes[a.project.Path].client = client, client
	updates := composerAsync65(t, a)
	view := readingView(a, 1100, 720)
	if !a.timeline.AtEnd() {
		t.Fatal("did not open on newest reply")
	}
	scrollReading(t, view, -1400)
	first, last := a.timeline.Visible()
	if a.timeline.AtEnd() || first < 1 {
		t.Fatalf("could not scroll to history: %d..%d", first, last)
	}
	const prompt = "请把刚才的核对结果整理成表格。"
	a.setComposerDraftText(prompt)
	view.Frame()
	readingShot(t, view, "reading")
	jump, found := view.AccessByRole(ui.RoleButton, "回到底部")
	question, shown := view.Find("帮我核对第 12 版的导出记录。")
	if !found || !shown || jump.Bounds.X < question.X+question.W+16 {
		t.Errorf("jump overlaps the right edge of the question: jump=%+v, question=%+v", jump.Bounds, question)
	}
	if err := view.Click("发送消息 · Ctrl+Enter"); err != nil {
		t.Fatalf("send: %v, %q", err, view.Texts())
	}
	if len(a.transcript.echoes) != 1 {
		t.Fatalf("no local echo after Send: %q", a.notice)
	}
	view.Frame()
	if !a.timeline.AtEnd() {
		t.Errorf("local send stayed at %d..%d instead of following the new message", first, last)
	}
	if raw := composerWireRequest(t, log, "send"); !strings.Contains(string(raw), prompt) {
		t.Fatalf("wrong send: %s", raw)
	}
	for a.sending[a.sessionID] {
		select {
		case f := <-updates:
			f()
		case <-time.After(10 * time.Second):
			t.Fatal("send callback did not settle")
		}
	}
	view.Frame()
	readingShot(t, view, "sent")
	if a.draft != "" || !view.HasText(prompt) || !a.timeline.AtEnd() {
		t.Errorf("accepted send not visible: draft=%q, texts=%q", a.draft, view.Texts())
	}
}

func TestChatReadingBackgroundStreamAndReturn(t *testing.T) {
	a := readingDesktop(t, readingMessages(20))
	view := readingView(a, 1100, 720)
	if _, ok := view.AccessByRole(ui.RoleButton, "回到底部"); ok {
		t.Fatal("jump button visible at bottom")
	}
	scrollReading(t, view, -1200)
	first, last := a.timeline.Visible()
	if a.timeline.AtEnd() || first < 1 {
		t.Fatalf("could not leave the tail: %d..%d", first, last)
	}
	stream := func(raw string) {
		a.applyEvent(dsh.Event{Type: "assistant-stream", SessionID: a.sessionID, Raw: json.RawMessage(raw)})
		view.Frame()
	}
	stream(`{"type":"start","attemptId":"reply","turn":21,"step":1,"revision":1}`)
	stream(`{"type":"chunk","attemptId":"reply","revision":2,"index":0,"chunk":{"type":"text-delta","index":0,"text":"新增回复的开头"}}`)
	if len(a.transcript.rows) != 41 {
		t.Fatal("missing streamed row")
	}
	if f, l := a.timeline.Visible(); f != first || l != last || a.timeline.AtEnd() {
		t.Fatalf("stream moved reading position %d..%d to %d..%d", first, last, f, l)
	}
	readingShot(t, view, "background")
	jump, ok := view.AccessByRole(ui.RoleButton, "回到底部")
	if !ok {
		t.Fatal("no way back to the live reply while reading history")
	}
	view.ClickAt(jump.Bounds.X+jump.Bounds.W/2, jump.Bounds.Y+jump.Bounds.H/2)
	view.Frame()
	if !a.timeline.AtEnd() {
		t.Fatal("click did not return to the live reply")
	}
	stream(`{"type":"chunk","attemptId":"reply","revision":3,"index":1,"chunk":{"type":"text-delta","index":0,"text":"。\n\n新增回复的末尾"}}`)
	if got := a.transcript.rows[len(a.transcript.rows)-1].Text; got != "新增回复的开头。\n\n新增回复的末尾" {
		t.Fatalf("stream lost content: %q", got)
	}
	// Markdown reveals incoming Chinese one character at a time. Drive its
	// clock through both the line break and the fade while checking follow.
	for range 14 {
		view.Advance(50 * time.Millisecond)
		if !a.timeline.AtEnd() {
			t.Fatal("follow was lost as the reply grew")
		}
	}
	if !view.HasText("新增回复的末尾") {
		t.Fatalf("live reply did not finish revealing: %q", view.Texts())
	}
	if _, ok := view.AccessByRole(ui.RoleButton, "回到底部"); ok {
		t.Fatal("jump button remained at tail")
	}
	readingShot(t, view, "resumed")
}

func TestChatReadingSparseOpeningWindow(t *testing.T) {
	for _, tail := range []string{"empty", "short"} {
		t.Run(tail, func(t *testing.T) {
			messages := historyMessages(2)
			for i := 2; i < conversationInitialWindow+2; i++ {
				raw := fmt.Sprintf(`{"seq":%d,"type":"step/end","data":{"turn":1,"step":%d}}`, i, i)
				messages = append(messages, dsh.Message{ID: fmt.Sprint(i), Raw: json.RawMessage(raw)})
			}
			if tail == "short" {
				messages[len(messages)-1] = dsh.Message{ID: "121", Role: "assistant", Text: "最近一条回复"}
			}
			a := readingDesktop(t, messages)
			view := readingView(a, 900, 680)
			readingShot(t, view, "sparse-"+tail)
			if len(a.historyBacklog) != 0 {
				if err := view.Click("加载更早的消息"); err != nil {
					t.Fatalf("%d older messages stranded with no scroll range: %v, %q", len(a.historyBacklog), err, view.Texts())
				}
				view.Frame()
			}
			if !view.HasText("第0条") || !view.HasText("第1条") || (tail == "short" && !view.HasText("最近一条回复")) {
				t.Fatalf("missing messages after loading: %q", view.Texts())
			}
			readingShot(t, view, "loaded-"+tail)
		})
	}
}

func TestChatReadingProcessTracksWholeTurn(t *testing.T) {
	a := readingDesktop(t, historyMessages(1))
	a.client = nil
	apply := func(kind string, seq int64, data string) {
		a.applyEvent(dsh.Event{SessionID: a.sessionID, Type: kind, Raw: json.RawMessage(streamEventFrame(t, kind, seq, seq*1000, data))})
	}
	apply("turn/start", 1, `{"turn":1}`)
	apply("assistant/message", 2, `{"turn":1,"step":1,"message":{"id":"a1","content":[{"type":"reasoning","text":"先检查附件列表"}]}}`)
	apply("tool/call", 3, `{"turn":1,"step":1,"callId":"c1","name":"read","arguments":"{}"}`)
	apply("tool/result", 4, `{"message":{"source":{"kind":"tool","callId":"c1"},"content":[{"type":"text","text":"读取成功"}]}}`)
	a.settings.drafts = map[string]map[string]any{"ui-chat": {"transcriptView": "standard"}}
	view := readingView(a, 1000, 640)
	view.Frame()
	readingShot(t, view, "between-steps")
	const runningTitle = "正在分析请求 · 先检查附件列表"
	if _, ok := view.AccessByRole(ui.RoleButton, runningTitle); !ok || !a.isRunning() || view.HasText("已完成") {
		t.Errorf("turn folded while still running: %q", view.Texts())
	}
	if view.HasText("思考") {
		t.Errorf("running process group started open: %q", view.Texts())
	}
	if err := view.Click(runningTitle); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("思考") {
		t.Errorf("opening the running group lost its process body: %q", view.Texts())
	}
	if err := view.Click(runningTitle); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	apply("turn/end", 5, `{"turn":1,"reason":{"kind":"aborted"}}`)
	view.Frame()
	readingShot(t, view, "stopped")
	if _, ok := view.AccessByRole(ui.RoleButton, "已停止"); !ok || view.HasText("已完成") {
		t.Errorf("aborted turn reported as success: %q", view.Texts())
	}
	a.expanded = map[string]bool{}
	for _, mode := range []string{"detailed", "verbose"} {
		a.settings.drafts = map[string]map[string]any{"ui-chat": {"transcriptView": mode, "collapseTiming": "next-input"}}
		view.Frame()
		if !view.HasText("已停止") || view.HasText("已完成") {
			t.Errorf("%s view lost process details or outcome: %q", mode, view.Texts())
		}
		if mode == "detailed" {
			if !view.HasText("思考") {
				if _, ok := view.AccessByRole(ui.RoleButton, "已读取文件"); !ok {
					t.Fatalf("detailed stopped turn lost its process group: %q", view.Texts())
				}
				if err := view.Click("已读取文件"); err != nil {
					t.Fatal(err)
				}
				view.Frame()
			}
		}
		if !view.HasText("思考") {
			t.Errorf("%s view lost process details: %q", mode, view.Texts())
		}
	}
	a.showSession(dsh.Session{ID: "standalone", Messages: historyMessages(1)})
	apply("turn/start", 1, `{"turn":1}`)
	apply("turn/end", 2, `{"turn":1,"reason":{"kind":"aborted"}}`)
	view.Frame()
	if got := strings.Count(strings.Join(view.Texts(), " "), "已停止"); got != 1 {
		t.Errorf("standalone stop shown %d times: %q", got, view.Texts())
	}
}

func TestChatReadingExpandKeepsHeader(t *testing.T) {
	a := readingDesktop(t, readingMessages(8))
	for i := 0; i < 30; i++ {
		a.transcript.projectCall(fmt.Sprint(i), "read", `{"file_path":"example.go"}`, "done")
	}
	a.addMessage("answer", "assistant", "附件清单已经核对完成。", "", "")
	view := readingView(a, 960, 640)
	before, ok := view.AccessByRole(ui.RoleButton, "已完成")
	if !ok || !a.timeline.AtEnd() {
		t.Fatal("missing settled process header")
	}
	view.ClickAt(before.Bounds.X+24, before.Bounds.Y+12)
	view.Frame()
	readingShot(t, view, "expanded")
	after, ok := view.AccessByRole(ui.RoleButton, "已完成")
	if dy := after.Bounds.Y - before.Bounds.Y; !ok || dy < -1 || dy > 1 || !view.HasText("读取") {
		t.Fatalf("opening process moved clicked header from %+v to %+v", before.Bounds, after.Bounds)
	}
}

func TestChatReadingLongRailAndSwitch(t *testing.T) {
	a := readingDesktop(t, readingMessages(60))
	view := readingView(a, 1448, 640)
	area, _ := view.AccessByRole(ui.RoleList, "会话内容")
	readingShot(t, view, "long-rail")
	last, ok := view.AccessByRole(ui.RoleButton, "第 60 轮")
	if !ok || last.Bounds.Y+last.Bounds.H > area.Bounds.Y+area.Bounds.H || last.Bounds.H < 9 {
		t.Fatalf("last active mark is inaccessible: last=%+v, area=%+v", last.Bounds, area.Bounds)
	}
	x, y := last.Bounds.X+last.Bounds.W/2, last.Bounds.Y+last.Bounds.H/2
	view.Scroll(x, y, 0, -3000)
	view.Frame()
	first, ok := view.AccessByRole(ui.RoleButton, "第 1 轮")
	if !ok || first.Bounds.Y < area.Bounds.Y || !a.timeline.AtEnd() {
		t.Fatalf("rail should scroll independently to the first mark: %+v, end=%v", first.Bounds, a.timeline.AtEnd())
	}
	view.Move(first.Bounds.X+8, first.Bounds.Y+5)
	view.Frame()
	readingShot(t, view, "rail-preview")
	if box, shown := view.Find("帮我核对第 1 版的导出记录。"); !shown || box.X+box.W >= first.Bounds.X {
		t.Fatalf("first preview missing or covering rail: %+v", box)
	}
	second, ok := view.AccessByRole(ui.RoleButton, "第 2 轮")
	if !ok {
		t.Fatal("second turn mark is missing from the scrollable rail")
	}
	view.Move(second.Bounds.X+second.Bounds.W/2, second.Bounds.Y+second.Bounds.H/2)
	view.Frame()
	if !view.HasText("第 2 版已核对。") || view.HasText("第 1 版已核对。") {
		t.Fatal("preview did not follow the next mark")
	}
	view.Move(first.Bounds.X+8, first.Bounds.Y+5)
	view.ClickAt(first.Bounds.X+8, first.Bounds.Y+5)
	view.Move(80, 90)
	view.Frame()
	if !view.HasText("帮我核对第 1 版的导出记录。") || a.timeline.AtEnd() {
		t.Fatal("first mark did not navigate to the first turn")
	}
	if mark, found := view.AccessByRole(ui.RoleButton, "第 1 轮"); !found || !mark.Checked {
		t.Fatalf("first mark not selected after jump: %+v", mark)
	}
	readingShot(t, view, "rail-first")
	a.showSession(dsh.Session{ID: "other", Title: "另一场对话", Messages: readingMessages(18)})
	a.applyEvent(dsh.Event{SessionID: "reading", Type: "assistant-stream", Raw: json.RawMessage(`{"type":"chunk","attemptId":"late","index":0,"chunk":{"type":"text-delta","index":0,"text":"上一会话的延迟消息"}}`)})
	view.Frame()
	view.Frame()
	if !a.timeline.AtEnd() || view.HasText("上一会话的延迟消息") || !view.HasText("第 18 版已核对。") || view.HasText("回到底部") {
		t.Fatalf("switch kept reading state from previous chat: %q", view.Texts())
	}
}

func TestChatReadingHistoryScrollAndAnchor(t *testing.T) {
	a := readingDesktop(t, historyMessages(300))
	view := readingView(a, 850, 680)
	if len(a.historyBacklog) != 180 || !a.timeline.AtEnd() {
		t.Fatal("opening eagerly expanded long history")
	}
	scrollReading(t, view, -100000)
	if len(a.historyBacklog) != 100 || !view.HasText("第180条") {
		t.Fatalf("first prepend lost reader position: %d older, %q", len(a.historyBacklog), view.Texts())
	}
	scrollReading(t, view, -100000)
	scrollReading(t, view, -100000)
	scrollReading(t, view, -100000)
	if len(a.historyBacklog) != 0 || !view.HasText("第0条") || len(a.transcript.rows) != 300 {
		t.Fatalf("start of timeline unreachable: %d older, %q", len(a.historyBacklog), view.Texts())
	}
}

func TestChatReadingOlderTurnRetainsOutcomeAndCurrentSelection(t *testing.T) {
	messages := historyMessages(conversationInitialWindow + 5)
	put := func(i int, kind, data string) {
		messages[i] = dsh.Message{ID: fmt.Sprint(i), Type: kind, Raw: json.RawMessage(streamEventFrame(t, kind, int64(i), int64(i)*1000, data))}
	}
	put(1, "turn/start", `{"turn":1}`)
	put(2, "assistant/message", `{"turn":1,"step":1,"message":{"id":"step","source":{"model":"old"},"content":[{"type":"reasoning","text":"第一步"}]}}`)
	put(3, "turn/end", `{"turn":1,"reason":{"kind":"error","error":{"code":"LIMIT","message":"超过限制"}}}`)
	put(4, "step/end", `{"turn":1}`)
	put(len(messages)-2, "assistant/message", `{"turn":2,"step":1,"message":{"id":"latest-step","content":[{"type":"reasoning","text":"核对版本"}]}}`)
	put(len(messages)-1, "assistant/message", `{"turn":2,"step":1,"message":{"id":"new","source":{"model":"current"},"content":[{"type":"text","text":"最新回复"}]}}`)
	a := readingDesktop(t, nil)
	a.showSession(dsh.Session{ID: "paged", AgentPreset: "selected", Messages: messages})
	if a.sessionMeta.turnFailed[1] || a.modelLabel != "current" {
		t.Fatal("did not open on the newest window alone")
	}
	if !a.loadOlderHistory() || !a.sessionMeta.turnFailed[1] || a.sessionMeta.messageTimes[2] != 2000 || a.sessionMeta.messageTurns[2] != 1 {
		t.Fatal("paging lost the older turn outcome, membership or clock")
	}
	if a.modelLabel != "current" || a.sessionMeta.AgentPreset != "selected" {
		t.Errorf("paging changed the model or preset: %q, %q", a.modelLabel, a.sessionMeta.AgentPreset)
	}
	// A partial history can include the current response without its start.
	// Loading the old turn/start must not move the current-turn actions back.
	if a.isLatestTurn(1) || !a.isLatestTurn(2) {
		t.Errorf("older start displaced the latest response after paging")
	}
	a.running[a.sessionID] = true
	flow := chatFlow(a.transcript.rows, false)
	process := flow[len(flow)-2]
	if !process.process || !a.processRowRunning(process) {
		t.Error("the current turn folded after loading an older start")
	}
	a.readDisplayMetadata(json.RawMessage(streamEventFrame(t, "turn/start", int64(len(messages)), 126000, `{"turn":3}`)))
	if !a.isLatestTurn(3) || a.isLatestTurn(2) || a.processRowRunning(process) {
		t.Error("the next turn must take over even before its first reply")
	}
	a.running[a.sessionID] = false
	view := readingView(a, 980, 680)
	scrollReading(t, view, -100000)
	readingShot(t, view, "history-error")
	if !view.HasText("selected") || a.sessionMeta.AgentPreset != "selected" {
		t.Error("next turn removed the active preset from the header")
	}
	a.readDisplayMetadata(json.RawMessage(`{"type":"projection","seq":127,"key":"agentPreset","value":"changed"}`))
	view.Frame()
	if !view.HasText("changed") || view.HasText("selected") {
		t.Error("new preset projection did not replace the opening preset")
	}
	if _, ok := view.AccessByRole(ui.RoleButton, "处理失败"); !ok || !view.HasText("LIMIT") || !view.HasText("超过限制") {
		t.Fatalf("missing failure title or error body: %q", view.Texts())
	}
}

func TestChatReadingSelectionsStayWithSession(t *testing.T) {
	a := readingDesktop(t, nil)
	client, _ := composerWireBridge(t)
	a.client, a.settings.modelsClient = client, client
	a.settings.presets = []agentPresetView{{ID: "default", Name: "默认预设", IsDefault: true}, {ID: "picked", Name: "甲的预设"}}
	choice := sessionSelectedModel{Provider: "local", Model: "model-a", ReasoningEffort: "high"}
	model := a.modelSelectionRequest(a.sessionID, client, choice)
	preset := a.agentPresetRequest(a.sessionID, client, "picked")
	if a.sessionMeta.AgentPreset != "" || a.sessionMeta.ModelSelection != nil {
		t.Fatal("selection appeared before acknowledgement")
	}
	model.done(json.RawMessage(`{"selected":{"provider":"local","model":"model-a","reasoningEffort":"high"}}`), nil)
	preset.done(json.RawMessage(`"picked"`), nil)
	a.readDisplayMetadata(json.RawMessage(`{"type":"turn/start","seq":1,"data":{"turn":1}}`))
	if a.sessionMeta.AgentPreset != "picked" || a.sessionMeta.ModelSelection == nil || a.currentSelectedModel() != choice {
		t.Fatal("a new turn erased the acknowledged choices")
	}
	lateModel := a.modelSelectionRequest(a.sessionID, client, sessionSelectedModel{Provider: "local", Model: "late"})
	latePreset := a.agentPresetRequest(a.sessionID, client, "late")
	a.showSession(dsh.Session{ID: "second", Title: "乙的对话", Messages: historyMessages(2)})
	a.readDisplayMetadata(json.RawMessage(`{"type":"projection","seq":2,"key":"modelSelection","value":{"next":{"provider":"other","model":"model-b"}}}`))
	lateModel.done(json.RawMessage(`{"selected":{"provider":"local","model":"late"}}`), nil)
	latePreset.done(json.RawMessage(`"late"`), nil)
	view := readingView(a, 1050, 680)
	if !view.HasText("默认预设") || view.HasText("甲的预设") || a.currentSelectedModel().Model != "model-b" || a.settings.models.Default.Model != "model-a" {
		t.Fatalf("selection leaked to another session: %q", view.Texts())
	}
	if _, leaked := a.sendAnalyticsAttributes(a.sessionID, "queue")["agent_preset"]; leaked {
		t.Error("send metadata inherited a different session's preset")
	}
	a.showSession(dsh.Session{ID: "reading", Title: "甲的对话", Messages: historyMessages(2)})
	a.agentPresetRequest(a.sessionID, client, "refused").done(nil, fmt.Errorf("refused"))
	a.modelSelectionRequest(a.sessionID, client, sessionSelectedModel{Model: "refused"}).done(nil, fmt.Errorf("refused"))
	view.Frame()
	if !view.HasText("甲的预设") || a.currentSelectedModel() != choice || !strings.Contains(a.notice, "refused") {
		t.Fatalf("return or rejection changed the original selection: %q", view.Texts())
	}
}

func TestChatReadingReadOnlyControl(t *testing.T) {
	a := readingDesktop(t, readingMessages(3))
	a.readOnlySession = true
	a.setComposerDraftText("保留这条草稿")
	view := readingView(a, 900, 640)
	if button, ok := view.AccessByRole(ui.RoleButton, "发送消息 · Ctrl+Enter"); !ok || !button.Disabled {
		t.Fatal("send enabled for read-only history")
	}
	a.readOnlySession = false
	view.Frame()
	if button, ok := view.AccessByRole(ui.RoleButton, "发送消息 · Ctrl+Enter"); !ok || button.Disabled || a.draft != "保留这条草稿" {
		t.Fatal("writable history lost draft or retained disabled send")
	}
}

func TestChatReadingTurnPreviewBoundaries(t *testing.T) {
	rows := chatFlow([]transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "还没有回答的问题"},
		{ID: "2", Role: "user", Kind: "text", Text: "真正的问题"},
		{ID: "3", Role: "assistant", Kind: "reasoning", Text: "过程中的思考"},
		{ID: "4", Role: "assistant", Kind: "text", Text: "真正的回答"},
		{ID: "5", Role: "user", Kind: "text", Attachments: []attachmentRecord{{Name: "文档.pdf"}}},
		{ID: "6", Role: "assistant", Kind: "text", Text: "附件的回答"},
	}, false)
	for _, tc := range []struct {
		index         int
		prompt, reply string
	}{{0, "还没有回答的问题", ""}, {1, "真正的问题", "真正的回答"}, {4, "", "附件的回答"}} {
		if p, r := turnPreviewTexts(rows, tc.index); p != tc.prompt || r != tc.reply {
			t.Errorf("preview %d = (%q,%q), want (%q,%q)", tc.index, p, r, tc.prompt, tc.reply)
		}
	}
}
