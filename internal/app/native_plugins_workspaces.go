package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/dop251/goja"
	"github.com/egoist/mygo"
)

// nativeWorkspaceServices exposes the desktop's existing project Store, Session
// state, and navigation. Only subscriptions and in-flight work live here.
type nativeWorkspaceServices struct {
	desktop    *desktop
	mu         sync.Mutex
	next       int
	listeners  map[int]func()
	ui         nativeUiWorkspaceService
	connecting map[string]*nativeWorkspaceConnection
}
type nativeUiWorkspaceService struct{ owner *nativeWorkspaceServices }
type nativeWorkspaceConnection struct {
	done     chan struct{}
	row      dsh.Session
	err      error
	refs     int
	complete bool
}

// connection joins before scheduling VM work, so even an immediately completed
// Host request is shared by concurrent callers. Each VM releases its own wait;
// disposing one consumer leaves other consumers' Host operation intact.
func (s *nativeWorkspaceServices) connection(key string, request func(context.Context) (dsh.Session, error)) (*nativeWorkspaceConnection, func()) {
	s.mu.Lock()
	pending := s.connecting[key]
	fresh := pending == nil
	if fresh {
		pending = &nativeWorkspaceConnection{done: make(chan struct{})}
		if s.connecting == nil {
			s.connecting = map[string]*nativeWorkspaceConnection{}
		}
		s.connecting[key] = pending
	}
	pending.refs++
	s.mu.Unlock()
	var once sync.Once
	release := func() {
		once.Do(func() {
			s.mu.Lock()
			pending.refs--
			if pending.refs == 0 && pending.complete && s.connecting[key] == pending {
				delete(s.connecting, key)
			}
			s.mu.Unlock()
		})
	}
	if fresh {
		go func() {
			operation, cancel := context.WithTimeout(s.desktop.appContext(), 70*time.Second)
			defer cancel()
			pending.row, pending.err = request(operation)
			s.mu.Lock()
			pending.complete = true
			if pending.refs == 0 && s.connecting[key] == pending {
				delete(s.connecting, key)
			}
			close(pending.done)
			s.mu.Unlock()
		}()
	}
	return pending, release
}

func (a *desktop) nativeWorkspacesFace() *nativeWorkspaceServices {
	if a.nativeWorkspaces == nil {
		a.nativeWorkspaces = &nativeWorkspaceServices{desktop: a, listeners: map[int]func(){}}
		a.nativeWorkspaces.ui.owner = a.nativeWorkspaces
	}
	return a.nativeWorkspaces
}
func (a *desktop) nativeUiWorkspaceFace() *nativeUiWorkspaceService {
	return &a.nativeWorkspacesFace().ui
}

// refreshNativeWorkspaces runs after native project/session state commits.
func (a *desktop) refreshNativeWorkspaces() {
	if s := a.nativeWorkspaces; s != nil {
		s.publish()
	}
}
func (s *nativeWorkspaceServices) publish() {
	s.mu.Lock()
	listeners := make([]func(), 0, len(s.listeners))
	for _, f := range s.listeners {
		listeners = append(listeners, f)
	}
	s.mu.Unlock()
	for _, f := range listeners {
		f()
	}
}
func (s *nativeWorkspaceServices) subscribe(f func()) func() {
	s.mu.Lock()
	s.next++
	id := s.next
	s.listeners[id] = f
	s.mu.Unlock()
	return func() { s.mu.Lock(); delete(s.listeners, id); s.mu.Unlock() }
}
func (s *nativeWorkspaceServices) projects() []workspace.Project {
	if s.desktop.store != nil {
		return s.desktop.store.Snapshot().Projects
	}
	return slices.Clone(s.desktop.projects)
}
func (s *nativeWorkspaceServices) project(id string) (workspace.Project, error) {
	for _, p := range s.projects() {
		if p.Path == id {
			return p, nil
		}
	}
	return workspace.Project{}, fmt.Errorf("workspace %q is not registered", id)
}
func (s *nativeWorkspaceServices) sessions(path string) []dsh.Session {
	if path == s.desktop.project.Path {
		return s.desktop.sessions
	}
	return s.desktop.workspaceSessions[path]
}
func (s *nativeWorkspaceServices) view(p workspace.Project) map[string]any {
	ids := []string{}
	for _, row := range s.sessions(p.Path) {
		if row.ID != "" && row.Origin != "subagent" {
			ids = append(ids, row.ID)
		}
	}
	created := ""
	if p.CreatedAt > 0 {
		created = time.UnixMilli(p.CreatedAt).UTC().Format(time.RFC3339Nano)
	}
	return map[string]any{"workspaceId": p.Path, "path": p.Path, "title": p.Name, "sessionIds": ids, "createdAt": created, "updatedAt": created}
}
func (s *nativeWorkspaceServices) snapshot() map[string]any {
	s.desktop.loadSessionState()
	items := []any{}
	for _, p := range s.projects() {
		items = append(items, s.view(p))
	}
	doc := s.desktop.sessionStateDocument()
	return map[string]any{"items": items, "archivedSessionIds": doc.ArchivedSessions, "pinnedSessionIds": doc.PinnedSessions, "state": "idle", "phase": "ready", "error": nil}
}
func (s *nativeWorkspaceServices) committed() {
	a := s.desktop
	if a.store != nil {
		a.projects = a.store.Snapshot().Projects
	}
	for _, p := range a.projects {
		if p.Path == a.project.Path {
			a.project.Name = p.Name
			break
		}
	}
	s.publish()
	if a.window != nil {
		a.window.Invalidate()
	}
}

type workspaceError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details"`
}

func (e *workspaceError) Error() string { return e.Code + ": " + e.Message }

// workspacePromise preserves the business failure fields used by official UI
// consumers and delegates work/settlement lifetime to the existing VM binding.
func workspacePromise(b *nativeplugin.ServiceBinding, name string, work func(context.Context) (any, error), complete ...func(any, error)) goja.Value {
	vm := b.VM()
	p := b.Async(func(ctx context.Context) (any, error) {
		value, err := work(ctx)
		var request *dsh.RequestError
		if errors.As(err, &request) {
			var details any
			if len(request.Details) > 0 {
				if decodeErr := json.Unmarshal(request.Details, &details); decodeErr != nil {
					details = string(request.Details)
				}
			}
			return value, &workspaceError{Code: request.Code, Message: request.Message, Details: details}
		}
		return value, err
	}, complete...)
	value, err := vm.RunString("(function(p,name){return Promise.resolve(p).catch(function(e){var f=e.value;if(f&&f.code){e.name=name;e.rpcError={code:f.code,message:f.message,details:f.details}}throw e})})")
	if err != nil {
		panic(vm.NewGoError(err))
	}
	f, _ := goja.AssertFunction(value)
	out, err := f(goja.Undefined(), vm.ToValue(p), vm.ToValue(name))
	if err != nil {
		panic(err)
	}
	return out
}

func (s *nativeWorkspaceServices) BindNativeService(b *nativeplugin.ServiceBinding) any {
	vm := b.VM()
	face := vm.NewObject()
	list := vm.NewObject()
	var current goja.Value
	encoded := ""
	_ = list.Set("getSnapshot", func() goja.Value {
		snapshot := s.snapshot()
		data, _ := json.Marshal(snapshot)
		if current == nil || encoded != string(data) {
			current = vm.ToValue(snapshot)
			encoded = string(data)
		}
		return current
	})
	_ = list.Set("subscribe", func(f func()) func() { return b.Observe(s.subscribe, f) })
	_ = face.Set("list", list)
	_ = face.Set("create", func(input map[string]any) goja.Value {
		path, _ := input["path"].(string)
		store := s.desktop.store
		return workspacePromise(b, "WorkspaceCreateError", func(ctx context.Context) (any, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if store == nil {
				return nil, errors.New("workspace storage unavailable")
			}
			p, err := store.Add(path)
			if err != nil {
				return nil, &workspaceError{Code: "workspace/invalid-path", Message: err.Error(), Details: map[string]any{"path": path}}
			}
			return p, nil
		}, func(value any, err error) {
			if err == nil {
				s.committed()
			}
		})
	})
	_ = face.Set("rename", func(id, title string) goja.Value {
		store := s.desktop.store
		return workspacePromise(b, "Error", func(ctx context.Context) (any, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if store == nil {
				return nil, errors.New("workspace storage unavailable")
			}
			if err := store.Rename(id, title); err != nil {
				return nil, err
			}
			for _, p := range store.Snapshot().Projects {
				if p.Path == id {
					return p, nil
				}
			}
			return nil, errors.New("workspace disappeared")
		}, func(value any, err error) {
			if err == nil {
				s.committed()
			}
		})
	})
	_ = face.Set("delete", func(id string) goja.Value {
		return s.storeMutation(b, func(store *workspace.Store) error { return store.Delete(id) })
	})
	_ = face.Set("insertBefore", func(id string, before ...string) goja.Value {
		anchor := ""
		if len(before) > 0 {
			anchor = before[0]
		}
		return s.storeMutation(b, func(store *workspace.Store) error { return store.InsertBefore(id, anchor) })
	})
	_ = face.Set("initializeDefault", func() goja.Value {
		store, stateDir := s.desktop.store, s.desktop.stateDir
		eligible := len(s.projects()) == 0 && len(s.desktop.sessions) == 0
		return workspacePromise(b, "WorkspaceCreateError", func(ctx context.Context) (any, error) {
			if !eligible {
				return nil, nil
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if store == nil {
				return nil, errors.New("workspace storage unavailable")
			}
			path, err := ensureDefaultWorkspace(stateDir)
			if err != nil {
				return nil, err
			}
			return store.Add(path)
		}, func(value any, err error) {
			if err == nil && value != nil {
				s.committed()
			}
		})
	})
	for _, method := range []string{"archiveSession", "unarchiveSession", "pinSession", "unpinSession"} {
		method := method
		_ = face.Set(method, func(id string, options ...map[string]any) goja.Value {
			return s.sessionMutation(b, method, id, options, false)
		})
	}
	_ = face.Set("__view", func(p workspace.Project) map[string]any { return s.view(p) })
	// Normalize native command receipts to the official WorkspaceView/undefined.
	value, err := vm.RunString("(function(n){var view=n.__view;delete n.__view;['create','rename','initializeDefault'].forEach(function(key){var run=n[key];n[key]=function(){return run.apply(n,arguments).then(function(p){return p==null?undefined:view(p)})}});return n})")
	if err != nil {
		panic(vm.NewGoError(err))
	}
	f, _ := goja.AssertFunction(value)
	out, err := f(goja.Undefined(), face)
	if err != nil {
		panic(err)
	}
	return out
}
func (s *nativeWorkspaceServices) storeMutation(b *nativeplugin.ServiceBinding, change func(*workspace.Store) error) goja.Value {
	store := s.desktop.store
	return workspacePromise(b, "Error", func(ctx context.Context) (any, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if store == nil {
			return nil, errors.New("workspace storage unavailable")
		}
		return nil, change(store)
	}, func(value any, err error) {
		if err == nil {
			s.committed()
		}
	})
}
func (s *nativeWorkspaceServices) sessionOwner(id string) (string, dsh.Session, bool) {
	for _, p := range s.projects() {
		for _, row := range s.sessions(p.Path) {
			if row.ID == id {
				return p.Path, row, true
			}
		}
	}
	return "", dsh.Session{}, false
}
func (s *nativeWorkspaceServices) client(path string) *dsh.Client {
	a := s.desktop
	if path == a.project.Path {
		return a.client
	}
	if run := a.runtimes[path]; run != nil {
		return run.client
	}
	return nil
}
func (s *nativeWorkspaceServices) sessionMutation(b *nativeplugin.ServiceBinding, method, id string, options []map[string]any, clear bool) goja.Value {
	a := s.desktop
	a.loadSessionState()
	path, row, known := s.sessionOwner(id)
	client := s.client(path)
	active := len(a.sessionArchiveActivity(id, row)) > 0
	stop := len(options) > 0 && options[0]["stopActivity"] == true
	return workspacePromise(b, "WorkspaceArchiveError", func(ctx context.Context) (any, error) {
		if !known {
			return nil, &workspaceError{Code: "session/not-found", Message: "session is not listed in a registered workspace", Details: map[string]any{"sessionId": id}}
		}
		if method == "archiveSession" && active {
			if !stop {
				return nil, &workspaceError{Code: "workspace/session-active", Message: "session has running work", Details: map[string]any{"sessionId": id, "activity": []any{map[string]any{"kind": "turn", "sessionId": id}}}}
			}
			if client == nil {
				return nil, errors.New("session owner is not connected")
			}
			if err := client.Cancel(ctx, id); err != nil {
				return nil, err
			}
		}
		return nil, ctx.Err()
	}, func(value any, err error) {
		if err != nil {
			return
		}
		switch method {
		case "pinSession":
			a.setSessionPinned(id, true)
		case "unpinSession":
			a.setSessionPinned(id, false)
		case "archiveSession":
			if err := a.commitSessionArchive(path, id, clear); err != nil {
				a.notice = err.Error()
				return
			}
		case "unarchiveSession":
			delete(a.archivedSessions, id)
			a.saveSessionState()
		}
		s.publish()
	})
}

func fullyQualifiedWorkspacePath(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	if runtime.GOOS != "windows" {
		return true
	}
	slash := strings.ReplaceAll(path, "\\", "/")
	if len(slash) >= 3 && slash[1] == ':' && slash[2] == '/' {
		return true
	}
	if strings.HasPrefix(slash, "//") {
		parts := strings.Split(strings.TrimPrefix(slash, "//"), "/")
		return len(parts) >= 2 && parts[0] != "" && parts[1] != ""
	}
	return false
}
func listNativeWorkspaceDirectory(ctx context.Context, path string) (any, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	if path == "" {
		path = home
	}
	failure := func(err error) (any, error) {
		return nil, &workspaceError{Code: "directory-picker/unreadable", Message: err.Error(), Details: map[string]any{"path": path}}
	}
	if !fullyQualifiedWorkspacePath(path) {
		return failure(errors.New("directory path must be fully qualified"))
	}
	path = filepath.Clean(path)
	dir, err := os.Open(path)
	if err != nil {
		return failure(err)
	}
	defer dir.Close()
	entries := []map[string]any{}
	truncated := false
	const limit = 1000
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		rows, readErr := dir.ReadDir(128)
		if readErr != nil && readErr != io.EOF {
			return failure(readErr)
		}
		for _, entry := range rows {
			target := filepath.Join(path, entry.Name())
			isDir := entry.IsDir()
			if entry.Type()&os.ModeSymlink != 0 {
				info, err := os.Stat(target)
				isDir = err == nil && info.IsDir()
			}
			if !isDir {
				continue
			}
			entries = append(entries, map[string]any{"name": entry.Name(), "path": target, "hidden": strings.HasPrefix(entry.Name(), ".")})
			sort.Slice(entries, func(i, j int) bool { return entries[i]["name"].(string) < entries[j]["name"].(string) })
			if len(entries) > limit {
				entries = entries[:limit]
				truncated = true
			}
		}
		if readErr == io.EOF {
			break
		}
	}
	crumbs := []map[string]any{}
	for current := path; ; {
		parent := filepath.Dir(current)
		name := filepath.Base(current)
		if parent == current {
			name = current
		}
		crumbs = append([]map[string]any{{"name": name, "path": current, "hidden": false}}, crumbs...)
		if parent == current {
			break
		}
		current = parent
	}
	return map[string]any{"path": path, "home": home, "crumbs": crumbs, "entries": entries, "truncated": truncated}, nil
}
func createNativeWorkspaceDirectory(ctx context.Context, path, name string) (any, error) {
	failure := func(code string, err error) (any, error) {
		return nil, &workspaceError{Code: code, Message: err.Error(), Details: map[string]any{"path": path}}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !fullyQualifiedWorkspacePath(path) || name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00") {
		return failure("directory-picker/create-failed", errors.New("parent must be fully qualified and name must be one directory segment"))
	}
	target := filepath.Join(path, name)
	if err := os.Mkdir(target, 0700); err != nil {
		code := "directory-picker/create-failed"
		if errors.Is(err, os.ErrExist) {
			code = "directory-picker/exists"
		}
		return failure(code, err)
	}
	return target, nil
}

func workspaceSignalContext(vm *goja.Runtime, signal goja.Value) (context.Context, func(), func()) {
	ctx, cancel := context.WithCancel(context.Background())
	if signal == nil || goja.IsUndefined(signal) || goja.IsNull(signal) {
		return ctx, cancel, cancel
	}
	object := signal.ToObject(vm)
	if object.Get("aborted").ToBoolean() {
		cancel()
		return ctx, cancel, cancel
	}
	add, ok := goja.AssertFunction(object.Get("addEventListener"))
	if !ok {
		return ctx, cancel, cancel
	}
	listener := vm.ToValue(func() { cancel() })
	_, _ = add(object, vm.ToValue("abort"), listener)
	return ctx, cancel, func() {
		cancel()
		if remove, ok := goja.AssertFunction(object.Get("removeEventListener")); ok {
			_, _ = remove(object, vm.ToValue("abort"), listener)
		}
	}
}
func (s *nativeWorkspaceServices) navigationAborted(b *nativeplugin.ServiceBinding) func() bool {
	face := s.desktop.nativeLayoutFace().beginNavigation().BindNativeService(b).(*goja.Object)
	return func() bool { return face.Get("aborted").ToBoolean() }
}
func (s *nativeWorkspaceServices) reveal(id string, before func(string)) error {
	return s.revealAfter(id, before, nil)
}
func (s *nativeWorkspaceServices) revealAfter(id string, before func(string), after func()) error {
	a := s.desktop
	path, _, known := s.sessionOwner(id)
	if !known {
		return fmt.Errorf("unknown session %q", id)
	}
	if a.archivedSessions[id] {
		return fmt.Errorf("session %q is archived", id)
	}
	if before != nil {
		before(id)
	}
	a.navigateSessionTarget(path, id, after)

	return nil
}
func (s *nativeWorkspaceServices) selectedWorkspace() string {
	if s.desktop.project.Path != "" {
		if _, err := s.project(s.desktop.project.Path); err == nil {
			return s.desktop.project.Path
		}
	}
	selected := ""
	var latest int64
	for _, p := range s.projects() {
		if selected == "" {
			selected = p.Path
		}
		for _, row := range s.sessions(p.Path) {
			if row.UpdatedAt > latest {
				latest = row.UpdatedAt
				selected = p.Path
			}
		}
	}
	return selected
}
func (s *nativeWorkspaceServices) draft(options map[string]any) {
	a := s.desktop
	prompt, _ := options["prompt"].(string)
	policy, _ := options["whenDraftExists"].(string)
	if policy == "" {
		policy = "keep"
		if options["clearPreviousDraft"] == true {
			policy = "replace"
		}
	}
	snapshot := a.composerDraftSnapshot()
	if policy == "replace" {
		a.clearComposerDraft()
		if prompt != "" {
			a.appendComposerDraftParagraph(prompt)
		} else {
			a.composerDraftChanged()
		}
		return
	}
	if prompt != "" && (policy == "append" || (strings.TrimSpace(snapshot.Text) == "" && len(snapshot.References) == 0)) {
		a.appendComposerDraftParagraph(prompt)
	}
}
func (s *nativeWorkspaceServices) commitSession(path string, row dsh.Session) {
	if row.ID == "" {
		return
	}
	a := s.desktop
	if a.workspaceSessions == nil {
		a.workspaceSessions = map[string][]dsh.Session{}
	}
	rows := slices.Clone(s.sessions(path))
	found := false
	for i := range rows {
		if rows[i].ID == row.ID {
			rows[i] = row
			found = true
			break
		}
	}
	if !found {
		rows = append(rows, row)
	}
	a.workspaceSessions[path] = rows
	if a.project.Path == path {
		a.sessions = rows
		a.refreshNativeSessionCatalog()
	} else {
		s.publish()
	}
}

func (s *nativeWorkspaceServices) connect(b *nativeplugin.ServiceBinding, id, preset string, before func(string), navigate bool, after func()) goja.Value {
	a := s.desktop
	project, projectErr := s.project(id)
	client := s.client(id)
	var backend nativeSessionsBackend
	if id == a.project.Path && a.sessionCatalog != nil {
		backend, _, _ = a.sessionCatalog.backendState()
	}
	var waitHost func(context.Context) (*dsh.Client, error)
	if projectErr == nil && client == nil && backend == nil {
		waitHost = a.prepareNativeWorkspaceHost(project.Path)
	}
	a.loadSessionState()
	reuse := ""
	for _, row := range s.sessions(id) {
		if row.Blank && !a.archivedSessions[row.ID] && (row.AgentPreset == "" || row.AgentPreset == preset) {
			reuse = row.ID
			break
		}
	}
	aborted := func() bool { return false }
	if navigate {
		signalAborted := s.navigationAborted(b)
		revision := a.selectRevision
		aborted = func() bool { return signalAborted() || a.selectRevision != revision }
	}
	key := id + "\x00" + preset
	pending, release := s.connection(key, func(operation context.Context) (dsh.Session, error) {
		if projectErr != nil {
			return dsh.Session{}, projectErr
		}
		owner := client
		if owner == nil && waitHost != nil {
			var err error
			owner, err = waitHost(operation)
			if err != nil {
				return dsh.Session{}, err
			}
		}
		if owner != nil {
			return owner.CreateDetached(operation, project.Path, reuse, preset)
		}
		if backend != nil {
			if reuse != "" {
				return dsh.Session{ID: reuse, CWD: project.Path, Blank: true, AgentPreset: preset}, nil
			}
			created, err := backend.Create(operation, project.Path, preset)
			return dsh.Session{ID: created, CWD: project.Path, Blank: true, AgentPreset: preset}, err
		}
		return dsh.Session{}, errors.New("workspace owner is not connected")
	})
	b.OnDispose(release)
	return workspacePromise(b, "Error", func(ctx context.Context) (any, error) {
		select {
		case <-pending.done:
			return pending.row, pending.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}, func(value any, err error) {
		defer release()
		if err != nil {
			if navigate && !aborted() {
				a.notice = err.Error()
			}
			return
		}
		row := value.(dsh.Session)
		if row.ID == "" {
			return
		}
		s.commitSession(project.Path, row)
		if navigate && !aborted() {
			if err := s.revealAfter(row.ID, before, after); err != nil {
				a.notice = err.Error()
			}
		}
	})
}
func (u *nativeUiWorkspaceService) BindNativeService(b *nativeplugin.ServiceBinding) any {
	s := u.owner
	a := s.desktop
	vm := b.VM()
	face := vm.NewObject()
	_ = face.Set("openSession", func(target any) {
		s.desktop.nativeLayoutFace().cancelNavigation()
		if address, ok := target.(map[string]any); ok {
			parent, _ := address["parentSessionId"].(string)
			child, _ := address["childSessionId"].(string)
			if parent == "" || child == "" {
				panic(vm.NewTypeError("subagent address requires parentSessionId and childSessionId"))
			}
			if a.team.parents == nil {
				a.team.parents = map[string]string{}
			}
			a.team.parents[child] = parent
			if _, _, known := s.sessionOwner(child); !known {
				path, _, parentKnown := s.sessionOwner(parent)
				if !parentKnown {
					panic(vm.NewTypeError("unknown subagent parent"))
				}
				if a.workspaceSessions == nil {
					a.workspaceSessions = map[string][]dsh.Session{}
				}
				row := dsh.Session{ID: child, CWD: path, Origin: subagentOrigin}
				if path == a.project.Path {
					a.sessions = append(a.sessions, row)
				} else {
					a.workspaceSessions[path] = append(a.workspaceSessions[path], row)
				}
			}
			if err := s.reveal(child, nil); err != nil {
				panic(vm.NewGoError(err))
			}
			return
		}
		id, ok := target.(string)
		if !ok {
			panic(vm.NewTypeError("session target must be an id or subagent address"))
		}
		if err := s.reveal(id, nil); err != nil {
			panic(vm.NewGoError(err))
		}
	})
	_ = face.Set("connectWorkspace", func(id string, options ...map[string]any) goja.Value {
		preset := ""
		if len(options) > 0 {
			preset, _ = options[0]["agentPreset"].(string)
		}
		return s.connect(b, id, preset, nil, false, nil)
	})
	_ = face.Set("openWorkspace", func(call goja.FunctionCall) goja.Value {
		id := call.Argument(0).String()
		var before func(string)
		if f, ok := goja.AssertFunction(call.Argument(1)); ok {
			before = func(id string) {
				if _, err := f(goja.Undefined(), vm.ToValue(id)); err != nil {
					panic(err)
				}
			}
		}
		options, _ := call.Argument(2).Export().(map[string]any)
		preset, _ := options["agentPreset"].(string)
		return s.connect(b, id, preset, before, true, nil)
	})
	_ = face.Set("__start", func(call goja.FunctionCall) goja.Value {
		id, _ := call.Argument(0).Export().(string)
		if id == "" {
			id = s.selectedWorkspace()
		}
		options, _ := call.Argument(1).Export().(map[string]any)
		preset, _ := options["agentPreset"].(string)
		if id == "" {
			if prompt, _ := options["prompt"].(string); prompt != "" {
				a.notice = "A workspace is required to prepare a conversation draft."
			} else {
				a.sessionID = ""
				a.sessionTitle = ""
				a.transcript.set(nil)
				a.refreshNativeSessionCatalog()
			}
			return vm.ToValue(b.Async(func(context.Context) (any, error) { return nil, nil }))
		}
		return s.connect(b, id, preset, nil, true, func() { s.draft(options) })
	})
	_ = face.Set("__notice", func(message string) { a.notice = message })
	_ = face.Set("forkSession", func(call goja.FunctionCall) goja.Value {
		id := call.Argument(0).String()
		path, _, known := s.sessionOwner(id)
		client := s.client(path)
		var backend nativeSessionsBackend
		if path == a.project.Path && a.sessionCatalog != nil {
			backend, _, _ = a.sessionCatalog.backendState()
		}
		var waitHost func(context.Context) (*dsh.Client, error)
		if known && client == nil && backend == nil {
			waitHost = a.prepareNativeWorkspaceHost(path)
		}
		callback, _ := goja.AssertFunction(call.Argument(1))
		options, _ := call.Argument(2).Export().(map[string]any)
		forkOptions := dsh.ForkOptions{IncreaseTitle: true}
		if allow, ok := options["allowMigration"].(bool); ok {
			forkOptions.AllowMigration = &allow
		}
		return workspacePromise(b, "SessionForkError", func(ctx context.Context) (any, error) {
			if !known {
				return nil, errors.New("unknown session")
			}
			owner := client
			if owner == nil && waitHost != nil {
				var err error
				owner, err = waitHost(ctx)
				if err != nil {
					return nil, err
				}
			}
			if owner != nil {
				result, err := owner.ForkSessionWith(ctx, id, forkOptions)
				if err != nil {
					return nil, err
				}
				row := dsh.Session{ID: result.ChildID, CWD: path, Title: result.Title, State: "idle"}
				return row, nil
			}
			if backend != nil {
				child, err := backend.Fork(ctx, id, 0)
				if err != nil {
					return nil, err
				}
				if child == "" {
					return nil, errors.New("fork returned an empty session id")
				}
				return dsh.Session{ID: child, CWD: path, State: "idle"}, nil
			}
			return nil, errors.New("session owner is not connected")
		}, func(value any, err error) {
			if err != nil {
				return
			}
			row := value.(dsh.Session)
			s.commitSession(path, row)
			if callback != nil {
				if _, err := callback(goja.Undefined(), vm.ToValue(row.ID)); err != nil {
					panic(err)
				}
			}
		})
	})
	for _, method := range []string{"archiveSession", "unarchiveSession", "pinSession", "unpinSession"} {
		method := method
		_ = face.Set(method, func(id string, options ...map[string]any) goja.Value {
			return s.sessionMutation(b, method, id, options, true)
		})
	}
	_ = face.Set("listDirectory", func(call goja.FunctionCall) goja.Value {
		path, _ := call.Argument(0).Export().(string)
		ctx, cancel, release := workspaceSignalContext(vm, call.Argument(1))
		b.OnDispose(cancel)
		return workspacePromise(b, "DirectoryBrowseError", func(lifetime context.Context) (any, error) {
			stop := context.AfterFunc(lifetime, cancel)
			defer stop()
			if err := lifetime.Err(); err != nil {
				return nil, err
			}
			return listNativeWorkspaceDirectory(ctx, path)
		}, func(any, error) { release() })
	})
	_ = face.Set("createDirectory", func(path, name string) goja.Value {
		return workspacePromise(b, "DirectoryBrowseError", func(ctx context.Context) (any, error) { return createNativeWorkspaceDirectory(ctx, path, name) })
	})
	_ = face.Set("pickDirectory", func() goja.Value {
		return workspacePromise(b, "Error", func(ctx context.Context) (any, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return pickNativeWorkspaceDirectory()
		})
	})
	_ = face.Set("whenAccess", func(call goja.FunctionCall) goja.Value {
		id, action := call.Argument(0).String(), call.Argument(1).String()
		callback, ok := goja.AssertFunction(call.Argument(2))
		if !ok {
			panic(vm.NewTypeError("access effect must be callable"))
		}
		var dispose func()
		reconcile := func() {
			_, err := s.project(id)
			allowed := err == nil && strings.HasPrefix(action, "workspace/")
			if allowed && dispose == nil {
				effect, err := callback(goja.Undefined())
				if err != nil {
					panic(err)
				}
				factory, err := vm.RunString("(function(effect){return function(){if(typeof effect==='function'){effect()}else if(effect&&typeof effect[Symbol.iterator]==='function'){for(var f of effect){if(typeof f==='function')f()}}}})")
				if err != nil {
					panic(err)
				}
				makeDispose, _ := goja.AssertFunction(factory)
				value, err := makeDispose(goja.Undefined(), effect)
				if err != nil {
					panic(err)
				}
				f, _ := goja.AssertFunction(value)
				dispose = func() {
					if _, err := f(goja.Undefined()); err != nil {
						panic(err)
					}
				}
			}
			if !allowed && dispose != nil {
				dispose()
				dispose = nil
			}
		}
		reconcile()
		off := b.Observe(s.subscribe, reconcile)
		var once sync.Once
		close := func() {
			once.Do(func() {
				off()
				if dispose != nil {
					dispose()
					dispose = nil
				}
			})
		}
		b.OnDispose(close)
		return vm.ToValue(close)
	})
	// The shared creation path returns a Session record internally; public callers
	// receive its id, while startSession reports failures through the native notice.
	value, err := vm.RunString("(function(n){['connectWorkspace','openWorkspace','forkSession'].forEach(function(key){var run=n[key];n[key]=function(){var source=arguments[0];return run.apply(n,arguments).then(function(row){return key==='openWorkspace'?undefined:row.id}).catch(function(error){if(key==='forkSession')error.sourceSessionId=source;throw error})}});var start=n.__start,notice=n.__notice;delete n.__start;delete n.__notice;n.startSession=function(){start.apply(n,arguments).catch(function(e){notice(String(e))})};return n})")
	if err != nil {
		panic(vm.NewGoError(err))
	}
	f, _ := goja.AssertFunction(value)
	out, err := f(goja.Undefined(), face)
	if err != nil {
		panic(err)
	}
	return out
}

func pickNativeWorkspaceDirectory() (any, error) {
	if !mygo.App.IsReady() {
		return nil, &workspaceError{Code: "directory-picker/unavailable", Message: "native application is not ready", Details: map[string]any{"capability": "pick"}}
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Directory: true, CreateDirectories: true})
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, nil
	}
	return paths[0], nil
}
