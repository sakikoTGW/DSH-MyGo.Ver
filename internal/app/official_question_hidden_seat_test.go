package app

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

const hiddenSeatSession = "question-dismissal-parity"
const hiddenSeatFirstCall = "official-call-id"

// The view renders the real composer and tool row. It deliberately does not
// reproduce their pending/Hidden selection conditions in this test fixture.
func hiddenSeatNativeView(a *desktop, callID string) *ui.Tester {
	// The fixture's channel is for dismissal receipts. As in the focus
	// fixture, keep unrelated model and permission requests off that channel.
	a.settings.modelsClient, a.settings.modelsLoaded, a.settings.permissionsLoaded = a.client, true, true
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Gap(16).Children(func() {
			if callID != "" {
				a.toolView(c, transcriptMessage{ID: "hidden-seat-tool", Tool: &toolRecord{CallID: callID, Name: "ask_user_question", Status: "done"}})
			}
			ui.Spacer(c)
			a.composer(c)
		})
	}, 1000, 850)
	view.SetLocale("zh-CN")
	view.Frame()
	return view
}

func hiddenSeatQuestion(callID, text string) *interaction {
	return &interaction{ID: callID, Label: "DSH 需要你回答", Questions: []questionForm{{ID: callID + "-question", Header: "隐藏问题席位验收", Question: text}}}
}

func hiddenSeatClose(t *testing.T, view *ui.Tester, gesture string) {
	t.Helper()
	if gesture == "enter" {
		focusQuestionSubmissionOption(t, view, "收起问题面板")
		view.Key(0, ui.KeyEnter)
	} else if err := view.Click("收起问题面板"); err != nil {
		t.Fatal(err)
	}
}

func hiddenSeatImage(t *testing.T, name string, view *ui.Tester) {
	t.Helper()
	dir := os.Getenv("DSH_QUESTION_HIDDEN_SEAT_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, view.Image()); err != nil {
		t.Fatal(err)
	}
}

func hiddenSeatAssertHostStillWaiting(t *testing.T, journal string) {
	t.Helper()
	data, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	dismissals := 0
	for _, line := range bytes.Split(bytes.TrimSpace(data), []byte("\n")) {
		var record struct {
			Request struct {
				Op     string `json:"op"`
				CallID string `json:"callId"`
			} `json:"request"`
			Pending       bool   `json:"pending"`
			RejectionCode string `json:"rejectionCode"`
		}
		if err := json.Unmarshal(line, &record); err != nil {
			t.Fatal(err)
		}
		if record.Request.Op != "dismiss-question" {
			continue
		}
		if record.Request.CallID != hiddenSeatFirstCall || !record.Pending || record.RejectionCode != "" {
			t.Fatalf("hiding changed the live Host question: %s", line)
		}
		dismissals++
	}
	if dismissals != 1 {
		t.Fatalf("got %d Host dismissals, want exactly one: %s", dismissals, data)
	}
}

func TestQuestionHiddenSeatNativeQueuedHandoff(t *testing.T) {
	for _, nextKind := range []string{"question", "approval"} {
		for _, gesture := range []string{"click", "enter"} {
			t.Run(nextKind+"-"+gesture, func(t *testing.T) {
				client, journal := questionDismissalParityBridge(t, "keyed")
				updates := make(chan func(), 4)
				a := &desktop{ctx: t.Context(), client: client, sessionID: hiddenSeatSession, running: map[string]bool{}, runtimeUI: func(update func()) { updates <- update }}
				first := hiddenSeatQuestion(hiddenSeatFirstCall, "隐藏前的第一条问题")
				first.Questions[0].Custom = "保留在原卡上的草稿"
				a.enqueueInteraction(a.sessionID, first)
				event := dsh.Event{Type: nextKind, SessionID: a.sessionID, CallID: "next-seat", ToolName: "shell", Reason: "等待接位的授权请求"}
				text := event.Reason
				if nextKind == "question" {
					event.Questions = json.RawMessage(`[{"id":"next","question":"等待接位的第二条问题"}]`)
					text = "等待接位的第二条问题"
				}
				a.applyEvent(event)
				next := a.findInteraction(a.sessionID, event.CallID)
				view := hiddenSeatNativeView(a, hiddenSeatFirstCall)
				hiddenSeatImage(t, nextKind+"-"+gesture+"-before.png", view)
				hiddenSeatClose(t, view, gesture)
				if first.Hidden || !first.Submitting || a.pending[a.sessionID] != first {
					t.Fatalf("close moved the seat before Host acknowledgement: %+v", first)
				}
				applyQuestionDismissalParityUpdate(t, updates)
				view.Frame()
				hiddenSeatImage(t, nextKind+"-"+gesture+"-after-hide.png", view)
				hiddenSeatAssertHostStillWaiting(t, journal)
				if !first.Hidden || first.Submitting || a.findInteraction(a.sessionID, first.ID) != first || first.Questions[0].Custom != "保留在原卡上的草稿" {
					t.Fatalf("hide discarded or changed the live question draft: %+v", first)
				}
				if a.pending[a.sessionID] != next || !view.HasText(text) || view.HasText("隐藏前的第一条问题") {
					t.Fatalf("hidden keyed question blocked the queued %s: current=%+v next=%p texts=%v", nextKind, a.pending[a.sessionID], next, view.Texts())
				}
				if view.HasText("1 个请求在等待回答") {
					t.Fatalf("a hidden question was counted as a visible waiting request: %v", view.Texts())
				}
			})
		}
	}
}

func TestQuestionHiddenSeatNativeLateArrival(t *testing.T) {
	client, journal := questionDismissalParityBridge(t, "keyed")
	updates := make(chan func(), 4)
	a := &desktop{ctx: t.Context(), client: client, sessionID: hiddenSeatSession, running: map[string]bool{}, runtimeUI: func(update func()) { updates <- update }}
	first := hiddenSeatQuestion(hiddenSeatFirstCall, "先隐藏再接收新问题")
	a.enqueueInteraction(a.sessionID, first)
	view := hiddenSeatNativeView(a, hiddenSeatFirstCall)
	hiddenSeatClose(t, view, "click")
	applyQuestionDismissalParityUpdate(t, updates)
	view.Frame()
	if !first.Hidden || a.findInteraction(a.sessionID, first.ID) != first || view.HasText(first.Questions[0].Question) {
		t.Fatalf("the only hidden question was lost or still rendered: %+v texts=%v", first, view.Texts())
	}
	a.applyEvent(dsh.Event{Type: "question", SessionID: a.sessionID, CallID: "late-seat", Questions: json.RawMessage(`[{"id":"late","question":"隐藏后才到达的问题"}]`)})
	view.Frame()
	hiddenSeatImage(t, "late-arrival.png", view)
	hiddenSeatAssertHostStillWaiting(t, journal)
	if !view.HasText("隐藏后才到达的问题") || a.pending[a.sessionID] == first || a.findInteraction(a.sessionID, first.ID) != first {
		t.Fatalf("hidden-only ownership blocked a newly arriving card: current=%+v texts=%v", a.pending[a.sessionID], view.Texts())
	}
}

func TestQuestionHiddenSeatNativeResolveSkipsHidden(t *testing.T) {
	a := &desktop{sessionID: hiddenSeatSession, running: map[string]bool{}}
	current := hiddenSeatQuestion("current", "即将解决的问题")
	hidden := hiddenSeatQuestion("hidden", "已经隐藏的问题")
	hidden.Hidden = true
	next := hiddenSeatQuestion("next", "跳过隐藏卡后的下一问题")
	last := hiddenSeatQuestion("last", "仍排在最后的问题")
	a.pending = map[string]*interaction{a.sessionID: current}
	a.pendingQueue = map[string][]*interaction{a.sessionID: {hidden, next, last}}
	view := hiddenSeatNativeView(a, hidden.ID)
	a.applyEvent(dsh.Event{Type: "question-resolved", SessionID: a.sessionID, CallID: current.ID})
	view.Frame()
	hiddenSeatImage(t, "resolve-skips-hidden.png", view)
	if a.pending[a.sessionID] != next || !view.HasText(next.Questions[0].Question) || !view.HasText("1 个请求在等待回答") || a.findInteraction(a.sessionID, hidden.ID) != hidden {
		t.Fatalf("resolve promoted a hidden card or changed visible FIFO/count: current=%+v texts=%v", a.pending[a.sessionID], view.Texts())
	}
	a.applyEvent(dsh.Event{Type: "question-resolved", SessionID: a.sessionID, CallID: next.ID})
	view.Frame()
	if a.pending[a.sessionID] != last || !view.HasText(last.Questions[0].Question) {
		t.Fatalf("visible FIFO changed after skipping hidden ownership: current=%+v texts=%v", a.pending[a.sessionID], view.Texts())
	}
}

func TestQuestionHiddenSeatNativeToolRowReopen(t *testing.T) {
	a := &desktop{sessionID: hiddenSeatSession, running: map[string]bool{}}
	hidden := hiddenSeatQuestion("hidden", "原工具行重新打开的问题")
	hidden.Hidden, hidden.Minimized = true, true
	hidden.Questions[0].Custom = "重开后保留的草稿"
	current := hiddenSeatQuestion("current", "重开期间保留的当前问题")
	next := hiddenSeatQuestion("next", "仍在后面的请求")
	a.pending = map[string]*interaction{a.sessionID: current}
	a.pendingQueue = map[string][]*interaction{a.sessionID: {hidden, next}}
	view := hiddenSeatNativeView(a, hidden.ID)
	hiddenSeatImage(t, "tool-row-before-reopen.png", view)
	if err := view.Click("回答"); err != nil {
		t.Fatalf("hidden queued question lost its original tool-row reopen action: %v; texts=%v", err, view.Texts())
	}
	view.Frame()
	hiddenSeatImage(t, "tool-row-reopened.png", view)
	if a.pending[a.sessionID] != hidden || hidden.Hidden || hidden.Minimized || hidden.Questions[0].Custom != "重开后保留的草稿" || !view.HasText(hidden.Questions[0].Question) || !view.HasText("2 个请求在等待回答") {
		t.Fatalf("tool-row reopen did not restore its card/draft/queue: current=%+v hidden=%+v texts=%v", a.pending[a.sessionID], hidden, view.Texts())
	}
	a.applyEvent(dsh.Event{Type: "question-resolved", SessionID: a.sessionID, CallID: hidden.ID})
	view.Frame()
	if a.pending[a.sessionID] != current || !view.HasText(current.Questions[0].Question) || a.findInteraction(a.sessionID, next.ID) != next {
		t.Fatalf("reopening lost the displaced visible card or its FIFO position: current=%+v texts=%v", a.pending[a.sessionID], view.Texts())
	}
}

func TestQuestionHiddenSeatNativeQueuedWaitIdentity(t *testing.T) {
	a := &desktop{sessionID: hiddenSeatSession, running: map[string]bool{}}
	hidden := hiddenSeatQuestion("hidden-wait", "隐藏期间到期后仍能回答的问题")
	hidden.Hidden = true
	hidden.Questions[0].Custom = "计时结束仍保留的草稿"
	current := hiddenSeatQuestion("current", "计时期间保持可见的问题")
	a.pending = map[string]*interaction{a.sessionID: current}
	a.pendingQueue = map[string][]*interaction{a.sessionID: {hidden}}
	view := hiddenSeatNativeView(a, hidden.ID)
	a.applyEvent(dsh.Event{Type: "question-wait", SessionID: a.sessionID, CallID: hidden.ID, RemainingMs: 10000})
	deadline := hidden.Deadline
	if !hidden.Timed || deadline.IsZero() || a.findInteraction(a.sessionID, hidden.ID) != hidden {
		t.Fatalf("queued hidden identity did not receive its Host wait frame: %+v", hidden)
	}
	// Headless has no native Window.Update loop. Advance native UI time and
	// invoke the same production expiry entry deterministically; this does not
	// claim to exercise the platform timer scheduler or Host timeout transport.
	view.Advance(11 * time.Second)
	a.questionCountdownExpiredAt(hidden, deadline.Add(time.Second))
	view.Frame()
	if !hidden.Continued || !hidden.Hidden || !hidden.Deadline.IsZero() || hidden.Questions[0].Custom != "计时结束仍保留的草稿" || a.pending[a.sessionID] != current || !view.HasText(current.Questions[0].Question) {
		t.Fatalf("hidden expiry changed its draft, hidden ownership, or visible seat: hidden=%+v current=%+v texts=%v", hidden, a.pending[a.sessionID], view.Texts())
	}
	hiddenSeatImage(t, "hidden-wait-expired.png", view)
	if err := view.Click("回答"); err != nil {
		t.Fatalf("expired hidden question no longer reopens through its original tool row: %v; texts=%v", err, view.Texts())
	}
	view.Frame()
	hiddenSeatImage(t, "hidden-wait-reopened.png", view)
	if a.pending[a.sessionID] != hidden || !view.HasText("已继续工作，仍可回答") || !view.HasText(hidden.Questions[0].Question) {
		t.Fatalf("reopened timed question lost its continued state: hidden=%+v texts=%v", hidden, view.Texts())
	}
	a.applyEvent(dsh.Event{Type: "question-resolved", SessionID: a.sessionID, CallID: hidden.ID})
	view.Frame()
	if a.findInteraction(a.sessionID, hidden.ID) != nil || a.pending[a.sessionID] != current {
		t.Fatalf("settling hidden identity cleared another live card: current=%+v texts=%v", a.pending[a.sessionID], view.Texts())
	}
}
