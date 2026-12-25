package app

import (
	"context"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

type goalTestCall struct {
	method string
	args   []any
	answer chan goalTestAnswer
}
type goalTestAnswer struct {
	raw json.RawMessage
	err error
}

func goalTestFixture(t *testing.T) (*goalRecord, *goalDockState, *ui.Tester, <-chan goalTestCall) {
	t.Helper()
	goal := &goalRecord{ID: "goal-one", Revision: 3, Objective: "完成当前桌面端的官方目标栏", Phase: "active", MaxGoalRounds: 8, Activation: "armed"}
	state := newGoalDockState(context.Background(), nil)
	t.Cleanup(func() { _ = state.Close() })
	calls := make(chan goalTestCall, 8)
	call := func(ctx context.Context, method string, args []any) (json.RawMessage, error) {
		request := goalTestCall{method: method, args: args, answer: make(chan goalTestAnswer, 1)}
		select {
		case calls <- request:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		select {
		case answer := <-request.answer:
			return answer.raw, answer.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(16).Background(c.Theme().Background).Children(func() {
			state.drain(goal)
			goalDockBar(c, goal, &state, true, func(method, objective string) { state.action(goal, method, objective, call) })
		})
	}, 760, 230)
	view.SetLocale("zh-CN")
	return goal, &state, view, calls
}

func goalNextCall(t *testing.T, calls <-chan goalTestCall) goalTestCall {
	t.Helper()
	select {
	case request := <-calls:
		return request
	case <-time.After(10 * time.Second):
		t.Fatal("goal action did not reach its Host transport")
	}
	return goalTestCall{}
}

func goalFinish(t *testing.T, state *goalDockState, view *ui.Tester, request goalTestCall, raw string, err error) {
	t.Helper()
	request.answer <- goalTestAnswer{json.RawMessage(raw), err}
	select {
	case reply := <-state.replies:
		state.replies <- reply
	case <-time.After(10 * time.Second):
		t.Fatal("goal Host response did not settle")
	}
	view.Frame()
}

func TestGoalDockControlsFollowActivationAndKeepOfficialGeometry(t *testing.T) {
	goal, _, view, _ := goalTestFixture(t)
	if !view.HasText("进行中的目标") {
		t.Fatalf("missing ongoing label: %v", view.Texts())
	}
	last := float32(0)
	for _, label := range []string{"编辑目标", "清除目标", "暂停目标"} {
		button, ok := view.AccessByRole(ui.RoleButton, label)
		if !ok || button.Disabled || button.Bounds.W != 28 || button.Bounds.H != 28 || button.Bounds.Y != 20 {
			t.Fatalf("%s = %+v, present=%v", label, button, ok)
		}
		if last != 0 && button.Bounds.X-last != 8 {
			t.Fatalf("action gap = %v; want 8", button.Bounds.X-last)
		}
		last = button.Bounds.X + button.Bounds.W
	}
	if last != 739 {
		t.Fatalf("right inset ended at %v; want 739", last)
	}
	goal.Activation = ""
	view.Frame()
	pause, _ := view.AccessByRole(ui.RoleButton, "暂停目标")
	edit, _ := view.AccessByRole(ui.RoleButton, "编辑目标")
	if !pause.Disabled || edit.Disabled {
		t.Fatalf("unknown activation must disable pause only: pause=%+v edit=%+v", pause, edit)
	}
	goal.Activation = "disarmed"
	view.Frame()
	resume, ok := view.AccessByRole(ui.RoleButton, "恢复目标")
	if !view.HasText("待继续的目标") || !ok || resume.Disabled {
		t.Fatalf("disarmed goal cannot resume: %v", view.AccessAll())
	}
	goal.Phase = "paused"
	view.Frame()
	if !view.HasText("已暂停的目标") {
		t.Fatalf("paused label missing: %v", view.Texts())
	}
	goal.Phase, goal.BlockedReason = "blocked", &goalBlockReason{Code: "dependency", Message: "等待可用输入"}
	view.Frame()
	if !view.HasText("受阻的目标") {
		t.Fatalf("blocked label missing: %v", view.Texts())
	}
	goal.Phase = "complete"
	view.Frame()
	if len(view.Texts()) != 0 {
		t.Fatalf("complete goal is still shown: %v", view.Texts())
	}
}

func TestGoalDockInlineEditPreservesMultilineIMEAndFailedDraft(t *testing.T) {
	goal, state, view, calls := goalTestFixture(t)
	if err := view.Click("编辑目标"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.Focused("目标内容") {
		t.Fatal("inline editor did not autofocus")
	}
	field, ok := view.AccessByRole(ui.RoleTextField, "目标内容")
	if !ok || !field.Multiline || field.Value != goal.Objective {
		t.Fatalf("prefilled field = %+v", field)
	}
	view.Command("selectAll")
	view.Type("第一行")
	view.Key(ui.Shift, ui.KeyEnter)
	view.Type("第二行")
	view.Frame()
	if state.draft != "第一行\n第二行" {
		t.Fatalf("Shift+Enter lost newline: %q", state.draft)
	}
	view.Compose("输入法", 3)
	view.Key(0, ui.KeyEnter)
	select {
	case request := <-calls:
		t.Fatalf("IME Enter submitted %s", request.method)
	default:
	}
	view.Compose("", 0)
	view.Key(0, ui.KeyRight)
	view.Key(0, ui.KeyEnter)
	request := goalNextCall(t, calls)
	if request.method != "edit" {
		t.Fatalf("Enter method = %s", request.method)
	}
	ref, ok := request.args[0].(goalReference)
	if !ok || ref != goal.ref() {
		t.Fatalf("edit lost current CAS ref: %#v", request.args)
	}
	if got := request.args[1].(map[string]any)["objective"]; got != "第一行\n第二行" {
		t.Fatalf("edit objective = %q", got)
	}
	goalFinish(t, state, view, request, "", &dsh.RequestError{Code: "GOAL_STALE_REVISION", Message: "目标版本已更新"})
	if !view.Focused("目标内容") || state.draft != "第一行\n第二行" || !view.HasText("目标版本已更新 (GOAL_STALE_REVISION)") {
		t.Fatalf("failed edit lost draft/error: draft=%q, texts=%v", state.draft, view.Texts())
	}
	if _, ok := view.AccessByRole(ui.RoleAlert, "目标版本已更新 (GOAL_STALE_REVISION)"); !ok {
		t.Fatal("goal mutation failure is not announced as an alert")
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleTextField, "目标内容"); ok {
		t.Fatal("Escape did not cancel inline editing")
	}
	if goal.Objective != "完成当前桌面端的官方目标栏" {
		t.Fatal("canceled draft changed the durable objective")
	}
}

func TestGoalDockEmptyEditAndPendingActionsDoNotSubmit(t *testing.T) {
	_, state, view, calls := goalTestFixture(t)
	if err := view.Click("编辑目标"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Command("selectAll")
	view.Type("   ")
	view.Frame()
	button, _ := view.AccessByRole(ui.RoleButton, "保存目标")
	if !button.Disabled {
		t.Fatal("blank save is enabled")
	}
	view.Key(0, ui.KeyEnter)
	select {
	case request := <-calls:
		t.Fatalf("blank edit submitted: %+v", request)
	default:
	}
	view.Key(0, ui.KeyEscape)
	view.Frame()
	if err := view.Click("清除目标"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	request := goalNextCall(t, calls)
	for _, label := range []string{"编辑目标", "清除目标", "暂停目标"} {
		button, _ := view.AccessByRole(ui.RoleButton, label)
		if !button.Disabled {
			t.Fatalf("pending %s remained enabled", label)
		}
	}
	_ = view.Click("清除目标")
	select {
	case duplicate := <-calls:
		t.Fatalf("pending clear repeated: %+v", duplicate)
	default:
	}
	goalFinish(t, state, view, request, `{"id":"goal-one","revision":4}`, nil)
	if len(view.Texts()) != 0 {
		t.Fatalf("successful clear waits for a late projection: %v", view.Texts())
	}
}

func TestGoalDockRejectsAnUnacknowledgedMutation(t *testing.T) {
	for _, response := range []string{`{}`, `{"id":"goal-one","revision":5}`} {
		t.Run(response, func(t *testing.T) {
			_, state, view, calls := goalTestFixture(t)
			if err := view.Click("清除目标"); err != nil {
				t.Fatal(err)
			}
			request := goalNextCall(t, calls)
			goalFinish(t, state, view, request, response, nil)
			if !view.HasText("完成当前桌面端的官方目标栏") || !view.HasText("Invalid goal response (native/invalid-response)") {
				t.Fatalf("invalid Host acknowledgement falsely cleared goal: %v", view.Texts())
			}
		})
	}
}

func TestGoalRecordKeepsCASAndSeparatesLiveActivationFromProjection(t *testing.T) {
	var transcript transcript
	transcript.applySnapshot(json.RawMessage(`{"projections":{"asOfSeq":5,"values":{"goal":{"goal":{"id":"goal-one","revision":3,"objective":"ship","phase":"blocked","maxGoalRounds":8,"blockedReason":{"code":"dependency","message":"need input"}},"roundsStarted":1,"createdAt":1,"updatedAt":2}}}}`))
	goal := transcript.goal
	if goal == nil || goal.ID != "goal-one" || goal.Revision != 3 || goal.MaxGoalRounds != 8 || goal.BlockedReason == nil || goal.BlockedReason.Message != "need input" {
		t.Fatalf("goal projection discarded action fields: %+v", goal)
	}
	goal.Activation, goal.activationVersion = "disarmed", 2
	transcript.replaceGoal(&goalRecord{ID: goal.ID, Revision: 3, Objective: "ship", Phase: "active"}, 6)
	if transcript.goal.Activation != "disarmed" {
		t.Fatal("same-ref snapshot erased live activation")
	}
	transcript.replaceGoal(&goalRecord{ID: goal.ID, Revision: 4, Objective: "edited", Phase: "active"}, 7)
	if transcript.goal.Activation != "" {
		t.Fatal("new durable revision inherited obsolete activation")
	}
	raw, err := json.Marshal(goal)
	if err != nil || strings.Contains(string(raw), "disarmed") || strings.Contains(string(raw), "Activation") {
		t.Fatalf("process activation leaked into durable JSON: %s / %v", raw, err)
	}
}

func TestGoalActivationMatchesSessionAndRevisionAndBeatsOldRead(t *testing.T) {
	goal, state, view, _ := goalTestFixture(t)
	a := &desktop{sessionID: "session-one", transcript: transcript{goal: goal}}
	apply := func(session, id string, revision int, activation string) {
		raw, _ := json.Marshal(map[string]any{"sessionId": session, "goal": map[string]any{"id": id, "revision": revision, "activation": activation}})
		a.applyEvent(dsh.Event{Type: "goal/activation-changed", SessionID: session, Raw: raw})
	}
	apply("other", goal.ID, 3, "disarmed")
	apply("session-one", goal.ID, 2, "disarmed")
	if goal.Activation != "armed" {
		t.Fatal("unrelated activation event changed the current goal")
	}
	apply("session-one", goal.ID, 3, "disarmed")
	state.readEpoch = 1
	state.replies <- goalDockReply{method: "get", ref: goal.ref(), epoch: 1, activationVersion: 0, raw: json.RawMessage(`{"id":"goal-one","revision":3,"activation":"armed"}`)}
	view.Frame()
	if !view.HasText("待继续的目标") {
		t.Fatalf("old activation read overwrote a newer event: %v", view.Texts())
	}
	apply("session-one", goal.ID, 3, "armed")
	view.Frame()
	if !view.HasText("进行中的目标") {
		t.Fatalf("live rearm did not refresh label: %v", view.Texts())
	}
}

func TestGoalActivationConnectionResetDropsOldProcessAuthority(t *testing.T) {
	first, second := &dsh.Client{}, &dsh.Client{}
	goal := &goalRecord{ID: "goal-one", Revision: 3, Objective: "ship", Phase: "active", Activation: "armed", activationOwner: first}
	goal.bindActivationOwner(first)
	if goal.Activation != "armed" {
		t.Fatal("an unchanged connection discarded live authority")
	}
	goal.bindActivationOwner(second)
	if goal.Activation != "" {
		t.Fatal("a new Host connection inherited the old process authority")
	}
	goal.Activation = "disarmed"
	goal.bindActivationOwner(nil)
	if goal.Activation != "" {
		t.Fatal("a disconnected Host kept process activation")
	}
}

func TestGoalHostCallsOfficialAgentContextAndCAS(t *testing.T) {
	client := feedbackFakeBridge(t)
	ref := goalReference{ID: "goal-current", Revision: 17}
	for _, item := range []struct {
		method string
		args   []any
	}{
		{"get", []any{}},
		{"edit", []any{ref, map[string]any{"objective": "new objective"}}},
		{"pause", []any{ref}}, {"resume", []any{ref}}, {"clear", []any{ref}},
	} {
		if _, err := goalRemoteCall(context.Background(), client, "session-one", item.method, item.args); err != nil {
			t.Fatal(err)
		}
		wire := nextFeedbackCall(t, client, "remote", "invoke")
		var envelope struct {
			Namespace, Method string
			Context           struct{ Name, Identity string }
			Args              []json.RawMessage
		}
		if len(wire) != 1 || json.Unmarshal(wire[0], &envelope) != nil || envelope.Namespace != "goals" || envelope.Method != item.method || envelope.Context.Name != "agent" || envelope.Context.Identity != "session-one" {
			t.Fatalf("goal Remote envelope = %s", wire)
		}
		if item.method != "get" {
			var actual goalReference
			if len(envelope.Args) == 0 || json.Unmarshal(envelope.Args[0], &actual) != nil || actual != ref {
				t.Fatalf("%s omitted expected CAS: %s", item.method, wire)
			}
		}
	}
}

func TestGoalDockEvidence(t *testing.T) {
	if os.Getenv("DSH_TASK_GOAL_EVIDENCE_DIR") == "" {
		t.Skip("set DSH_TASK_GOAL_EVIDENCE_DIR to save native screenshots")
	}
	for _, variant := range []string{"dark-ongoing", "light-paused", "dark-editing", "dark-error", "dark-narrow"} {
		goal := &goalRecord{ID: "goal-evidence", Revision: 2, Objective: "让当前任务和目标栏与官方 DSH 保持一致，并完成原生交互验证。", Phase: "active", Activation: "armed"}
		state := newGoalDockState(context.Background(), nil)
		if variant == "light-paused" {
			goal.Phase = "paused"
		}
		if variant == "dark-editing" {
			state.editing, state.draft = true, "让当前任务和目标栏与官方 DSH 保持一致。\n支持编辑、暂停、恢复和清除，并保留多行目标。"
		}
		if variant == "dark-error" {
			state.actionError = "目标版本已更新，请重试 (GOAL_STALE_REVISION)"
		}
		width := 760
		if variant == "dark-narrow" {
			width = 420
		}
		view := ui.NewTester(func(c *ui.Context) {
			if variant == "light-paused" {
				c.SetTheme(ui.LightTheme())
			} else {
				c.SetTheme(workbenchTheme)
			}
			ui.Column(c).Fill().Padding(16).Background(c.Theme().Background).Children(func() { goalDockBar(c, goal, &state, true, func(string, string) {}) })
		}, width, 180)
		view.SetLocale("zh-CN")
		path := filepath.Join(os.Getenv("DSH_TASK_GOAL_EVIDENCE_DIR"), "goalbar-"+variant+".png")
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
		_ = state.Close()
	}
}
