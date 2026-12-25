package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestQueueDockSteerClickDuringRunningStep(t *testing.T) {
	const item = `{"id":"q1","source":{"kind":"user","rpcId":"r1"},"content":[{"type":"text","text":"懂我意思吗"}]}`
	for _, outcome := range []string{"accepted", "rejected", "delivered-first"} {
		t.Run(outcome, func(t *testing.T) {
			carrier := strings.Replace(workspaceListsCarrier56, "if(q.op==='list'", "if(q.op==='queue-update'||q.op==='list'", 1)
			carrier = strings.Replace(carrier, "op:q.op,", "op:q.op==='queue-update'?q.action.kind+'/'+q.itemId:q.op,", 1)
			f := newWorkspaceListsFixtureWithCarrier56(t, carrier)
			a := f.a
			a.running[a.sessionID] = true
			a.addMessage("first", "assistant", "正在处理上一步", "", "")
			project := func(seq int, value string) {
				a.readDisplayMetadata(json.RawMessage(fmt.Sprintf(`{"type":"projection","seq":%d,"key":"inbox","value":%s}`, seq, value)))
				f.view.Frame()
			}
			project(1, `{"next-turn":[`+item+`]}`)
			if err := f.view.Click("插话发送"); err != nil {
				t.Fatal(err)
			}
			check := func(label string) {
				t.Helper()
				f.view.Frame()
				if len(a.queueDockRows()) != 0 || len(a.pendingSteering()) != 1 || !f.view.HasText(label) ||
					!f.view.HasText("懂我意思吗") || !f.view.HasText("正在处理上一步") || transcriptHasText56(a, "懂我意思吗") {
					t.Fatalf("expected one transient bubble (%q) under the live step, got %v", label, f.view.Texts())
				}
			}
			check("发送中…")
			req := f.nextSessionAsync56(t, "steer/q1")
			if req.SessionID != a.sessionID {
				t.Fatal("steered into a different session")
			}
			a.setComposerDraftText("另一条草稿")
			if outcome == "rejected" {
				f.release(t, req, nil, "refused")
				f.apply(t)
				if len(a.pendingSteering()) != 0 || len(a.queueDockRows()) != 1 || !strings.Contains(a.notice, "refused") ||
					a.composerDraftSnapshot().Text != "另一条草稿" {
					t.Fatal("rejection did not restore just the queue row", f.view.Texts())
				}
				return
			}
			if outcome == "accepted" {
				f.release(t, req, map[string]any{"accepted": true}, "")
				f.apply(t)
				project(2, `{"next-turn":[]}`)
				check("发送中…")
				project(3, `{"next-step":[`+item+`]}`)
				check("等待下一步处理")
			}
			a.applyEvent(dsh.Event{Type: "user/message", SessionID: a.sessionID,
				Raw: json.RawMessage(`{"type":"user/message","seq":4,"data":` + item + `}`)})
			if outcome == "delivered-first" {
				f.release(t, req, nil, "late failure")
				f.apply(t)
			}
			f.view.Frame()
			if len(a.pendingSteering()) != 0 || len(a.queueDockRows()) != 0 || !transcriptHasText56(a, "懂我意思吗") ||
				!f.view.HasText("懂我意思吗") || f.view.HasText("等待下一步处理") || strings.Contains(a.notice, "late failure") ||
				a.composerDraftSnapshot().Text != "另一条草稿" {
				t.Fatal("durable user message did not replace the pending bubble", f.view.Texts())
			}
		})
	}
}

func TestQueueDockSteeringProjectionKeepsDistinctUsersAndAttachments(t *testing.T) {
	a := &desktop{sessionID: "s"}
	echo := a.echoComposerSubmission("相同", nil, false)
	a.readDisplayMetadata(json.RawMessage(fmt.Sprintf(`{"type":"projection","seq":1,"key":"inbox","value":{"next-step":[
		{"id":"a","source":{"kind":"user","rpcId":%q},"content":[{"type":"text","text":"相同"}]},
		{"id":"b","source":{"kind":"user"},"content":[{"type":"text","text":"相同"},{"type":"file","attachment":{"attachmentId":"f","name":"notes.md"}}]},
		{"id":"c","source":{"kind":"system"},"content":[{"type":"text","text":"内部通知"}]}
	]}}`, a.transcript.echoRPCID(echo))))
	rows := a.pendingSteering()
	if len(rows) != 1 || rows[0].ID != "b" || len(rows[0].Attachments) != 1 || rows[0].Attachments[0].ID != "f" {
		t.Fatalf("unexpected pending steering: %+v", rows)
	}
}

func TestQueueDockSteerRequeueDuringSecondClick(t *testing.T) {
	// The Host can cancel the active turn and return an item to next-turn
	// between the removal and insertion projections.
	one := sessionQueuedItem{ID: "first", SourceKind: "user", Text: "相同"}
	two := sessionQueuedItem{ID: "second", SourceKind: "user", Text: "相同"}
	a := &desktop{sessionID: "s"}
	a.transcript.steering = []sessionQueuedItem{one, two}
	set := func(turn, step []sessionQueuedItem) {
		old := a.sessionMeta.Inbox
		a.sessionMeta.Inbox = &sessionInbox{NextTurn: turn, NextStep: step}
		a.transcript.admitQueuedEchoes(old, a.sessionMeta.Inbox)
	}
	a.sessionMeta.Inbox = &sessionInbox{NextTurn: []sessionQueuedItem{one, two}}
	set([]sessionQueuedItem{two}, []sessionQueuedItem{one})
	if got := a.pendingSteering(); len(got) != 2 || got[0].ID != one.ID || got[1].ID != two.ID || len(a.queueDockRows()) != 0 {
		t.Fatalf("two clicks were lost or reordered: %+v", got)
	}
	set(nil, []sessionQueuedItem{one})
	set([]sessionQueuedItem{two}, []sessionQueuedItem{one})
	if got, dock := a.pendingSteering(), a.queueDockRows(); len(got) != 1 || got[0].ID != one.ID || len(dock) != 1 || dock[0].ID != two.ID {
		t.Fatalf("requeue misplaced a message: pending=%+v dock=%+v", got, dock)
	}
	a.transcript.steering = []sessionQueuedItem{two}
	a.transcript.set(nil)
	a.sessionMeta = sessionMeta{}
	if len(a.pendingSteering()) != 0 {
		t.Fatal("steering leaked into the next session")
	}
}

func TestQueueDockSubmissionHandoff(t *testing.T) {
	for _, projectionFirst := range []bool{false, true} {
		f := newSessionAsyncFixture56(t)
		a := f.a
		id := a.sessionID
		a.running[id] = true
		request := f.sendDraft56(t, "哇额")
		pending := a.queueDockRows()
		if len(pending) != 1 || !pending[0].Pending || pending[0].RPCID == "" || pending[0].Text != "哇额" {
			t.Fatalf("pending queue = %+v", pending)
		}
		rpc := pending[0].RPCID
		check := func(wantPending bool) {
			t.Helper()
			for _, row := range visibleChatMessages(a.transcript.rows) {
				if row.Text == "哇额" {
					t.Fatal("pending message appeared in the conversation")
				}
			}
			rows := a.queueDockRows()
			if len(rows) != 1 || rows[0].Pending != wantPending || rows[0].RPCID != rpc {
				t.Fatalf("dock lost or duplicated a message: %+v", rows)
			}
		}
		project := func() {
			a.readDisplayMetadata(json.RawMessage(fmt.Sprintf(`{"type":"projection","seq":17,"key":"inbox","value":{"next-turn":[{"id":"q1","source":{"kind":"user","rpcId":%q},"content":[{"type":"text","text":"哇额"}]}]}}`, rpc)))
			check(false)
		}
		check(true)
		if projectionFirst {
			project()
		}
		a.setComposerDraftText("啊11")
		later := &composerAttachment{Name: "next.png", ReceiptID: "later"}
		a.composerFiles = map[string][]*composerAttachment{id: {later}}
		f.release(t, request, map[string]any{"accepted": true}, "")
		f.apply(t)
		if files := a.composerFiles[id]; len(files) != 1 || files[0] != later || a.composerDraftSnapshot().Text != "啊11" {
			t.Fatal("a late acceptance cleared the next draft or attachment")
		}
		check(!projectionFirst)
		if !projectionFirst {
			project()
		}
		a.applyEvent(dsh.Event{Type: "user/message", SessionID: id, Raw: json.RawMessage(fmt.Sprintf(`{"type":"user/message","seq":18,"data":{"id":"q1","role":"user","source":{"kind":"user","rpcId":%q},"content":[{"type":"text","text":"哇额"}]}}`, rpc))})
		if len(a.queueDockRows()) != 0 || !transcriptHasText56(a, "哇额") {
			t.Fatal("durable message was missing or remained queued")
		}
	}
}

func TestQueueDockIdenticalPromptsKeepTheirOwnPlacement(t *testing.T) {
	a := &desktop{sessionID: "s"}
	first := a.echoComposerSubmission("相同", nil, false)
	second := a.echoComposerSubmission("相同", nil, true)
	r1, r2 := a.transcript.echoRPCID(first), a.transcript.echoRPCID(second)
	a.readDisplayMetadata(json.RawMessage(fmt.Sprintf(`{"type":"projection","seq":1,"key":"inbox","value":{"next-turn":[{"id":"a","source":{"kind":"user","rpcId":%q}},{"id":"b","source":{"kind":"user","rpcId":%q}},{"id":"c","source":{"kind":"user","rpcId":"other"}}]}}`, r1, r2)))
	if got := a.queueDockRows(); len(got) != 2 || got[0].ID != "b" || got[1].ID != "c" || got[0].Pending {
		t.Fatalf("wrong dock ownership: %+v", got)
	}
	if got := visibleChatMessages(a.transcript.rows); len(got) != 1 || got[0].ID != first {
		t.Fatalf("wrong transcript ownership: %+v", got)
	}
}

func TestQueueDockRejectsFailedPendingItem(t *testing.T) {
	f := newSessionAsyncFixture56(t)
	a := f.a
	a.running[a.sessionID] = true
	req := f.sendDraft56(t, "拒绝入队")
	f.release(t, req, nil, "refused")
	f.apply(t)
	if len(a.queueDockRows()) != 0 || a.composerDraftSnapshot().Text != "拒绝入队" || transcriptHasText56(a, "拒绝入队") {
		t.Fatal("a rejected prompt should remain editable only in the composer")
	}
}

func TestSessionInboxProjectionDecodesQueue(t *testing.T) {
	meta := &sessionMeta{}
	raw := json.RawMessage(`{
		"next-turn": [
			{"id": "q1", "source": {"kind": "user", "rpcId": "r1"}, "content": [
				{"type": "text", "text": "第一条排队消息"},
				{"type": "image", "attachment": {"name": "shot.png", "bytes": 12}},
				{"type": "file", "attachment": {"name": "notes.md", "bytes": 34}}
			]},
			{"id": "q2", "source": {"kind": "user"}, "content": [{"type": "text", "text": "第二条"}]}
		],
		"next-step": [{"id": "s1", "source": {"kind": "user"}, "content": [{"type": "text", "text": "插话"}]}]
	}`)
	if !meta.setProjection("inbox", raw) {
		t.Fatal("inbox projection was rejected")
	}
	if meta.Inbox == nil || len(meta.Inbox.NextTurn) != 2 || len(meta.Inbox.NextStep) != 1 {
		t.Fatalf("inbox = %+v; want two next-turn rows and one next-step row", meta.Inbox)
	}
	first := meta.Inbox.NextTurn[0]
	if first.ID != "q1" || first.RPCID != "r1" || first.Text != "第一条排队消息" || first.Images != 1 || first.Files != 1 {
		t.Fatalf("first queued item = %+v", first)
	}
	if len(first.Names) != 2 || first.Names[0] != "shot.png" || first.Names[1] != "notes.md" {
		t.Fatalf("queued attachment names = %v", first.Names)
	}
	if !meta.setProjection("inbox", json.RawMessage("null")) || meta.Inbox != nil {
		t.Fatal("a null inbox did not clear the queue")
	}
}

func TestQueueDockEditabilityByContent(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		editable      bool
	}{
		{"text", `[{"type":"text","text":"hello"}]`, true},
		{"image", `[{"type":"text","text":"hello"},{"type":"image"}]`, false},
		{"file", `[{"type":"text","text":"hello"},{"type":"file"}]`, false},
		{"unknown", `[{"type":"text","text":"hello"},{"type":"future"}]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &desktop{client: &dsh.Client{}, sessionID: "s"}
			if !a.sessionMeta.setProjection("inbox", json.RawMessage(`{"next-turn":[{"id":"q","content":`+tc.content+`}]}`)) {
				t.Fatal("projection rejected")
			}
			v := ui.NewTester(func(c *ui.Context) { c.SetTheme(workbenchTheme); a.queueDock(c) }, 600, 320)
			v.SetLocale("zh-CN")
			v.Frame()
			button, ok := v.AccessByRole(ui.RoleButton, "编辑排队消息")
			if !ok || button.Disabled == tc.editable {
				t.Fatalf("edit button: %+v", button)
			}
			if v.HasText("仅支持编辑纯文字消息") == tc.editable {
				t.Fatal("a disabled edit action must have a visible explanation")
			}
			v.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
			v.Frame()
			_, editing := v.AccessByRole(ui.RoleTextField, "编辑排队消息")
			if editing != tc.editable {
				t.Fatalf("editing = %v", editing)
			}
		})
	}
}

func TestQueueDockScrollKeepsComposerVisible(t *testing.T) {
	a := &desktop{sessionID: "s", sessionMeta: sessionMeta{Inbox: &sessionInbox{}}}
	for i := 1; i <= 16; i++ {
		a.sessionMeta.Inbox.NextTurn = append(a.sessionMeta.Inbox.NextTurn, sessionQueuedItem{ID: fmt.Sprint(i), Text: fmt.Sprintf("第 %d 条排队消息", i)})
	}
	draft := ""
	v := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { a.queueDock(c); ui.TextInput(c, &draft).Label("模拟输入").Height(48).FillWidth() })
	}, 600, 700)
	v.SetLocale("zh-CN")
	if err := v.Click("16 条排队消息"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	input, ok := v.AccessByRole(ui.RoleTextField, "模拟输入")
	if !ok || input.Offscreen || input.Bounds.Y+input.Bounds.H > 700 {
		t.Fatalf("composer clipped: %+v", input)
	}
	v.Scroll(300, 100, 0, 1500)
	v.Frame()
	last, ok := v.Find("第 16 条排队消息")
	if !ok || last.W <= 0 || last.H <= 0 || last.Y+last.H > input.Bounds.Y {
		t.Fatalf("last queue row not visible: %+v", last)
	}
}

func TestQueueDockShowsPendingMessages(t *testing.T) {
	render := func(a *desktop) *ui.Tester {
		view := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(workbenchTheme)
			a.queueDock(c)
		}, 600, 320)
		view.SetLocale("zh-CN")
		return view
	}
	single := &desktop{sessionMeta: sessionMeta{Inbox: &sessionInbox{NextTurn: []sessionQueuedItem{{ID: "q1", Text: "第一条排队消息"}}}}}
	one := render(single)
	if !one.HasText("第一条排队消息") {
		t.Fatalf("single queued row is missing: %v", one.Texts())
	}

	two := &desktop{sessionMeta: sessionMeta{Inbox: &sessionInbox{NextTurn: []sessionQueuedItem{
		{ID: "q1", Text: "第一条排队消息"},
		{ID: "q2", Text: "第二条排队消息"},
	}}}}
	view := render(two)
	if _, ok := view.AccessByRole(ui.RoleButton, "2 条排队消息"); !ok {
		t.Fatalf("collapsed queue header is missing: %v", view.AccessAll())
	}
	if view.HasText("第一条排队消息") {
		t.Fatal("collapsed queue rendered its rows")
	}
	if err := view.Click("2 条排队消息"); err != nil {
		t.Fatalf("expand queue: %v", err)
	}
	if !view.HasText("第一条排队消息") || !view.HasText("第二条排队消息") {
		t.Fatalf("expanded queue did not render both rows: %v", view.Texts())
	}
}

func TestQueueUpdateDoesNotClearANewerEditDraft(t *testing.T) {
	state := &queueDockState{EditingID: "q2", EditText: "尚未保存的新草稿"}
	clearQueueEditIfUnchanged(state, "q1", "已提交的旧文本")
	if state.EditingID != "q2" || state.EditText != "尚未保存的新草稿" {
		t.Fatalf("late q1 success erased q2's edit: %+v", state)
	}

	// The exact edit that was accepted may clear, but only while it is still
	// the editor's current value.
	state.EditingID, state.EditText = "q1", "已提交文本"
	clearQueueEditIfUnchanged(state, "q1", "已提交文本")
	if state.EditingID != "" || state.EditText != "" {
		t.Fatalf("accepted unchanged edit was not cleared: %+v", state)
	}
	state.EditingID, state.EditText = "q1", "用户继续输入"
	clearQueueEditIfUnchanged(state, "q1", "已提交文本")
	if state.EditingID != "q1" || state.EditText != "用户继续输入" {
		t.Fatalf("late success erased a newer revision of the same edit: %+v", state)
	}
}

func TestQueueDockRendersNothingWhenEmpty(t *testing.T) {
	a := &desktop{}
	view := ui.NewTester(func(c *ui.Context) { a.queueDock(c) }, 400, 200)
	if texts := view.Texts(); len(texts) != 0 {
		t.Fatalf("empty inbox rendered %v", texts)
	}
}
