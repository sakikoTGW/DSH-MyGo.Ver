package app

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTodoToolItems(t *testing.T) {
	tool := &toolRecord{Args: json.RawMessage(`{"todos":[{"content":"Build","status":"completed"},{"content":"Test","status":"in_progress"},{"content":"Ship","status":"pending"}]}`)}
	want := []todoItem{{"Build", "completed"}, {"Test", "in_progress"}, {"Ship", "pending"}}
	if got := todoToolItems(tool); !reflect.DeepEqual(got, want) {
		t.Fatalf("todoToolItems = %#v, want %#v", got, want)
	}
	if got := todoToolItems(&toolRecord{Args: json.RawMessage(`{"todos":[]}`)}); got == nil || len(got) != 0 {
		t.Fatalf("valid empty plan = %#v, want non-nil empty slice", got)
	}
	for _, raw := range []string{``, `null`, `{}`, `{"todos":null}`, `{"todos":{}}`, `{"todos":[null]}`, `{"todos":[{"content":42,"status":"pending"}]}`, `{"todos":[{"content":" ","status":"pending"}]}`, `{"todos":[{"content":"Build","status":"unknown"}]}`, `{"todos":[`} {
		if got := todoToolItems(&toolRecord{Args: json.RawMessage(raw)}); got != nil {
			t.Errorf("invalid args %q produced %#v", raw, got)
		}
	}
	if got := todoToolItems(nil); got != nil {
		t.Errorf("todoToolItems(nil) = %#v", got)
	}
}

// TestTodoToolPlanSummary proves completed counts, first-active selection and
// the parallel +N count rather than using the number of remaining plan entries.
func TestTodoToolPlanSummary(t *testing.T) {
	cases := []struct {
		name  string
		items []todoItem
		want  string
	}{
		{"empty", nil, "0/0"},
		{"pending", []todoItem{{"Wait", "pending"}}, "0/1"},
		{"complete", []todoItem{{"Built", "completed"}, {"Tested", "completed"}}, "2/2"},
		{"one active", []todoItem{{"Built", "completed"}, {"Test", "in_progress"}, {"Ship", "pending"}}, "1/3 · Test"},
		{"parallel", []todoItem{{"Built", "completed"}, {"Test", "in_progress"}, {"Review", "in_progress"}, {"Package", "in_progress"}, {"Ship", "pending"}}, "1/5 · Test · +2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := todoToolPlanSummary(tc.items); got != tc.want {
				t.Errorf("summary = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestTodoToolDiff checks each user-visible change, the unchanged-item omission
// and input immutability. Content changes are an addition and a removal because
// todo_write arguments provide no persistent item id to infer a rename.
func TestTodoToolDiff(t *testing.T) {
	baseline := []todoItem{{"Build", "in_progress"}, {"Keep", "pending"}, {"Retry", "completed"}, {"Drop", "pending"}}
	items := []todoItem{{"Build", "completed"}, {"Keep", "pending"}, {"Retry", "pending"}, {"Add", "pending"}}
	beforeItems, beforeBaseline := append([]todoItem(nil), items...), append([]todoItem(nil), baseline...)
	want := []todoToolChange{
		{Kind: "completed", Item: todoItem{"Build", "completed"}},
		{Kind: "reopened", Item: todoItem{"Retry", "pending"}},
		{Kind: "added", Item: todoItem{"Add", "pending"}},
		{Kind: "removed", Item: todoItem{"Drop", "pending"}},
	}
	if got := todoToolChanges(items, baseline); !reflect.DeepEqual(got, want) {
		t.Fatalf("diff = %#v, want %#v", got, want)
	}
	if !reflect.DeepEqual(items, beforeItems) || !reflect.DeepEqual(baseline, beforeBaseline) {
		t.Fatal("diff mutated current items or historical baseline")
	}
	if got := todoToolChanges(items, nil); len(got) != len(items) {
		t.Errorf("initial plan produced %d changes, want %d additions", len(got), len(items))
	}
	cleared := todoToolChanges([]todoItem{}, baseline)
	if len(cleared) != len(baseline) {
		t.Fatalf("clear plan diff = %#v, want every baseline item removed", cleared)
	}
	for _, change := range cleared {
		if change.Kind != "removed" {
			t.Errorf("clear plan produced %q, want removed", change.Kind)
		}
	}
}

func TestTodoToolDiffStatusAndReorder(t *testing.T) {
	cases := []struct {
		name            string
		items, baseline []todoItem
		want            []todoToolChange
	}{
		{"unchanged", []todoItem{{"Same", "pending"}}, []todoItem{{"Same", "pending"}}, nil},
		{"reordered", []todoItem{{"Second", "pending"}, {"First", "completed"}}, []todoItem{{"First", "completed"}, {"Second", "pending"}}, nil},
		{"repeated content reordered", []todoItem{{"Same", "completed"}, {"Same", "pending"}}, []todoItem{{"Same", "pending"}, {"Same", "completed"}}, nil},
		{"start", []todoItem{{"Work", "in_progress"}}, []todoItem{{"Work", "pending"}}, []todoToolChange{{Kind: "in_progress", Item: todoItem{"Work", "in_progress"}}}},
		{"defer", []todoItem{{"Work", "pending"}}, []todoItem{{"Work", "in_progress"}}, []todoToolChange{{Kind: "pending", Item: todoItem{"Work", "pending"}}}},
		{"one duplicate removed", []todoItem{{"Same", "pending"}}, []todoItem{{"Same", "pending"}, {"Same", "pending"}}, []todoToolChange{{Kind: "removed", Item: todoItem{"Same", "pending"}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := todoToolChanges(tc.items, tc.baseline); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("diff = %#v, want %#v", got, tc.want)
			}
		})
	}
}

// TestTodoToolDetailsRender exercises native rendering and verifies details
// show the diff while excluding the otherwise still-present unchanged task.
func TestTodoToolDetailsRender(t *testing.T) {
	a := &desktop{}
	tool := &toolRecord{Name: "todo_write", Args: json.RawMessage(`{"todos":[{"content":"Build","status":"completed"},{"content":"Keep unchanged","status":"pending"},{"content":"Retry","status":"in_progress"},{"content":"Add","status":"pending"}]}`)}
	baseline := []todoItem{{"Build", "in_progress"}, {"Keep unchanged", "pending"}, {"Retry", "completed"}, {"Drop", "pending"}}
	drew := false
	view := func(c *ui.Context) { drew = a.todoToolDetails(c, tool, baseline) }
	if img := ui.Render(view, 520, 280, 1); !drew || img == nil {
		t.Fatalf("todoToolDetails = %v, image nil = %v", drew, img == nil)
	}
	scene := ui.NewTester(view, 520, 280)
	for _, text := range []string{"Build", "Retry", "Add", "Drop"} {
		if !scene.HasText(text) {
			t.Errorf("missing diff content %q in %q", text, scene.Texts())
		}
	}
	if scene.HasText("Keep unchanged") {
		t.Fatalf("details rendered the full plan instead of its diff: %q", scene.Texts())
	}
}

func TestTodoToolDetailsFallbackAndClear(t *testing.T) {
	a := &desktop{}
	baseline := []todoItem{{"Unchanged", "pending"}}
	for _, raw := range []string{`{"todos":[{"content":"Unchanged","status":"pending"}]}`, `{"todos":[`, `{}`} {
		drew := true
		ui.Render(func(c *ui.Context) {
			drew = a.todoToolDetails(c, &toolRecord{Args: json.RawMessage(raw)}, baseline)
		}, 320, 120, 1)
		if drew {
			t.Errorf("todoToolDetails(%q) = true, want unchanged/invalid fallback", raw)
		}
	}
	if a.todoToolDetails(nil, nil, baseline) {
		t.Error("nil Todo tool did not decline to generic fallback")
	}
	drew := false
	ui.Render(func(c *ui.Context) {
		drew = a.todoToolDetails(c, &toolRecord{Args: json.RawMessage(`{"todos":[]}`)}, baseline)
	}, 320, 120, 1)
	if !drew {
		t.Error("clearing a valid plan did not render its removal")
	}
}
