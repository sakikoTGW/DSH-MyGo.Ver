package app

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func taskDockTester(a *desktop, width, height int, light bool) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		if light {
			c.SetTheme(ui.LightTheme())
		} else {
			c.SetTheme(workbenchTheme)
		}
		ui.Column(c).Fill().Padding(16).Background(c.Theme().Background).Children(func() {
			a.taskDock(c)
		})
	}, width, height)
}

func TestTaskDockUsesOfficialSummaryAndStates(t *testing.T) {
	long := strings.Repeat("保持任务内容可读并在窄窗口内省略而不是撑开面板 ", 5)
	a := &desktop{}
	a.transcript.tasks = []taskRecord{
		{Content: "已完成的任务", Status: "completed"},
		{Content: "正在执行的任务", Status: "in_progress"},
		{Content: long, Status: "pending"},
	}
	view := taskDockTester(a, 640, 320, false)
	view.SetLocale("zh-CN")

	if !view.HasText("1 已完成") || !view.HasText("1 进行中") || !view.HasText("1 待处理") {
		t.Fatalf("official summary missing: %v", view.Texts())
	}
	if view.HasText("已完成的任务") {
		t.Fatal("Todo rows should be collapsed initially")
	}
	header, ok := view.AccessByRole(ui.RoleButton, "任务")
	if !ok || header.Expanded {
		t.Fatalf("collapsed task header = %+v, found=%v", header, ok)
	}
	if err := view.Click("任务"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("已完成的任务") || !view.HasText("正在执行的任务") || !view.HasText(long) {
		t.Fatalf("expanded task rows missing: %v", view.Texts())
	}
	header, ok = view.AccessByRole(ui.RoleButton, "任务")
	if !ok || !header.Expanded {
		t.Fatalf("expanded task header = %+v, found=%v", header, ok)
	}
	bounds, ok := view.Find(long)
	if !ok || bounds.H > 20 || bounds.W > 576 {
		t.Fatalf("long task escaped one-line narrow layout: bounds=%+v found=%v", bounds, ok)
	}
}

func TestTaskDockHidesEmptyPlan(t *testing.T) {
	view := taskDockTester(&desktop{}, 640, 120, false)
	if len(view.Texts()) != 0 {
		t.Fatalf("empty plan rendered a dock: %v", view.Texts())
	}
}

func TestTaskDockEvidence(t *testing.T) {
	dir := os.Getenv("DSH_TASK_GOAL_EVIDENCE_DIR")
	if dir == "" {
		t.Skip("set DSH_TASK_GOAL_EVIDENCE_DIR to save native screenshots")
	}
	long := "检查任务面板在窄窗口中的官方折叠布局和状态点。"
	for _, variant := range []struct {
		name   string
		width  int
		light  bool
		expand bool
	}{
		{"task-dark-collapsed", 840, false, false},
		{"task-dark-expanded", 840, false, true},
		{"task-dark-narrow", 420, false, true},
		{"task-light-expanded", 840, true, true},
	} {
		a := &desktop{}
		a.tasksExpanded = variant.expand
		a.transcript.tasks = []taskRecord{
			{Content: "已完成的任务", Status: "completed"},
			{Content: "正在执行的任务", Status: "in_progress"},
			{Content: long, Status: "pending"},
		}
		view := taskDockTester(a, variant.width, 320, variant.light)
		view.SetLocale("zh-CN")
		path := filepath.Join(dir, variant.name+".png")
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
	}
}
