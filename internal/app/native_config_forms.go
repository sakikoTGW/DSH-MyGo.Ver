package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/dop251/goja"
)

type nativeSettingsCall func(context.Context, string, ...any) (json.RawMessage, error)

// nativeConfigFormsService owns the accepted Host mirror and one write queue per namespace.
type nativeConfigFormsService struct {
	mu           sync.Mutex
	acceptMu     sync.Mutex
	call         nativeSettingsCall
	view         *settingsDescribeView
	status       string
	lastError    any
	version      uint64
	generation   uint64
	workspace    uint64
	bindWrite    func() nativeSettingsCall
	loading      chan struct{}
	rerun        bool
	forms        map[string]*nativeConfigForm
	listeners    map[uint64]func()
	nextListener uint64
	accept       func(settingsDescribeView)
}

type nativeConfigForm struct {
	service         *nativeConfigFormsService
	id              string
	snapshot        map[string]any
	version         uint64
	generation      uint64
	pendingRevision *int64
	tail            chan struct{}
}

func newNativeConfigFormsService(call nativeSettingsCall) *nativeConfigFormsService {
	return &nativeConfigFormsService{call: call, status: "idle", forms: map[string]*nativeConfigForm{}, listeners: map[uint64]func(){}}
}

func (a *desktop) nativeConfigFormsFace() *nativeConfigFormsService {
	if a.nativeConfigForms == nil {
		call := func(client *dsh.Client) nativeSettingsCall {
			return func(ctx context.Context, method string, args ...any) (json.RawMessage, error) {
				if client == nil {
					return nil, errors.New("settings Host connection is unavailable")
				}
				ctx, cancel := context.WithTimeout(ctx, nativePluginHostCallLimit)
				defer cancel()
				return client.AdminCall(ctx, "settings", method, args...)
			}
		}
		s := newNativeConfigFormsService(func(ctx context.Context, method string, args ...any) (json.RawMessage, error) {
			return call(a.nativePluginAdminClient("settings"))(ctx, method, args...)
		})
		if a.isolateWorkspaces {
			s.bindWrite = func() nativeSettingsCall { return call(a.nativePluginAdminClient("settings")) }
		}
		s.accept = func(_ settingsDescribeView) {
			apply := func() {
				s.mu.Lock()
				if s.view == nil {
					s.mu.Unlock()
					return
				}
				view := nativeConfigClone(*s.view)
				s.mu.Unlock()
				a.settings.writable, a.settings.hasDocument = view.Writable, view.HasDocument
				a.settings.namespaces = view.Namespaces
				if a.settings.drafts == nil {
					a.settings.drafts = map[string]map[string]any{}
				}
				for _, row := range view.Namespaces {
					if len(a.settings.edits[row.NS]) == 0 {
						var value map[string]any
						_ = json.Unmarshal(row.Value, &value)
						a.settings.drafts[row.NS] = value
					}
				}
				a.settings.loaded = true
				a.syncOfficialClientPreferences()
			}
			if a.window != nil {
				a.window.Update(apply)
			}
		}
		a.nativeConfigForms = s
		if a.settings.loaded || len(a.settings.namespaces) > 0 {
			a.publishNativeConfigForms()
		}
	}
	return a.nativeConfigForms
}

// publishNativeConfigForms folds a completed native settings read/write into plugin forms.
func (a *desktop) publishNativeConfigForms() {
	if a.nativeConfigForms != nil {
		a.nativeConfigForms.publish(settingsDescribeView{Writable: a.settings.writable, HasDocument: a.settings.hasDocument, Namespaces: a.settings.namespaces})
	}
}

// refreshNativeConfigForms refreshes live forms on a Host settings invalidation.
func (a *desktop) refreshNativeConfigForms() {
	if s := a.nativeConfigForms; s != nil {
		go func() { _ = s.load(context.Background(), true) }()
	}
}

func nativeConfigClone[T any](value T) T {
	raw, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var clone T
	if json.Unmarshal(raw, &clone) != nil {
		return value
	}
	return clone
}

func (s *nativeConfigFormsService) form(id string) *nativeConfigForm {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f := s.forms[id]; f != nil {
		return f
	}
	tail := make(chan struct{})
	close(tail)
	f := &nativeConfigForm{service: s, id: id, tail: tail, snapshot: map[string]any{"status": "loading", "value": nil, "base": nil, "user": nil, "revision": nil, "writable": false}}
	s.forms[id] = f
	s.deriveLocked(f)
	return f
}

// Bound plugin faces survive navigation. Clear their snapshots in place and
// invalidate both queued mutations and old describe responses.
func (s *nativeConfigFormsService) changeWorkspace() {
	s.mu.Lock()
	s.workspace++
	s.generation++
	s.view, s.lastError, s.status = nil, nil, "idle"
	s.version++
	for _, f := range s.forms {
		f.pendingRevision = nil
		f.generation++
		f.version++
		f.snapshot = map[string]any{"status": "loading", "value": nil, "base": nil, "user": nil, "revision": nil, "writable": false}
	}
	listeners := s.notifyLocked()
	s.mu.Unlock()
	nativeConfigNotify(listeners)
}

func (s *nativeConfigFormsService) deriveLocked(f *nativeConfigForm) {
	if s.view == nil {
		return
	}
	next := nativeConfigClone(f.snapshot)
	next["status"], next["writable"] = "unavailable", s.view.Writable
	for _, row := range s.view.Namespaces {
		if row.NS != f.id {
			continue
		}
		next["revision"] = row.Revision
		var base, user any
		_ = json.Unmarshal(row.Base, &base)
		_ = json.Unmarshal(row.User, &user)
		next["base"], next["user"] = base, user
		var value map[string]any
		if json.Unmarshal(row.Value, &value) == nil && value != nil {
			next["status"], next["value"] = "ready", value
		} else {
			next["status"] = f.snapshot["status"]
		}
		break
	}
	if !reflect.DeepEqual(next, f.snapshot) {
		f.snapshot = next
		f.version++
	}
}

func (s *nativeConfigFormsService) notifyLocked() []func() {
	listeners := make([]func(), 0, len(s.listeners))
	for _, listener := range s.listeners {
		listeners = append(listeners, listener)
	}
	return listeners
}
func nativeConfigNotify(listeners []func()) {
	for _, listener := range listeners {
		func() { defer func() { _ = recover() }(); listener() }()
	}
}
func (s *nativeConfigFormsService) publish(view settingsDescribeView) {
	view = nativeConfigClone(view)
	s.mu.Lock()
	listeners := s.publishLocked(view)
	s.mu.Unlock()
	nativeConfigNotify(listeners)
}

func (s *nativeConfigFormsService) publishLocked(view settingsDescribeView) []func() {
	s.generation++
	if s.loading != nil {
		s.rerun = true
	}
	if s.view != nil && reflect.DeepEqual(*s.view, view) && s.lastError == nil {
		return nil
	}
	s.view, s.status, s.lastError = &view, "ready", nil
	s.version++
	for _, form := range s.forms {
		s.deriveLocked(form)
	}
	return s.notifyLocked()
}

func (s *nativeConfigFormsService) acceptIfCurrent(generation uint64) {
	s.acceptMu.Lock()
	defer s.acceptMu.Unlock()
	s.mu.Lock()
	if s.generation != generation || s.view == nil || s.accept == nil {
		s.mu.Unlock()
		return
	}
	view, accept := nativeConfigClone(*s.view), s.accept
	s.mu.Unlock()
	accept(view)
}

func (s *nativeConfigFormsService) subscribe(listener func()) func() {
	s.mu.Lock()
	s.nextListener++
	id := s.nextListener
	s.listeners[id] = listener
	s.mu.Unlock()
	var once sync.Once
	return func() { once.Do(func() { s.mu.Lock(); delete(s.listeners, id); s.mu.Unlock() }) }
}
func (s *nativeConfigFormsService) mirror() (map[string]any, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var view any
	if s.view != nil {
		view = nativeConfigClone(*s.view)
	}
	return map[string]any{"status": s.status, "view": view, "error": s.lastError}, s.version
}
func (s *nativeConfigFormsService) load(ctx context.Context, force bool) error {
	s.mu.Lock()
	if wait := s.loading; wait != nil {
		if force {
			s.rerun = true
		}
		s.mu.Unlock()
		select {
		case <-wait:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if !force && s.status != "idle" {
		s.mu.Unlock()
		return nil
	}
	s.loading = make(chan struct{})
	if s.view == nil {
		s.status = "loading"
		s.version++
	}
	listeners := s.notifyLocked()
	s.mu.Unlock()
	nativeConfigNotify(listeners)
	var finalErr error
	for {
		s.mu.Lock()
		s.rerun = false
		generation := s.generation
		s.mu.Unlock()
		raw, err := s.call(ctx, "describe")
		var view settingsDescribeView
		if err == nil {
			err = json.Unmarshal(raw, &view)
		}
		s.mu.Lock()
		if generation == s.generation {
			if err == nil {
				owned := nativeConfigClone(view)
				s.view, s.status, s.lastError = &owned, "ready", nil
				for _, f := range s.forms {
					s.deriveLocked(f)
				}
			} else {
				s.lastError = err.Error()
				if s.view == nil {
					s.status = "idle"
				} else {
					s.status = "ready"
				}
			}
			s.version++
		}
		rerun := s.rerun && ctx.Err() == nil
		listeners = s.notifyLocked()
		if !rerun {
			close(s.loading)
			s.loading = nil
		}
		s.mu.Unlock()
		nativeConfigNotify(listeners)
		finalErr = err
		if !rerun {
			if err == nil {
				s.acceptIfCurrent(generation)
			}
			return finalErr
		}
	}
}

// enqueue reserves order before asynchronous workers start, and owns queued JSON values.
func (f *nativeConfigForm) enqueue(ops []settingsPathOp, expected *int64) func(context.Context) (any, error) {
	ops = nativeConfigClone(ops)
	s := f.service
	s.mu.Lock()
	previous := f.tail
	done := make(chan struct{})
	f.tail = done
	f.generation++
	generation := f.generation
	workspace, call := s.workspace, s.call
	if s.bindWrite != nil {
		call = s.bindWrite()
	}
	s.mu.Unlock()
	return func(ctx context.Context) (any, error) {
		defer close(done)
		// A cancelled queued operation still owns its place behind the in-flight write.
		<-previous
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		s.mu.Lock()
		if s.workspace != workspace {
			s.mu.Unlock()
			return false, context.Canceled
		}
		revision := f.snapshot["revision"]
		if f.pendingRevision != nil {
			revision = *f.pendingRevision
		}
		if expected != nil {
			revision = *expected
		}
		s.mu.Unlock()
		args := []any{f.id, ops}
		if revision != nil {
			args = append(args, revision)
		}
		raw, err := call(ctx, "mutate", args...)
		refused := false
		if err != nil {
			var requestErr *dsh.RequestError
			refused = errors.As(err, &requestErr) && strings.HasPrefix(requestErr.Code, "settings/")
			if !refused {
				return false, err
			}
		}
		var row settingsNamespaceView
		if !refused {
			var envelope struct {
				OK    *bool           `json:"ok"`
				Value json.RawMessage `json:"value"`
			}
			if json.Unmarshal(raw, &envelope) == nil && envelope.OK != nil {
				refused = !*envelope.OK
				if !refused {
					raw = envelope.Value
				}
			}
		}
		if !refused {
			if err := json.Unmarshal(raw, &row); err != nil {
				return false, err
			}
			if row.NS != f.id || len(row.Value) == 0 {
				return false, fmt.Errorf("settings mutate returned no accepted namespace %q", f.id)
			}
		}
		s.mu.Lock()
		if s.workspace != workspace {
			s.mu.Unlock()
			return false, context.Canceled
		}
		latest := generation == f.generation
		if !refused && !latest {
			revision := row.Revision
			f.pendingRevision = &revision
		}
		if latest {
			f.pendingRevision = nil
		}
		s.mu.Unlock()
		if refused {
			if latest {
				_ = s.load(ctx, true)
			}
			return false, nil
		}
		if latest {
			s.acceptViewInWorkspace(row, &workspace)
		}
		return true, nil
	}
}
func (s *nativeConfigFormsService) acceptView(row settingsNamespaceView) {
	s.acceptViewInWorkspace(row, nil)
}
func (s *nativeConfigFormsService) acceptViewInWorkspace(row settingsNamespaceView, workspace *uint64) {
	s.mu.Lock()
	if workspace != nil && s.workspace != *workspace {
		s.mu.Unlock()
		return
	}
	if s.view == nil {
		s.generation++
		if s.loading != nil {
			s.rerun = true
		}
		s.mu.Unlock()
		return
	}
	view := nativeConfigClone(*s.view)
	found := false
	for i := range view.Namespaces {
		if view.Namespaces[i].NS == row.NS {
			view.Namespaces[i] = row
			found = true
			break
		}
	}
	if !found {
		view.Namespaces = append(view.Namespaces, row)
	}
	listeners := s.publishLocked(view)
	generation := s.generation
	s.mu.Unlock()
	nativeConfigNotify(listeners)
	s.acceptIfCurrent(generation)
}

// BindNativeService creates Promise-returning writes and VM-owned subscriptions.
func (s *nativeConfigFormsService) BindNativeService(binding *nativeplugin.ServiceBinding) any {
	vm := binding.VM()
	face := vm.NewObject()
	forms := map[string]*goja.Object{}
	snapshotFace := func(read func() (map[string]any, uint64)) *goja.Object {
		object := vm.NewObject()
		var cached goja.Value
		var version uint64
		_ = object.Set("getSnapshot", func() goja.Value {
			next, v := read()
			if cached == nil || version != v {
				cached = vm.ToValue(next)
				version = v
			}
			return cached
		})
		_ = object.Set("subscribe", func(listener func()) func() { return binding.Observe(s.subscribe, listener) })
		return object
	}
	describe := snapshotFace(s.mirror)
	_ = describe.Set("ensure", func() *goja.Promise {
		return binding.Async(func(ctx context.Context) (any, error) { _ = s.load(ctx, false); return nil, nil })
	})
	_ = describe.Set("acceptView", func(row settingsNamespaceView) { s.acceptView(row) })
	_ = face.Set("describe", func() *goja.Object { return describe })
	_ = face.Set("get", func(id string) *goja.Object {
		go func() { _ = s.load(context.Background(), false) }()
		if object := forms[id]; object != nil {
			return object
		}
		f := s.form(id)
		object := snapshotFace(func() (map[string]any, uint64) { s.mu.Lock(); defer s.mu.Unlock(); return f.snapshot, f.version })
		_ = object.Set("set", func(field string, value any) *goja.Promise {
			work := f.enqueue([]settingsPathOp{{Op: "set", Path: []string{field}, Value: value}}, nil)
			return binding.Async(work)
		})
		_ = object.Set("unset", func(field string) *goja.Promise {
			work := f.enqueue([]settingsPathOp{{Op: "unset", Path: []string{field}}}, nil)
			return binding.Async(work)
		})
		_ = object.Set("mutate", func(call goja.FunctionCall) goja.Value {
			var ops []settingsPathOp
			if err := vm.ExportTo(call.Argument(0), &ops); err != nil {
				panic(vm.NewGoError(err))
			}
			var expected *int64
			if arg := call.Argument(1); arg != nil && !goja.IsUndefined(arg) && !goja.IsNull(arg) {
				n := arg.ToInteger()
				expected = &n
			}
			return vm.ToValue(binding.Async(f.enqueue(ops, expected)))
		})
		forms[id] = object
		return object
	})
	_ = face.Set("whileServed", func(call goja.FunctionCall) goja.Value {
		var namespaces []string
		if err := vm.ExportTo(call.Argument(0), &namespaces); err != nil {
			panic(vm.NewGoError(err))
		}
		register, ok := goja.AssertFunction(call.Argument(1))
		if !ok {
			panic(vm.NewTypeError("whileServed requires a registration callback"))
		}
		var cleanup goja.Callable
		syncServed := func() {
			s.mu.Lock()
			served := []any{}
			watched := false
			if s.view != nil {
				for _, row := range s.view.Namespaces {
					served = append(served, row.NS)
					for _, ns := range namespaces {
						if row.NS == ns {
							watched = true
						}
					}
				}
			}
			s.mu.Unlock()
			if watched && cleanup == nil {
				set, err := vm.New(vm.Get("Set"), vm.NewArray(served...))
				if err != nil {
					return
				}
				result, err := register(goja.Undefined(), set)
				if err == nil {
					cleanup, _ = goja.AssertFunction(result)
				}
			} else if !watched && cleanup != nil {
				off := cleanup
				cleanup = nil
				_, _ = off(goja.Undefined())
			}
		}
		off := binding.Observe(s.subscribe, syncServed)
		disposed := false
		dispose := func() {
			if disposed {
				return
			}
			disposed = true
			off()
			if cleanup != nil {
				fn := cleanup
				cleanup = nil
				_, _ = fn(goja.Undefined())
			}
		}
		binding.OnDispose(dispose)
		syncServed()
		go func() { _ = s.load(context.Background(), false) }()
		return vm.ToValue(dispose)
	})
	return face
}

// nativeSettingsNamespace finds one currently served settings namespace.
func (a *desktop) nativeSettingsNamespace(id string) (settingsNamespaceView, bool) {
	for _, entry := range a.settings.namespaces {
		if entry.NS == id {
			return entry, true
		}
	}
	return settingsNamespaceView{}, false
}
