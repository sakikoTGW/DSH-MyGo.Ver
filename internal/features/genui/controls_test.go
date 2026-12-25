package genui

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func controlsTestSpec(t *testing.T, body string) Spec {
	t.Helper()
	var spec Spec
	if err := json.Unmarshal([]byte(body), &spec); err != nil {
		t.Fatal(err)
	}
	return spec
}

func controlsTestMount(t *testing.T, body string, state *State, actions *[]Action) (*ui.Tester, *Spec) {
	t.Helper()
	spec := controlsTestSpec(t, body)
	opts := Options{State: state}
	if actions != nil {
		opts.OnAction = func(a Action) { *actions = append(*actions, a) }
	}
	tt := ui.NewTester(func(c *ui.Context) { Render(c, spec, opts) }, 700, 1500)
	tt.SetLocale("en-US")
	return tt, &spec
}

func controlsTestClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
}

func controlsTestRead(t *testing.T, tt *ui.Tester, label string) string {
	t.Helper()
	controlsTestClick(t, tt, label)
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Key(ui.Ctrl, ui.KeyC)
	return tt.Clipboard()
}

func controlsTestPayload(t *testing.T, action Action, kind, id string) map[string]any {
	t.Helper()
	if action.Kind != kind || action.ID != id {
		t.Fatalf("action = %+v, want %s/%s", action, kind, id)
	}
	payload, ok := action.Value.(map[string]any)
	if !ok {
		t.Fatalf("payload = %#v", action.Value)
	}
	return payload
}

func TestControlsInputCommitAndIME(t *testing.T) {
	state := NewState()
	var actions []Action
	tt, _ := controlsTestMount(t, `{"items":[{"type":"input","id":"name","label":"Name","action":"save-name"},{"type":"button","label":"Elsewhere","action":"elsewhere"}]}`, state, &actions)
	controlsTestClick(t, tt, "Name")
	// Native IME confirmation is not an action submit.
	tt.Compose("中文", 2)
	tt.Key(0, ui.KeyEnter)
	if len(actions) != 0 {
		t.Fatalf("IME Enter sent %+v", actions)
	}
	tt.Compose("", 0)
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("Ada")
	if state.value("name", nil) != "Ada" || len(actions) != 0 {
		t.Fatalf("draft = %#v, actions %+v", state.value("name", nil), actions)
	}
	tt.Key(0, ui.KeyEnter)
	if len(actions) != 1 {
		t.Fatalf("Enter actions %+v", actions)
	}
	payload := controlsTestPayload(t, actions[0], "change", "save-name")
	if payload["type"] != "input" || payload["value"] != "Ada" || payload["id"] != "name" || payload["submit"] != true || actions[0].Form["name"] != "Ada" {
		t.Fatalf("Enter = %+v", actions[0])
	}
	controlsTestClick(t, tt, "Elsewhere")
	if len(actions) != 2 || actions[1].ID != "elsewhere" {
		t.Fatalf("unchanged blur sent again: %+v", actions)
	}
	controlsTestClick(t, tt, "Name")
	tt.Type(" Lovelace")
	controlsTestClick(t, tt, "Elsewhere")
	if len(actions) != 4 {
		t.Fatalf("edited blur = %+v", actions)
	}
	payload = controlsTestPayload(t, actions[2], "change", "save-name")
	if payload["value"] != "Ada Lovelace" || payload["submit"] != nil {
		t.Fatalf("blur payload %#v", payload)
	}
}

func TestControlsTextareaEditorAndStateRestore(t *testing.T) {
	state := NewState()
	var actions []Action
	tt, spec := controlsTestMount(t, `{"items":[{"type":"textarea","id":"notes","label":"Notes","rows":3,"action":"save-notes"},{"type":"editor","id":"draft","label":"Draft","value":"initial","rows":3},{"type":"submit","label":"Send","action":"send"}]}`, state, &actions)
	controlsTestClick(t, tt, "Notes")
	tt.Type("line one")
	tt.Key(0, ui.KeyEnter)
	tt.Type("line two")
	if len(actions) != 0 || state.value("notes", nil) != "line one\nline two" {
		t.Fatalf("textarea = %#v / %+v", state.value("notes", nil), actions)
	}
	tt.Key(ui.Ctrl, ui.KeyEnter)
	if len(actions) != 1 {
		t.Fatalf("Ctrl+Enter %+v", actions)
	}
	payload := controlsTestPayload(t, actions[0], "change", "save-notes")
	if payload["submit"] != true || payload["value"] != "line one\nline two" {
		t.Fatalf("textarea submit %#v", payload)
	}
	controlsTestClick(t, tt, "Draft")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("edited native draft")
	if state.value("draft", nil) != "edited native draft" || len(actions) != 1 {
		t.Fatalf("editor = %#v / %+v", state.value("draft", nil), actions)
	}
	controlsTestClick(t, tt, "Send")
	if len(actions) != 2 {
		t.Fatalf("submit = %+v", actions)
	}
	if actions[1].Form["draft"] != "edited native draft" || actions[1].Form["notes"] != "line one\nline two" {
		t.Fatalf("form = %#v", actions[1].Form)
	}
	// Updating the author defaults does not overwrite the user's live draft.
	spec.Items[0].Fields["value"] = "replacement"
	tt.Frame()
	if read := controlsTestRead(t, tt, "Notes"); read != "line one\nline two" || state.value("notes", nil) != read {
		t.Fatalf("refresh lost draft: %q", read)
	}
}

func TestControlsSelectSegmentedAndSlider(t *testing.T) {
	state := NewState()
	var actions []Action
	tt, _ := controlsTestMount(t, `{"items":[{"type":"select","id":"city","label":"City","options":["Tokyo","Paris"],"action":"city-change"},{"type":"segmented-control","id":"view","label":"View","options":["List","Grid"],"action":"view-change"},{"type":"slider","id":"volume","label":"Volume","min":0,"max":10,"step":0.5,"value":2,"action":"volume-change"},{"type":"submit","label":"Send","action":"send","groups":["city","view","volume"]}]}`, state, &actions)
	if state.value("city", nil) != nil || state.value("view", nil) != nil || state.value("volume", nil) != "2" {
		t.Fatalf("implicit defaults: %#v", state.values)
	}
	controlsTestClick(t, tt, "City")
	tt.Key(0, ui.KeyDown)
	controlsTestClick(t, tt, "Paris")
	if len(actions) != 1 || state.value("city", nil) != "Paris" {
		t.Fatalf("select %+v / %#v", actions, state.values)
	}
	payload := controlsTestPayload(t, actions[0], "change", "city-change")
	if payload["value"] != "Paris" || payload["id"] != "city" {
		t.Fatalf("select payload %#v", payload)
	}
	controlsTestClick(t, tt, "Grid")
	if len(actions) != 2 || state.value("view", nil) != "Grid" {
		t.Fatalf("segment %+v / %#v", actions, state.values)
	}
	controlsTestClick(t, tt, "Volume")
	tt.Key(0, ui.KeyEnd)
	if state.value("volume", nil) != "10" {
		t.Fatalf("slider End = %#v", state.value("volume", nil))
	}
	tt.Key(0, ui.KeyLeft)
	if state.value("volume", nil) != "9.5" {
		t.Fatalf("slider step = %#v", state.value("volume", nil))
	}
	controlsTestClick(t, tt, "Send")
	last := actions[len(actions)-1]
	payload = controlsTestPayload(t, last, "submit", "send")
	if !reflect.DeepEqual(last.Form, map[string]any{"city": "Paris", "view": "Grid", "volume": "9.5"}) || payload["answered"] != 3 || payload["total"] != 3 {
		t.Fatalf("submit %+v", last)
	}
}

func TestControlsLongSelectScrollsToKeyboardChoice(t *testing.T) {
	state := NewState()
	options := make([]string, 40)
	for i := range options {
		options[i] = fmt.Sprintf("Size %02d", i)
	}
	body, err := json.Marshal(map[string]any{"items": []any{map[string]any{"type": "select", "id": "size", "label": "Size", "options": options, "action": "size-change"}}})
	if err != nil {
		t.Fatal(err)
	}
	var actions []Action
	tt, _ := controlsTestMount(t, string(body), state, &actions)
	controlsTestClick(t, tt, "Size")
	tt.Key(0, ui.KeyDown)
	first, ok := tt.Find("Size 00")
	if !ok {
		t.Fatalf("missing first option: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnd)
	last, ok := tt.Find("Size 39")
	if !ok || last.Y < first.Y || last.Y+last.H > first.Y+260 {
		t.Fatalf("keyboard highlight did not scroll into bounded popup: first=%+v last=%+v", first, last)
	}
	tt.Key(0, ui.KeyEnter)
	if len(actions) != 1 || state.value("size", nil) != "Size 39" || actions[0].Form["size"] != "Size 39" {
		t.Fatalf("long select choice: %+v / %#v", actions, state.values)
	}
}

func TestControlsGroupedAnswersAndDefaults(t *testing.T) {
	state := NewState()
	var actions []Action
	tt, _ := controlsTestMount(t, `{"items":[{"type":"submit","label":"Send","action":"send","groups":["course","features","prefill"]},{"type":"radio","label":"Course","group":"course","options":["Art","Math"],"selected":1,"action":"should-not-send"},{"type":"checkbox","label":"A","group":"features","action":"should-not-send"},{"type":"checkbox","label":"B","group":"features","checked":true},{"type":"input","id":"prefill","label":"Prefill","value":"author default"}]}`, state, &actions)
	if state.value("course", nil) != "Math" || !reflect.DeepEqual(state.value("features", nil), []string{"B"}) {
		t.Fatalf("defaults %#v", state.values)
	}
	controlsTestClick(t, tt, "A")
	controlsTestClick(t, tt, "Art")
	if len(actions) != 0 {
		t.Fatalf("group per-click action %+v", actions)
	}
	controlsTestClick(t, tt, "Send")
	if len(actions) != 1 {
		t.Fatalf("submit %+v", actions)
	}
	payload := controlsTestPayload(t, actions[0], "submit", "send")
	answers := payload["answers"].(map[string]any)
	if answers["course"] != "Art" || !reflect.DeepEqual(answers["features"], []string{"B", "A"}) || actions[0].Form["prefill"] != "author default" {
		t.Fatalf("collected = %+v", actions[0])
	}
	// Snapshot maps must not alias future toggles.
	controlsTestClick(t, tt, "B")
	if !reflect.DeepEqual(answers["features"], []string{"B", "A"}) {
		t.Fatalf("past action mutated: %#v", answers)
	}
}

func TestControlsLocalGradingLocksAndResets(t *testing.T) {
	state := NewState()
	var actions []Action
	tt, _ := controlsTestMount(t, `{"items":[{"type":"radio","label":"Capital","group":"q1","options":["Paris","Rome"],"answer":0,"explanation":"France's capital is Paris."},{"type":"choices","title":"Two plus two","group":"q2","mode":"multi","answer":1,"items":[{"label":"Retired option","disabled":true},{"label":"Four"},{"label":"Five"}]},{"type":"editor","id":"notes","label":"Notes","value":"author notes"},{"type":"submit","label":"Grade","groups":["q1","q2"],"resetAction":"retry"}]}`, state, &actions)
	controlsTestClick(t, tt, "Notes")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("keep this draft")
	controlsTestClick(t, tt, "Rome")
	controlsTestClick(t, tt, "Four")
	controlsTestClick(t, tt, "Grade")
	if len(actions) != 0 || !tt.HasText("得分 1 / 2") || !tt.HasText("正确答案：Paris") || !tt.HasText("France's capital is Paris.") {
		t.Fatalf("grade: %q, actions %+v", tt.Texts(), actions)
	}
	// Clicking a locked answer has no effect.
	r, ok := tt.Find("Paris")
	if !ok {
		t.Fatal("missing locked radio")
	}
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	if state.value("q1", nil) != "Rome" {
		t.Fatalf("locked answer changed: %#v", state.value("q1", nil))
	}
	controlsTestClick(t, tt, "重新作答")
	if len(actions) != 1 || actions[0].ID != "retry" || tt.HasText("得分 1 / 2") {
		t.Fatalf("reset = %+v / %q", actions, tt.Texts())
	}
	if state.value("q1", nil) != nil || state.value("q2", nil) != nil || controlsTestRead(t, tt, "Notes") != "keep this draft" {
		t.Fatalf("reset lost field or kept answers: %#v", state.values)
	}
	// Selecting the same answer as before retry must produce a fresh answer;
	// a stale native radio binding would silently swallow this click.
	controlsTestClick(t, tt, "Rome")
	if state.value("q1", nil) != "Rome" {
		t.Fatalf("retry retained a stale native selection: %#v", state.values)
	}
	controlsTestClick(t, tt, "Paris")
	controlsTestClick(t, tt, "Four")
	controlsTestClick(t, tt, "Grade")
	if !tt.HasText("得分 2 / 2") {
		t.Fatalf("retry grade = %q", tt.Texts())
	}
}

func TestControlsChoicesCapDisabledAndPayload(t *testing.T) {
	state := NewState()
	var actions []Action
	tt, _ := controlsTestMount(t, `{"items":[{"type":"choices","title":"Plan","prompt":"Which plan?","mode":"multi","max":2,"submit":"Confirm","action":"choose","items":[{"label":"Small","hint":"low cost","recommended":true},{"label":"Medium","meta":"balanced"},{"label":"Large"},{"label":"Unavailable","disabled":true,"reason":"No capacity"}]}]}`, state, &actions)
	if badge, ok := tt.Find("推荐"); !ok || badge.W > 80 || badge.H == 0 {
		t.Fatalf("recommended badge stretched or disappeared: %+v", badge)
	}
	controlsTestClick(t, tt, "Small")
	controlsTestClick(t, tt, "Medium")
	r, _ := tt.Find("Large")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	r, _ = tt.Find("Unavailable")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	controlsTestClick(t, tt, "Confirm")
	if len(actions) != 1 {
		t.Fatalf("choice actions %+v", actions)
	}
	payload := controlsTestPayload(t, actions[0], "submit", "choose")
	if payload["question"] != "Which plan?" || payload["mode"] != "multi" || !reflect.DeepEqual(payload["selected"], []string{"Small", "Medium"}) {
		t.Fatalf("choices payload %#v", payload)
	}
	if !tt.HasText("已提交") || !tt.HasText("No capacity") {
		t.Fatalf("choice state %q", tt.Texts())
	}
	controlsTestClick(t, tt, "Small")
	if tt.HasText("已提交") {
		t.Fatal("editing kept submitted status")
	}
	controlsTestClick(t, tt, "Large")
	controlsTestClick(t, tt, "Confirm")
	payload = actions[1].Value.(map[string]any)
	if !reflect.DeepEqual(payload["selected"], []string{"Medium", "Large"}) {
		t.Fatalf("cap did not reopen %#v", payload)
	}
}

func TestControlsLocalAndExplicitDisabled(t *testing.T) {
	state := NewState()
	tt, _ := controlsTestMount(t, `{"items":[{"type":"input","id":"local","label":"Local"},{"type":"checkbox","label":"Check"},{"type":"switch","label":"Toggle"},{"type":"radio","label":"Radio","options":["One","Two"]},{"type":"button","label":"No action"},{"type":"input","id":"blocked","label":"Blocked","disabled":true,"value":"fixed"},{"type":"submit","label":"No send"}]}`, state, nil)
	controlsTestClick(t, tt, "Local")
	tt.Type("draft")
	controlsTestClick(t, tt, "Check")
	controlsTestClick(t, tt, "Toggle")
	controlsTestClick(t, tt, "Two")
	if state.value("local", nil) != "draft" {
		t.Fatalf("local draft %#v", state.values)
	}
	for _, label := range []string{"No action", "Blocked", "No send"} {
		r, ok := tt.Find(label)
		if !ok {
			t.Fatalf("missing %s", label)
		}
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		tt.Type("oops")
	}
	if state.value("blocked", nil) != "fixed" {
		t.Fatal("disabled field accepted input")
	}
	// A nil state is an explicitly read-only native surface.
	var actions []Action
	readonly, _ := controlsTestMount(t, `{"items":[{"type":"input","label":"Read only","action":"edit"},{"type":"button","label":"Blocked action","action":"click"}]}`, nil, &actions)
	for _, label := range []string{"Read only", "Blocked action"} {
		r, _ := readonly.Find(label)
		readonly.ClickAt(r.X+r.W/2, r.Y+r.H/2)
		readonly.Type("x")
		readonly.Key(0, ui.KeyEnter)
	}
	if len(actions) != 0 {
		t.Fatalf("read only sent %+v", actions)
	}
}

func TestControlsNativeTogglePayloads(t *testing.T) {
	state := NewState()
	var actions []Action
	tt, _ := controlsTestMount(t, `{"items":[{"type":"checkbox","label":"Accept","action":"accept"},{"type":"switch","label":"Enabled","action":"enabled"},{"type":"radio","label":"Theme","options":["Light","Dark"],"action":"theme"},{"type":"button","label":"Run","action":"run","tone":"primary","full":true}]}`, state, &actions)
	for _, label := range []string{"Accept", "Enabled", "Dark", "Run"} {
		controlsTestClick(t, tt, label)
	}
	if len(actions) != 4 {
		t.Fatalf("toggles %+v", actions)
	}
	for i, want := range []struct {
		id, typ string
		value   any
	}{{"accept", "checkbox", true}, {"enabled", "switch", true}, {"theme", "radio", "Dark"}, {"run", "button", "Run"}} {
		payload := controlsTestPayload(t, actions[i], "change", want.id)
		key := "value"
		if i < 2 {
			key = "checked"
		}
		if i == 3 {
			key = "label"
		}
		if payload["type"] != want.typ || payload[key] != want.value {
			t.Fatalf("toggle %d %#v", i, payload)
		}
	}
}

func TestControlsHiddenSecretsInvalidAndEnableWhen(t *testing.T) {
	state := NewState()
	var actions []Action
	tt, _ := controlsTestMount(t, `{"items":[{"type":"input","id":"kind","label":"Kind","value":"person"},{"type":"col","when":{"field":"kind","op":"eq","value":"company"},"items":[{"type":"input","id":"tax","label":"Tax","value":"stale"}]},{"type":"input","id":"number","label":"Number","inputType":"number","action":"number"},{"type":"input","id":"password","label":"Password","inputType":"password","value":"must not restore","action":"secret"},{"type":"input","id":"locked","label":"Locked","enableWhen":{"field":"kind","op":"eq","value":"company"}},{"type":"submit","label":"Send","action":"send","groups":["kind","tax"]}]}`, state, &actions)
	if tt.HasText("Tax") || tt.HasText("must not restore") {
		t.Fatalf("hidden/secret rendered %q", tt.Texts())
	}
	controlsTestClick(t, tt, "Number")
	tt.Type("1x")
	tt.Key(0, ui.KeyEnter)
	if len(actions) != 0 || !tt.HasText("请输入有效数字") {
		t.Fatalf("invalid number %+v / %q", actions, tt.Texts())
	}
	controlsTestClick(t, tt, "Password")
	tt.Type("s3cr3t")
	tt.Key(0, ui.KeyEnter)
	if len(actions) != 1 || actions[0].ID != "secret" || actions[0].Form["password"] != nil || state.value("password", nil) != nil {
		t.Fatalf("secret leaked: %+v / %#v", actions, state.values)
	}
	controlsTestClick(t, tt, "Send")
	if len(actions) != 2 {
		t.Fatalf("send %+v", actions)
	}
	if !reflect.DeepEqual(actions[1].Form, map[string]any{"kind": "person"}) {
		t.Fatalf("hidden/secret/invalid submitted %#v", actions[1].Form)
	}
	controlsTestClick(t, tt, "Kind")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("company")
	controlsTestClick(t, tt, "Locked")
	tt.Type("unlocked")
	controlsTestClick(t, tt, "Send")
	if len(actions) != 3 || actions[2].Form["tax"] != "stale" || actions[2].Form["locked"] != "unlocked" {
		t.Fatalf("condition unlock = %+v", actions)
	}
}

func TestControlsHiddenConditionDependencyFixedPoint(t *testing.T) {
	state := NewState()
	var actions []Action
	// Reverse author order deliberately: downstream sees its source only after
	// the hidden-key computation reaches a fixed point, never from stale text.
	tt, _ := controlsTestMount(t, `{"items":[{"type":"input","id":"root","label":"Root","value":"off"},{"type":"input","id":"downstream","label":"Downstream","value":"downstream old","when":{"field":"middle","op":"not-empty"}},{"type":"input","id":"middle","label":"Middle","value":"middle old","when":{"field":"source","op":"not-empty"}},{"type":"col","when":{"field":"root","op":"eq","value":"on"},"items":[{"type":"input","id":"source","label":"Source","value":"source old"}]},{"type":"submit","label":"Send","action":"send","groups":["root","source","middle","downstream"]}]}`, state, &actions)
	for _, label := range []string{"Source", "Middle", "Downstream"} {
		if tt.HasText(label) {
			t.Fatalf("hidden source leaked to %s: %q", label, tt.Texts())
		}
	}
	controlsTestClick(t, tt, "Send")
	if len(actions) != 1 || !reflect.DeepEqual(actions[0].Form, map[string]any{"root": "off"}) {
		t.Fatalf("dependent hidden values submitted: %+v", actions)
	}
	controlsTestClick(t, tt, "Root")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("on")
	for _, label := range []string{"Source", "Middle", "Downstream"} {
		if !tt.HasText(label) {
			t.Fatalf("restored source failed to reveal %s: %q", label, tt.Texts())
		}
	}
	controlsTestClick(t, tt, "Send")
	if len(actions) != 2 || actions[1].Form["source"] != "source old" || actions[1].Form["downstream"] != "downstream old" {
		t.Fatalf("restored dependent values: %+v", actions)
	}
	cycleState := NewState()
	cycle, _ := controlsTestMount(t, `{"items":[{"type":"input","id":"a","label":"Cycle A","value":"old a","when":{"field":"b","op":"empty"}},{"type":"input","id":"b","label":"Cycle B","value":"old b","when":{"field":"a","op":"empty"}}]}`, cycleState, nil)
	_, _, form, _ := controlsCollected(Options{State: cycleState})
	hidden, _ := cycleState.value(controlsHiddenKey, nil).(map[string]bool)
	if !hidden["a"] || !hidden["b"] || len(form) != 0 {
		t.Fatalf("cyclic conditions kept stale submission: mask=%#v form=%#v text=%q", hidden, form, cycle.Texts())
	}
}

func TestControlsTabsAccordionAndDraftIdentity(t *testing.T) {
	state := NewState()
	var actions []Action
	tt, _ := controlsTestMount(t, `{"items":[{"type":"tabs","tabs":[{"label":"First","items":[{"type":"input","id":"first","label":"First field","value":"first default"}]},{"label":"Second","items":[{"type":"input","id":"second","label":"Second field","value":"second default"}]}]},{"type":"accordion","items":[{"title":"Section A","items":[{"type":"text","content":"A content"}]},{"title":"Section B","items":[{"type":"text","content":"B content"}]}]},{"type":"submit","label":"Send","action":"send"}]}`, state, &actions)
	controlsTestClick(t, tt, "First field")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("edited first")
	controlsTestClick(t, tt, "Second")
	if tt.HasText("First field") || !tt.HasText("Second field") {
		t.Fatalf("tab content %q", tt.Texts())
	}
	controlsTestClick(t, tt, "Second field")
	tt.Key(ui.Ctrl, ui.KeyA)
	tt.Type("edited second")
	controlsTestClick(t, tt, "First")
	if read := controlsTestRead(t, tt, "First field"); read != "edited first" || tt.HasText("Second field") {
		t.Fatalf("draft identity %q / %q", read, tt.Texts())
	}
	if !tt.HasText("A content") {
		t.Fatalf("first accordion closed %q", tt.Texts())
	}
	controlsTestClick(t, tt, "Section B")
	tt.Advance(300 * time.Millisecond)
	if tt.HasText("A content") || !tt.HasText("B content") {
		t.Fatalf("accordion exclusive %q", tt.Texts())
	}
	controlsTestClick(t, tt, "Section B")
	tt.Advance(300 * time.Millisecond)
	if tt.HasText("B content") {
		t.Fatal("accordion did not collapse")
	}
	controlsTestClick(t, tt, "Send")
	if len(actions) != 1 || actions[0].Form["first"] != "edited first" || actions[0].Form["second"] != "edited second" {
		t.Fatalf("tab fields %+v", actions)
	}
}

func TestControlsCalendarRangeAndConstraints(t *testing.T) {
	state := NewState()
	var actions []Action
	tt, _ := controlsTestMount(t, `{"items":[{"type":"date-picker","id":"trip","label":"Trip","mode":"range","value":"2026-10-10/2026-10-20","min":"2026-10-01","max":"2026-10-31"},{"type":"submit","label":"Send","action":"send","groups":["trip"]}]}`, state, &actions)
	controlsTestClick(t, tt, "Trip 开始")
	controlsTestClick(t, tt, "October 15, 2026")
	controlsTestClick(t, tt, "Trip 结束")
	controlsTestClick(t, tt, "October 25, 2026")
	if state.value("trip", nil) != "2026-10-15/2026-10-25" {
		t.Fatalf("range %#v / %q", state.value("trip", nil), tt.Texts())
	}
	controlsTestClick(t, tt, "Send")
	if len(actions) != 1 || actions[0].Form["trip"] != "2026-10-15/2026-10-25" {
		t.Fatalf("range submit %+v", actions)
	}
	controlsTestClick(t, tt, "Trip 开始")
	controlsTestClick(t, tt, "Next month")
	controlsTestClick(t, tt, "November 5, 2026")
	if state.value("trip", nil) != "2026-10-15/2026-10-25" || !tt.HasText("日期不在允许范围内") {
		t.Fatalf("max ignored %#v / %q", state.value("trip", nil), tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	controlsTestClick(t, tt, "Trip 结束")
	controlsTestClick(t, tt, "Trip 结束 清除")
	if state.value("trip", nil) != "" {
		t.Fatalf("incomplete range submitted %#v", state.value("trip", nil))
	}
	r, _ := tt.Find("Send")
	tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	if len(actions) != 1 {
		t.Fatalf("incomplete submitted %+v", actions)
	}
}

func TestControlsCopyLinkAndPopover(t *testing.T) {
	state := NewState()
	var actions []Action
	tt, _ := controlsTestMount(t, `{"items":[{"type":"copy","label":"Copy code","text":"one\ntwo\nthree","expandable":true,"previewLines":1},{"type":"link","label":"Docs","href":"https://example.com/docs"},{"type":"link","label":"Unsafe","href":"javascript:alert(1)"},{"type":"link","label":"Plain"},{"type":"popover","label":"Details","content":"Native floating explanation","placement":"right"},{"type":"popover","label":"Hover details","content":"Hover explanation","trigger":"hover","placement":"top"}]}`, state, &actions)
	controlsTestClick(t, tt, "Copy code")
	if tt.Clipboard() != "one\ntwo\nthree" || !tt.HasText("已复制") {
		t.Fatalf("clipboard %q / %q", tt.Clipboard(), tt.Texts())
	}
	controlsTestClick(t, tt, "查看文本")
	if !tt.HasText("three") {
		t.Fatalf("expanded preview %q", tt.Texts())
	}
	controlsTestClick(t, tt, "收起文本")
	if tt.HasText("three") {
		t.Fatal("copy preview did not collapse")
	}
	controlsTestClick(t, tt, "Docs")
	if !slices.Equal(tt.OpenedURLs(), []string{"https://example.com/docs"}) {
		t.Fatalf("opened %#v", tt.OpenedURLs())
	}
	for _, label := range []string{"Unsafe", "Plain"} {
		r, _ := tt.Find(label)
		tt.ClickAt(r.X+r.W/2, r.Y+r.H/2)
	}
	if len(tt.OpenedURLs()) != 1 || len(actions) != 0 {
		t.Fatalf("fake navigation/action: %#v / %+v", tt.OpenedURLs(), actions)
	}
	controlsTestClick(t, tt, "Details")
	if !tt.HasText("Native floating explanation") {
		t.Fatalf("popover closed %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if tt.HasText("Native floating explanation") {
		t.Fatal("Escape did not dismiss")
	}
	controlsTestClick(t, tt, "Details")
	controlsTestClick(t, tt, "关闭 Details")
	if tt.HasText("Native floating explanation") {
		t.Fatal("native close button did not dismiss")
	}
	r, _ := tt.Find("Hover details")
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	if !tt.HasText("Hover explanation") {
		t.Fatalf("hover closed %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if tt.HasText("Hover explanation") {
		t.Fatal("hover Escape immediately reopened under the pointer")
	}
	tt.Move(680, 1400)
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	if !tt.HasText("Hover explanation") {
		t.Fatal("hover did not reopen on a new pointer entry")
	}
	tt.Move(680, 1400)
	tt.Advance(200 * time.Millisecond)
	if tt.HasText("Hover explanation") {
		t.Fatal("hover did not close after linger")
	}
	// Focus the hover trigger through keyboard navigation with the pointer away.
	keyboard, _ := controlsTestMount(t, `{"items":[{"type":"popover","label":"Keyboard details","content":"Keyboard explanation","trigger":"hover","placement":"bottom"}]}`, NewState(), nil)
	keyboard.Move(680, 1400)
	keyboard.Key(0, ui.KeyTab)
	keyboard.Key(0, ui.KeyEnter)
	keyboard.Advance(time.Second)
	if !keyboard.HasText("Keyboard explanation") {
		t.Fatalf("keyboard-open hover expired: %q", keyboard.Texts())
	}
	keyboard.Key(0, ui.KeyEscape)
	if keyboard.HasText("Keyboard explanation") {
		t.Fatal("keyboard hover Escape did not dismiss")
	}
}

func TestControlsButtonWidthAndIcon(t *testing.T) {
	var actions []Action
	tt, _ := controlsTestMount(t, `{"items":[{"type":"button","label":"Compact","icon":"Play","action":"compact"},{"type":"button","label":"Full width","full":true,"action":"full"}]}`, NewState(), &actions)
	compact, compactOK := tt.Find("Compact")
	full, fullOK := tt.Find("Full width")
	if !compactOK || !fullOK || compact.W >= 350 || full.W < 650 {
		t.Fatalf("native button width semantics: compact=%+v full=%+v", compact, full)
	}
	controlsTestClick(t, tt, "Compact")
	controlsTestClick(t, tt, "Full width")
	if len(actions) != 2 || actions[0].ID != "compact" || actions[1].ID != "full" {
		t.Fatalf("icon/full native button actions: %+v", actions)
	}
}

func TestControlsAllEighteenNativeDispatch(t *testing.T) {
	state := NewState()
	body := `{"items":[{"type":"button","label":"Button"},{"type":"input","label":"Input"},{"type":"select","label":"Select","options":["A"]},{"type":"date-picker","label":"Date"},{"type":"segmented-control","label":"Segments","options":["A","B"]},{"type":"checkbox","label":"Checkbox"},{"type":"radio","options":["A","B"]},{"type":"switch","label":"Switch"},{"type":"slider","label":"Slider"},{"type":"textarea","label":"Textarea"},{"type":"editor","label":"Editor"},{"type":"choices","items":[{"label":"Choice"}]},{"type":"submit","label":"Submit"},{"type":"tabs","tabs":[{"label":"Tab","items":[]}]},{"type":"accordion","items":[{"title":"Section","items":[]}]},{"type":"popover","label":"Popover","content":"Details"},{"type":"copy","text":"copy"},{"type":"link","label":"Link","href":"https://example.com"}]}`
	spec := controlsTestSpec(t, body)
	count := 0
	tt := ui.NewTester(func(c *ui.Context) {
		count = 0
		ui.Column(c).FillWidth().Children(func() {
			controlsPrepare(spec.Items, Options{State: state})
			for _, node := range spec.Items {
				if e, ok := controlsView(c, node, Options{State: state}); !ok || !e.Valid() {
					t.Errorf("type %s did not render native UI", node.Type)
				} else {
					count++
				}
			}
		})
	}, 700, 1800)
	if count != 18 {
		t.Fatalf("rendered %d of 18", count)
	}
	for _, text := range tt.Texts() {
		if strings.Contains(text, "未实现") || strings.Contains(text, "placeholder") {
			t.Fatalf("placeholder %q", text)
		}
	}
}
