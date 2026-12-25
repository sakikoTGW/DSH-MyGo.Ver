package app

import (
	"encoding/json"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// A re-opened conversation has no local echo. Its inbox should still show a
// pending interjection beside a draft. Opt in to a screenshot with
// MYGO_CHAT_READING_ARTIFACTS. All display content comes from the fixture.
func TestSteeringPreviewOnReopen(t *testing.T) {
	a := readingDesktop(t, []dsh.Message{
		{ID: "1", Role: "user", Text: "周末去海边拍照。把这几条笔记整理成一条步行路线吧。"},
		{ID: "2", Role: "assistant", Text: "## 从旧车站走到防波堤\n\n把海边留给日落。先拍街区的细节，再去码头等光，沿途不用折返。\n\n| 时间 | 地点 | 拍什么 |\n| --- | --- | --- |\n| 15:30 | 旧车站 | 站牌和长椅上的树影 |\n| 16:20 | 唱片店 | 橱窗里的街景倒影 |\n| 17:10 | 防波堤 | 逆光里回港的渔船 |\n\n我再把每一段的步行时间补上。"},
	})
	a.sessionTitle = "周末的海边散步"
	a.sidebarCollapsed = false
	a.projects[0].Name = "旅行笔记"
	a.projects[1].Name = "相机手册"
	a.project = a.projects[0]
	a.sessions = []dsh.Session{{ID: "reading", Title: a.sessionTitle}, {ID: "notes", Title: "去海边的路线"}, {ID: "light", Title: "蓝调时刻怎么拍"}}
	a.workspaceSessions[a.project.Path] = a.sessions
	a.workspaceSessions[a.projects[1].Path] = []dsh.Session{{ID: "lens", Title: "定焦镜头的选择"}}
	a.workspaceExpanded = map[string]bool{a.project.Path: true, a.projects[1].Path: true}
	a.running[a.sessionID] = true
	a.readDisplayMetadata(json.RawMessage(`{"type":"projection","key":"inbox","seq":3,"value":{"next-step":[{"id":"q1","source":{"kind":"user","rpcId":"r1"},"content":[{"type":"text","text":"顺路加一家可以冲洗胶卷的店。"}]}]}}`))
	a.setComposerDraftText("如果下雨，就多留一点时间逛唱片店。")
	v := ui.NewTester(a.view, 1240, 812)
	v.SetLocale("zh-CN")
	v.Frame()
	v.Frame()
	if !v.HasText("等待下一步处理") || !v.HasText("顺路加一家可以冲洗胶卷的店。") || len(a.queueDockRows()) != 0 {
		t.Fatalf("missing pending interjection after reopen: %v", v.Texts())
	}
	readingShot(t, v, "conversation")
}
