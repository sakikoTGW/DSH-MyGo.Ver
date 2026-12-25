package app

import (
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/features/shelf"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
)

func TestShelfConversationThroughCaption(t *testing.T) {
	s := shelfDesktopFixture(t)
	a := s.app
	src := dsh.Session{ID: "session-private-42", Title: "预约页 [旧] 🐋", State: "running"}
	a.sessions = []dsh.Session{src}
	a.draft = "原有草稿"
	doc := a.composerDraftDocument()
	doc.Edit(func(e *richtext.Edit) { e.Select(2, 0) })
	s.tab, s.search = shelfPinned, "不打断搜索"
	v := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Background(c.Theme().Background).Children(func() {
			a.titleStripFrame(c, c.Theme().Background, true)
			ui.Column(c).Width(300).Margin(12).Children(func() {
				a.workspaceSession(c, a.project.Path, src)
				a.shelfTextAction(c, shelf.Item{Kind: shelf.Message, Text: "参考这次讨论", Origin: a.shelfOrigin()})
			})
			card := ui.Box(c).Margin(20).FillWidth().Height(100).Label("草稿区")
			a.shelfComposerTarget(c, card)
		})
	}, 920, 370)
	shelfClick(t, v, "暂存消息")
	shelfTestDrag(t, v, src.Title, "Pocket")
	v.Advance(time.Second)
	if s.search != "不打断搜索" || s.tab != shelfPinned || s.review || s.opening || a.opening || a.draft != "原有草稿" || len(s.selection) != 2 {
		t.Fatalf("unexpected gather: %#v %q %s %v", s.selection, a.draft, s.status, v.Texts())
	}
	group := s.selected()
	if group[1].Kind != shelf.Session || group[1].Origin.Project != a.project.Path || group[1].Text != src.Title || group[0].Text != "参考这次讨论" {
		t.Fatal(group)
	}
	if _, label := s.sessionDetail(group[1]); label != "会话进行中" {
		t.Fatal(label)
	}
	a.running = map[string]bool{src.ID: false}
	if _, label := s.sessionDetail(group[1]); label == "会话进行中" {
		t.Fatal("stale running state")
	}
	shelfClick(t, v, "暂存消息")
	if len(s.selection) != 2 || s.selected()[0].Kind != shelf.Message {
		t.Fatal(s.selected())
	}
	shelfTestImage(t, v, "caption-group")
	shelfTestDrag(t, v, "Pocket", "草稿区")
	got := a.composerDraftSnapshot()
	if len(got.References) != 1 || got.References[0].Kind != composerReferenceSession || got.References[0].ID != src.ID || got.Text != "原有\n\n参考这次讨论\n\n@"+src.Title+"\n\n草稿" {
		t.Fatalf("draft lost group: %#v, status=%s", got, s.status)
	}
	if !strings.Contains(a.composerPromptText(), composerSessionReferenceURI(src.ID)) || strings.Contains(got.Text, src.ID) {
		t.Fatal("session reference degraded to plain text")
	}
	doc.Undo()
	if doc.Text().String() != "原有草稿" {
		t.Fatal(doc.Text().String())
	}
	s.clearSelection()
	if len(s.book.Items) != 2 || len(s.selection) != 0 {
		t.Fatal("clearing also deleted material")
	}
	shelfTestDrag(t, v, src.Title, "草稿区")
	if len(a.composerDraftSnapshot().References) != 1 || len(s.selection) != 0 || a.opening {
		t.Fatal("direct session drop failed", s.status)
	}
}

func TestShelfSessionReferenceRefusesInvalidGroup(t *testing.T) {
	s := shelfDesktopFixture(t)
	a := s.app
	a.draft = "不能丢"
	a.composerDraftDocument()
	origin := t.TempDir()
	src := dsh.Session{ID: "remote", Title: "外部会话"}
	a.workspaceSessions = map[string][]dsh.Session{origin: {src}}
	a.isolateWorkspaces = true
	for _, d := range []shelfDrag{shelfSessionDrag(a.project.Path, a.sessionID, "自己"), shelfSessionDrag(origin, src.ID, src.Title), shelfSessionDrag(a.project.Path, "missing", "已删除")} {
		s.take(d, shelfIntent{insert: true, prepend: shelf.Collection{shelf.Plain("不应写入")}})
		if !s.problem || a.draft != "不能丢" || a.opening {
			t.Fatal(a.draft, s.status)
		}
		s.problem = false
	}
	a.isolateWorkspaces = false
	s.gather(shelfSessionDrag(origin, src.ID, src.Title))
	s.pin(s.selected()[0])
	s.gather(shelfSessionDrag(origin, src.ID, "新名字"))
	if len(s.selection) != 1 || !s.selected()[0].Pinned || s.selected()[0].Text != "新名字" {
		t.Fatal(s.selected())
	}
	intent := shelfIntent{insert: true, quote: true, instruction: "结合 {{内容}} 解释"}
	a.archivedSessions = map[string]bool{src.ID: true}
	s.applySelection(intent)
	if !s.problem || a.draft != "不能丢" {
		t.Fatal(a.draft, s.status)
	}
	delete(a.archivedSessions, src.ID)
	s.applySelection(intent)
	if !strings.Contains(a.draft, "新名字") || len(a.composerDraftSnapshot().References) != 1 {
		t.Fatal(a.draft, s.status)
	}
}

func TestShelfJobSnapshotIsExplicit(t *testing.T) {
	s := shelfDesktopFixture(t)
	a := s.app
	job := rightbarJob{ID: "job-private-id", Command: "go test ./ui", Status: "running"}
	snap := &jobsOutputSnapshot{loaded: true, status: "running", text: "first result", gap: true, fetched: time.Now().Add(time.Hour)}
	state := jobsPanelFor(a)
	state.output[job.ID] = snap
	v := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			a.titleStripFrame(c, c.Theme().Background, true)
			ui.Column(c).Width(340).Children(func() { jobsRow(a, c, job, state) })
		})
	}, 800, 440)
	shelfTestDrag(t, v, job.Command, "Pocket")
	if state.expanded != "" || len(s.selected()) != 1 || strings.Contains(s.selected()[0].Text, snap.text) {
		t.Fatal(state.expanded, s.selected())
	}
	shelfClick(t, v, job.Command)
	shelfClick(t, v, "暂存任务和当前输出")
	if len(s.selection) != 2 {
		t.Fatal(s.status, s.selected())
	}
	captured := s.selected()[1]
	snap.text = "later private output"
	v.Frame()
	if captured.Origin.Job != job.ID || captured.Origin.Session != a.sessionID || !strings.Contains(captured.Text, "first result") || !strings.Contains(captured.Text, "部分输出") || strings.Contains(captured.Text, job.ID) || strings.Contains(s.selected()[1].Text, snap.text) {
		t.Fatal(captured)
	}
	state.expanded = ""
	a.revealShelfJob(captured.Origin.Job)
	if state.expanded != job.ID || !a.sessionPanel.revealJob || state.killArmed != "" || state.killPending != "" {
		t.Fatal("wrong job or changed lifecycle")
	}
}
