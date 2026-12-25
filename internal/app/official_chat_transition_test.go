package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestChatTransitionSelectionOrdering(t *testing.T) {
	a := readingDesktop(t, nil)
	client := a.client
	model := func(id string) adminRequest {
		return a.modelSelectionRequest(a.sessionID, client, sessionSelectedModel{Provider: "test", Model: id})
	}
	preset := func(id string) adminRequest { return a.agentPresetRequest(a.sessionID, client, id) }
	ack := func(id string) json.RawMessage {
		return json.RawMessage(fmt.Sprintf(`{"selected":{"provider":"test","model":%q}}`, id))
	}
	old, oldPreset := model("old"), preset("old")
	model("new").done(ack("new"), nil)
	preset("new").done(json.RawMessage(`"new"`), nil)
	old.done(ack("old"), nil)
	oldPreset.done(json.RawMessage(`"old"`), nil)
	if a.currentSelectedModel().Model != "new" || a.settings.models.Default.Model != "new" || a.sessionMeta.AgentPreset != "new" {
		t.Errorf("late success reverted choices: model=%q default=%q preset=%q", a.currentSelectedModel().Model, a.settings.models.Default.Model, a.sessionMeta.AgentPreset)
	}
	pending, pendingPreset := model("pending"), preset("pending")
	a.readDisplayMetadata(json.RawMessage(`{"type":"projection","key":"modelSelection","seq":11,"value":{"next":{"provider":"host","model":"confirmed"}}}`))
	a.readDisplayMetadata(json.RawMessage(`{"type":"projection","key":"agentPreset","seq":12,"value":"confirmed"}`))
	pending.done(ack("pending"), nil)
	pendingPreset.done(json.RawMessage(`"pending"`), nil)
	if a.currentSelectedModel().Model != "confirmed" || a.sessionMeta.AgentPreset != "confirmed" {
		t.Errorf("reply overwrote a newer Host projection: %q / %q", a.currentSelectedModel().Model, a.sessionMeta.AgentPreset)
	}
	old, oldPreset = model("old"), preset("old")
	a.showSession(dsh.Session{ID: "other"})
	a.showSession(dsh.Session{ID: "reading"})
	a.notice = "保留当前提示"
	old.done(nil, errors.New("旧请求失败"))
	oldPreset.done(json.RawMessage(`"old"`), nil)
	if a.notice != "保留当前提示" || a.sessionMeta.AgentPreset != "confirmed" {
		t.Errorf("leaving and returning let an old operation change the chat: %s, %q", a.notice, a.sessionMeta.AgentPreset)
	}
	model("requested").done(ack("resolved"), nil)
	if a.currentSelectedModel().Model != "resolved" || a.settings.models.Default.Model != "resolved" {
		t.Errorf("picker ignored the confirmed model %q", a.currentSelectedModel().Model)
	}
	model("bad").done(json.RawMessage(`{}`), nil)
	if a.currentSelectedModel().Model != "resolved" || !strings.Contains(a.notice, "切换模型失败") {
		t.Errorf("unconfirmed model shown as accepted: %q %q", a.currentSelectedModel().Model, a.notice)
	}
}

func TestChatTransitionArchiveToNewDraft(t *testing.T) {
	a := readingDesktop(t, historyMessages(170))
	a.settings.modelsClient = a.client
	a.settings.presets = []agentPresetView{{ID: "default", Name: "默认预设", IsDefault: true}, {ID: "old", Name: "旧会话专用"}}
	a.settings.models.Default = sessionSelectedModel{Provider: "test", Model: "默认模型"}
	a.sessions = []dsh.Session{{ID: "reading", State: "ready"}}
	a.project.SessionID = a.sessionID
	if err := a.store.SetSession(a.project.Path, a.sessionID); err != nil {
		t.Fatal(err)
	}
	a.readDisplayMetadata(json.RawMessage(`{"type":"projection","key":"agentPreset","seq":171,"value":"old"}`))
	a.readDisplayMetadata(json.RawMessage(`{"type":"projection","key":"modelSelection","seq":172,"value":{"next":{"provider":"test","model":"旧会话模型"}}}`))
	a.setComposerDraftText("只属于归档对话的草稿")
	a.readOnlySession = true
	a.notice = readOnlyHistoryNotice
	view := readingView(a, 860, 680)
	if _, err := a.archiveSession("reading", false); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Frame()
	readingShot(t, view, "archive-new")
	if !view.HasText("默认预设") || view.HasText("旧会话专用") || a.currentSelectedModel().Model != "默认模型" || a.draft != "" || a.hasChatHistory() || strings.Contains(a.notice, "只读") {
		t.Errorf("new chat inherited archived content: draft=%q history=%t texts=%q", a.draft, a.hasChatHistory(), view.Texts())
	}
	for _, p := range a.store.Snapshot().Projects {
		if p.Path == a.project.Path && (p.SessionID != "" || p.ComposerDraft("reading").Text != "只属于归档对话的草稿") {
			t.Errorf("archive lost its own draft or remained selected for restart: %q, %q", p.SessionID, p.ComposerDraft("reading").Text)
		}
	}
	a.setComposerDraftText("新会话的内容")
	view.Frame()
	if button, ok := view.AccessByRole(ui.RoleButton, "发送消息 · Ctrl+Enter"); !ok || button.Disabled {
		t.Error("new chat retained the archived read-only lock")
	}
	if !a.activateComposerSession("reading", false) || a.draft != "只属于归档对话的草稿" {
		t.Errorf("returning to old conversation found %q", a.draft)
	}
}

func TestChatTransitionArchiveAfterFirstSend(t *testing.T) {
	for _, cross := range []bool{false, true} {
		t.Run(map[bool]string{false: "same", true: "cross"}[cross], func(t *testing.T) {
			a, first, other := workspaceSwitchFixture(t)
			a.window = nil
			a.running, a.sending = map[string]bool{}, map[string]bool{}
			path := first.Path
			if cross {
				path = other.Path
				a.setComposerDraftText("甲工作区另有草稿")
				if err := a.store.SetDraft(path, "已发送的首条消息"); err != nil {
					t.Fatal(err)
				}
			} else {
				a.setComposerDraftText("已发送的首条消息")
			}
			n := &foregroundSessionNavigation{path: path, client: a.client, create: true, cancel: func() {}, list: &workspaceSessionListRefresh{}}
			a.sessionNavigation = n
			session := dsh.Session{ID: "first-send", CWD: path, State: "ready"}
			a.finishSessionNavigation(n, session, nil, false, false)
			if a.sessionID != session.ID || a.draft != "已发送的首条消息" {
				t.Fatalf("failed to assign first draft %q / %q", a.draft, a.notice)
			}
			for _, p := range a.store.Snapshot().Projects {
				if p.Path == path && (p.ComposerDraft(session.ID).Text != a.draft || p.ComposerDraft("").Text != "") {
					t.Fatal("before acknowledgement the draft should belong only to its new session")
				}
			}
			// Apply the same acknowledgement path as sendCapturedComposer.
			if !a.clearAcceptedComposerSnapshot(a.composerDraftSnapshot()) || !a.flushDraft() {
				t.Fatal("send did not clear the named draft")
			}
			a.sessions = []dsh.Session{session}
			if _, err := a.archiveSession(session.ID, false); err != nil {
				t.Fatal(err)
			}
			if a.draft != "" {
				t.Errorf("archive restored a sent message in the empty composer: %q", a.draft)
			}
			for _, p := range a.store.Snapshot().Projects {
				if p.Path == path && p.ComposerDraft("").Text != "" {
					t.Errorf("sent message will return after restart: %q", p.ComposerDraft("").Text)
				}
				if cross && p.Path == first.Path && p.ComposerDraft("").Text != "甲工作区另有草稿" {
					t.Error("creation consumed another workspace's draft")
				}
			}
		})
	}
}

func TestChatTransitionNarrowPager(t *testing.T) {
	messages := historyMessages(180)
	for i := 180; i < 300; i++ {
		messages = append(messages, dsh.Message{ID: fmt.Sprint(i), Raw: json.RawMessage(fmt.Sprintf(`{"seq":%d,"type":"step/end","data":{"turn":1,"step":1}}`, i))})
	}
	a := readingDesktop(t, messages)
	view := readingView(a, 540, 640)
	if err := view.Click("加载更早的消息"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Frame()
	if !view.HasText("第179条") {
		t.Fatalf("newest visible message missing after paging from a hidden tail: %q", view.Texts())
	}
	scrollReading(t, view, -240)
	jump, ok := view.AccessByRole(ui.RoleButton, "回到底部")
	if !ok {
		t.Fatal("missing jump")
	}
	var label string
	for i := 179; i >= 100; i-- {
		s := fmt.Sprintf("第%d条", i)
		if r, found := view.Find(s); found && r.Y > 100 && r.Y < 500 {
			label = s
			scrollReading(t, view, r.Y+r.H/2-jump.Bounds.Y-jump.Bounds.H/2)
			break
		}
	}
	view.Frame()
	readingShot(t, view, "narrow-pager")
	r, found := view.Find(label)
	jump, ok = view.AccessByRole(ui.RoleButton, "回到底部")
	if !ok || !found || r.Y > jump.Bounds.Y+jump.Bounds.H || r.Y+r.H < jump.Bounds.Y {
		t.Fatalf("could not align message %q %+v with jump %+v", label, r, jump.Bounds)
	}
	if jump.Bounds.X < r.X+r.W+16 {
		t.Errorf("narrow jump covers the question bubble: %q %+v, jump %+v", label, r, jump.Bounds)
	}
	for range 3 {
		scrollReading(t, view, -100000)
	}
	if !view.HasText("第0条") {
		t.Errorf("first message unreachable: %q", view.Texts())
	}
	if err := view.Click("回到底部"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("第179条") {
		t.Error("jump did not return to newest visible turn")
	}
}

func TestChatTransitionReadOnlyAfterDismiss(t *testing.T) {
	a := readingDesktop(t, readingMessages(2))
	a.readOnlySession = true
	a.notice = readOnlyHistoryNotice
	view := readingView(a, 740, 640)
	if err := view.Click("关闭通知"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if a.notice != "" {
		t.Fatal("read-only notice did not dismiss")
	}
	view.Type("无法提交的正文")
	view.Frame()
	readingShot(t, view, "read-only")
	if !strings.Contains(strings.Join(view.Texts(), " "), "只读") || a.composerDraftText() != "" {
		t.Errorf("read-only history looks editable after dismiss: draft=%q, %q", a.composerDraftText(), view.Texts())
	}
}
