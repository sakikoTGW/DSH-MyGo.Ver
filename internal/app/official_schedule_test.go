package app

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func scheduleListTester(a *desktop) *ui.Tester {
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { a.scheduleListPane(c) })
	}, 1100, 800)
	view.SetLocale("zh-CN")
	return view
}

func TestScheduleNewButtonsReturnToConversationWithoutDirectCreateForm(t *testing.T) {
	for _, test := range []struct {
		name, button string
	}{
		{"header", "新建"},
		{"empty state", "新建自动化任务"},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := &desktop{panel: "schedule", draft: "保留这段草稿"}
			a.schedule.Status, a.schedule.Filter = "ready", "all"
			view := scheduleListTester(a)
			if !view.HasText("还没有自动化任务") {
				t.Fatalf("missing official empty state: %q", view.Texts())
			}
			if view.HasText("创建任务") || view.HasText("自动化任务名称") {
				t.Fatalf("standalone create form is exposed: %q", view.Texts())
			}
			if err := view.Click(test.button); err != nil {
				t.Fatal(err)
			}
			if a.panel != "" {
				t.Fatalf("%s New left panel route at %q, want conversation", test.name, a.panel)
			}
			if a.draft != "保留这段草稿\n\n请根据需求创建一个自动化任务。" || a.sendAfterOpen || a.schedule.CreateOpen {
				t.Fatalf("expected an appended, unsent prompt, got %q", a.draft)
			}
		})
	}
}

func TestScheduleEditUsesReadRevisionWithoutSessionBinding(t *testing.T) {
	var record scheduleRecord
	if err := json.Unmarshal([]byte(`{"id":"task-1","kind":"every","title":"Before","prompt":"check","everySeconds":3600,"updatedAt":"2026-12-05T08:00:00.000Z","target":{"kind":"new","create":{}}}`), &record); err != nil {
		t.Fatal(err)
	}
	a := &desktop{}
	a.schedule.SelectedID = record.ID
	a.schedule.Form = scheduleFormFromRecord(record, "")
	a.schedule.Form.Title = "After"
	var request map[string]any
	a.schedule.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		switch method {
		case "edit":
			request = args[0].(map[string]any)
			done(json.RawMessage(`{"id":"task-1","kind":"every","title":"After","prompt":"check","everySeconds":3600,"updatedAt":"2026-12-05T08:01:00.000Z","target":{"kind":"new","create":{}},"status":"active"}`), nil)
		case "catalog":
			done(json.RawMessage(`[]`), nil)
		default:
			t.Fatalf("unexpected call %s.%s", service, method)
		}
	}
	a.scheduleSave(record)
	if request["action"] != "update" || request["expectedUpdatedAt"] != "2026-12-05T08:00:00.000Z" {
		t.Fatalf("edit lost the version read by the form: %#v", request)
	}
	for _, key := range []string{"sessionId", "expected", "title", "change"} {
		if _, exists := request[key]; exists {
			t.Fatalf("legacy request field %s still reaches the SDK: %#v", key, request)
		}
	}
}

func TestScheduleTimingChangeWire(t *testing.T) {
	tests := []struct {
		name string
		form scheduleForm
		want string
	}{
		{"at", scheduleForm{Kind: "at", Date: "2026-11-21", Time: "09:10:00", TimeZone: "Asia/Shanghai"}, `{"at":{"date":"2026-11-21","time":"09:10:00","time_zone":"Asia/Shanghai"},"kind":"at"}`},
		{"every", scheduleForm{Kind: "every", EverySeconds: "3600"}, `{"every_seconds":3600,"kind":"every"}`},
		{"daily", scheduleForm{Kind: "daily", Time: "09:10:00", TimeZone: "UTC"}, `{"daily":{"time":"09:10:00","time_zone":"UTC"},"kind":"daily"}`},
		{"weekly", scheduleForm{Kind: "weekdays", Time: "09:10:00", TimeZone: "UTC", Weekdays: "1,2,3,4,5"}, `{"kind":"weekly","weekly":{"time":"09:10:00","time_zone":"UTC","weekdays":[1,2,3,4,5]}}`},
		{"cron", scheduleForm{Kind: "cron", Expression: "0 9 * * 1-5", TimeZone: "UTC"}, `{"cron":{"expression":"0 9 * * 1-5","time_zone":"UTC"},"kind":"cron"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := scheduleTimingChange(tt.form)
			if err != nil {
				t.Fatal(err)
			}
			gotJSON, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var gotValue, wantValue any
			if err := json.Unmarshal(gotJSON, &gotValue); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(tt.want), &wantValue); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(gotValue, wantValue) {
				t.Fatalf("wire = %s, want %s", gotJSON, tt.want)
			}
		})
	}
}

func TestScheduleDecodeArrayHasNoSyntheticRows(t *testing.T) {
	var rows []scheduleCatalogEntry
	if err := scheduleDecodeArray([]byte(`[]`), &rows); err != nil {
		t.Fatal(err)
	}
	if rows == nil || len(rows) != 0 {
		t.Fatalf("empty response produced rows: %#v", rows)
	}
	if err := scheduleDecodeArray(nil, &rows); err == nil {
		t.Fatal("empty response should fail")
	}
	if err := scheduleDecodeArray([]byte(`{"records":[]}`), &rows); err != nil {
		t.Fatal(err)
	}
	if err := scheduleDecodeArray([]byte(`{"items":[],"shown":0,"total":0,"limit":100,"offset":0}`), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("wrapped empty response produced rows: %#v", rows)
	}
}

func TestScheduleAtContentSaveReadbackOmitsUnchangedTiming(t *testing.T) {
	record := scheduleRecord{ID: "task-1", Kind: "at", Title: "Before", Prompt: "check", ScheduledAt: "2026-11-21T00:20:00Z"}
	a := &desktop{sessionID: "session-a"}
	a.schedule.Catalog = []scheduleCatalogEntry{{scheduleRecord: record, SessionID: "session-a", Status: "active"}}
	a.schedule.SelectedID = "task-1"
	a.schedule.Form = scheduleFormFromRecord(record, "session-a")
	a.schedule.Form.Title = "After"
	a.schedule.Dirty = true
	var updateRequest map[string]any
	var methods []string
	a.schedule.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		methods = append(methods, service+"."+method)
		switch method {
		case "edit":
			updateRequest = args[0].(map[string]any)
			done(json.RawMessage(`{"id":"task-1","kind":"at","title":"After","prompt":"check","scheduledAt":"2026-11-21T00:20:00Z"}`), nil)
		case "catalog":
			done(json.RawMessage(`[{"id":"task-1","kind":"at","title":"After","prompt":"check","scheduledAt":"2026-11-21T00:20:00Z","sessionId":"session-a","status":"active"}]`), nil)
		default:
			t.Fatalf("unexpected service call %s.%s", service, method)
		}
	}
	a.scheduleSave(record)
	if !reflect.DeepEqual(methods, []string{"schedule.edit", "schedule.catalog"}) {
		t.Fatalf("methods = %#v", methods)
	}
	patch, ok := updateRequest["patch"].(map[string]any)
	if !ok {
		t.Fatalf("missing edit patch: %#v", updateRequest)
	}
	if _, ok := patch["timing"]; ok {
		t.Fatal("content-only update must omit timing")
	}
	if got := a.schedule.Detail.Title; got != "After" {
		t.Fatalf("readback title = %q", got)
	}
	if a.schedule.Dirty {
		t.Fatal("successful readback must clear dirty state")
	}
}

func TestScheduleSelectionIgnoresStaleReadback(t *testing.T) {
	a := &desktop{}
	rowA := scheduleCatalogEntry{scheduleRecord: scheduleRecord{ID: "a", Title: "A", Prompt: "a"}, SessionID: "session-a", Status: "active"}
	rowB := scheduleCatalogEntry{scheduleRecord: scheduleRecord{ID: "b", Title: "B", Prompt: "b"}, SessionID: "session-b", Status: "active"}
	a.schedule.Catalog = []scheduleCatalogEntry{rowA, rowB}
	var callbacks []func(json.RawMessage, error)
	a.schedule.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if method != "view" {
			t.Fatalf("unexpected method %s.%s", service, method)
		}
		callbacks = append(callbacks, done)
	}
	a.scheduleSelect(rowA)
	a.scheduleSelect(rowB)
	if len(callbacks) != 2 {
		t.Fatalf("list callbacks = %d", len(callbacks))
	}
	callbacks[0](json.RawMessage(`{"id":"a","kind":"daily","title":"stale A","prompt":"old"}`), nil)
	if a.schedule.SelectedID != "b" || a.schedule.Detail == nil || a.schedule.Detail.ID != "b" || a.schedule.Detail.Title != "B" {
		t.Fatalf("stale callback changed current selection: selected=%q detail=%#v", a.schedule.SelectedID, a.schedule.Detail)
	}
}

func TestScheduleDeleteReadbackAndHistoryPagination(t *testing.T) {
	record := scheduleRecord{ID: "task-1", Kind: "at", Title: "One shot", Prompt: "check", ScheduledAt: "2026-11-21T09:00:00Z"}
	a := &desktop{}
	a.schedule.Catalog = []scheduleCatalogEntry{{scheduleRecord: record, SessionID: "session-a", Status: "active"}}
	a.schedule.SelectedID = "task-1"
	var historyCalls int
	a.schedule.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		switch method {
		case "edit":
			request := args[0].(map[string]any)
			if request["action"] != "delete" {
				t.Fatalf("delete action = %#v", request)
			}
			done(json.RawMessage(`{"id":"task-1","deleted":true}`), nil)
		case "catalog":
			done(json.RawMessage(`[]`), nil)
		case "history":
			historyCalls++
			if historyCalls == 1 {
				done(json.RawMessage(`{"id":"task-1","records":[{"scheduledAt":"2026-11-20T09:00:00Z","deliveredAt":"2026-11-20T09:00:01Z","messageId":"m1","prompt":"first"}],"nextBefore":"m1","earlierRecordsPruned":false,"retention":{"days":30,"records":100}}`), nil)
			} else {
				done(json.RawMessage(`{"id":"task-1","records":[{"scheduledAt":"2026-11-19T09:00:00Z","deliveredAt":"2026-11-19T09:00:01Z","messageId":"m0","prompt":"older"}],"earlierRecordsPruned":true,"retention":{"days":30,"records":100}}`), nil)
			}
		default:
			t.Fatalf("unexpected service call %s.%s", service, method)
		}
	}
	a.scheduleLoadHistory(&record, "")
	if len(a.schedule.History) != 1 || !a.schedule.HistoryMore {
		t.Fatalf("first history page = %#v more=%v", a.schedule.History, a.schedule.HistoryMore)
	}
	a.scheduleLoadHistory(&record, a.schedule.HistoryBefore)
	if len(a.schedule.History) != 2 || !a.schedule.HistoryPruned {
		t.Fatalf("second history page = %#v pruned=%v", a.schedule.History, a.schedule.HistoryPruned)
	}
	a.scheduleDelete("task-1")
	if a.schedule.SelectedID != "" || a.schedule.Detail != nil || len(a.schedule.Catalog) != 0 {
		t.Fatalf("delete readback retained task: selected=%q detail=%#v catalog=%#v", a.schedule.SelectedID, a.schedule.Detail, a.schedule.Catalog)
	}
}

func TestScheduleChangedRefreshesAuthoritativeCatalog(t *testing.T) {
	a := &desktop{}
	a.schedule.Status = "ready"
	a.schedule.Revision = 7
	var gotMethod string
	a.schedule.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		gotMethod = service + "." + method
		done(json.RawMessage(`[]`), nil)
	}
	a.scheduleChanged(json.RawMessage(`{"id":"changed-outside"}`))
	if gotMethod != "schedule.catalog" {
		t.Fatalf("event refresh method = %q", gotMethod)
	}
	if a.schedule.Status != "ready" || a.schedule.Loading {
		t.Fatalf("event refresh state = status %q loading %v", a.schedule.Status, a.schedule.Loading)
	}
	if a.schedule.Revision != 8 {
		t.Fatalf("revision = %d", a.schedule.Revision)
	}
}

func TestScheduleAtTimingEditSendsUTC(t *testing.T) {
	record := scheduleRecord{ID: "task-at", Kind: "at", Title: "one shot", Prompt: "check", ScheduledAt: "2026-11-21T00:20:00Z"}
	a := &desktop{sessionID: "session-a"}
	a.schedule.Catalog = []scheduleCatalogEntry{{scheduleRecord: record, SessionID: "session-a", Status: "active"}}
	a.schedule.SelectedID = record.ID
	a.schedule.Form = scheduleFormFromRecord(record, "session-a")
	a.schedule.Form.Time = "01:20:00"
	var updateRequest map[string]any
	a.schedule.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		switch method {
		case "edit":
			updateRequest = args[0].(map[string]any)
			done(json.RawMessage(`{"id":"task-at","kind":"at","title":"one shot","prompt":"check","scheduledAt":"2026-11-21T01:20:00Z"}`), nil)
		case "catalog":
			done(json.RawMessage(`[{"id":"task-at","kind":"at","title":"one shot","prompt":"check","scheduledAt":"2026-11-21T01:20:00Z","sessionId":"session-a","status":"active"}]`), nil)
		default:
			t.Fatalf("unexpected service call %s.%s", service, method)
		}
	}
	a.scheduleSave(record)
	patch, ok := updateRequest["patch"].(map[string]any)
	if !ok {
		t.Fatalf("edit patch = %#v", updateRequest)
	}
	change, ok := patch["timing"].(map[string]any)
	if !ok {
		t.Fatalf("edit timing = %#v", patch["timing"])
	}
	at, ok := change["at"].(map[string]any)
	if !ok || at["date"] != "2026-11-21" || at["time"] != "01:20:00" || at["time_zone"] != "UTC" {
		t.Fatalf("at update = %#v", change["at"])
	}
}

func TestScheduleAtReadbackUsesUTCWithoutImplicitShift(t *testing.T) {
	record := scheduleRecord{
		ID: "task-at", Kind: "at", Title: "one shot", Prompt: "check",
		ScheduledAt: "2026-11-21T00:20:00Z",
	}
	form := scheduleFormFromRecord(record, "session-a")
	if form.Date != "2026-11-21" || form.Time != "00:20:00" || form.TimeZone != "UTC" {
		t.Fatalf("at form = date %q time %q zone %q", form.Date, form.Time, form.TimeZone)
	}
	if scheduleTimingChanged(form) {
		t.Fatal("unchanged UTC at task reported timing change")
	}
	form.Time = "01:20:00"
	change, err := scheduleTimingChange(form)
	if err != nil {
		t.Fatal(err)
	}
	at := change["at"].(map[string]any)
	if at["time"] != "01:20:00" || at["time_zone"] != "UTC" {
		t.Fatalf("changed at wire = %#v", at)
	}
}
func TestScheduleTimingChangedContentOnlyAndTimingEdit(t *testing.T) {
	record := scheduleRecord{ID: "task-1", Kind: "daily", Title: "x", Prompt: "p", Time: "09:00:00", TimeZone: "UTC", ScheduledAt: "2026-11-21T09:00:00Z"}
	clean := scheduleFormFromRecord(record, "s")
	if scheduleTimingChanged(clean) {
		t.Fatal("clean form reported timing change")
	}
	clean.Title = "renamed"
	if scheduleTimingChanged(clean) {
		t.Fatal("content-only edit reported timing change")
	}
	clean.Time = "10:00:00"
	if !scheduleTimingChanged(clean) {
		t.Fatal("timing edit was not detected")
	}
	if strings.Contains(scheduleDaysCanonical(""), ",") {
		t.Fatal("empty weekday canonicalization should be empty")
	}
}

func TestScheduleCreateUsesSessionAndAuthoritativeReadback(t *testing.T) {
	a := &desktop{sessionID: "session-a"}
	a.project.Path = "project-a"
	a.schedule.ProjectPath = "project-a"
	a.schedule.Create = scheduleForm{Title: "Hourly", Prompt: "check", Kind: "every", EverySeconds: "3600"}
	var methods []string
	a.schedule.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		methods = append(methods, service+"."+method)
		switch method {
		case "create":
			if len(args) != 1 {
				t.Fatalf("create takes one request: %#v", args)
			}
			request := args[0].(map[string]any)
			timing := request["timing"].(map[string]any)
			target := request["target"].(map[string]any)
			if timing["every_seconds"] != 3600 || request["title"] != "Hourly" || target["kind"] != "session" || target["sessionId"] != "session-a" {
				t.Fatalf("create request = %#v", request)
			}
			done(json.RawMessage(`{"id":"created-1","kind":"every","title":"Hourly","prompt":"check","everySeconds":3600}`), nil)
		case "catalog":
			done(json.RawMessage(`[{"id":"created-1","kind":"every","title":"Hourly","prompt":"check","everySeconds":3600,"sessionId":"session-a","status":"active"}]`), nil)
		default:
			t.Fatalf("unexpected service call %s.%s", service, method)
		}
	}
	a.scheduleCreate()
	if !reflect.DeepEqual(methods, []string{"schedule.create", "schedule.catalog"}) {
		t.Fatalf("methods = %#v", methods)
	}
	if len(a.schedule.Catalog) != 1 || a.schedule.Catalog[0].ID != "created-1" {
		t.Fatalf("catalog readback = %#v", a.schedule.Catalog)
	}
}

func TestScheduleProjectSwitchRejectsBusyCatalogCallback(t *testing.T) {
	a := &desktop{}
	a.project.Path = "project-a"
	a.schedule.ProjectPath = "old-project"
	a.schedule.Revision = 9
	a.schedule.Catalog = []scheduleCatalogEntry{{scheduleRecord: scheduleRecord{ID: "old"}}}
	a.schedule.SelectedID = "old"
	var callbacks []func(json.RawMessage, error)
	a.schedule.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if service != "schedule" || method != "catalog" {
			t.Fatalf("unexpected service call %s.%s", service, method)
		}
		callbacks = append(callbacks, done)
	}
	a.scheduleEnsureProject()
	if a.schedule.ProjectPath != "project-a" || len(a.schedule.Catalog) != 0 || a.schedule.SelectedID != "" {
		t.Fatalf("project switch did not clear prior state: %#v", a.schedule)
	}
	a.schedule.Status = "loading"
	a.schedule.Revision++
	a.scheduleLoadCatalog(a.schedule.Revision)
	if len(callbacks) != 1 {
		t.Fatalf("callbacks = %d", len(callbacks))
	}
	a.project.Path = "project-b"
	a.scheduleEnsureProject()
	callbacks[0](json.RawMessage(`[{"id":"stale-a","title":"stale"}]`), nil)
	if a.schedule.ProjectPath != "project-b" || a.schedule.Status != "" || len(a.schedule.Catalog) != 0 {
		t.Fatalf("stale callback crossed project boundary: %#v", a.schedule)
	}
}
