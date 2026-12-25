package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"os"
	"path/filepath"
	"reflect"
	"sync"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/dop251/goja"
)

// nativeModulesService projects the desktop's installed runtime roster. It owns
// serialization and observable identities; nativePluginsState owns every entry.
type nativeModulesService struct {
	desktop      *desktop
	mu           sync.Mutex
	operation    sync.Mutex
	tail         chan struct{}
	closed       bool
	stopped      chan struct{}
	syncing      bool
	snapshot     *nativeModulesState
	release      *nativeModulesReleaseChange
	page, host   *nativeModulesRelease
	dismissed    *nativeModulesRelease
	hasDismissed bool
	pageBound    bool
	listeners    map[bool]map[uint64]func()
	next         uint64
}
type nativeModulesFailure struct {
	ID      string `json:"id"`
	Message string `json:"message"`
}
type nativeModulesState struct {
	Syncing  bool                   `json:"syncing"`
	Failures []nativeModulesFailure `json:"failures"`
}
type nativeModulesRelease = dsh.ModuleRelease
type nativeModulesReleaseChange struct{ Page, Previous, Host *nativeModulesRelease }

func (a *desktop) nativeModulesFace() *nativeModulesService {
	if a.nativePlugins.Modules == nil {
		done := make(chan struct{})
		close(done)
		release, _ := a.readNativeModulesRelease()
		a.nativePlugins.Modules = &nativeModulesService{desktop: a, tail: done, stopped: make(chan struct{}), page: release, host: release, pageBound: release != nil, snapshot: &nativeModulesState{Failures: []nativeModulesFailure{}}, listeners: map[bool]map[uint64]func(){false: {}, true: {}}}
	}
	return a.nativePlugins.Modules
}

// readNativeModulesRelease reads the ready handshake of the currently selected
// owned Host connection. A disconnected Host supplies no new graph or release.
func (a *desktop) readNativeModulesRelease() (*nativeModulesRelease, error) {
	client := a.nativePluginAdminClient("modules")
	if client == nil {
		return nil, nil
	}
	release, ok := client.ModuleRelease()
	if !ok {
		return nil, errors.New("modules: connected Host did not publish its client release")
	}
	return &release, nil
}
func nativeModulesSameRelease(a, b *nativeModulesRelease) bool { return reflect.DeepEqual(a, b) }
func (s *nativeModulesService) observeRelease() bool {
	next, err := s.desktop.readNativeModulesRelease()
	if err != nil {
		s.publishGraphError(err)
		return false
	}
	s.mu.Lock()
	if next == nil {
		matches := nativeModulesSameRelease(s.page, s.host)
		s.mu.Unlock()
		return matches
	}
	if !s.pageBound {
		s.page = next
		s.host = next
		s.pageBound = true
	}
	previous := s.host
	s.host = next
	quiet := nativeModulesSameRelease(next, s.page) || (s.hasDismissed && nativeModulesSameRelease(next, s.dismissed))
	changed := false
	if quiet {
		changed = s.release != nil
		s.release = nil
	} else if s.release == nil || !nativeModulesSameRelease(s.release.Host, next) {
		s.release = &nativeModulesReleaseChange{Page: s.page, Previous: previous, Host: next}
		changed = true
	}
	matches := nativeModulesSameRelease(s.page, next)
	listeners := s.listenersLocked(true, changed)
	s.mu.Unlock()
	nativeModulesNotify(listeners)
	return matches
}
func (a *desktop) observeNativeModulesRelease() {
	if a.nativePlugins.Modules != nil {
		a.nativePlugins.Modules.observeRelease()
	}
}
func (s *nativeModulesService) dismiss() {
	s.mu.Lock()
	if s.release == nil {
		s.mu.Unlock()
		return
	}
	s.dismissed = s.host
	s.hasDismissed = true
	s.release = nil
	listeners := s.listenersLocked(true, true)
	s.mu.Unlock()
	nativeModulesNotify(listeners)
}
func nativeModulesNotify(listeners []func()) {
	for _, f := range listeners {
		f()
	}
}
func (s *nativeModulesService) listenersLocked(release, changed bool) []func() {
	var out []func()
	if changed {
		for _, f := range s.listeners[release] {
			out = append(out, f)
		}
	}
	return out
}
func (s *nativeModulesService) subscribe(release bool, f func()) func() {
	s.mu.Lock()
	s.next++
	id := s.next
	s.listeners[release][id] = f
	s.mu.Unlock()
	return func() { s.mu.Lock(); delete(s.listeners[release], id); s.mu.Unlock() }
}
func (s *nativeModulesService) publish(snapshot *nativeModulesState) {
	s.mu.Lock()
	changed := !reflect.DeepEqual(s.snapshot, snapshot)
	if changed {
		s.snapshot = snapshot
	}
	listeners := s.listenersLocked(false, changed)
	s.mu.Unlock()
	nativeModulesNotify(listeners)
}
func (s *nativeModulesService) publishGraphError(err error) {
	s.mu.Lock()
	failures := []nativeModulesFailure{}
	for _, failure := range s.snapshot.Failures {
		if failure.ID != "graph" {
			failures = append(failures, failure)
		}
	}
	s.mu.Unlock()
	failures = append(failures, nativeModulesFailure{ID: "graph", Message: err.Error()})
	s.publish(&nativeModulesState{Failures: failures})
}
func (s *nativeModulesService) publishState() {
	state := &s.desktop.nativePlugins
	failures := []nativeModulesFailure{}
	for _, failure := range state.Failures {
		id := failure.Plugin
		if id == "" {
			id = filepath.Base(failure.Dir)
		}
		failures = append(failures, nativeModulesFailure{ID: id, Message: failure.Err.Error()})
	}
	for _, runtime := range state.Runtimes {
		if message := state.ReloadErrors[runtime]; message != "" {
			failures = append(failures, nativeModulesFailure{ID: runtime.PluginName(), Message: message})
			continue
		}
		problems := runtime.Problems()
		if len(problems) > 0 {
			failures = append(failures, nativeModulesFailure{ID: runtime.PluginName(), Message: runtime.ProblemsText()})
		}
	}
	if state.Error != "" {
		failures = append(failures, nativeModulesFailure{ID: "graph", Message: state.Error})
	}
	s.mu.Lock()
	syncing := s.syncing
	s.mu.Unlock()
	s.publish(&nativeModulesState{Syncing: syncing, Failures: failures})
}
func (s *nativeModulesService) close() {
	s.operation.Lock()
	defer s.operation.Unlock()
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.stopped)
	}
	s.mu.Unlock()
}
func nativeModulesRevision(dir string) string {
	sum := sha256.New()
	for _, name := range []string{nativeplugin.IRFileName, nativeplugin.LogicFileName} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return ""
		}
		sum.Write(data)
		sum.Write([]byte{0})
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// enqueue reserves its place before entering the VM worker queue. Every caller
// settles after its own reconciliation, even when an earlier operation failed.
func (s *nativeModulesService) enqueue() <-chan error {
	s.mu.Lock()
	before := s.tail
	after := make(chan struct{})
	s.tail = after
	s.mu.Unlock()
	result := make(chan error, 1)
	settle := func(err error) {
		select {
		case result <- err:
		default:
		}
	}
	go func() {
		defer close(after)
		select {
		case <-before:
		case <-s.stopped:
			settle(errors.New("modules: native entries are closed"))
			return
		}
		done := make(chan struct{})
		run := func() {
			s.operation.Lock()
			defer s.operation.Unlock()
			defer close(done)
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed {
				settle(errors.New("modules: native entries are closed"))
				return
			}
			if !s.observeRelease() {
				settle(nil)
				return
			}
			s.mu.Lock()
			s.syncing = true
			s.mu.Unlock()
			s.publishState()
			err := s.reconcile()
			s.mu.Lock()
			s.syncing = false
			s.mu.Unlock()
			if err != nil {
				s.publishGraphError(err)
			} else {
				s.publishState()
			}
			settle(err)
		}
		if s.desktop.window == nil {
			run()
		} else {
			s.desktop.window.Update(run)
		}
		select {
		case <-done:
		case <-s.stopped:
			settle(errors.New("modules: native entries are closed"))
		}
	}()
	return result
}

func (s *nativeModulesService) reconcile() error {
	a := s.desktop
	state := &a.nativePlugins
	root := nativePluginStateDir(a.stateDir)
	if info, err := os.Stat(root); err == nil && !info.IsDir() {
		return errors.New("modules: native graph root is not a directory: " + root)
	}
	active, disabled, err := nativePluginScan(root)
	if err != nil {
		return err
	}
	state.Disabled = disabled
	wanted := map[string]bool{}
	for _, dir := range active {
		wanted[dir] = true
	}
	kept := make([]*nativeplugin.Runtime, 0, len(state.Runtimes))
	byDir := map[string]*nativeplugin.Runtime{}
	for _, runtime := range state.Runtimes {
		dir := state.Dirs[runtime]
		if wanted[dir] {
			kept = append(kept, runtime)
			byDir[dir] = runtime
			continue
		}
		state.detachNativePlugin(runtime)
	}
	state.Runtimes = kept
	state.Failures = nil
	state.Error = ""
	services := a.nativePluginHostServices()
	if state.Dirs == nil {
		state.Dirs = map[*nativeplugin.Runtime]string{}
	}
	if state.Revisions == nil {
		state.Revisions = map[*nativeplugin.Runtime]string{}
	}
	if state.SlotCleanups == nil {
		state.SlotCleanups = map[*nativeplugin.Runtime]func(){}
	}
	for _, dir := range active {
		if runtime := byDir[dir]; runtime != nil {
			if state.Revisions[runtime] != nativeModulesRevision(dir) || len(runtime.Problems()) > 0 || state.ReloadErrors[runtime] != "" {
				a.reloadNativePlugin(runtime)
			}
			continue
		}
		runtime, err := nativeplugin.LoadDir(dir, nativeplugin.Options{Host: services, Session: nativePluginSessionID(a.sessionID)})
		if err != nil {
			state.Failures = append(state.Failures, nativeplugin.LoadFailure{Dir: dir, Plugin: filepath.Base(dir), Err: err})
			continue
		}
		a.attachNativePlugin(runtime, dir)
	}
	state.Loading, state.Loaded = false, true
	a.syncNativeRightbarTab()
	return nil
}

// BindNativeService publishes only VM-local faces over the shared native owner.
func (s *nativeModulesService) BindNativeService(b *nativeplugin.ServiceBinding) any {
	vm := b.VM()
	face := vm.NewObject()
	entries := vm.NewObject()
	for _, release := range []bool{false, true} {
		source := vm.NewObject()
		var previous any
		var cached goja.Value
		_ = source.Set("getSnapshot", func() goja.Value {
			s.mu.Lock()
			var current any = s.snapshot
			if release {
				current = s.release
			}
			s.mu.Unlock()
			if cached != nil && previous == current {
				return cached
			}
			previous = current
			if release {
				change := current.(*nativeModulesReleaseChange)
				if change == nil {
					cached = goja.Undefined()
					return cached
				}
				object := vm.NewObject()
				for key, value := range map[string]*nativeModulesRelease{"page": change.Page, "previous": change.Previous, "host": change.Host} {
					member := goja.Undefined()
					if value != nil {
						item := vm.NewObject()
						_ = item.Set("version", value.Version)
						if value.Commit != nil {
							_ = item.Set("commit", *value.Commit)
						}
						member = item
					}
					_ = object.Set(key, member)
				}
				cached = object
				return cached
			}
			data, _ := json.Marshal(current)
			value, err := vm.RunString("(" + string(data) + ")")
			if err != nil {
				panic(vm.NewGoError(err))
			}
			cached = value
			return cached
		})
		_ = source.Set("subscribe", func(listener func()) func() {
			return b.Observe(func(f func()) func() { return s.subscribe(release, f) }, listener)
		})
		name := "state"
		if release {
			name = "releaseChange"
		}
		_ = entries.Set(name, source)
	}
	_ = entries.Set("retry", func() goja.Value {
		pending := s.enqueue()
		promise := b.Async(func(ctx context.Context) (any, error) {
			select {
			case err := <-pending:
				return nil, err
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		})
		value := vm.ToValue(promise)
		then, _ := goja.AssertFunction(value.ToObject(vm).Get("then"))
		result, err := then(value, vm.ToValue(func() goja.Value { return goja.Undefined() }))
		if err != nil {
			panic(err)
		}
		return result
	})
	_ = entries.Set("dismissRelease", func() goja.Value { s.dismiss(); return goja.Undefined() })
	_ = face.Set("entries", entries)
	return face
}
