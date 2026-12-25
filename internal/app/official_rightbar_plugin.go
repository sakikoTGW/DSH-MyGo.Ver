package app

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"

	"dsh-mygo/internal/features/rightbar/dockkit"
	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui"
)

const nativePluginRightbarKind = "plugin-rightbar"

type nativeSidebarTabInput struct {
	ID          string                    `json:"id"`
	Kind        string                    `json:"kind"`
	Multiple    bool                      `json:"multiple"`
	KeepMounted bool                      `json:"keepMounted"`
	Patterns    []string                  `json:"patterns"`
	Priority    string                    `json:"priority"`
	CanOpen     func(string) bool         `json:"canOpen"`
	Title       func(string) string       `json:"title"`
	Guide       []nativeSidebarGuideInput `json:"guide"`
}
type nativeSidebarGuideInput struct {
	CommandID   string        `json:"commandId"`
	ID          string        `json:"id"`
	Order       float64       `json:"order"`
	Title       func() string `json:"title"`
	Description func() string `json:"description"`
	Icon        any           `json:"icon"`
}
type nativeSidebarRegistration struct {
	input    nativeSidebarTabInput
	binding  *nativeplugin.ServiceBinding
	sequence uint64
	native   *rightbarTabDefinition
}
type nativeSidebarRightService struct {
	// A floating facade owns only its window lane; registry state stays on root.
	registry          *nativeSidebarRightService
	commandScope      *nativeSidebarRightService
	desktop           *desktop
	frameContext      *ui.Context
	fullscreenTarget  map[string]any
	flashes           map[string]map[string]any
	mu                sync.Mutex
	definitions       map[string]*nativeSidebarRegistration
	mounted           map[string]func()
	mountedRecords    map[string]*nativeSidebarRegistration
	sequence          uint64
	mountedSession    string
	inventorySnapshot []map[string]any
	inventoryJSON     string
	listeners         map[uint64]func()
	nextListener      uint64
	closeHandlers     map[string]func(string, map[string]any) error
	commands          map[nativeSidebarOccurrence]*nativeSidebarCommandBinding
	tabDomain         *nativeSidebarTabDomain
}
type nativeSidebarControllerFace struct{ service *nativeSidebarRightService }
type nativeSidebarRegistryFace struct{ service *nativeSidebarRightService }

type nativeSidebarOccurrence struct {
	panel *rightbarPanelState
	tab   *rightbarTabRecord
}
type nativeSidebarTabCommands struct {
	Refresh func() `json:"refresh"`
}
type nativeSidebarCommandBinding struct {
	binding  *nativeplugin.ServiceBinding
	commands nativeSidebarTabCommands
}
type nativeSidebarTabActionsFace struct {
	service *nativeSidebarRightService
	owner   *rightbarPanelState
	tab     *rightbarTabRecord
}

func nativeSidebarCopyOptions(options map[string]any) map[string]any {
	copy := make(map[string]any, len(options)+2)
	for key, value := range options {
		copy[key] = value
	}
	return copy
}
func (f *nativeSidebarTabActionsFace) current() bool { return f.owner.record(f.tab.id) == f.tab }
func (f *nativeSidebarTabActionsFace) BindNativeService(binding *nativeplugin.ServiceBinding) any {
	s := f.service
	key := nativeSidebarOccurrence{f.owner, f.tab}
	place := func(options map[string]any) map[string]any {
		options = nativeSidebarCopyOptions(options)
		if _, exists := options["paneId"]; !exists {
			options["paneId"] = s.tabPaneIDIn(f.owner, f.tab.id)
		}
		options["sourceTabId"] = f.tab.id
		return options
	}
	return map[string]any{
		"bindCommands": func(commands nativeSidebarTabCommands) func() {
			if !f.current() {
				return func() {}
			}
			held := &nativeSidebarCommandBinding{binding: binding, commands: commands}
			s.commands[key] = held
			var once sync.Once
			release := func() {
				once.Do(func() {
					if s.commands[key] == held {
						delete(s.commands, key)
					}
				})
			}
			binding.OnDispose(release)
			return release
		},
		"close": func() error {
			if !f.current() {
				return nil
			}
			return s.closeIn(f.owner, f.tab.id)
		},
		"openResource": func(address string, options map[string]any) error {
			if !f.current() {
				return nil
			}
			if !strings.HasPrefix(address, "dsh-resource://") {
				return errors.New("sidebarRight: expected dsh-resource:// address")
			}
			if destination, explicit := options["destination"]; explicit {
				options = map[string]any{"destination": destination, "params": options["params"]}
			} else {
				options = place(options)
			}
			return s.openIn(f.owner, address, options)
		},
		"openTab": func(kind string, options map[string]any) error {
			if !f.current() {
				return nil
			}
			return s.openPageIn(f.owner, kind, place(options))
		},
	}
}
func (a *desktop) nativeSidebarCanRefreshTab(id string) bool {
	s := a.nativePlugins.Rightbar
	if s == nil {
		return false
	}
	owner := a.rightbarPanelOwner()
	tab := owner.record(id)
	if tab == nil {
		return false
	}
	held := s.commands[nativeSidebarOccurrence{owner, tab}]
	return held != nil && held.commands.Refresh != nil
}
func (a *desktop) nativeSidebarRefreshTab(id string) bool {
	if !a.nativeSidebarCanRefreshTab(id) {
		return false
	}
	owner := a.rightbarPanelOwner()
	tab := owner.record(id)
	held := a.nativePlugins.Rightbar.commands[nativeSidebarOccurrence{owner, tab}]
	if err := nativeSidebarBindingCall(held.binding, held.commands.Refresh); err != nil {
		a.notice = err.Error()
	}
	return true
}

func (a *desktop) nativeSidebarRightService() *nativeSidebarRightService {
	if a.nativePlugins.Rightbar == nil {
		a.nativePlugins.Rightbar = &nativeSidebarRightService{desktop: a, definitions: map[string]*nativeSidebarRegistration{}, mounted: map[string]func(){}, mountedRecords: map[string]*nativeSidebarRegistration{}, listeners: map[uint64]func(){}, closeHandlers: map[string]func(string, map[string]any) error{}, commands: map[nativeSidebarOccurrence]*nativeSidebarCommandBinding{}}
	}
	return a.nativePlugins.Rightbar
}
func (s *nativeSidebarRightService) registryOwner() *nativeSidebarRightService {
	if s.registry != nil {
		return s.registry
	}
	return s
}

// initNativeRightbarWindowPluginFacade is called after a floating host has its
// project, Session and detachedRightbar owner. Only the window-facing facade is
// new: registrations, callback bindings and events retain their original owner.
// In particular, never copy a service or native plugin Runtime containing locks.
func (a *desktop) initNativeRightbarWindowPluginFacade(root *desktop) {
	shared := root.nativeSidebarRightService().registryOwner()
	if current := a.nativePlugins.Rightbar; current != nil && current.desktop == a && current.registry == shared {
		return
	}
	a.nativePlugins.Rightbar = &nativeSidebarRightService{
		desktop: a, registry: shared,
		mounted: shared.mounted, mountedRecords: shared.mountedRecords,
		closeHandlers: shared.closeHandlers, commands: shared.commands,
	}
}

func (a *desktop) nativeSidebarRightServiceFace() *nativeSidebarControllerFace {
	return &nativeSidebarControllerFace{a.nativeSidebarRightService()}
}
func (a *desktop) nativeSidebarRightTabsFace() *nativeSidebarRegistryFace {
	return &nativeSidebarRegistryFace{a.nativeSidebarRightService()}
}

func (s *nativeSidebarRightService) changed() {
	if s.registry != nil {
		s.registry.changed()
		if s.desktop.window != nil {
			s.desktop.window.Invalidate()
		}
		return
	}
	s.mu.Lock()
	listeners := make([]func(), 0, len(s.listeners))
	for _, listener := range s.listeners {
		listeners = append(listeners, listener)
	}
	s.mu.Unlock()
	for _, listener := range listeners {
		listener()
	}
	if s.desktop.window != nil {
		s.desktop.window.Invalidate()
	}
}
func (s *nativeSidebarRightService) subscribe(listener func()) func() {
	if s.registry != nil {
		return s.registry.subscribe(listener)
	}
	s.mu.Lock()
	s.nextListener++
	id := s.nextListener
	s.listeners[id] = listener
	s.mu.Unlock()
	var once sync.Once
	return func() { once.Do(func() { s.mu.Lock(); delete(s.listeners, id); s.mu.Unlock() }) }
}
func (s *nativeSidebarRightService) registrations() []*nativeSidebarRegistration {
	if s.registry != nil {
		return s.registry.registrations()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := make([]*nativeSidebarRegistration, 0, len(s.definitions))
	for _, row := range s.definitions {
		rows = append(rows, row)
	}
	for index, def := range rightbarTabs() {
		if strings.HasPrefix(def.Kind, nativePluginRightbarKind+":") {
			continue
		}
		def := def
		input := nativeSidebarTabInput{ID: def.ID, Kind: def.Kind, Multiple: def.Multiple, Priority: def.Priority, Title: func(string) string { return def.Title }}
		if input.Priority == "" {
			input.Priority = "builtin"
		}
		if def.GuideTitle != "" {
			input.Guide = []nativeSidebarGuideInput{{ID: "new", Order: float64(def.Order), Title: func() string { return def.GuideTitle }, Description: func() string { return def.GuideDescription }}}
		}
		if def.Kind == "text" {
			input.Patterns = []string{"dsh-resource://file/**"}
			input.CanOpen = func(address string) bool {
				file, ok := sidebarfiles.ParseFileAddress(address)
				return ok && file.Scope == sidebarfiles.FileScopeSession
			}
			input.Title = func(address string) string {
				if file, ok := sidebarfiles.ParseFileAddress(address); ok {
					return path.Base(file.Path)
				}
				return def.Title
			}
		}
		rows = append(rows, &nativeSidebarRegistration{input: input, native: &def, sequence: uint64(index)})
	}
	priority := func(value string) int {
		switch value {
		case "extension":
			return 3
		case "builtin":
			return 2
		default:
			return 1
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if priority(rows[i].input.Priority) != priority(rows[j].input.Priority) {
			return priority(rows[i].input.Priority) > priority(rows[j].input.Priority)
		}
		return rows[i].sequence < rows[j].sequence
	})
	return rows
}
func nativeSidebarKind(kind string) string { return nativePluginRightbarKind + ":" + kind }
func (s *nativeSidebarRightService) registered(kind string) *nativeSidebarRegistration {
	for _, record := range s.registrations() {
		if record.input.Kind == kind {
			return record
		}
	}
	return nil
}
func (s *nativeSidebarRightService) register(binding *nativeplugin.ServiceBinding, input nativeSidebarTabInput) (func(), error) {
	if s.registry != nil {
		return s.registry.register(binding, input)
	}
	if strings.TrimSpace(input.ID) == "" || strings.TrimSpace(input.Kind) == "" || input.Title == nil {
		return nil, errors.New("sidebarRightTabs.register requires id, kind and title")
	}
	if input.Priority == "" {
		input.Priority = "extension"
	}
	if input.Priority != "extension" && input.Priority != "builtin" && input.Priority != "fallback" {
		return nil, errors.New("sidebarRightTabs.register has invalid priority")
	}
	for _, native := range rightbarTabs() {
		if strings.HasPrefix(native.Kind, nativePluginRightbarKind+":") {
			continue
		}
		if native.ID == input.ID {
			return nil, fmt.Errorf("sidebarRightTabs: id %q is already registered", input.ID)
		}
		if native.Kind == input.Kind && (native.Priority == input.Priority || native.Priority == "fallback" || input.Priority == "fallback") {
			return nil, fmt.Errorf("sidebarRightTabs: conflicting kind %q", input.Kind)
		}
	}
	for _, pattern := range input.Patterns {
		if pattern == "" {
			return nil, errors.New("sidebarRightTabs.register requires non-empty URL patterns")
		}
	}
	s.mu.Lock()
	if s.definitions[input.ID] != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("sidebarRightTabs: kind %q is already registered", input.Kind)
	}
	for _, held := range s.definitions {
		if held.input.Kind == input.Kind && (held.input.Priority == input.Priority || held.input.Priority == "fallback" || input.Priority == "fallback") {
			s.mu.Unlock()
			return nil, fmt.Errorf("sidebarRightTabs: conflicting kind %q", input.Kind)
		}
	}
	s.sequence++
	record := &nativeSidebarRegistration{input: input, binding: binding, sequence: s.sequence}
	s.definitions[input.ID] = record
	s.mu.Unlock()
	var once sync.Once
	dispose := func() {
		once.Do(func() {
			s.mu.Lock()
			if s.definitions[input.ID] == record {
				delete(s.definitions, input.ID)
			}
			s.mu.Unlock()
			s.changed()
		})
	}
	binding.OnDispose(dispose)
	s.changed()
	return dispose, nil
}
func nativeSidebarBindingCall(binding *nativeplugin.ServiceBinding, fn func()) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("sidebarRight: plugin callback failed: %v", recovered)
		}
	}()
	return binding.Call(fn)
}
func (r *nativeSidebarRegistration) call(fn func()) error {
	if r.binding == nil {
		fn()
		return nil
	}
	return nativeSidebarBindingCall(r.binding, fn)
}
func (r *nativeSidebarRegistration) title(address string) string {
	var title string
	if r.call(func() { title = r.input.Title(address) }) != nil || title == "" {
		return address
	}
	return title
}
func nativeSidebarPatternMatches(pattern, address string) bool {
	candidate := address
	if !strings.Contains(pattern, ":") {
		parsed, err := url.Parse(address)
		if err != nil || parsed.Scheme == "" {
			return false
		}
		candidate = parsed.Path
		if !strings.Contains(pattern, "/") {
			candidate = path.Base(candidate)
		}
	}
	var expression strings.Builder
	expression.WriteString("(?i)^")
	for at := 0; at < len(pattern); at++ {
		switch pattern[at] {
		case '*':
			if at+1 < len(pattern) && pattern[at+1] == '*' {
				expression.WriteString(".*")
				at++
			} else {
				expression.WriteString("[^/]*")
			}
		case '?':
			expression.WriteString("[^/]")
		default:
			expression.WriteString(regexp.QuoteMeta(string(pattern[at])))
		}
	}
	expression.WriteByte('$')
	ok, _ := regexp.MatchString(expression.String(), candidate)
	return ok
}
func (r *nativeSidebarRegistration) matchLength(address string) int {
	length := -1
	for _, pattern := range r.input.Patterns {
		if nativeSidebarPatternMatches(pattern, address) && len(pattern) > length {
			length = len(pattern)
		}
	}
	if length < 0 {
		return -1
	}
	if r.input.CanOpen != nil {
		allowed := false
		if r.call(func() { allowed = r.input.CanOpen(address) }) != nil || !allowed {
			return -1
		}
	}
	return length
}
func (r *nativeSidebarRegistration) claims(address string) bool { return r.matchLength(address) >= 0 }
func (s *nativeSidebarRightService) candidates(address string) []*nativeSidebarRegistration {
	rows := []*nativeSidebarRegistration{}
	seen := map[string]bool{}
	for _, registration := range s.registrations() {
		if seen[registration.input.Kind] {
			continue
		}
		seen[registration.input.Kind] = true
		if registration.claims(address) {
			rows = append(rows, registration)
		}
	}
	rank := func(band string) int {
		switch band {
		case "extension":
			return 3
		case "builtin":
			return 2
		default:
			return 1
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		left, right := rows[i], rows[j]
		if rank(left.input.Priority) != rank(right.input.Priority) {
			return rank(left.input.Priority) > rank(right.input.Priority)
		}
		if left.matchLength(address) != right.matchLength(address) {
			return left.matchLength(address) > right.matchLength(address)
		}
		return left.sequence < right.sequence
	})
	return rows
}
func (s *nativeSidebarRightService) claim(address string) map[string]any {
	if candidates := s.candidates(address); len(candidates) > 0 {
		registration := candidates[0]
		return map[string]any{"kind": registration.input.Kind, "contentId": address, "title": registration.title(address)}
	}
	return nil
}
func (f *nativeSidebarRegistryFace) BindNativeService(binding *nativeplugin.ServiceBinding) any {
	s := f.service
	return map[string]any{
		"register": func(input nativeSidebarTabInput) (func(), error) { return s.register(binding, input) },
		"get": func(kind string) any {
			if record := s.registered(kind); record != nil {
				return record.input
			}
			return nil
		},
		"entries": func() []nativeSidebarTabInput {
			rows := []nativeSidebarTabInput{}
			seen := map[string]bool{}
			for _, r := range s.registrations() {
				if !seen[r.input.Kind] {
					seen[r.input.Kind] = true
					rows = append(rows, r.input)
				}
			}
			return rows
		},
		"guide": s.guideEntries,
		"candidates": func(address string) []nativeSidebarTabInput {
			rows := []nativeSidebarTabInput{}
			for _, r := range s.candidates(address) {
				rows = append(rows, r.input)
			}
			return rows
		},
		"claim": func(address string, kind *string) (map[string]any, error) {
			if kind != nil {
				r := s.registered(*kind)
				if r == nil {
					return nil, fmt.Errorf("sidebarRight: unknown tab kind %q", *kind)
				}
				if r.input.CanOpen != nil {
					allowed := false
					if err := r.call(func() { allowed = r.input.CanOpen(address) }); err != nil {
						return nil, err
					}
					if !allowed {
						return nil, errors.New("sidebarRight: tab type declined address")
					}
				}
				return map[string]any{"kind": *kind, "contentId": address, "title": r.title(address)}, nil
			}
			if claim := s.claim(address); claim != nil {
				return claim, nil
			}
			return nil, fmt.Errorf("sidebarRight: no registered tab type claims %q", address)
		},
		"subscribe": func(listener func()) func() { return binding.Observe(s.subscribe, listener) },
	}
}
func (s *nativeSidebarRightService) guideEntries() []map[string]any {
	entries := []map[string]any{}
	seen := map[string]bool{}
	for _, r := range s.registrations() {
		if seen[r.input.Kind] {
			continue
		}
		seen[r.input.Kind] = true
		for _, guide := range r.input.Guide {
			r, guide := r, guide
			title := func() string {
				result := guide.ID
				_ = r.call(func() {
					if guide.Title != nil {
						result = guide.Title()
					}
				})
				return result
			}
			description := func() string {
				result := ""
				_ = r.call(func() {
					if guide.Description != nil {
						result = guide.Description()
					}
				})
				return result
			}
			entries = append(entries, map[string]any{"kind": r.input.Kind, "id": guide.ID, "order": guide.Order, "providerId": r.input.ID, "title": title, "description": description, "icon": guide.Icon, "commandId": guide.CommandID})
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i]["order"].(float64) < entries[j]["order"].(float64) })
	return entries
}
func (f *nativeSidebarControllerFace) BindNativeService(binding *nativeplugin.ServiceBinding) any {
	s := f.service
	a := s.desktop
	occurrences := map[nativeSidebarOccurrence]*goja.Object{}
	observable := func(get func() any) map[string]any {
		return map[string]any{"getSnapshot": get, "get": get, "subscribe": func(listener func()) func() { return binding.Observe(s.subscribe, listener) }}
	}
	return map[string]any{
		"mounted": observable(func() any {
			if a.sessionID == "" || a.nativeMainPanelKey != "" {
				return nil
			}
			return a.sessionID
		}),
		"tabDomain": s.bindTabDomain(binding),
		"openTabs":  observable(func() any { return s.openTabInventory() }),
		"openTab":   func(kind string, options map[string]any) error { return s.openPage(kind, options) },
		"openTabIn": func(sessionID, kind string, options map[string]any) error {
			if state := s.sessionState(sessionID); state != nil {
				return s.openPageIn(state, kind, options)
			}
			return nil
		},
		"openResourceIn": func(sessionID, address string, options map[string]any) error {
			if state := s.sessionState(sessionID); state != nil {
				if !strings.HasPrefix(address, "dsh-resource://") {
					return errors.New("sidebarRight: expected dsh-resource:// address")
				}
				return s.openIn(state, address, options)
			}
			return nil
		},
		"closeIn": func(sessionID, id string) error {
			if state := s.sessionState(sessionID); state != nil {
				return s.closeIn(state, id)
			}
			return nil
		},
		"focusedTarget":   func(element map[string]any) any { return s.bindTarget(binding, s.focusedTarget(element), occurrences) },
		"commandTarget":   func(element map[string]any) any { return s.bindTarget(binding, s.commandTarget(element), occurrences) },
		"isTargetCurrent": func(target map[string]any) bool { _, _, ok := s.currentTarget(target); return ok },
		"canCloseTarget": func(target map[string]any) bool {
			_, _, ok := s.currentTarget(target)
			return ok && target["tabId"] != nil
		},
		"closeTarget":       s.closeTarget,
		"openTabFromTarget": s.openTabFromTarget,
		"splitBlock": func(target map[string]any) any {
			if reason := s.splitBlock(target); reason != nil {
				return reason
			}
			return goja.Undefined()
		},
		"toggleFullscreen": s.toggleFullscreen,
		"menuTabs":         s.menuTabs,
		"flashOf": func(session string) map[string]any {
			key := a.project.Path + "\x00" + session
			return observable(func() any {
				if snapshot := s.registryOwner().flashes[key]; snapshot != nil {
					return snapshot
				}
				return goja.Undefined()
			})
		},
		"_undo": func() error { return s.historyStep(-1) },
		"_redo": func() error { return s.historyStep(1) },
		"openResource": func(address string, options map[string]any) error {
			if !strings.HasPrefix(address, "dsh-resource://") {
				return errors.New("sidebarRight: expected dsh-resource:// address")
			}
			return s.open(address, options)
		},
		"openContent": func(kind string, content any, options map[string]any) error {
			if options == nil {
				options = map[string]any{}
			}
			key, _ := options["key"].(string)
			if key == "" {
				shared := s.registryOwner()
				shared.sequence++
				key = fmt.Sprint(shared.sequence)
			}
			options["params"] = content
			options["kind"] = kind
			return s.open("dsh-resource://content/"+url.PathEscape(kind)+"/"+url.PathEscape(key), options)
		},
		"close": s.close,
		"hide": func(id string) error {
			state := a.rightbarPanelOwner()
			if state.record(id) == nil {
				return nil
			}
			if pane, err := dockkit.FindTabPane(a.rightbarDockSurface(state).Layout(), dockkit.TabID(id)); err == nil && pane.Host == dockkit.HostFloat {
				return s.close(id)
			}
			a.nativeSidebarRightSetExpanded(false)
			a.rightbarDockCommit(state)
			s.changed()
			return nil
		},
		"active":     func() any { return s.tabRecord(a.rightbarPanelOwner().active()) },
		"isExpanded": a.nativeRightbarOwnerExpanded,
		"toggleExpanded": func() {
			a.nativeSidebarRightSetExpanded(!a.nativeRightbarOwnerExpanded())
			a.rightbarDockCommit(a.rightbarPanelOwner())
		},
		"focus": func(id string) {
			state := a.rightbarPanelOwner()
			if state.selectTab(id) {
				if pane, err := dockkit.FindTabPane(state.dock.Layout(), dockkit.TabID(id)); err == nil && pane.Host == dockkit.HostDock {
					a.nativeSidebarRightSetExpandedIn(state, true)
				}
				a.rightbarDockCommit(state)
				s.changed()
			}
		},
		"split": func(id string) any {
			if id == "" {
				id = s.activePaneID()
			}
			state := a.rightbarPanelOwner()
			surface := a.rightbarDockSurface(state)
			requested, err := dockkit.GetPane(surface.Layout(), dockkit.NodeID(id))
			if err != nil || s.splitBlock(s.target(state, requested, string(requested.ActiveTabID))) != nil {
				return nil
			}
			pane, err := surface.SplitPane(dockkit.PaneID(id), dockkit.AxisRow, dockkit.DirectionAfter)
			if err != nil {
				return nil
			}
			_, _ = surface.FocusPane(pane)
			state.projectDockSelection()
			a.openRightbarRecord("guide", "", false)
			a.rightbarDockCommit(state)
			s.changed()
			return string(pane)
		},
		"float": func(id string, rect *dockkit.FloatRect) {
			state := a.rightbarPanelOwner()
			if _, err := a.rightbarDockSurface(state).FloatTab(dockkit.TabID(id), rect); err == nil {
				a.rightbarDockCommit(state)
				s.changed()
			}
		},
		"dock": func(id string) {
			state := a.rightbarPanelOwner()
			if a.rightbarDockSurface(state).DockPane(dockkit.PaneID(id), nil) == nil {
				a.nativeSidebarRightSetExpandedIn(state, true)
				a.rightbarDockCommit(state)
				s.changed()
			}
		},
		"tabsIn": func(sessionID string) []map[string]any {
			tabs := []map[string]any{}
			for _, state := range a.rightbar.sessions {
				if state.session == sessionID && state.project == a.project.Path {
					for _, tab := range state.tabs {
						tabs = append(tabs, s.tabRecord(tab))
					}
				}
			}
			return tabs
		},
		"registerCloseHandler": func(kind string, handler func(string, map[string]any)) (func(), error) {
			if s.closeHandlers[kind] != nil {
				return nil, fmt.Errorf("sidebarRight: close handler already registered for %s", kind)
			}
			s.closeHandlers[kind] = func(session string, tab map[string]any) error {
				return nativeSidebarBindingCall(binding, func() { handler(session, tab) })
			}
			var once sync.Once
			dispose := func() { once.Do(func() { delete(s.closeHandlers, kind) }) }
			binding.OnDispose(dispose)
			return dispose, nil
		},
	}
}
func nativeSidebarContentID(tab *rightbarTabRecord) string {
	if tab.navigationAddress != "" {
		return tab.navigationAddress
	}
	return rightbarDockRecordContentID(tab)
}
func (s *nativeSidebarRightService) tabRecord(tab *rightbarTabRecord) map[string]any {
	if tab == nil {
		return nil
	}
	return map[string]any{"id": tab.id, "kind": strings.TrimPrefix(tab.kind, nativePluginRightbarKind+":"), "contentId": nativeSidebarContentID(tab), "title": tab.title}
}
func (s *nativeSidebarRightService) sessionState(sessionID string) *rightbarPanelState {
	if window := s.desktop.detachedRightbar; window != nil && window.owner.session == sessionID && window.owner.project == s.desktop.project.Path {
		return window.owner
	}
	return s.desktop.rightbar.sessions[s.desktop.project.Path+"\x00"+sessionID]
}
func (s *nativeSidebarRightService) openPage(kind string, options map[string]any) error {
	if s.desktop.nativeMainPanelKey != "" {
		return errors.New("sidebarRight: no Session is mounted")
	}
	return s.openPageIn(s.desktop.rightbarPanelOwner(), kind, options)
}
func (s *nativeSidebarRightService) openPageIn(state *rightbarPanelState, kind string, options map[string]any) error {
	record := s.registered(kind)
	if record == nil {
		return fmt.Errorf("sidebarRight: unknown tab kind %q", kind)
	}
	if options == nil {
		options = map[string]any{}
	}
	options = nativeSidebarCopyOptions(options)
	options["kind"] = kind
	address := "sidebar://" + url.PathEscape(kind)
	if record.input.Multiple {
		address += "/" + rand.Text()
	}
	return s.openIn(state, address, options)
}
func (a *desktop) nativeSidebarRightSetExpanded(expanded bool) {
	a.nativeSidebarRightSetExpandedIn(a.rightbarPanelOwner(), expanded)
}
func (a *desktop) nativeSidebarRightSetExpandedIn(state *rightbarPanelState, expanded bool) {
	a.syncNativeWorkspace()
	if a.nativeWorkspace.sessions == nil {
		a.nativeWorkspace.sessions = map[string]*nativeWorkspaceSession{}
	}
	pane := a.nativeWorkspace.sessions[state.session]
	if pane == nil {
		pane = &nativeWorkspaceSession{id: state.session}
		a.nativeWorkspace.sessions[state.session] = pane
	}
	pane.open = expanded
	a.rightbarDockSurface(state).SetExpanded(expanded)
	a.rightbarDockCommit(state)
}
func (s *nativeSidebarRightService) activePaneID() string {
	return s.activePaneIDIn(s.desktop.rightbarPanelOwner())
}
func (s *nativeSidebarRightService) activePaneIDIn(state *rightbarPanelState) string {
	pane, err := s.desktop.rightbarDockSurface(state).ActiveDockPaneID()
	if err != nil {
		return ""
	}
	return string(pane)
}
func (s *nativeSidebarRightService) paneTabIDs(id string) []string {
	state := s.desktop.rightbarPanelOwner()
	pane, err := dockkit.GetPane(s.desktop.rightbarDockSurface(state).Layout(), dockkit.NodeID(id))
	if err != nil {
		return []string{}
	}
	ids := make([]string, len(pane.Tabs))
	for i, id := range pane.Tabs {
		ids[i] = string(id)
	}
	return ids
}
func (s *nativeSidebarRightService) tabPaneID(id string) string {
	return s.tabPaneIDIn(s.desktop.rightbarPanelOwner(), id)
}
func (s *nativeSidebarRightService) tabPaneIDIn(state *rightbarPanelState, id string) string {
	pane, err := dockkit.FindTabPane(s.desktop.rightbarDockSurface(state).Layout(), dockkit.TabID(id))
	if err != nil {
		return ""
	}
	return string(pane.ID)
}
func (s *nativeSidebarRightService) paneInfo() map[string]any {
	state := s.desktop.rightbarPanelOwner()
	tabs := []map[string]any{}
	for _, r := range state.tabs {
		tabs = append(tabs, map[string]any{"id": r.id, "kind": strings.TrimPrefix(r.kind, nativePluginRightbarKind+":"), "contentId": r.resource, "title": r.title, "paneId": s.tabPaneID(r.id)})
	}
	return map[string]any{"tabs": tabs, "selectedId": state.activeID}
}
func (s *nativeSidebarRightService) layoutInfo() map[string]any {
	state := s.desktop.rightbarPanelOwner()
	surface := s.desktop.rightbarDockSurface(state)
	panes := []map[string]any{}
	for _, id := range dockkit.DockPaneIDs(surface.Layout()) {
		panes = append(panes, map[string]any{"paneId": string(id), "tabIds": s.paneTabIDs(string(id))})
	}
	return map[string]any{"expanded": surface.Expanded(), "dockMode": surface.Layout().Mode.String(), "activePaneId": s.activePaneID(), "panes": panes}
}
func (s *nativeSidebarRightService) open(address string, options map[string]any) error {
	if s.desktop.nativeMainPanelKey != "" {
		return errors.New("sidebarRight: no Session is mounted")
	}
	return s.openIn(s.desktop.rightbarPanelOwner(), address, options)
}
func (s *nativeSidebarRightService) openIn(state *rightbarPanelState, address string, options map[string]any) error {
	a := s.desktop
	if state == nil || state.session == "" || state.project != a.project.Path {
		return errors.New("sidebarRight: no Session is mounted")
	}
	if options == nil {
		options = map[string]any{}
	}
	var registration *nativeSidebarRegistration
	if kind, _ := options["kind"].(string); kind != "" {
		registration = s.registered(kind)
		if registration == nil {
			return fmt.Errorf("sidebarRight: unknown tab kind %q", kind)
		}
		if registration.input.CanOpen != nil {
			allowed := false
			if err := registration.call(func() { allowed = registration.input.CanOpen(address) }); err != nil {
				return err
			}
			if !allowed {
				return errors.New("sidebarRight: tab type declined address")
			}
		}
	} else {
		claim := s.claim(address)
		if claim == nil {
			return fmt.Errorf("sidebarRight: no tab claims %q", address)
		}
		registration = s.registered(claim["kind"].(string))
	}
	a.syncNativeRightbarTab()
	surface := a.rightbarDockSurface(state)
	kind := nativeSidebarKind(registration.input.Kind)
	if registration.native != nil {
		kind = registration.input.Kind
	}
	reveal := true
	if value, ok := options["revealIfOpened"].(bool); ok {
		reveal = value
	}
	paneID, _ := options["paneId"].(string)
	if paneID == "" {
		paneID = s.activePaneIDIn(state)
	}
	page := strings.HasPrefix(address, "sidebar://")
	if destination, _ := options["destination"].(string); destination != "" {
		if destination == "floating" {
			destination = "float"
		}
		if destination != "float" && destination != "sidebar" {
			return fmt.Errorf("sidebarRight: unknown destination %q", destination)
		}
		var candidate *rightbarTabRecord
		for _, record := range state.tabs {
			if record.kind != kind || nativeSidebarContentID(record) != address {
				continue
			}
			pane, err := dockkit.FindTabPane(surface.Layout(), dockkit.TabID(record.id))
			if err != nil {
				continue
			}
			candidate = record
			if destination == "float" && pane.Host == dockkit.HostFloat || destination == "sidebar" && pane.Host == dockkit.HostDock {
				break
			}
		}
		if candidate != nil {
			pane, _ := dockkit.FindTabPane(surface.Layout(), dockkit.TabID(candidate.id))
			if destination == "float" && pane.Host == dockkit.HostFloat || destination == "sidebar" && pane.Host == dockkit.HostDock {
				s.flashShowing(state, candidate)
			}
			if destination == "float" && pane.Host != dockkit.HostFloat {
				if _, err := surface.FloatTab(dockkit.TabID(candidate.id), nil); err != nil {
					return err
				}
			} else if destination == "sidebar" && pane.Host == dockkit.HostFloat {
				if err := surface.DockPane(pane.ID, nil); err != nil {
					return err
				}
			}
			_ = surface.FocusTab(dockkit.TabID(candidate.id))
			candidate.navigationParams = options["params"]
			candidate.navigationRevision++
			if destination == "sidebar" {
				a.nativeSidebarRightSetExpandedIn(state, true)
			}
			a.rightbarDockCommit(state)
			return nil
		}
		options = map[string]any{"destination": destination, "params": options["params"]}
		paneID = s.activePaneIDIn(state)
	}
	var replacing *rightbarTabRecord
	replaceID, _ := options["replaceTab"].(string)
	if replace, _ := options["replaceTab"].(bool); replace {
		replaceID, _ = options["sourceTabId"].(string)
	}
	if replaceID != "" {
		replacing = state.record(replaceID)
		if replacing != nil {
			paneID = s.tabPaneIDIn(state, replaceID)
		}
	}
	for _, record := range state.tabs {
		deduplicate := !page && reveal || page && !registration.input.Multiple && s.tabPaneIDIn(state, record.id) == paneID
		if destination, _ := options["destination"].(string); destination != "" {
			pane, err := dockkit.FindTabPane(surface.Layout(), dockkit.TabID(record.id))
			deduplicate = deduplicate && err == nil && ((destination == "float" && pane.Host == dockkit.HostFloat) || (destination == "sidebar" && pane.Host == dockkit.HostDock))
		}
		if record.kind == kind && nativeSidebarContentID(record) == address && deduplicate {
			s.flashShowing(state, record)
			if err := surface.FocusTab(dockkit.TabID(record.id)); err != nil {
				return err
			}
			record.navigationParams = options["params"]
			record.navigationRevision++
			if pane, err := dockkit.FindTabPane(surface.Layout(), dockkit.TabID(record.id)); err == nil && pane.Host == dockkit.HostDock {
				a.nativeSidebarRightSetExpandedIn(state, true)
			}
			a.rightbarDockCommit(state)
			s.changed()
			return nil
		}
	}
	if prefer, _ := options["preferNewPane"].(bool); prefer && replacing == nil && state.session == a.sessionID {
		if pane, err := dockkit.GetPane(surface.Layout(), dockkit.NodeID(paneID)); err == nil && pane.Host == dockkit.HostDock && len(pane.Tabs) > 0 {
			if id, err := surface.SplitPane(dockkit.PaneID(paneID), dockkit.AxisRow, dockkit.DirectionAfter); err == nil {
				paneID = string(id)
			}
		}
	}
	target, err := dockkit.GetPane(surface.Layout(), dockkit.NodeID(paneID))
	if err != nil {
		return err
	}
	index := len(target.Tabs)
	if replacing != nil {
		for i, id := range target.Tabs {
			if string(id) == replacing.id {
				index = i
				break
			}
		}
	}
	resource := address
	if registration.native != nil {
		resource = ""
		if !page && registration.input.Kind == "text" {
			var ok bool
			resource, ok = sidebarfiles.RelativeFileOf(address, state.session, state.project)
			if !ok {
				return errors.New("sidebarRight: file does not belong to this Session workspace")
			}
		}
	}
	tab := &rightbarTabRecord{id: state.minter.Next("tab"), kind: kind, resource: resource, navigationAddress: address, title: registration.title(address), navigationParams: options["params"], navigationRevision: 1, lifetime: nativeplugin.NewLifetimeSignal(), document: documentPreviewState{wrap: true}}
	if target.Host == dockkit.HostFloat && replacing != nil {
		if err := a.replaceFloatingRightbarTab(state, target, replacing, tab); err != nil {
			return err
		}
		surface = state.dock
		replacing = nil
	} else {
		if err := surface.OpenTab(target.ID, dockkit.TabRecord{ID: dockkit.TabID(tab.id), Kind: kind, ContentID: address, Title: tab.title}, index); err != nil {
			return err
		}
		state.tabs = append(state.tabs, tab)
	}
	if replacing != nil {
		if err := s.closeIn(state, replacing.id); err != nil {
			a.removeRightbarRecord(state, tab.id)
			return err
		}
	}
	state.selectTab(tab.id)
	if destination, _ := options["destination"].(string); destination == "floating" || destination == "float" {
		if _, err := surface.FloatTab(dockkit.TabID(tab.id), nil); err != nil {
			return err
		}
	} else if target.Host == dockkit.HostDock {
		a.nativeSidebarRightSetExpandedIn(state, true)
	}
	a.rightbarDockCommit(state)
	s.changed()
	return nil
}
func (s *nativeSidebarRightService) close(id string) error {
	return s.closeIn(s.desktop.rightbarPanelOwner(), id)
}
func (s *nativeSidebarRightService) closeIn(state *rightbarPanelState, id string) error {
	a := s.desktop
	tab := state.record(id)
	if tab == nil {
		return nil
	}
	if !rightbarDockCanClose(state, id) {
		return nil
	}
	if !a.removeRightbarRecord(state, id) {
		return errors.New("sidebarRight: tab close was refused")
	}
	a.commitRightbarTabClose(state)
	return nil
}

// Definitions and keyed renderers are independent registrations; their join is
// refreshed on every host frame and when a registry changes.
func (a *desktop) syncNativeRightbarTab() {
	service := a.nativePlugins.Rightbar
	if service == nil {
		return
	}
	current := map[string]*nativeSidebarRegistration{}
	for _, record := range service.registrations() {
		if record.native != nil {
			continue
		}
		if current[record.input.Kind] == nil {
			current[record.input.Kind] = record
		}
	}
	for kind, dispose := range service.mounted {
		if current[kind] != service.mountedRecords[kind] {
			dispose()
			delete(service.mounted, kind)
			delete(service.mountedRecords, kind)
			if current[kind] == nil {
				a.removeNativeRightbarRecords(nativeSidebarKind(kind))
			}
		}
	}
	for kind, record := range current {
		if service.mounted[kind] != nil {
			continue
		}
		kind, record := kind, record
		dispose, err := registerRightbarTab(rightbarTabDefinition{Kind: nativeSidebarKind(kind), ID: record.input.ID, Multiple: record.input.Multiple, Title: kind, Order: 40, Priority: "extension",
			RetainText: func(a *desktop, c *ui.Context) string { return record.title(a.rightbarCurrentTab().resource) },
			TitleBody: func(a *desktop, c *ui.Context, tab *rightbarTabRecord) bool {
				return a.nativeRightbarSlot(c, "sidebar.right.pane.tab.title", record.input.ID, tab)
			},
			Body: func(a *desktop, c *ui.Context) {
				tab := a.rightbarCurrentTab()
				if tab == nil {
					return
				}
				if !a.nativeRightbarSlot(c, "sidebar.right.pane.tab", record.input.ID, tab) {
					a.rightbarNote(c, officialText(c, "没有插件面板。"))
				}
			},
		})
		if err == nil {
			service.mounted[kind] = dispose
			service.mountedRecords[kind] = record
		}
	}
}
func (a *desktop) removeNativeRightbarRecords(kind string) {
	for _, state := range a.rightbar.sessions {
		if state == nil {
			continue
		}
		kept := state.tabs[:0]
		for _, record := range state.tabs {
			if record.kind == kind {
				if service := a.nativePlugins.Rightbar; service != nil {
					delete(service.commands, nativeSidebarOccurrence{state, record})
				}
				record.browser.dispose()
				record.document.revision++
				if record.lifetime != nil {
					record.lifetime.Abort("plugin unloaded")
				}
				if state.dock != nil {
					_ = state.dock.CloseTab(dockkit.TabID(record.id))
				}
				continue
			}
			kept = append(kept, record)
		}
		state.tabs = kept
		if state.dock != nil {
			state.dock.Settle()
		}
		a.rightbarDockCommit(state)
	}
}
func (a *desktop) nativeRightbarSlot(c *ui.Context, name, kind string, tab *rightbarTabRecord) bool {
	for _, contribution := range nativeplugin.Contributions("sidebar") {
		if contribution.Name == name && contribution.Key == kind {
			contribution.RenderAt(c, a.nativeRightbarOwnerProps(tab), name+":"+tab.id)
			return true
		}
	}
	return false
}
func (a *desktop) nativeRightbarOwnerProps(tab *rightbarTabRecord) map[string]any {
	service := a.nativeSidebarRightService()
	state := a.rightbarPanelOwner()
	surface := a.rightbarDockSurface(state)
	pane, _ := dockkit.FindTabPane(surface.Layout(), dockkit.TabID(tab.id))
	visible, _ := surface.TabVisible(dockkit.TabID(tab.id))
	if tab.pluginActions == nil {
		tab.pluginActions = &nativeSidebarTabActionsFace{service: service, owner: state, tab: tab}
	}
	actions := tab.pluginActions
	if tab.lifetime == nil {
		tab.lifetime = nativeplugin.NewLifetimeSignal()
	}
	info := map[string]any{"sidebar": map[string]any{"expanded": surface.Expanded(), "fullscreen": surface.Layout().Mode == dockkit.ModeFullscreen}, "panel": map[string]any{"id": string(pane.ID), "isFloating": pane.Host == dockkit.HostFloat}, "tab": map[string]any{"id": tab.id, "kind": strings.TrimPrefix(tab.kind, nativePluginRightbarKind+":"), "contentId": nativeSidebarContentID(tab), "title": tab.title, "visible": visible, "navigation": map[string]any{"address": nativeSidebarContentID(tab), "params": tab.navigationParams, "revision": tab.navigationRevision}, "actions": actions, "signal": tab.lifetime}}
	return map[string]any{"__hooks": map[string]any{"tabInfo": info}}
}

func (s *nativeSidebarRightService) openTabInventory() []map[string]any {
	keys := make([]string, 0, len(s.desktop.rightbar.sessions))
	for key := range s.desktop.rightbar.sessions {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	next := []map[string]any{}
	for _, key := range keys {
		state := s.desktop.rightbar.sessions[key]
		if state == nil || state.project != s.desktop.project.Path {
			continue
		}
		for _, tab := range state.tabs {
			next = append(next, map[string]any{"sessionId": state.session, "tabId": tab.id, "kind": strings.TrimPrefix(tab.kind, nativePluginRightbarKind+":"), "contentId": nativeSidebarContentID(tab)})
		}
	}
	encoded, _ := json.Marshal(next)
	if string(encoded) != s.inventoryJSON {
		s.inventoryJSON = string(encoded)
		s.inventorySnapshot = next
	}
	return s.inventorySnapshot
}
