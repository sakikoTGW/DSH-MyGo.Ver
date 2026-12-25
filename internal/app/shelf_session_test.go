package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/features/shelf"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// Exercise the real installed Host, two local sessions and the desktop's
// ordinary navigation transaction. Never issue a turn, create provider
// credentials or use a personal workspace.
func TestShelfSessionInstalledSDK(t *testing.T) {
	a, project, _ := workspaceSwitchFixture(t)
	client, ctx := hostServicesClient(t, false, project.Path)
	first, err := client.Create(ctx, project.Path)
	if err != nil {
		t.Fatal(err)
	}
	second, err := client.Create(ctx, project.Path)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == "" || second.ID == "" || first.ID == second.ID {
		t.Fatal("distinct sessions required")
	}
	a.ctx, a.window, a.client = ctx, nil, client
	a.runtimes[project.Path].client = client
	a.sessions = []dsh.Session{first, second}
	a.running, a.sending = map[string]bool{}, map[string]bool{}
	a.sessionID = first.ID
	a.sessionTitle = "来源对话"
	if err := a.store.SetSession(project.Path, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := a.store.SetDraft(project.Path, "甲的未完成草稿"); err != nil {
		t.Fatal(err)
	}
	a.setComposerDraftText("甲的未完成草稿")
	q := make(chan func(), 64)
	a.runtimeUI = func(f func()) {
		select {
		case q <- f:
		case <-ctx.Done():
		}
	}
	drain := func() {
		t.Helper()
		deadline := time.After(30 * time.Second)
		for a.opening {
			select {
			case f := <-q:
				f()
			case <-deadline:
				t.Fatal("navigation did not settle")
			}
		}
	}
	s := a.localShelf()
	defer s.dispose()
	text := shelf.Item{Kind: shelf.Message, Text: "只引用这一条。", Origin: a.shelfOrigin()}
	if !s.collect(shelf.Collection{text}, false) {
		t.Fatal(s.status)
	}
	v := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() {
			b := ui.ButtonBase(c).Label("已收集的消息").Size(170, 50)
			a.shelfSource(b, s.selected())
			a.workspaceSession(c, project.Path, dsh.Session{ID: second.ID, Title: "目标会话"})
		})
	}, 410, 180)
	shelfTestDrag(t, v, "已收集的消息", "目标会话")
	if !a.opening {
		t.Fatalf("sidebar did not start navigation: %q %q %v", s.status, a.notice, v.Texts())
	}
	a.setComposerDraftText("甲在切换中继续输入")
	drain()
	if a.sessionID != second.ID || !strings.Contains(a.draft, text.Text) || strings.Contains(a.draft, "继续输入") || strings.Contains(a.draft, first.ID) || !strings.Contains(a.draft, "来源对话") {
		t.Fatalf("target draft=%q, second=%v, notice=%q, status=%q", a.draft, a.sessionID == second.ID, a.notice, s.status)
	}
	originalSecond := a.draft
	s.openOrigin(text)
	drain()
	if a.sessionID != first.ID || a.draft != "甲在切换中继续输入" {
		t.Fatalf("source draft=%q, status=%q, notice=%q", a.draft, s.status, a.notice)
	}

	s.take(shelfDrag{items: s.selected()}, shelfIntent{insert: true, quote: true, path: project.Path, session: second.ID})
	if !a.opening {
		t.Fatal("expected a pending switch", s.status)
	}
	a.cancelSessionNavigation()
	// A canceled request must not append to the source or to the restored target.
	a.openSessionTargetWithPreset(project.Path, second.ID, "", nil, nil, nil)
	drain()
	if a.sessionID != second.ID || a.draft != originalSecond {
		t.Fatalf("stale drop changed target: %q (%q / %q)", a.draft, a.notice, s.status)
	}

	prev := composerRunUpload
	t.Cleanup(func() { composerRunUpload = prev })
	composerRunUpload = func(f func()) { f() }
	img := composerClipboardTestPNG(t)
	data := transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, img)))
	s.take(shelfDrag{external: data}, shelfIntent{insert: true})
	files := a.composerFiles[second.ID]
	if len(files) != 1 || files[0].Err != "" || files[0].ReceiptID == "" && files[0].InlineImage == nil || len(a.composerFiles[first.ID]) != 0 {
		t.Fatalf("image stage failure: %d / %q / %q", len(files), a.notice, s.status)
	}
	path := filepath.Join(project.Path, "设计 稿.txt")
	if err := os.WriteFile(path, []byte("native"), 0600); err != nil {
		t.Fatal(err)
	}
	s.take(shelfDrag{paths: []string{path}}, shelfIntent{insert: true})
	if !strings.Contains(a.draft, "设计 稿.txt") || strings.Count(a.draft, text.Text) != 1 {
		t.Fatal(a.draft)
	}
	// This is a real composer session chip, not a text copy of the conversation.
	s.gather(shelfSessionDrag(project.Path, first.ID, "来源对话"))
	group := s.selected()
	if len(group) == 0 || group[len(group)-1].Kind != shelf.Session {
		t.Fatal("no session reference", s.status)
	}
	s.take(shelfDrag{items: shelf.Collection{group[len(group)-1]}}, shelfIntent{insert: true})
	draft := a.composerDraftSnapshot()
	if n := len(draft.References); n < 2 || draft.References[n-1].Kind != composerReferenceSession || draft.References[n-1].ID != first.ID ||
		!strings.Contains(a.composerPromptText(), composerSessionReferenceURI(first.ID)) || strings.Contains(draft.Text, first.ID) ||
		!strings.Contains(draft.Text, "设计 稿.txt") || len(a.composerFiles[second.ID]) != 1 {
		t.Fatalf("session chip lost or replaced existing attachments: %v %s", draft, s.status)
	}
	for _, id := range []string{first.ID, second.ID} {
		opened, err := client.Open(ctx, project.Path, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, msg := range opened.Messages {
			if msg.Role == "user" || msg.Role == "assistant" {
				t.Fatal("a draft caused a model turn")
			}
		}
	}
}
