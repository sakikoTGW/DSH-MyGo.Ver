package app

import (
	"encoding/json"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
)

func planReviewFixture(t *testing.T, callID, title string) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal([]map[string]any{{
		"id": "plan-review", "header": "Plan review", "question": "Approve this plan and leave plan mode?",
		"detail":  "# " + title + "\n\n先核对协议，再实现界面。\n\n- 解析 intent\n- 验证计划审批",
		"options": []map[string]string{{"label": "Keep planning"}, {"label": "Ship exactly this", "description": "Execute the reviewed plan"}},
		"intent":  map[string]string{"kind": "plan-review", "approve": "Ship exactly this", "callId": callID},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestQuestionPlanIntentParsingAndFallback(t *testing.T) {
	p := questionInteraction("request-1", planReviewFixture(t, "exit-1", "实现计划"))
	if p == nil || p.Questions[0].Intent == nil {
		t.Fatal("question parser discarded intent")
	}
	q := p.Questions[0]
	if q.Intent.Kind != "plan-review" || q.Intent.Approve != "Ship exactly this" || q.Intent.CallID != "exit-1" || !strings.HasPrefix(q.Detail, "# 实现计划") {
		t.Fatalf("intent or reviewed detail lost: %+v", q)
	}
	for _, tc := range []struct{ name, raw string }{
		{"plain", `[{"id":"q","question":"Choose","options":[{"label":"A"}]}]`},
		{"unknown", `[{"id":"q","question":"Choose","detail":"# Plan","options":[{"label":"A"}],"intent":{"kind":"future-kind","approve":"A"}}]`},
		{"missing-plan", `[{"id":"q","question":"Choose","options":[{"label":"A"}],"intent":{"kind":"plan-review","approve":"A"}}]`},
		{"missing-approve", `[{"id":"q","question":"Choose","detail":"# Plan","options":[{"label":"A"}],"intent":{"kind":"plan-review","approve":"B"}}]`},
		{"multi-select", `[{"id":"q","question":"Choose","detail":"# Plan","multiSelect":true,"options":[{"label":"A"}],"intent":{"kind":"plan-review","approve":"A"}}]`},
		{"larger-options", `[{"id":"q","question":"Choose","detail":"# Plan","options":[{"label":"A"},{"label":"B"},{"label":"C"}],"intent":{"kind":"plan-review","approve":"A"}}]`},
		{"batch", `[{"id":"q","question":"Choose","detail":"# Plan","options":[{"label":"A"}],"intent":{"kind":"plan-review","approve":"A"}},{"id":"other","question":"Other"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pending := questionInteraction("request", json.RawMessage(tc.raw))
			view := interactionCardView(&desktop{}, pending, 900, 700)
			view.SetLocale("zh-CN")
			view.Frame()
			if view.HasText("批准执行") || !view.HasText("补充回答") {
				t.Fatalf("generic question fallback lost: %q", view.Texts())
			}
		})
	}
}

func TestPlanReviewPanelActionsAndHeadlessFrame(t *testing.T) {
	for _, height := range []float32{540, 800} {
		a := &desktop{sessionID: "review"}
		p := questionInteraction("request-1", planReviewFixture(t, "exit-1", "实现计划"))
		q := &p.Questions[0]
		q.Detail += strings.Repeat("\n\n这是用于验证滚动和底部操作可达的长计划内容。", 50)
		q.Options[0].Selected = true
		q.Custom, q.Skipped = "old answer", true
		view := interactionCardView(a, p, 900, height)
		view.SetLocale("zh-CN")
		view.Frame()
		for _, text := range []string{"计划审阅", "实现计划", "要求修改", "批准执行", "解析 intent"} {
			if !view.HasText(text) {
				t.Fatalf("height=%v: missing %q: %q", height, text, view.Texts())
			}
		}
		if view.HasText("补充回答") || view.HasText("跳过") || view.HasText("提交回答") {
			t.Fatalf("plan review rendered generic question controls: %q", view.Texts())
		}
		if button, ok := view.Find("批准执行"); !ok || button.Y+button.H > height {
			t.Fatalf("height=%v: approval action outside the window: %+v", height, button)
		}
		if err := view.Click("批准执行"); err != nil {
			t.Fatal(err)
		}
		answers, ready := questionAnswers(p)
		payload, err := json.Marshal(map[string]any{"answers": answers})
		if err != nil || !ready || string(payload) != `{"answers":[{"id":"plan-review","selected":["Ship exactly this"]}]}` {
			t.Fatalf("approval answer must use the named option verbatim: %s ready=%v err=%v", payload, ready, err)
		}
		if p.Hidden {
			t.Fatal("approval hid a request before Host acknowledgement")
		}
		view.Frame()
		if height == 800 {
			path := os.Getenv("DSH_PLAN_REVIEW_SCREENSHOT")
			if path == "" {
				path = filepath.Join(t.ArtifactDir(), "plan-review.png")
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			file, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(file, view.Image()); err != nil {
				_ = file.Close()
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			t.Logf("plan review screenshot: %s", path)
		}
	}
	t.Run("request-changes-requires-host-acknowledgement", func(t *testing.T) {
		a := &desktop{sessionID: "review"}
		p := questionInteraction("request-1", planReviewFixture(t, "exit-1", "实现计划"))
		a.pending = map[string]*interaction{a.sessionID: p}
		view := interactionCardView(a, p, 900, 700)
		view.SetLocale("zh-CN")
		if err := view.Click("要求修改"); err != nil {
			t.Fatal(err)
		}
		view.Frame()
		if p.Hidden || p.Submitting || a.focusInput || a.pending[a.sessionID] != p || !strings.Contains(p.Notice, "无法结束计划审阅") || !view.HasText("无法结束计划审阅") {
			t.Fatalf("unconfirmed dismissal must stay visible and pending: hidden=%v submitting=%v focus=%v notice=%s", p.Hidden, p.Submitting, a.focusInput, p.Notice)
		}
		if _, ready := questionAnswers(p); ready {
			t.Fatal("request changes fabricated an answer")
		}
	})
	t.Run("keyed-dismiss-hides-only-after-host-acknowledgement", func(t *testing.T) {
		a := &desktop{sessionID: "review", pending: map[string]*interaction{}}
		p := questionInteraction("request-1", planReviewFixture(t, "exit-1", "实现计划"))
		a.enqueueInteraction(a.sessionID, p)
		a.finishPlanReviewDismiss(a.sessionID, p, true, nil)
		if !p.Hidden || a.pending[a.sessionID] != p || !a.focusInput {
			t.Fatalf("keyed hide changed request state: hidden=%v pending=%+v focus=%v", p.Hidden, a.pending[a.sessionID], a.focusInput)
		}
	})
	t.Run("unkeyed-dismiss-removes-host-cancelled-request", func(t *testing.T) {
		a := &desktop{sessionID: "review", pending: map[string]*interaction{}}
		p := questionInteraction("request-1", planReviewFixture(t, "exit-1", "实现计划"))
		a.enqueueInteraction(a.sessionID, p)
		a.finishPlanReviewDismiss(a.sessionID, p, false, nil)
		if a.pending[a.sessionID] != nil || !a.focusInput {
			t.Fatalf("cancelled request remained pending: pending=%+v focus=%v", a.pending[a.sessionID], a.focusInput)
		}
	})
	t.Run("host-rejection-remains-visible-and-pending", func(t *testing.T) {
		a := &desktop{sessionID: "review", pending: map[string]*interaction{}}
		p := questionInteraction("request-1", planReviewFixture(t, "exit-1", "实现计划"))
		a.enqueueInteraction(a.sessionID, p)
		a.finishPlanReviewDismiss(a.sessionID, p, false, errors.New("unknown or no longer pending question"))
		view := interactionCardView(a, p, 900, 700)
		view.SetLocale("zh-CN")
		view.Frame()
		if p.Hidden || p.Submitting || a.pending[a.sessionID] != p || !view.HasText("unknown or no longer pending question") {
			t.Fatalf("Host failure was not visible without clearing pending: hidden=%v submitting=%v pending=%+v texts=%q", p.Hidden, p.Submitting, a.pending[a.sessionID], view.Texts())
		}
	})
}

func TestPlanDocumentSubmissionCloseAndHistoryRestore(t *testing.T) {
	dir := t.TempDir()
	a := rightbarPersistenceDesktop(t, dir)
	a.project.Path, a.sessionID = filepath.Join(dir, "project"), "review"
	first := dsh.Event{Type: "question", SessionID: a.sessionID, CallID: "request-1", Questions: planReviewFixture(t, "exit-1", "第一个计划")}
	a.applyEvent(first)
	state := a.rightbarPanelOwner()
	tab := state.active()
	if tab == nil || tab.kind != "plan" || !a.rightbarPaneOpen() || planDocumentFromTab(tab).Title != "第一个计划" {
		t.Fatalf("new submission did not open the plan document: %+v", tab)
	}
	firstID := tab.id
	second := dsh.Event{Type: "question", SessionID: a.sessionID, CallID: "request-2", Questions: planReviewFixture(t, "exit-2", "第二个计划")}
	a.applyEvent(second)
	if len(state.tabs) != 2 || state.active().id == firstID {
		t.Fatalf("new plan replaced earlier submission: %+v", state.tabs)
	}
	secondID := state.active().id
	if !a.removeRightbarRecord(state, secondID) {
		t.Fatal("could not close second plan")
	}
	a.rightbarDockCommit(state)
	a.applyEvent(second)
	if len(state.tabs) != 1 {
		t.Fatal("duplicate question reopened a closed document")
	}
	// An actual restart reads the existing sidebar snapshot, including the
	// submitted Markdown, without requiring a Host or a currently loaded row.
	restarted := rightbarPersistenceDesktop(t, dir)
	restarted.project.Path, restarted.sessionID = a.project.Path, a.sessionID
	restored := restarted.rightbarPanelOwner()
	if len(restored.tabs) != 1 || planDocumentFromTab(restored.tabs[0]).Title != "第一个计划" || planDocumentFromTab(restored.tabs[0]).Markdown != planDocumentFromTab(state.tabs[0]).Markdown {
		t.Fatalf("submitted plan document did not survive restart: %+v; %s", restored.tabs, restarted.storageError)
	}
	second.Status = "open" // bridge snapshot restoration, not a new submission
	restarted.applyEvent(second)
	if len(restored.tabs) != 1 {
		t.Fatal("restored pending question reopened a closed document")
	}
	view := renderRightbar(restarted)
	view.SetLocale("zh-CN")
	view.Frame()
	if !view.HasText("第一个计划") || !view.HasText("解析 intent") {
		t.Fatalf("restored document did not render Markdown: %q", view.Texts())
	}
}
