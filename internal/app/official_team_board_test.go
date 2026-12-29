package app

import (
	"fmt"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestTeamBoardSessionPanelRegistration(t *testing.T) {
	a := &desktop{sessionID: "root"}
	orders := map[string]int{}
	for _, section := range sessionPanelSectionList() {
		orders[section.ID] = section.Order
	}
	if orders["subagents"] != 200 || orders["shared-tasks"] != 250 || orders["background-jobs"] != 300 {
		t.Fatal(orders)
	}
	if teamBoardVisible(a) {
		t.Fatal("missing agentTeam projection should not display a board")
	}
	a.sessionMeta.Team = &sessionTeam{Enabled: true, Tasks: []sessionTeamTask{{ID: "old", Status: "deleted"}}}
	if teamBoardVisible(a) {
		t.Fatal("deleted tasks left an empty section")
	}
	a.sessionMeta.Team.Failure = "记录未能解析"
	if !teamBoardVisible(a) {
		t.Fatal("board error was lost without a task list")
	}
	a.sessionMeta.Team.Enabled = false
	if teamBoardVisible(a) {
		t.Fatal("disabled team still visible")
	}
	a.sessionMeta.Team.Enabled = true
	a.sessionMeta.ParentSession = "parent"
	if teamBoardVisible(a) {
		t.Fatal("child session shows a team board")
	}
	a.sessionMeta.ParentSession = ""
	a.sessions = []dsh.Session{{ID: a.sessionID, Origin: subagentOrigin}}
	if teamBoardVisible(a) {
		t.Fatal("child identified only by catalog shows a team board")
	}
}

func TestTeamBoardProjectionAndDisclosure(t *testing.T) {
	a := &desktop{sessionID: "root", connecting: true, draft: "保留草稿"}
	a.sessionMeta.apply([]byte(`{"type":"projection","seq":10,"key":"agentTeam","value":{
		"enabled":true,"failure":"记录缺少任务编号",
		"members":[{"id":"A","name":"不应再次列出成员"}],
		"tasks":[
			{"id":"done","subject":"核对版本","status":"completed"},
			{"id":"wait","subject":"合并测试报告","status":"pending","ownerId":"A","ready":false,"description":"等待复测数据"},
			{"id":"gone","subject":"撤回的工作","status":"deleted"},
			{"id":"run","subject":"验证签名","status":"in_progress","ownerName":"小林","ownerId":"A"},
			{"id":"next","subject":"准备发布","status":"pending","ready":true}
		]}}`))
	v := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.sessionPanelSections(c, 480)
	}, 280, 500)
	v.SetLocale("zh-CN")
	v.Frame()
	if v.HasText("撤回的工作") || v.HasText("不应再次列出成员") || v.HasText("等待复测数据") {
		t.Fatal(v.Texts())
	}
	last := float32(-1)
	for _, text := range []string{"共享任务", "任务记录无效：记录缺少任务编号", "验证签名", "合并测试报告", "准备发布", "核对版本"} {
		r, ok := v.Find(text)
		if !ok || r.Y <= last {
			t.Fatalf("wrong order at %q, bounds=%+v, frame=%v", text, r, v.Texts())
		}
		last = r.Y
	}
	if _, ok := v.AccessByRole(ui.RoleButton, "任务记录无效：记录缺少任务编号"); ok {
		t.Fatal("a board error cannot be expanded like a task")
	}
	for label, hint := range map[string]string{
		"验证签名": "进行中\n负责人：小林", "合并测试报告": "被依赖阻塞\n负责人：A\n等待复测数据",
		"准备发布": "待处理\n负责人：未分配", "核对版本": "已完成\n负责人：未分配",
	} {
		button, ok := v.AccessByRole(ui.RoleButton, label)
		if !ok || button.Description != hint || button.Expanded {
			t.Fatalf("task %q metadata %+v", label, button)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := v.Click(label); err != nil {
			t.Fatal(err)
		}
		v.Frame()
	}
	click("合并测试报告")
	if !v.HasText("等待复测数据") || !v.HasText("被依赖阻塞") || !v.HasText("负责人：A") {
		t.Fatal(v.Texts())
	}
	click("验证签名")
	if !v.HasText("负责人：小林") || v.HasText("等待复测数据") {
		t.Fatal(v.Texts())
	}
	// Keep the disclosed task by ID when the projection changes its group
	// and owner. An old projection cannot change what the user is reading.
	a.sessionMeta.apply([]byte(`{"type":"projection","seq":11,"key":"agentTeam","value":{"enabled":true,"tasks":[
		{"id":"new","subject":"复测","status":"in_progress"},
		{"id":"run","subject":"验证签名","status":"completed","ownerName":"小周"}]}}`))
	a.sessionMeta.apply([]byte(`{"type":"projection","seq":9,"key":"agentTeam","value":{"enabled":false}}`))
	v.Frame()
	if !v.HasText("负责人：小周") || v.HasText("记录缺少任务编号") || a.sessionID != "root" || a.draft != "保留草稿" {
		t.Fatal(v.Texts())
	}
	a.sessionID = "other"
	v.Frame()
	if v.HasText("负责人：小周") {
		t.Fatal("expanded state leaked to another session")
	}
	a.sessionMeta.Team.Enabled = false
	v.Frame()
	if v.HasText("共享任务") {
		t.Fatal("section title remained after disabling the team")
	}
}

func TestTeamBoardFold(t *testing.T) {
	a := &desktop{sessionID: "root", connecting: true}
	team := &sessionTeam{Enabled: true}
	a.sessionMeta.Team = team
	for i := 0; i < 11; i++ {
		id := fmt.Sprintf("task-%02d", i)
		team.Tasks = append(team.Tasks, sessionTeamTask{ID: id, Subject: id, Status: "pending", Ready: true})
	}
	v := ui.NewTester(func(c *ui.Context) { a.sessionPanelSections(c, 500) }, 280, 540)
	v.SetLocale("en")
	v.Frame()
	if !v.HasText("Shared tasks") || !v.HasText("task-03") || v.HasText("task-04") {
		t.Fatal(v.Texts())
	}
	if err := v.Click("Expand shared tasks"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !v.HasText("task-10") {
		t.Fatal(v.Texts())
	}
	if err := v.Click("Collapse shared tasks"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if v.HasText("task-10") {
		t.Fatal(v.Texts())
	}
}

func TestTeamBoardSessionPanelLayout(t *testing.T) {
	old := rightbarJobSource
	t.Cleanup(func() { rightbarJobSource = old })
	rightbarJobSource = func(*desktop) ([]rightbarJob, bool) { return nil, true }
	for _, size := range [][2]int{{1280, 820}, {520, 600}} {
		w, h := size[0], size[1]
		t.Run(fmt.Sprint(w), func(t *testing.T) {
			dark := w == 520
			a := nativeViewFixture()
			a.stateDir = t.TempDir()
			a.settings.theme, a.settings.locale = "light", "zh-CN"
			if dark {
				a.sidebarCollapsed, a.settings.theme = true, "dark"
			}
			a.sessionPanel = sessionPanelState{session: a.sessionID, overlay: true, pinned: true}
			a.sessionTitle = "发布前的最后检查"
			a.transcript.set([]transcriptMessage{
				{ID: "1", Role: "user", Kind: "text", Text: "这版准备得怎么样？"},
				{ID: "2", Role: "assistant", Kind: "text", Text: "签名还在验证。等测试报告回来，我再一起核对。"},
			})
			a.transcript.tasks, a.transcript.goal = nil, nil
			a.sessionMeta.Team = &sessionTeam{Enabled: true, Tasks: []sessionTeamTask{
				{ID: "a", Subject: "验证安装包签名", Status: "in_progress", OwnerName: "小林"},
				{ID: "b", Subject: "核对发布材料", Status: "pending", Description: "等 Windows 测试报告完成后，对照更新日志核对版本号。", OwnerName: "桌面客户端 · " + strings.Repeat("兼容性验证组", 4)},
				{ID: "c", Subject: "校对中英文更新日志", Status: "completed"},
			}}
			v := ui.NewTesterWith(a.view, w, h, ui.TesterOptions{Dark: dark, Preferences: ui.Preferences{ReduceMotion: true}})
			v.SetLocale("zh-CN")
			v.Frame()
			b, ok := v.AccessByRole(ui.RoleButton, "核对发布材料")
			if !ok || b.Offscreen {
				t.Fatal(v.Texts())
			}
			v.ClickAt(b.Bounds.X+b.Bounds.W/2, b.Bounds.Y+b.Bounds.H/2)
			v.Frame()
			panel, ok := v.Find("会话面板")
			button, opened := v.AccessByRole(ui.RoleButton, "核对发布材料")
			if !ok || !opened || !button.Expanded || !v.HasText("被依赖阻塞") || panel.X < 0 || panel.X+panel.W > float32(w) || panel.Y+panel.H > float32(h) {
				t.Fatalf("panel=%+v button=%+v frame=%v", panel, button, v.Texts())
			}
			saveInteractionParityImage(t, fmt.Sprintf("team-board-%d", w)+".png", v)
		})
	}
}
