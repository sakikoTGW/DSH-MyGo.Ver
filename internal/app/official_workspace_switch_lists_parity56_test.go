package app

import (
	"context"
	"encoding/json"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The installed rc.5 navigation retains its target, publishes selection, then
// releases the previous reference without waiting for history. Its public
// workspace list must therefore keep already-known membership during a switch.
// This fixture replaces only the external line-JSON Host: Store, navigation,
// Goja public workspace consumers, Client IPC, native clicks and rendering are real.
type workspaceListsFixture56 struct {
	a       *desktop
	client  *dsh.Client
	first   workspace.Project
	second  workspace.Project
	updates chan func()
	view    *ui.Tester
	public  *ui.Tester
}

type workspaceListRequest56 struct {
	Index     int    `json:"index"`
	Op        string `json:"op"`
	CWD       string `json:"cwd"`
	SessionID string `json:"sessionId"`
}

func newWorkspaceListsFixture56(t *testing.T) *workspaceListsFixture56 {
	t.Helper()
	f := newWorkspaceListsFixtureWithCarrier56(t, workspaceListsCarrier56)
	// Switching projects invalidates all three catalogs. Keep unrelated
	// catalog requests pending so one apply() consumes exactly the list or
	// open response released by the test, in either order.
	f.a.settings.modelsLoading = true
	f.a.settings.permissionsLoading = true
	f.a.settings.presetsLoading = true
	return f
}

func newWorkspaceListsFixtureWithCarrier56(t *testing.T, carrier string) *workspaceListsFixture56 {
	t.Helper()
	// Both guards are process-wide. A leftover activity signature from an
	// earlier test makes the first frame refresh the current workspace list
	// before the switch under test and steals one expected Host request.
	displayedSubagentActivity, lastSubagentBadgeRefresh = "", time.Time{}
	root := t.TempDir()
	paths := []string{filepath.Join(root, "甲工作区"), filepath.Join(root, "乙工作区")}
	for _, path := range paths {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	store, err := workspace.Open(filepath.Join(root, "workspace.json"))
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.Select(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Add(paths[1])
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetSession(first.Path, "lists-a"); err != nil {
		t.Fatal(err)
	}
	if err := store.SetSession(second.Path, "lists-b"); err != nil {
		t.Fatal(err)
	}
	projects := store.Snapshot().Projects
	for _, project := range projects {
		if project.Path == first.Path {
			first = project
		} else if project.Path == second.Path {
			second = project
		}
	}
	node, err := exec.LookPath("node.exe")
	if err != nil {
		t.Fatal(err)
	}
	carrierRoot := filepath.Join(root, "carrier")
	profile := filepath.Join(carrierRoot, "node_modules", "@deepseek-ai", "dsh", "lib", "profile-boot.js")
	if err := os.MkdirAll(filepath.Dir(profile), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profile, []byte("// isolated external transport\n"), 0600); err != nil {
		t.Fatal(err)
	}
	bridge := filepath.Join(carrierRoot, "lists56.mjs")
	if err := os.WriteFile(bridge, []byte(carrier), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	client, err := dsh.New(ctx, dsh.Config{NodePath: node, RuntimeRoot: carrierRoot, BridgePath: bridge, StateDir: filepath.Join(root, "host"), WorkingDirectory: first.Path, PermissionMode: "read-only"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	updates := make(chan func(), 64)
	a := &desktop{
		ctx: ctx, store: store, stateDir: filepath.Join(root, "native"),
		project: first, projects: projects, client: client, sessionID: "lists-a", sessionTitle: "甲缓存会话",
		sessions: []dsh.Session{{ID: "lists-a", CWD: first.Path, Title: "甲缓存会话"}},
		workspaceSessions: map[string][]dsh.Session{
			first.Path:  {{ID: "lists-a", CWD: first.Path, Title: "甲缓存会话"}},
			second.Path: {{ID: "lists-b", CWD: second.Path, Title: "乙缓存会话"}},
		},
		running:           map[string]bool{},
		workspaceExpanded: map[string]bool{first.Path: true, second.Path: true},
		runtimeUI:         func(fn func()) { updates <- fn },
	}
	// Bind the preloaded catalog to this Host before the first frame.
	// Otherwise loadModelCatalog discards it and queues a fourth UI callback.
	a.admin.connecting = true
	a.account.loaded = true
	a.settings.modelsClient = client
	a.settings.presetsLoaded, a.settings.modelsLoaded, a.settings.permissionsLoaded = true, true, true
	encodedPath, _ := json.Marshal(second.Path)
	script := `(function(){var w,u;globalThis.__np={apply:function(ctx){w=ctx.workspaces;u=ctx.uiWorkspace},run:function(){u.openSession('lists-b')},status:function(){var p=w.list.getSnapshot().items.find(function(p){return p.path===` + string(encodedPath) + `});return '目标列表：'+(p?p.sessionIds.join(','):'missing')}}})();`
	_, public := workspaceConsumer(t, a, script)
	view := ui.NewTester(a.view, 1448, 838)
	view.SetLocale("zh-CN")
	public.SetLocale("zh-CN")
	// The first headless frame computes the caption theme. Attaching a
	// placeholder sooner would call into a native event loop that isn't running.
	a.window = &mygo.Window{}
	return &workspaceListsFixture56{a: a, client: client, first: first, second: second, updates: updates, view: view, public: public}
}

func (f *workspaceListsFixture56) click(t *testing.T, entry string) {
	t.Helper()
	// This is the explicit workspace-selection path. Existing Session rows
	// use the separately tested Session navigation transaction.
	f.a.requestedSession = "lists-b"
	f.a.selectProject(f.second.Path)
	f.view.Frame()
	f.public.Frame()
	if f.a.project.Path != f.second.Path {
		t.Fatalf("workspace selection did not select the target: %q", f.a.project.Path)
	}
}

func (f *workspaceListsFixture56) next(t *testing.T, op string) workspaceListRequest56 {
	t.Helper()
	guard := time.NewTimer(time.Minute)
	defer guard.Stop()
	for {
		select {
		case event := <-f.client.Events():
			if event.Type != "lists56/request" {
				continue
			}
			var request workspaceListRequest56
			if err := json.Unmarshal(event.Raw, &request); err != nil {
				t.Fatal(err)
			}
			if op != "" && request.Op != op {
				t.Fatalf("Host received %q when waiting for %q: %+v", request.Op, op, request)
			}
			return request
		case <-guard.C:
			t.Fatalf("Host request %q did not arrive", op)
		}
	}
}

func (f *workspaceListsFixture56) initial(t *testing.T) (list, open workspaceListRequest56) {
	t.Helper()
	for range 2 {
		r := f.next(t, "")
		switch r.Op {
		case "list":
			list = r
		case "open":
			open = r
		default:
			t.Fatalf("unexpected initial Host request: %+v", r)
		}
	}
	if list.Op == "" || open.Op == "" {
		t.Fatalf("workspace switch did not request one list and one open: list=%+v open=%+v", list, open)
	}
	return list, open
}

func (f *workspaceListsFixture56) release(t *testing.T, r workspaceListRequest56, value any, failure string) {
	t.Helper()
	if _, err := f.client.Call(t.Context(), "lists56", "release", r.Index, value, failure); err != nil {
		t.Fatal(err)
	}
}

func (f *workspaceListsFixture56) apply(t *testing.T) {
	t.Helper()
	select {
	case update := <-f.updates:
		update()
	case <-time.After(time.Minute):
		t.Fatal("Host result did not reach the native UI owner")
	}
	f.view.Frame()
	f.public.Frame()
}

func (f *workspaceListsFixture56) rows(path, id, title string) []dsh.Session {
	return []dsh.Session{{ID: id, CWD: path, Title: title}}
}

func (f *workspaceListsFixture56) opened(r workspaceListRequest56) dsh.Session {
	return dsh.Session{ID: r.SessionID, CWD: r.CWD, Title: "乙缓存会话", Messages: []dsh.Message{}}
}

func (f *workspaceListsFixture56) requests(t *testing.T) []workspaceListRequest56 {
	t.Helper()
	raw, err := f.client.Call(t.Context(), "lists56", "requests")
	if err != nil {
		t.Fatal(err)
	}
	var rows []workspaceListRequest56
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	return rows
}

func workspaceListsImage56(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("DSH_MYGO_LISTS56_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	dir = filepath.Join(dir, strings.NewReplacer("/", "-", "\\", "-").Replace(t.Name()))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name+".png"))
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

func TestWorkspaceSwitchListsNativeHeadlessParity56(t *testing.T) {
	for _, entry := range []string{"sidebar", "public-workspace"} {
		t.Run(entry, func(t *testing.T) {
			f := newWorkspaceListsFixture56(t)
			workspaceListsImage56(t, f.view, "01-before")
			workspaceListsImage56(t, f.public, "02-consumer-before")
			f.click(t, entry)
			workspaceListsImage56(t, f.view, "03-pending")
			workspaceListsImage56(t, f.public, "04-consumer-pending")
			if !f.public.HasText("目标列表：lists-b") {
				t.Fatalf("public workspace consumer lost known target membership while Host opening is pending: %v", f.public.Texts())
			}
			// The active slice must not permit foreground edits to mutate the
			// sole workspace cache before the next authoritative Host result.
			f.a.sessions[0].Title = "仅前台临时变化"
			if f.a.workspaceSessions[f.second.Path][0].Title != "乙缓存会话" {
				t.Fatal("foreground target list aliases the workspace cache slice")
			}
			list, open := f.initial(t)
			f.release(t, list, f.rows(f.second.Path, "lists-host", "乙 Host 新列表"), "")
			f.apply(t)
			if !f.public.HasText("目标列表：lists-host") || !f.view.HasText("乙 Host 新列表") {
				t.Fatalf("authoritative Host list did not replace cached membership: public=%v shell=%v", f.public.Texts(), f.view.Texts())
			}
			f.release(t, open, f.opened(open), "")
			f.apply(t)
			workspaceListsImage56(t, f.view, "05-after")
			workspaceListsImage56(t, f.public, "06-consumer-after")
			if got := f.requests(t); len(got) != 2 {
				t.Fatalf("one existing cross-workspace open made redundant Host requests: %+v", got)
			}
		})
	}
}

func TestWorkspaceSwitchListsCompletionOrderParity56(t *testing.T) {
	for _, order := range []string{"list-first", "open-first"} {
		t.Run(order, func(t *testing.T) {
			f := newWorkspaceListsFixture56(t)
			f.click(t, "sidebar")
			list, open := f.initial(t)
			if order == "list-first" {
				f.release(t, list, f.rows(f.second.Path, "lists-host", "Host 刷新"), "")
				f.apply(t)
				f.release(t, open, f.opened(open), "")
				f.apply(t)
			} else {
				f.release(t, open, f.opened(open), "")
				f.apply(t)
				f.release(t, list, f.rows(f.second.Path, "lists-host", "Host 刷新"), "")
				f.apply(t)
			}
			if !f.public.HasText("目标列表：lists-host") || f.a.sessionID != "lists-b" {
				t.Fatalf("completion order lost session/list ownership: id=%s public=%v", f.a.sessionID, f.public.Texts())
			}
			if got := f.requests(t); len(got) != 2 {
				t.Fatalf("completion order issued a duplicate List: %+v", got)
			}
		})
	}
}

func TestWorkspaceSwitchListsFailureParity56(t *testing.T) {
	for _, order := range []string{"failure-before-open", "failure-after-open"} {
		t.Run(order, func(t *testing.T) {
			f := newWorkspaceListsFixture56(t)
			f.click(t, "sidebar")
			list, open := f.initial(t)
			if order == "failure-before-open" {
				f.release(t, list, nil, "first list unavailable")
				f.apply(t)
				f.release(t, open, f.opened(open), "")
				f.apply(t)
			} else {
				f.release(t, open, f.opened(open), "")
				f.apply(t)
				f.release(t, list, nil, "first list unavailable")
				f.apply(t)
			}
			retry := f.next(t, "list")
			f.release(t, retry, f.rows(f.second.Path, "lists-recovered", "恢复后的 Host 列表"), "")
			f.apply(t)
			if !f.public.HasText("目标列表：lists-recovered") {
				t.Fatal("open succeeded but the first List failure left membership without recovery", f.public.Texts())
			}
			if got := f.requests(t); len(got) != 3 {
				t.Fatalf("list recovery did not use exactly one retry: %+v", got)
			}
		})
	}
}

func TestWorkspaceSwitchListsLateReplyParity56(t *testing.T) {
	for _, late := range []string{"success", "failure", "replaced-client"} {
		t.Run(late, func(t *testing.T) {
			f := newWorkspaceListsFixture56(t)
			f.click(t, "sidebar")
			oldList, oldOpen := f.initial(t)
			f.a.requestedSession = "lists-a"
			f.a.selectProject(f.first.Path)
			middleList, middleOpen := f.initial(t)
			f.a.requestedSession = "lists-b"
			f.a.selectProject(f.second.Path)
			currentList, currentOpen := f.initial(t)
			// Selecting A then B cancelled both earlier opens. Their UI
			// completions arrive before the Host releases any pending response.
			f.apply(t)
			f.apply(t)
			f.release(t, currentOpen, f.opened(currentOpen), "")
			f.apply(t)
			f.release(t, currentList, f.rows(f.second.Path, "current-host", "当前导航列表"), "")
			f.apply(t)
			if f.a.opening || f.a.sessionID != "lists-b" || !f.public.HasText("目标列表：current-host") {
				t.Fatalf("current navigation did not finish before late replies: id=%s opening=%t public=%v", f.a.sessionID, f.a.opening, f.public.Texts())
			}
			client := f.a.client
			if late == "replaced-client" {
				f.a.client = &dsh.Client{}
			}
			failure := ""
			if late == "failure" {
				failure = "obsolete list unavailable"
			}
			f.a.notice = "current navigation notice"
			f.release(t, oldList, f.rows(f.second.Path, "obsolete-host", "过期导航列表"), failure)
			f.apply(t)
			// Cancelled opens already completed locally; late Host replies do
			// not enqueue another completion for the same operation.
			f.release(t, oldOpen, f.opened(oldOpen), "")
			f.release(t, middleList, f.rows(f.first.Path, "middle-host", "中间工作区列表"), "")
			f.apply(t)
			f.release(t, middleOpen, f.opened(middleOpen), "")
			f.a.client = client
			if !f.public.HasText("目标列表：current-host") || f.a.notice != "current navigation notice" {
				t.Fatalf("late response polluted selected navigation: public=%v notice=%s", f.public.Texts(), f.a.notice)
			}
			if got := f.requests(t); len(got) != 6 {
				t.Fatalf("obsolete completion started extra refreshes: %+v", got)
			}
		})
	}
}

func TestWorkspaceSwitchListsEmptyAndCreateParity56(t *testing.T) {
	for _, state := range []string{"unknown", "known-empty"} {
		t.Run(state, func(t *testing.T) {
			f := newWorkspaceListsFixture56(t)
			if state == "unknown" {
				delete(f.a.workspaceSessions, f.second.Path)
			} else {
				f.a.workspaceSessions[f.second.Path] = []dsh.Session{}
			}
			f.a.requestedSession = "lists-b"
			f.a.selectProject(f.second.Path)
			if len(f.a.sessions) != 0 || state == "known-empty" && f.a.sessions == nil || state == "unknown" && f.a.sessions != nil {
				t.Fatalf("%s target leaked the previous workspace or lost known empty membership: %#v", state, f.a.sessions)
			}
			list, open := f.initial(t)
			f.release(t, list, []dsh.Session{}, "")
			f.apply(t)
			f.release(t, open, f.opened(open), "")
			f.apply(t)
		})
	}
	t.Run("new-session-still-refreshes", func(t *testing.T) {
		f := newWorkspaceListsFixture56(t)
		f.a.newSession()
		reuseList := f.next(t, "list")
		f.release(t, reuseList, []dsh.Session{}, "")
		create := f.next(t, "create")
		f.release(t, create, dsh.Session{ID: "created-56", CWD: f.first.Path, Title: "新创建会话"}, "")
		f.apply(t)
		fresh := f.next(t, "list")
		f.release(t, fresh, f.rows(f.first.Path, "created-56", "新创建会话"), "")
		f.apply(t)
		if f.a.sessionID != "created-56" || !f.view.HasText("新创建会话") || !reflect.DeepEqual(f.a.sessions, f.a.workspaceSessions[f.first.Path]) {
			t.Fatalf("new Session was not refreshed into the real workspace list: id=%s rows=%+v", f.a.sessionID, f.a.sessions)
		}
	})
	t.Run("same-workspace-still-refreshes", func(t *testing.T) {
		f := newWorkspaceListsFixture56(t)
		f.a.openSession("other-a")
		open := f.next(t, "open")
		f.release(t, open, f.opened(open), "")
		f.apply(t)
		fresh := f.next(t, "list")
		f.release(t, fresh, f.rows(f.first.Path, "other-a", "同工作区更新"), "")
		f.apply(t)
		if !f.view.HasText("同工作区更新") {
			t.Fatal("ordinary same-workspace open lost its post-open refresh", f.view.Texts())
		}
	})
}

const workspaceListsCarrier56 = `
import readline from 'node:readline';
const emit = value => process.stdout.write(JSON.stringify(value)+'\n');
const pending = new Map();
const requests = [];
const respond = (q,value,error='') => emit({kind:'response',id:q.requestId,ok:!error,...(error?{error:{code:'fixture/list-unavailable',message:error}}:{value})});
emit({kind:'ready'});
for await (const line of readline.createInterface({input:process.stdin,crlfDelay:Infinity})) {
 const q=JSON.parse(line);
 if(q.op==='close'){respond(q,{});break;}
 if(q.op==='list'||q.op==='open'||q.op==='create'){
  const row={index:requests.length,op:q.op,cwd:q.cwd??'',sessionId:q.sessionId??''};
  requests.push(row);pending.set(row.index,q);
  emit({kind:'event',event:{type:'lists56/request',raw:row}});
 }else if(q.op==='call'&&q.service==='lists56'&&q.method==='release'){
  const [index,value,error]=q.args;const request=pending.get(index);
  if(!request){respond(q,null,'missing pending request '+index);continue;}
  pending.delete(index);respond(request,value,error);respond(q,{});
 }else if(q.op==='call'&&q.service==='lists56'&&q.method==='requests'){
  respond(q,requests);
 }else{
  respond(q,{});
 }
}
`
