package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// TestConversationSubagentBreadcrumbFrame checks the child Session's header
// lineage: the parent title as a back crumb and the child's own title as a
// sibling switcher (ui-subagent SubagentHeaderLineage.tsx:209-245).
func TestConversationSubagentBreadcrumbFrame(t *testing.T) {
	a := &desktop{sessionID: "c1", sessions: []dsh.Session{{ID: "p1", Title: "主任务"}}}
	meta := &sessionMeta{Origin: subagentOrigin, ParentSession: "p1"}
	meta.Siblings = []sessionSubagent{{ID: "c1", Label: "子任务 A"}, {ID: "c2", Label: "子任务 B"}}
	meta.SiblingsLoaded = true
	a.sessionMetas = map[string]*sessionMeta{"c1": meta}
	a.sessionMeta = *meta
	if !a.isSubagentSession() {
		t.Fatal("a child Session did not report itself as a subagent session")
	}
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		if _, ok := a.subagentBreadcrumb(c); !ok {
			t.Fatal("the child Session rendered no breadcrumb")
		}
	}, 900, 200)
	view.Frame()
	for _, want := range []string{"主任务", "子任务 A"} {
		if !view.HasText(want) {
			t.Fatalf("breadcrumb is missing %q: %v", want, view.Texts())
		}
	}
	for _, label := range []string{"主任务", "切换子智能体：子任务 A"} {
		box, ok := view.Find(label)
		if !ok {
			t.Fatalf("%q has no box: %v", label, view.Texts())
		}
		if box.H < 27 || box.H > 29 {
			t.Fatalf("%q height = %v; want the 28px header row", label, box.H)
		}
	}
	// A root Session uses the plain title instead of a breadcrumb.
	root := &desktop{sessionID: "p1", sessions: a.sessions}
	rootMeta := &sessionMeta{SiblingsLoaded: true}
	root.sessionMetas = map[string]*sessionMeta{"p1": rootMeta}
	root.sessionMeta = *rootMeta
	rootView := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		if _, ok := root.subagentBreadcrumb(c); ok {
			t.Fatal("a root Session rendered a breadcrumb")
		}
	}, 900, 200)
	rootView.Frame()
}

// TestConversationSubagentSwitchListsSiblings checks the switcher menu: the
// parent's catalog rows with the current child marked, and the main-session
// entry (SubagentHeaderLineage.tsx:128-204, SubagentCatalog.tsx).
func TestConversationSubagentSwitchListsSiblings(t *testing.T) {
	a := &desktop{sessionID: "c1", sessions: []dsh.Session{{ID: "p1", Title: "主任务"}}}
	meta := &sessionMeta{Origin: subagentOrigin, ParentSession: "p1", SiblingsLoaded: true}
	meta.Siblings = []sessionSubagent{{ID: "c1", Label: "子任务 A"}, {ID: "c2", Label: "子任务 B"}}
	a.sessionMetas = map[string]*sessionMeta{"c1": meta}
	a.sessionMeta = *meta
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.subagentBreadcrumb(c)
	}, 900, 300)
	view.Frame()
	if err := view.Click("子任务 A"); err != nil {
		t.Fatalf("open the sibling switcher: %v", err)
	}
	view.Frame()
	for _, want := range []string{"主会话", "子任务 B"} {
		if !view.HasText(want) {
			t.Fatalf("the switcher menu is missing %q: %v", want, view.Texts())
		}
	}
}

// TestConversationSubagentOpenRecordsParent checks that entering a child sets
// the parent address openSession uses to call the runtime's OpenSubagent path
// (internal/dsh/dsh.go:792-799, desktop.go:304-321).
func TestConversationSubagentOpenRecordsParent(t *testing.T) {
	a := &desktop{}
	a.openSubagentSession("p1", "c1")
	if a.team.parents["c1"] != "p1" {
		t.Fatalf("parent map = %v; want c1 -> p1", a.team.parents)
	}
	// Opening the current Session or an unaddressed child is a no-op.
	a.openSubagentSession("p1", "")
	a.openSubagentSession("", "c9")
	if len(a.team.parents) != 1 {
		t.Fatalf("parent map grew on a no-op: %v", a.team.parents)
	}
	// A nested child's parent is itself a child; the back path keeps its own
	// direct parent recorded so the runtime reads it under the same address.
	a.sessionMetas = map[string]*sessionMeta{"p2": {ParentSession: "p1"}}
	a.openParentSession("p2")
	if a.team.parents["p2"] != "p1" {
		t.Fatalf("nested parent map = %v; want p2 -> p1", a.team.parents)
	}
}

func TestConversationSessionForkErrorsKeepConversation(t *testing.T) {
	for _, tc := range []struct {
		name, code, want string
	}{
		{"unfinished source", "session/fork-unavailable", "无法分叉会话"},
		{"migration required", "session/migration-required", "请先打开原会话完成迁移"},
		{"attachment failed after creation", "session/workspace-attach-failed", "会话已分叉，但未能关联到工作区"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &dsh.Client{}
			a := &desktop{
				client: client, project: workspace.Project{Path: "source-project"},
				sessionID: "source", draft: "unsent draft",
				sessions: []dsh.Session{{ID: "source"}},
			}
			failure := fmt.Errorf("fork rejected: %w", &dsh.RequestError{Code: tc.code, Message: "Host business rejection"})
			a.completeSessionFork(client, a.project.Path, sessionForkResult{err: failure})
			if !strings.Contains(a.notice, tc.want) || !strings.Contains(a.notice, tc.code) || !strings.Contains(a.notice, "Host business rejection") {
				t.Fatalf("fork failure lost its action or business diagnostic: %q", a.notice)
			}
			if a.sessionID != "source" || a.draft != "unsent draft" || len(a.sessions) != 1 || a.sessions[0].ID != "source" || len(a.team.parents) != 0 {
				t.Fatalf("a rejected fork changed the conversation: id=%q draft=%q sessions=%+v", a.sessionID, a.draft, a.sessions)
			}
		})
	}
}

// Only the external provider response is supplied by this test. Session
// creation, fork boundaries, catalog reads, and cold replay use the real Host.
func TestConversationSessionForkInstalledHost(t *testing.T) {
	runtimeRoot := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if runtimeRoot == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT to verify the real session fork action")
	}
	var requests atomic.Int64
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" {
			http.NotFound(w, r)
			return
		}
		var request struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		requests.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		emit := func(kind string, fields map[string]any) {
			fields["type"] = kind
			data, _ := json.Marshal(fields)
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", kind, data)
		}
		emit("message_start", map[string]any{"message": map[string]any{
			"id": "msg_fork_source", "type": "message", "role": "assistant", "model": request.Model,
			"content": []any{}, "stop_reason": nil, "stop_sequence": nil,
			"usage": map[string]any{"input_tokens": 25, "output_tokens": 0},
		}})
		emit("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
		emit("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "text_delta", "text": "Completed source answer."}})
		emit("content_block_stop", map[string]any{"index": 0})
		emit("message_delta", map[string]any{"delta": map[string]any{"stop_reason": "end_turn", "stop_sequence": nil}, "usage": map[string]any{"output_tokens": 40}})
		emit("message_stop", map[string]any{})
	}))
	defer model.Close()
	t.Setenv("DEEPSEEK_API_KEY", "local-fork-fixture-not-a-secret")
	t.Setenv("DEEPSEEK_BASE_URL", model.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
	defer cancel()
	path, state := t.TempDir(), t.TempDir()
	config := dsh.Config{
		RuntimeRoot: runtimeRoot, StateDir: state, WorkingDirectory: path,
		PermissionMode: "read-only", InheritProviderCredentials: true,
	}
	client, err := dsh.New(ctx, config)
	if err != nil {
		t.Fatalf("boot actual fork Host: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	source, err := client.Create(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	a := &desktop{
		client: client, project: workspace.Project{Path: path},
		sessionID: source.ID, sessionTitle: "Current conversation",
		draft: "Keep this unsent draft", savedDraft: "Keep this saved draft",
		sessions: []dsh.Session{source},
	}
	empty := requestSessionFork(ctx, client, path, source.ID, 0)
	var rejection *dsh.RequestError
	if !errors.As(empty.err, &rejection) || rejection.Code != "session/fork-unavailable" || empty.id != "" {
		t.Fatalf("empty source fork = %+v; want real session/fork-unavailable", empty)
	}
	a.completeSessionFork(client, path, empty)
	if !strings.Contains(a.notice, rejection.Code) || len(a.sessions) != 1 {
		t.Fatalf("rejected fork was presented as created: notice=%q sessions=%+v", a.notice, a.sessions)
	}
	const prompt = "Complete one source turn for the session fork test."
	if err := client.Send(ctx, source.ID, prompt); err != nil {
		t.Fatal(err)
	}
	completed := false
	for !completed {
		select {
		case <-ctx.Done():
			t.Fatalf("wait for the source turn: %v", ctx.Err())
		case event, ok := <-client.Events():
			if !ok || event.Type == "error" {
				t.Fatalf("source event stream failed: open=%v event=%+v", ok, event)
			}
			completed = event.SessionID == source.ID && event.Type == "turn/end"
		}
	}
	source, err = client.Open(ctx, path, source.ID)
	if err != nil {
		t.Fatal(err)
	}
	conversation := func(session dsh.Session) []string {
		var rows []string
		for _, message := range session.Messages {
			if message.Role == "user" || message.Role == "assistant" {
				rows = append(rows, message.Role+": "+message.Text)
			}
		}
		return rows
	}
	want := conversation(source)
	if len(want) != 2 || !strings.Contains(want[0], prompt) || !strings.Contains(want[1], "Completed source answer.") {
		t.Fatalf("source did not complete the provider-backed turn: %q", want)
	}
	before := requests.Load()
	result := requestSessionFork(ctx, client, path, source.ID, 0)
	if result.err != nil || result.refreshErr != nil || result.id == "" || result.id == source.ID {
		t.Fatalf("real Host fork did not publish a distinct catalogued session: %+v", result)
	}
	a.completeSessionFork(client, path, result)
	if a.notice != "" || a.sessionID != source.ID || a.sessionTitle != "Current conversation" || a.draft != "Keep this unsent draft" || a.savedDraft != "Keep this saved draft" || len(a.team.parents) != 0 {
		t.Fatalf("fork changed the active conversation: id=%q title=%q draft=%q notice=%q", a.sessionID, a.sessionTitle, a.draft, a.notice)
	}
	if len(a.sessions) != 2 || !reflect.DeepEqual(a.workspaceSessions[path], a.sessions) {
		t.Fatalf("the new fork was not published to the project catalog: %+v", a.sessions)
	}
	for _, session := range a.sessions {
		if session.ID == result.id && session.Origin != "" {
			t.Fatalf("ordinary fork was presented as a subagent: %+v", session)
		}
	}
	child, err := client.Open(ctx, path, result.id)
	if err != nil || !reflect.DeepEqual(conversation(child), want) {
		t.Fatalf("fork history = %q, error=%v; want inherited history %q", conversation(child), err, want)
	}
	after, err := client.Open(ctx, path, source.ID)
	if err != nil || !reflect.DeepEqual(conversation(after), want) || requests.Load() != before {
		t.Fatalf("fork changed its source or started a model request: history=%q requests=%d (before fork %d) error=%v", conversation(after), requests.Load(), before, err)
	}
	// Advance the original and then branch from its first response. Checking
	// text alone cannot detect a cut at assistant/message: the Host also
	// returns that text for an unfinished prefix with synthetic closers.
	if err := client.Send(ctx, source.ID, "This second turn must not be inherited."); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case <-ctx.Done():
			t.Fatalf("wait for second turn: %v", ctx.Err())
		case event, ok := <-client.Events():
			if !ok || event.Type == "error" {
				t.Fatalf("second turn failed: open=%v event=%+v", ok, event)
			}
			if event.SessionID != source.ID || event.Type != "turn/end" {
				continue
			}
		}
		break
	}
	two, err := client.Open(ctx, path, source.ID)
	if err != nil || len(conversation(two)) != 4 {
		t.Fatalf("second turn was not committed: %v %v", conversation(two), err)
	}
	d := readingDesktop(t, two.Messages)
	var firstReply transcriptMessage
	for _, row := range d.transcript.rows {
		if row.Role == "assistant" && row.Text == "Completed source answer." {
			firstReply = row
			break
		}
	}
	turn, ownsTail := d.turnTailTurn(firstReply)
	boundary, eligible := d.sessionMeta.replyForkBoundary(turn, firstReply)
	if !ownsTail || !eligible || boundary <= messageBoundarySeq(firstReply.ID) {
		t.Fatalf("no real first-turn end: reply=%q turn=%d boundary=%d", firstReply.ID, turn, boundary)
	}
	before = requests.Load()
	historical := requestSessionFork(ctx, client, path, source.ID, boundary)
	if historical.err != nil || historical.refreshErr != nil {
		t.Fatalf("historical fork: %+v", historical)
	}
	history, err := client.Open(ctx, path, historical.id)
	if err != nil || history.InheritedEventCount != boundary+1 || !reflect.DeepEqual(conversation(history), want) || requests.Load() != before {
		t.Fatalf("historical fork inherited %d, expected %d events: %q, error=%v", history.InheritedEventCount, boundary+1, conversation(history), err)
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	cold, err := dsh.New(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cold.Close() })
	restored, err := cold.Open(ctx, path, result.id)
	if err != nil || !reflect.DeepEqual(conversation(restored), want) || requests.Load() != before {
		t.Fatalf("cold fork replay = %q, error=%v requests=%d (before fork %d)", conversation(restored), err, requests.Load(), before)
	}
	reopened, err := cold.Open(ctx, path, historical.id)
	if err != nil || reopened.InheritedEventCount != boundary+1 || !reflect.DeepEqual(conversation(reopened), want) || requests.Load() != before {
		t.Fatalf("cold historical fork replay = %q, inherited=%d, error=%v", conversation(reopened), reopened.InheritedEventCount, err)
	}
	// A late result from the previous connection cannot overwrite a reconnected
	// project, and a result for another project cannot overwrite the current one.
	a.client, a.notice = cold, "Current connection notice"
	a.completeSessionFork(client, path, result)
	if a.notice != "Current connection notice" {
		t.Fatal("the previous connection overwrote the current notice")
	}
	a.project.Path, a.notice = t.TempDir(), "Other project notice"
	a.completeSessionFork(cold, path, result)
	if a.notice != "Other project notice" {
		t.Fatal("a fork from another project overwrote the current notice")
	}
}

func TestMessageBoundarySeq(t *testing.T) {
	for _, tc := range []struct {
		id   string
		want int64
	}{
		{"10", 10},
		{"10:2", 10},
		{"988:0", 988},
		{"", 0},
		{"assistant-live", 0},
		{"tool-result:12", 0},
	} {
		if got := messageBoundarySeq(tc.id); got != tc.want {
			t.Errorf("messageBoundarySeq(%q) = %d, want %d", tc.id, got, tc.want)
		}
	}
}

// A known completed boundary is required. Falling back to the newest turn
// for incomplete history would silently branch from the wrong response.
func TestTurnTailBranchActionAvailability(t *testing.T) {
	message := transcriptMessage{ID: "10", Role: "assistant", Kind: "text", MessageID: "m1"}
	base := func() *desktop {
		return &desktop{
			client:     &dsh.Client{},
			sessionID:  "s1",
			sessions:   []dsh.Session{{ID: "s1"}},
			transcript: transcript{rows: []transcriptMessage{message}},
			sessionMeta: sessionMeta{
				turnStarts:   map[int]int64{1: 1},
				turnEnds:     map[int]int64{1: 3},
				turnForks:    map[int]turnForkEvents{1: {lastContent: 10, end: 12}},
				messageTurns: map[int64]int{10: 1},
			},
		}
	}
	render := func(a *desktop) *ui.Tester {
		view := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(workbenchTheme)
			a.turnTailView(c, message, 1, true)
		}, 900, 500)
		view.SetLocale("zh-CN")
		return view
	}

	available := render(base())
	if _, ok := available.AccessByRole(ui.RoleButton, "在新对话中分支"); !ok {
		t.Fatalf("latest turn is missing the branch action: %v", available.AccessAll())
	}

	earlier := base()
	earlier.sessionMeta.turnStarts = map[int]int64{1: 1, 2: 2}
	earlier.sessionMeta.turnEnds = map[int]int64{1: 3, 2: 4}
	if _, ok := render(earlier).AccessByRole(ui.RoleButton, "在新对话中分支"); !ok {
		t.Fatal("an earlier completed response lost its own boundary")
	}
	earlier.sessionMeta.turnForks = nil
	unavailable := render(earlier)
	if _, ok := unavailable.AccessByRole(ui.RoleButton, "在新对话中分支"); ok {
		t.Fatal("an unknown boundary offered a branch action")
	}
	if _, ok := unavailable.AccessByRole(ui.RoleButton, "仅可从已完成轮次的最后一条消息分支"); !ok {
		t.Fatalf("earlier turn is missing the official branch-unavailable reason: %v", unavailable.AccessAll())
	}
}
