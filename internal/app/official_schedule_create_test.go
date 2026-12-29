package app

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"github.com/egoist/mygo/ui"
)

func scheduleCreateFixture(t *testing.T) *desktop {
	t.Helper()
	a := &desktop{panel: "schedules", draft: "整理这周的发布记录"}
	a.projects = []workspace.Project{{Name: "发布材料", Path: "project-a"}, {Name: "默认工作区", Path: "default"}}
	a.project = a.projects[0]
	a.scheduleEnsureProject()
	a.schedule.Status = "ready"
	a.schedule.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		t.Fatalf("unexpected Host call %s.%s: %#v", service, method, args)
	}
	return a
}

func TestScheduleCreateMenuAppendsPromptWithoutSending(t *testing.T) {
	a := scheduleCreateFixture(t)
	a.draft = ""
	v := scheduleListTester(a)
	if err := v.Click("新建选项"); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(v.Menu(), []string{"在会话中创建", "手动创建"}) {
		t.Fatalf("creation menu: %v", v.Menu())
	}
	if err := v.ChooseMenuItem("在会话中创建"); err != nil {
		t.Fatal(err)
	}
	if a.panel != "" || a.draft != "请根据需求创建一个自动化任务。" || a.sendAfterOpen || a.schedule.CreateOpen {
		t.Fatalf("new conversation draft = %q, panel = %q", a.draft, a.panel)
	}
}

func TestScheduleManualCreationUI(t *testing.T) {
	for _, size := range []struct {
		name  string
		w, h  int
		theme *ui.Theme
	}{
		{"wide-dark", 1100, 800, workbenchTheme},
		{"small-light", 400, 500, ui.LightTheme()},
	} {
		t.Run(size.name, func(t *testing.T) {
			a := scheduleCreateFixture(t)
			v := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(size.theme)
				ui.Column(c).Fill().Background(c.Theme().Background).Children(func() { a.scheduleView(c) })
			}, size.w, size.h)
			v.SetLocale("zh-CN")
			click := func(label string) {
				t.Helper()
				if err := v.Click(label); err != nil {
					t.Fatal(err, v.Texts())
				}
			}
			choose := func(item string) {
				t.Helper()
				if err := v.ChooseMenuItem(item); err != nil {
					t.Fatal(err, v.Menu())
				}
			}
			click("新建选项")
			choose("手动创建")
			v.Frame()
			s := &a.schedule
			if !s.CreateOpen || s.Create.TargetKind != "new_once" || s.Create.CWD != "default" || s.Create.Kind != "at" || a.sessionID != "" || a.panel != "schedules" {
				t.Fatalf("manual creation changed route or seeded the wrong target: %+v", s.Create)
			}
			s.Create.Title, s.Create.Prompt = "核对每周发布材料", "检查本周的更新日志，列出还没有确认的项目。"
			v.Frame()
			click("关联工作区: 默认工作区")
			choose("发布材料")
			v.Frame()
			if s.Create.CWD != "project-a" {
				t.Fatalf("selected workspace = %q", s.Create.CWD)
			}
			for _, text := range []string{"执行位置: 新建会话并复用", "关联工作区: 发布材料", "取消", "创建任务"} {
				r, ok := v.Find(text)
				if !ok || r.W <= 0 || r.H <= 0 || r.X < 0 || r.Y < 0 || r.X+r.W > float32(size.w) || r.Y+r.H > float32(size.h) {
					t.Fatalf("control %q outside viewport: %+v %v", text, r, v.Texts())
				}
			}
			saveInteractionParityImage(t, "schedule-create-"+size.name+".png", v)
			click("取消")
			if s.CreateOpen || s.Dirty || a.draft != "整理这周的发布记录" || a.panel != "schedules" {
				t.Fatal("cancel interfered with task edits or the conversation")
			}
		})
	}
}

func TestScheduleManualCreationTargetsAndReadback(t *testing.T) {
	for _, kind := range []string{"new_once", "new"} {
		t.Run(kind, func(t *testing.T) {
			a := scheduleCreateFixture(t)
			s := &a.schedule
			s.Form, s.Dirty, s.Error = scheduleForm{ID: "old", Title: "已编辑"}, true, "未解决的编辑冲突"
			a.scheduleStartManual()
			s.Create.Title, s.Create.Prompt = "每周提醒", "核对发布清单"
			s.ruleChanged(&s.Create)
			var created func(json.RawMessage, error)
			var writes, reads int
			s.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
				if service != "schedule" {
					t.Fatal(service)
				}
				switch method {
				case "deliveryLimits":
					if kind != "new" || len(args) != 0 {
						t.Fatalf("unexpected limits query %v", args)
					}
					done(json.RawMessage(`{"newSessionIntervalSeconds":300}`), nil)
				case "create":
					writes++
					req := args[0].(map[string]any)
					want := map[string]any{"kind": kind, "create": map[string]any{"cwd": "default"}}
					if !reflect.DeepEqual(req["target"], want) || req["timing"].(map[string]any)["kind"] != "at" || req["prompt"] != "核对发布清单" {
						t.Fatalf("manual creation request: %#v", req)
					}
					created = done
				case "catalog":
					reads++
					done(json.RawMessage(`[{"id":"created","kind":"at","status":"active","title":"来自 Host"}]`), nil)
				default:
					t.Fatal(method)
				}
			}
			a.scheduleChooseTarget(kind)
			if kind == "new" && s.CreateLimit != 300 {
				t.Fatal("Host interval was not used")
			}
			a.scheduleCreate()
			a.scheduleCreate()
			if writes != 1 || created == nil || !s.CreateOpen || !s.Saving {
				t.Fatalf("expected one inflight create, got %d", writes)
			}
			created(nil, errors.New("Host 暂不可用"))
			if s.CreateError == "" || !s.CreateOpen || s.Create.Prompt != "核对发布清单" || s.Saving || reads != 0 {
				t.Fatal("failure lost the create draft or reported success")
			}
			a.scheduleCreate()
			created(json.RawMessage(`{"id":"created","kind":"at","status":"active"}`), nil)
			if writes != 2 || reads != 1 || s.CreateOpen || s.Saving || len(s.Catalog) != 1 || s.Catalog[0].Title != "来自 Host" {
				t.Fatal("creation did not complete with a catalog refresh")
			}
			if !s.Dirty || s.Form.Title != "已编辑" || s.Error != "未解决的编辑冲突" || a.draft != "整理这周的发布记录" {
				t.Fatal("creation modified an unrelated draft")
			}
		})
	}
}

func TestScheduleManualCreationRejectsStaleLimitsAndWorkspace(t *testing.T) {
	a := scheduleCreateFixture(t)
	a.scheduleStartManual()
	s := &a.schedule
	s.Create.Title, s.Create.Prompt = "发布检查", "列出缺项"
	var reads []func(json.RawMessage, error)
	s.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if service != "schedule" || method != "deliveryLimits" {
			t.Fatalf("unexpected write %s.%s", service, method)
		}
		reads = append(reads, done)
	}
	a.scheduleChooseTarget("new")
	a.scheduleCreate()
	a.scheduleChooseTarget("new_once")
	a.scheduleChooseTarget("new")
	reads[0](json.RawMessage(`{"newSessionIntervalSeconds":60}`), nil)
	if !s.LimitLoading || s.CreateLimit != 0 {
		t.Fatal("stale limit applied after target switch")
	}
	reads[1](nil, errors.New("timeout"))
	a.scheduleCreate()
	if s.LimitLoading || s.CreateLimit != 0 || s.Create.Prompt != "列出缺项" {
		t.Fatal("failed limits query lost input or invented a valid limit")
	}
	a.scheduleLoadDeliveryLimit()
	reads[2](json.RawMessage(`{"newSessionIntervalSeconds":180}`), nil)
	a.projects = a.projects[:1]
	a.scheduleCreate()
	if s.CreateLimit != 180 || s.CreateError != "请重新选择关联工作区" || !s.CreateOpen {
		t.Fatal("removed workspace silently redirected the task")
	}
}
