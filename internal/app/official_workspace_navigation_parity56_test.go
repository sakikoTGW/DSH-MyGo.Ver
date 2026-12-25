package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
)

// Use the real Store, Client line transport, plugin workspace consumer and native
// shell from the list fixture. Only the external Host's reply timing is controlled.
func newWorkspaceNavigationFixture56(t *testing.T, carriers ...string) *workspaceListsFixture56 {
	t.Helper()
	// Production has one desktop; this suite constructs several in one process.
	// Each fixture starts with no background activity, so its first frame must not
	// inherit the prior desktop's badge refresh request.
	previousActivity, previousRefresh := displayedSubagentActivity, lastSubagentBadgeRefresh
	displayedSubagentActivity, lastSubagentBadgeRefresh = "", time.Time{}
	t.Cleanup(func() { displayedSubagentActivity, lastSubagentBadgeRefresh = previousActivity, previousRefresh })
	carrier := workspaceListsCarrier56
	if len(carriers) != 0 {
		carrier = carriers[0]
	}
	f := newWorkspaceListsFixtureWithCarrier56(t, carrier)
	f.a.running = map[string]bool{}
	f.a.pending = map[string]*interaction{}
	f.a.sending = map[string]bool{}
	for _, row := range []struct{ path, id, text string }{{f.first.Path, "lists-a", "甲独立草稿"}, {f.first.Path, "nav-b", "B独立草稿"}, {f.first.Path, "nav-c", "C独立草稿"}, {f.second.Path, "lists-b", "乙独立草稿"}} {
		if err := f.a.store.SetComposerDraft(row.path, row.id, workspace.DraftSnapshot{Text: row.text}); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range f.a.store.Snapshot().Projects {
		if p.Path == f.first.Path {
			f.first = p
			f.a.project = p
		} else if p.Path == f.second.Path {
			f.second = p
		}
	}
	f.a.restoreProjectComposerDraft(f.first)
	f.a.showSession(dsh.Session{ID: "lists-a", CWD: f.first.Path, Title: "甲缓存会话", Messages: []dsh.Message{{ID: "1", Role: "assistant", Text: "甲会话原有正文"}}})
	f.a.sessions = append(f.a.sessions, dsh.Session{ID: "nav-b", CWD: f.first.Path, Title: "同区目标B"}, dsh.Session{ID: "nav-c", CWD: f.first.Path, Title: "同区目标C"})
	f.a.workspaceSessions[f.first.Path] = copyWorkspaceSessionRows(f.a.sessions)
	f.view.Frame()
	f.public.Frame()
	if !f.view.HasText("甲会话原有正文") {
		t.Fatal("native fixture did not render its loaded conversation", f.view.Texts())
	}
	return f
}

func clickWorkspaceNavigation56(t *testing.T, f *workspaceListsFixture56, entry, label string) {
	t.Helper()
	if entry == "public-workspace" {
		if err := f.public.Click("Run workspace consumer"); err != nil {
			t.Fatal(err)
		}
	} else if err := f.view.Click(label); err != nil {
		t.Fatal(err, f.view.Texts())
	}
	f.view.Frame()
	f.public.Frame()
}
func nextWorkspaceNavigation56(t *testing.T, f *workspaceListsFixture56, op string) workspaceListRequest56 {
	t.Helper()
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	for {
		select {
		case event := <-f.client.Events():
			if event.Type != "lists56/request" {
				continue
			}
			var r workspaceListRequest56
			if err := json.Unmarshal(event.Raw, &r); err != nil {
				t.Fatal(err)
			}
			if r.Op != op {
				t.Fatalf("navigation requested %s before %s: %+v", r.Op, op, r)
			}
			return r
		case <-timer.C:
			t.Fatalf("latest explicit navigation target never reached Host (%s); a pending open must not discard the next click", op)
		}
	}
}
func settleWorkspaceNavigation56(t *testing.T, f *workspaceListsFixture56, done func() bool) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for !done() {
		select {
		case fn := <-f.updates:
			fn()
			f.view.Frame()
			f.public.Frame()
		case <-timer.C:
			t.Fatalf("navigation did not settle: project=%s session=%s opening=%t notice=%s", f.a.project.Path, f.a.sessionID, f.a.opening, f.a.notice)
		}
	}
}
func drainWorkspaceNavigation56(f *workspaceListsFixture56) {
	for {
		select {
		case fn := <-f.updates:
			fn()
			f.view.Frame()
			f.public.Frame()
		default:
			return
		}
	}
}
func releaseWorkspaceNavigation56(t *testing.T, f *workspaceListsFixture56, r workspaceListRequest56, title, body string) {
	t.Helper()
	f.release(t, r, dsh.Session{ID: r.SessionID, CWD: r.CWD, Title: title, Messages: []dsh.Message{{ID: "1", Role: "assistant", Text: body}}}, "")
}
func finishWorkspaceNavigationList56(t *testing.T, f *workspaceListsFixture56, path, id, title string) {
	t.Helper()
	r := nextWorkspaceNavigation56(t, f, "list")
	if r.CWD != path {
		t.Fatalf("post-open list belongs to %q, want %q", r.CWD, path)
	}
	f.release(t, r, f.rows(path, id, title), "")
	f.apply(t)
}
func assertWorkspaceNavigationPair56(t *testing.T, f *workspaceListsFixture56, path, id, draft, body string) {
	t.Helper()
	if f.a.project.Path != path || f.a.sessionID != id || f.a.composerDraftText() != draft || body != "" && !f.view.HasText(body) {
		t.Fatalf("loaded workspace/session/composer/body pair changed: project=%s id=%s draft=%q texts=%v", f.a.project.Path, f.a.sessionID, f.a.composerDraftText(), f.view.Texts())
	}
	if f.a.composerDraftState().owner != (composerDraftKey{path, id}) {
		t.Fatal("composer owner differs from the displayed conversation")
	}
}

func TestWorkspaceNavigationLoadedPairNativeParity56(t *testing.T) {
	for _, entry := range []string{"sidebar", "public-workspace"} {
		t.Run(entry, func(t *testing.T) {
			f := newWorkspaceNavigationFixture56(t)
			client := f.a.client
			models, presets, permissions := f.a.settings.modelsLoaded, f.a.settings.presetsLoaded, f.a.settings.permissionsLoaded
			workspaceListsImage56(t, f.view, "navigation-before")
			clickWorkspaceNavigation56(t, f, entry, "乙缓存会话")
			assertWorkspaceNavigationPair56(t, f, f.first.Path, "lists-a", "甲独立草稿", "甲会话原有正文")
			if !f.a.opening || f.a.client != client || f.a.settings.modelsLoaded != models || f.a.settings.presetsLoaded != presets || f.a.settings.permissionsLoaded != permissions {
				t.Fatal("pending same-Host navigation reset the connection or global settings")
			}
			workspaceListsImage56(t, f.view, "navigation-pending")
			open := nextWorkspaceNavigation56(t, f, "open")
			if open.CWD != f.second.Path || open.SessionID != "lists-b" {
				t.Fatal("open addressed the wrong workspace/session", open)
			}
			releaseWorkspaceNavigation56(t, f, open, "乙缓存会话", "乙会话目标正文")
			settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening && f.a.sessionID == "lists-b" })
			assertWorkspaceNavigationPair56(t, f, f.second.Path, "lists-b", "乙独立草稿", "乙会话目标正文")
			if f.a.client != client {
				t.Fatal("switching Session replaced the shared DSH connection")
			}
			finishWorkspaceNavigationList56(t, f, f.second.Path, "lists-b", "乙缓存会话")
			workspaceListsImage56(t, f.view, "navigation-after")
			if got := f.requests(t); len(got) != 2 {
				t.Fatal("one navigation must open then refresh its target without reconnecting", got)
			}
		})
	}
}

func TestWorkspaceNavigationLatestWinsNativeParity56(t *testing.T) {
	for _, late := range []string{"success", "failure"} {
		t.Run(late, func(t *testing.T) {
			f := newWorkspaceNavigationFixture56(t)
			clickWorkspaceNavigation56(t, f, "sidebar", "同区目标B")
			b := nextWorkspaceNavigation56(t, f, "open")
			oldIntent := false
			f.a.selectionAfterOpen = func() { oldIntent = true }
			f.a.sendAfterOpen = true
			clickWorkspaceNavigation56(t, f, "sidebar", "同区目标C")
			c := nextWorkspaceNavigation56(t, f, "open")
			if b.SessionID != "nav-b" || c.SessionID != "nav-c" || c.CWD != f.first.Path {
				t.Fatal("latest target was not sent to the same Host", b, c)
			}
			clickWorkspaceNavigation56(t, f, "sidebar", "同区目标C")
			if got := f.requests(t); len(got) != 2 {
				t.Fatal("same in-flight target opened twice", got)
			}
			if f.view.HasText("重命名会话") {
				if err := f.view.Click("取消"); err != nil {
					t.Fatal(err)
				}
				f.view.Frame()
			}
			releaseWorkspaceNavigation56(t, f, c, "同区目标C", "最新目标C正文")
			settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening && f.a.sessionID == "nav-c" })
			finishWorkspaceNavigationList56(t, f, f.first.Path, "nav-c", "同区目标C")
			failure := ""
			if late == "failure" {
				failure = "obsolete B open failed"
			}
			f.a.notice = "C当前提示"
			f.release(t, b, f.opened(b), failure)
			// The release RPC reply is a transport barrier after the obsolete response.
			_ = f.requests(t)
			drainWorkspaceNavigation56(f)
			assertWorkspaceNavigationPair56(t, f, f.first.Path, "nav-c", "C独立草稿", "最新目标C正文")
			if oldIntent || f.a.sendAfterOpen || f.a.notice != "C当前提示" {
				t.Fatal("superseded open retained its action/send/error intent")
			}
			workspaceListsImage56(t, f.view, "latest-C-after-obsolete-B")
		})
	}
}

func TestWorkspaceNavigationReturnToLoadedNativeParity56(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	clickWorkspaceNavigation56(t, f, "sidebar", "乙缓存会话")
	b := nextWorkspaceNavigation56(t, f, "open")
	clickWorkspaceNavigation56(t, f, "sidebar", "甲缓存会话")
	if f.a.opening {
		t.Fatal("clicking loaded A while B opens did not cancel pending B")
	}
	f.release(t, b, f.opened(b), "")
	_ = f.requests(t)
	drainWorkspaceNavigation56(f)
	assertWorkspaceNavigationPair56(t, f, f.first.Path, "lists-a", "甲独立草稿", "甲会话原有正文")
	if got := f.requests(t); len(got) != 1 {
		t.Fatal("returning to already-loaded A needlessly reopened its history", got)
	}
}

func breakWorkspaceNavigationStore56(t *testing.T, f *workspaceListsFixture56) func() {
	t.Helper()
	path := filepath.Join(filepath.Dir(f.first.Path), "workspace.json")
	backup := path + ".navigation-before"
	if err := os.Rename(path, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		_ = os.Rename(backup, path)
		t.Fatal(err)
	}
	restored := false
	restore := func() {
		if restored {
			return
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(backup, path); err != nil {
			t.Fatal(err)
		}
		restored = true
	}
	t.Cleanup(restore)
	return restore
}

func TestWorkspaceNavigationFailureKeepsOwnerParity56(t *testing.T) {
	t.Run("open-failure", func(t *testing.T) {
		f := newWorkspaceNavigationFixture56(t)
		clickWorkspaceNavigation56(t, f, "sidebar", "乙缓存会话")
		b := nextWorkspaceNavigation56(t, f, "open")
		f.release(t, b, nil, "target unavailable")
		settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening })
		assertWorkspaceNavigationPair56(t, f, f.first.Path, "lists-a", "甲独立草稿", "甲会话原有正文")
		if !strings.Contains(f.a.notice, "target unavailable") {
			t.Fatal("current open failure was not reported", f.a.notice)
		}
		if f.a.store.Snapshot().SelectedPath != f.first.Path {
			t.Fatal("failed open changed the persisted selected workspace")
		}
	})
	t.Run("wrong-workspace-reply", func(t *testing.T) {
		f := newWorkspaceNavigationFixture56(t)
		clickWorkspaceNavigation56(t, f, "sidebar", "同区目标B")
		open := nextWorkspaceNavigation56(t, f, "open")
		f.release(t, open, dsh.Session{ID: open.SessionID, CWD: f.second.Path, Title: "错误工作区", Messages: []dsh.Message{{ID: "1", Text: "错误工作区正文", Role: "assistant"}}}, "")
		settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening })
		assertWorkspaceNavigationPair56(t, f, f.first.Path, "lists-a", "甲独立草稿", "甲会话原有正文")
		if !strings.Contains(f.a.notice, "工作区不匹配") {
			t.Fatal("wrong workspace reply was not rejected", f.a.notice)
		}
	})
	t.Run("flush-failure-does-not-supersede", func(t *testing.T) {
		f := newWorkspaceNavigationFixture56(t)
		clickWorkspaceNavigation56(t, f, "sidebar", "同区目标B")
		b := nextWorkspaceNavigation56(t, f, "open")
		f.a.setComposerDraftText("A打开期间的新编辑")
		restore := breakWorkspaceNavigationStore56(t, f)
		revision := f.a.selectRevision
		clickWorkspaceNavigation56(t, f, "sidebar", "同区目标C")
		if !f.a.opening || f.a.selectRevision != revision || len(f.requests(t)) != 1 {
			t.Fatal("failed draft save cancelled or replaced the valid pending B navigation")
		}
		if !strings.Contains(f.a.notice, "保存草稿失败") {
			t.Fatal("fixture did not reach a real Store write failure", f.a.notice)
		}
		releaseWorkspaceNavigation56(t, f, b, "同区目标B", "B不可提交正文")
		settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening })
		assertWorkspaceNavigationPair56(t, f, f.first.Path, "lists-a", "A打开期间的新编辑", "甲会话原有正文")
		restore()
		clickWorkspaceNavigation56(t, f, "sidebar", "同区目标C")
		c := nextWorkspaceNavigation56(t, f, "open")
		releaseWorkspaceNavigation56(t, f, c, "同区目标C", "C保存恢复后正文")
		settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening && f.a.sessionID == "nav-c" })
		finishWorkspaceNavigationList56(t, f, f.first.Path, "nav-c", "同区目标C")
		assertWorkspaceNavigationPair56(t, f, f.first.Path, "nav-c", "C独立草稿", "C保存恢复后正文")
		for _, p := range f.a.store.Snapshot().Projects {
			if p.Path == f.first.Path && p.ComposerDraft("lists-a").Text != "A打开期间的新编辑" {
				t.Fatal("A edit was saved into the wrong session")
			}
		}
	})
}

func TestWorkspaceNavigationCreateDeduplicatesParity56(t *testing.T) {
	t.Run("same-workspace", func(t *testing.T) {
		f := newWorkspaceNavigationFixture56(t)
		f.a.newSession()
		f.a.newSession()
		reuse := nextWorkspaceNavigation56(t, f, "list")
		f.release(t, reuse, []dsh.Session{}, "")
		create := nextWorkspaceNavigation56(t, f, "create")
		f.a.newSession()
		if got := f.requests(t); len(got) != 2 {
			t.Fatal("repeated new action dispatched another create", got)
		}
		create.SessionID = "navigation-created"
		releaseWorkspaceNavigation56(t, f, create, "唯一新会话", "唯一新会话正文")
		settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening && f.a.sessionID == "navigation-created" })
		finishWorkspaceNavigationList56(t, f, f.first.Path, "navigation-created", "唯一新会话")
	})
	for _, mode := range []string{"cross-success", "cross-failure", "cross-unassigned"} {
		t.Run(mode, func(t *testing.T) {
			f := newWorkspaceNavigationFixture56(t)
			oldID, oldDraft := "lists-a", "甲独立草稿"
			oldBody := "甲会话原有正文"
			newDraft := workspace.DraftSnapshot{}
			if mode == "cross-unassigned" {
				newDraft = workspace.DraftSnapshot{Text: "@target.txt B未分配的草稿", References: []workspace.DraftReference{{Kind: "file", ID: "target.txt", Title: "target.txt", Offset: 0, Length: 11}}}
				if err := f.a.store.SetComposerDraft(f.second.Path, "", newDraft); err != nil {
					t.Fatal(err)
				}
				if !f.a.flushDraft() {
					t.Fatal(f.a.notice)
				}
				if err := f.a.store.SetSession(f.first.Path, ""); err != nil {
					t.Fatal(err)
				}
				f.a.project.SessionID = ""
				f.a.sessionID = ""
				f.a.restoreProjectComposerDraft(f.a.project)
				f.a.restoreComposerDraft(workspace.DraftSnapshot{Text: "A尚未分配的草稿"})
				oldID, oldDraft, oldBody = "", "A尚未分配的草稿", ""
				f.view.Frame()
				f.public.Frame()
				if !f.view.HasText("探索未至之境") || f.a.composerDraftText() != oldDraft {
					t.Fatal("unassigned composer did not start on its real hero view", f.view.Texts())
				}
			}
			pendingDraft := f.a.composerDraftSnapshot()
			models, presets, permissions := f.a.settings.modelsLoaded, f.a.settings.presetsLoaded, f.a.settings.permissionsLoaded
			f.a.nativeWorkspace.sidebar.createIn = "preexisting-initial-connect-intent"
			f.a.newSessionInWorkspace(f.second.Path)
			f.a.newSessionInWorkspace(f.second.Path)
			f.view.Frame()
			f.public.Frame()
			assertWorkspaceNavigationPair56(t, f, f.first.Path, oldID, oldDraft, oldBody)
			if !composerSnapshotsEqual(f.a.composerDraftSnapshot(), pendingDraft) || f.a.settings.modelsLoaded != models || f.a.settings.presetsLoaded != presets || f.a.settings.permissionsLoaded != permissions {
				t.Fatal("cross-workspace creation changed the pending draft or global settings")
			}
			if f.a.client != f.client || !f.a.opening {
				t.Fatal("cross-workspace creation reset the existing Host")
			}
			reuse := nextWorkspaceNavigation56(t, f, "list")
			if reuse.CWD != f.second.Path {
				t.Fatal("new Session reuse looked in the displayed workspace", reuse)
			}
			f.release(t, reuse, []dsh.Session{}, "")
			create := nextWorkspaceNavigation56(t, f, "create")
			f.a.newSessionInWorkspace(f.second.Path)
			if len(f.requests(t)) != 2 {
				t.Fatal("cross-workspace create intent was duplicated", f.requests(t))
			}
			if mode == "cross-failure" {
				f.release(t, create, nil, "cross creation rejected")
				settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening })
				assertWorkspaceNavigationPair56(t, f, f.first.Path, oldID, oldDraft, oldBody)
				if !strings.Contains(f.a.notice, "cross creation rejected") {
					t.Fatal("creation failure was not reported", f.a.notice)
				}
			} else {
				create.SessionID = "cross-created"
				releaseWorkspaceNavigation56(t, f, create, "乙新会话", "乙新会话完整正文")
				settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening && f.a.sessionID == "cross-created" })
				assertWorkspaceNavigationPair56(t, f, f.second.Path, "cross-created", newDraft.Text, "乙新会话完整正文")
				finishWorkspaceNavigationList56(t, f, f.second.Path, "cross-created", "乙新会话")
				if !composerSnapshotsEqual(f.a.composerDraftSnapshot(), newDraft) {
					t.Fatal("cross creation lost the target workspace unassigned rich draft", f.a.composerDraftSnapshot())
				}
				if mode == "cross-unassigned" {
					for _, p := range f.a.store.Snapshot().Projects {
						if p.Path == f.first.Path && p.ComposerDraft("").Text != "A尚未分配的草稿" {
							t.Fatal("A's unassigned draft moved to B")
						}
					}
				}
			}
			if f.a.nativeWorkspace.sidebar.createIn != "preexisting-initial-connect-intent" {
				t.Fatal("foreground creation consumed another initial-connect intent")
			}
		})
	}
}
func TestWorkspaceNavigationDuplicateCallbacksParity56(t *testing.T) {
	for _, failure := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[failure], func(t *testing.T) {
			f := newWorkspaceNavigationFixture56(t)
			success, failed := 0, 0
			after := func() {
				success++
				if f.a.sessionID != "nav-b" || f.a.project.Path != f.first.Path {
					t.Fatal("coalesced callback received another owner")
				}
			}
			rejected := func(string) { failed++ }
			f.a.openSessionWithPreset("nav-b", "", after, rejected)
			open := nextWorkspaceNavigation56(t, f, "open")
			f.a.openSessionWithPreset("nav-b", "", after, rejected)
			if len(f.requests(t)) != 1 {
				t.Fatal("coalescing repeated an existing target's Host request")
			}
			if failure {
				f.release(t, open, nil, "coalesced target unavailable")
			} else {
				releaseWorkspaceNavigation56(t, f, open, "同区目标B", "合并目标正文")
			}
			settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening })
			if failure {
				if success != 0 || failed != 2 {
					t.Fatal("duplicate failure callbacks were lost", success, failed)
				}
			} else {
				if success != 2 || failed != 0 {
					t.Fatal("duplicate success callbacks were lost", success, failed)
				}
				finishWorkspaceNavigationList56(t, f, f.first.Path, "nav-b", "同区目标B")
			}
		})
	}
}

func TestWorkspaceNavigationSharedRuntimeAliasParity56(t *testing.T) {
	carrier := strings.Replace(workspaceListsCarrier56, "if(q.op==='list'||q.op==='open'||q.op==='create')", "if(['list','open','create','send'].includes(q.op))", 1)
	f := newWorkspaceNavigationFixture56(t, carrier)
	runtime := &projectRuntime{client: f.client, active: map[string]struct{}{"lists-a": {}}}
	f.a.runtimes = map[string]*projectRuntime{f.first.Path: runtime}
	if f.a.runtimes[f.second.Path] != nil {
		t.Fatal("fixture already had the target runtime alias")
	}
	clickWorkspaceNavigation56(t, f, "sidebar", "乙缓存会话")
	open := nextWorkspaceNavigation56(t, f, "open")
	releaseWorkspaceNavigation56(t, f, open, "乙缓存会话", "首次访问乙工作区正文")
	settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening && f.a.sessionID == "lists-b" })
	finishWorkspaceNavigationList56(t, f, f.second.Path, "lists-b", "乙缓存会话")
	if f.a.client != f.client || f.a.runtimes[f.second.Path] != runtime || f.a.runtimes[f.first.Path] != runtime {
		t.Fatal("navigation did not alias the already-shared runtime")
	}
	f.a.restoreComposerDraft(workspace.DraftSnapshot{Text: "乙会话真实发送"})
	f.a.send()
	send := nextWorkspaceNavigation56(t, f, "send")
	if send.SessionID != "lists-b" {
		t.Fatal("prompt addressed another conversation", send)
	}
	f.release(t, send, map[string]any{"accepted": true}, "")
	settleWorkspaceNavigation56(t, f, func() bool { return !f.a.sending["lists-b"] })
	if f.a.composerDraftText() != "" {
		t.Fatal("accepted send in a newly visited workspace never settled its draft", f.a.composerDraftText())
	}
}

type navigationBlockedRead56 struct {
	entered, release chan struct{}
	once             sync.Once
}

func (r *navigationBlockedRead56) Read([]byte) (int, error) {
	r.once.Do(func() { close(r.entered) })
	<-r.release
	return 0, io.EOF
}
func (*navigationBlockedRead56) Close() error { return nil }

func TestWorkspaceNavigationRetiresBlockedFileOwnerParity56(t *testing.T) {
	f := newWorkspaceNavigationFixture56(t)
	body := &navigationBlockedRead56{entered: make(chan struct{}), release: make(chan struct{})}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(body.release) }) }
	t.Cleanup(release)
	f.a.fileActions.sourcePolicy = fileSourcePolicy{Transport: fileSourceRoundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: body}, nil
	})}
	operations := f.a.originalFileOperations()
	exportRoot, downloads := t.TempDir(), t.TempDir()
	operations.drags.root = exportRoot
	handle, err := operations.drags.prepare(t.Context(), fileActionSource{Bytes: []byte("old owner bytes"), Name: "owner.bin"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, finish, err := operations.operation(nil)
	if err != nil {
		t.Fatal(err)
	}
	written := make(chan error, 1)
	go func() {
		_, err := fileSourceDownload(ctx, operations.policy, fileActionSource{URL: "https://fixture.invalid/blocked.bin", Name: "blocked.bin"}, downloads)
		finish()
		written <- err
	}()
	select {
	case <-body.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("real original reader did not enter its blocked Read")
	}
	clickWorkspaceNavigation56(t, f, "sidebar", "乙缓存会话")
	open := nextWorkspaceNavigation56(t, f, "open")
	if operations.ctx.Err() != nil {
		t.Fatal("opening a target prematurely cancelled the still-displayed owner's operation")
	}
	committed := make(chan struct{})
	forced := make(chan bool, 1)
	go func() {
		select {
		case <-committed:
			forced <- false
		case <-time.After(3 * time.Second):
			release()
			forced <- true
		}
	}()
	releaseWorkspaceNavigation56(t, f, open, "乙缓存会话", "文件收尾期间仍可切换正文")
	settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening && f.a.sessionID == "lists-b" })
	close(committed)
	if <-forced {
		t.Fatal("UI commit waited for a context-ignoring source Read to finish")
	}
	if operations.ctx.Err() == nil || f.a.fileActions.originals != nil {
		t.Fatal("new pair retained the old file-operation owner")
	}
	if _, err := operations.drags.take(context.Background(), handle); err == nil {
		t.Fatal("old file drag handle remained redeemable while cleanup was waiting")
	}
	finishWorkspaceNavigationList56(t, f, f.second.Path, "lists-b", "乙缓存会话")
	release()
	select {
	case err := <-written:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("retired original IO did not observe cancellation", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("retired file IO did not finish after releasing Read")
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		entries, err := os.ReadDir(exportRoot)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) == 0 {
			break
		}
		select {
		case <-ticker.C:
		case <-deadline.C:
			t.Fatal("retired export cleanup never removed its private files")
		}
	}
	if entries, err := os.ReadDir(downloads); err != nil || len(entries) != 0 {
		t.Fatal("cancelled download left a partial output", entries, err)
	}
	fresh := f.a.originalFileOperations()
	if fresh == operations || fresh.ctx.Err() != nil {
		t.Fatal("new conversation did not receive an independent file-operation lifetime")
	}
	if err := f.a.closeFileSources(); err != nil {
		t.Fatal(err)
	}
}

func navigationEventCarrier56(t *testing.T) string {
	t.Helper()
	marker := "if(q.op==='close'){respond(q,{});break;}"
	replacement := `if(q.op==='call'&&q.service==='navigation56'&&q.method==='events'){for(const event of q.args[0])emit({kind:'event',event});respond(q,{});continue;}` + marker
	if !strings.Contains(workspaceListsCarrier56, marker) {
		t.Fatal("fixture carrier no longer exposes its transport boundary")
	}
	return strings.Replace(workspaceListsCarrier56, marker, replacement, 1)
}
func injectNavigationEvents56(t *testing.T, f *workspaceListsFixture56, events []dsh.Event) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := f.client.Call(ctx, "navigation56", "events", events); err != nil {
		t.Fatal(err)
	}
	marker := events[len(events)-1].SessionID
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for !f.a.completedSessions[marker] {
		select {
		case fn := <-f.updates:
			fn()
		case <-timer.C:
			t.Fatal("real follower did not apply the injected event batch")
		}
	}
	f.view.Frame()
	f.public.Frame()
}
func requestThroughNavigationFollow56(t *testing.T, f *workspaceListsFixture56, op string, index int) workspaceListRequest56 {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		rows := f.requests(t)
		for _, r := range rows {
			if r.Index >= index && r.Op == op {
				return r
			}
		}
		select {
		case fn := <-f.updates:
			fn()
			f.view.Frame()
			f.public.Frame()
		case <-timer.C:
			t.Fatalf("Host never received %s after request %d", op, index)
		}
	}
}
func TestWorkspaceNavigationEventOwnerBoundParity56(t *testing.T) {
	for _, mode := range []string{"offscreen", "create-resync", "questions-bytes", "repeated-overflow"} {
		t.Run(mode, func(t *testing.T) {
			f := newWorkspaceNavigationFixture56(t, navigationEventCarrier56(t))
			create := mode == "create-resync" || mode == "repeated-overflow"
			unassigned := workspace.DraftSnapshot{Text: "@owner.txt 待创建的丰富草稿", References: []workspace.DraftReference{{Kind: "file", ID: "owner.txt", Title: "owner.txt", Offset: 0, Length: 10}}}
			if mode == "create-resync" {
				// Exercise the first composer before any Session owns it, including its
				// semantic reference spans, rather than borrowing a loaded Session's draft.
				if !f.a.flushDraft() {
					t.Fatal(f.a.notice)
				}
				if err := f.a.store.SetSession(f.first.Path, ""); err != nil {
					t.Fatal(err)
				}
				project := f.first
				project.SessionID = ""
				f.a.project = project
				f.a.sessionID = ""
				f.a.restoreProjectComposerDraft(project)
				f.a.restoreComposerDraft(unassigned)
				f.view.Frame()
				f.public.Frame()
				if !f.view.HasText("探索未至之境") || !composerSnapshotsEqual(f.a.composerDraftSnapshot(), unassigned) {
					t.Fatal("unassigned rich composer fixture did not retain its real hero state", f.a.composerDraftSnapshot(), f.view.Texts())
				}
			}
			if create {
				f.a.newSession()
				list := nextWorkspaceNavigation56(t, f, "list")
				f.release(t, list, []dsh.Session{}, "")
			} else {
				clickWorkspaceNavigation56(t, f, "sidebar", "同区目标B")
			}
			op := "open"
			if create {
				op = "create"
			}
			original := nextWorkspaceNavigation56(t, f, op)
			runtime := &projectRuntime{client: f.client, active: map[string]struct{}{}}
			f.a.runtimes = map[string]*projectRuntime{f.first.Path: runtime}
			followDone := make(chan struct{})
			go func() { f.a.follow(f.first.Path, runtime); close(followDone) }()
			t.Cleanup(func() {
				_ = f.client.Close()
				select {
				case <-followDone:
				case <-time.After(3 * time.Second):
					t.Error("test follower did not close")
				}
			})
			target := "nav-b"
			if create {
				target = "created-event-target"
			}
			events := make([]dsh.Event, 0, 4100)
			for i := 0; i < 4096; i++ {
				id := "offscreen-busy"
				if mode == "repeated-overflow" {
					id = "offscreen-busy"
				}
				events = append(events, dsh.Event{SessionID: id, Type: "status", Status: "running"})
			}
			if mode == "questions-bytes" {
				events = []dsh.Event{{SessionID: target, Type: "status", Status: "running", Questions: json.RawMessage(`"` + strings.Repeat("q", navigationEventByteLimit56+1) + `"`)}}
			}
			events = append(events, dsh.Event{SessionID: target, Type: "status", Status: "running"}, dsh.Event{SessionID: "event-batch-one", Type: "turn/end"})
			injectNavigationEvents56(t, f, events)
			if f.a.sessionNavigation == nil || len(f.a.sessionNavigation.events) > navigationEventLimit56 || f.a.sessionNavigation.eventBytes > navigationEventByteLimit56 {
				t.Fatal("opening event staging grew beyond its owner budget")
			}
			original.SessionID = target
			releaseWorkspaceNavigation56(t, f, original, "事件目标", "完整目标历史正文")
			if mode == "create-resync" {
				// The in-flight create already captured its unknown-ID intent. Save the
				// rich draft edited while it was pending before the result is committed.
				f.a.restoreComposerDraft(unassigned)
			}
			last := original
			if mode != "offscreen" {
				last = requestThroughNavigationFollow56(t, f, "open", original.Index+1)
				if last.SessionID != target {
					t.Fatal("overflow refresh targeted another Session", last)
				}
				if mode == "repeated-overflow" {
					more := make([]dsh.Event, 0, 1100)
					for i := 0; i < navigationEventLimit56+1; i++ {
						more = append(more, dsh.Event{SessionID: target, Type: "status", Status: "running"})
					}
					more = append(more, dsh.Event{SessionID: "event-batch-two", Type: "turn/end"})
					injectNavigationEvents56(t, f, more)
				}
				releaseWorkspaceNavigation56(t, f, last, "事件目标", "重新同步完整目标历史正文")
			}
			settleWorkspaceNavigation56(t, f, func() bool { return !f.a.opening })
			if mode == "repeated-overflow" {
				assertWorkspaceNavigationPair56(t, f, f.first.Path, "lists-a", "甲独立草稿", "甲会话原有正文")
				if !strings.Contains(f.a.notice, "重新打开") {
					t.Fatal("incomplete target was silently admitted", f.a.notice)
				}
			} else {
				body := "完整目标历史正文"
				if mode != "offscreen" {
					body = "重新同步完整目标历史正文"
				}
				if !f.view.HasText(body) || f.a.sessionID != target || !f.a.running[target] {
					t.Fatal("target's current history or critical running state was lost", f.a.sessionID, f.a.running, f.view.Texts())
				}
				if mode == "create-resync" {
					got := f.a.composerDraftSnapshot()
					if got.Text != unassigned.Text || len(got.References) != 1 || got.References[0] != unassigned.References[0] {
						t.Fatal("resync lost the unassigned rich draft or its reference owner", got)
					}
					if f.a.composerDraftState().owner != (composerDraftKey{f.first.Path, target}) {
						t.Fatal("created rich draft retained its blank-session owner")
					}
				}
				list := requestThroughNavigationFollow56(t, f, "list", last.Index+1)
				if mode == "offscreen" && list.Index != original.Index+1 {
					t.Fatal("offscreen traffic forced an unnecessary target reopen", f.requests(t))
				}
				f.release(t, list, f.rows(f.first.Path, target, "事件目标"), "")
				settleWorkspaceNavigation56(t, f, func() bool { return len(f.a.sessions) == 1 && f.a.sessions[0].ID == target })
			}
		})
	}
}
