package app

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/nativeplugin"
)

// nativeUiSessionService reads the existing catalog, interactions and sidebar
// reading owner. It does not keep a second Session or reading-state table.
type nativeUiSessionService struct {
	desktop *desktop
	service *nativeplugin.UiSessionService
	mu      sync.RWMutex
	view    nativeplugin.UiSessionSnapshot
	marks   map[string]nativeUiSessionMarkSpec
}
type nativeUiSessionMarkSpec struct {
	path          string
	reading       *sidebarReading
	client        *dsh.Client
	completedTurn int
}
type nativeUiSessionMark struct {
	id      string
	path    string
	reading *sidebarReading
	client  *dsh.Client
	items   map[string]sidebarReadRecord
}

func (a *desktop) nativeUiSessionFace() *nativeUiSessionService {
	if a.nativeUiSession == nil {
		service := &nativeUiSessionService{desktop: a}
		service.service = nativeplugin.NewUiSessionService(nativeplugin.UiSessionOptions{Snapshot: service.snapshot, PrepareMark: service.prepareMark, ApplyMark: service.applyMark, Access: service.access})
		a.nativeUiSession = service
		service.refresh()
	}
	return a.nativeUiSession
}
func (a *desktop) refreshNativeUiSession() {
	if a.nativeUiSession != nil {
		a.nativeUiSession.refresh()
		a.nativeUiSession.service.Notify()
	}
}
func (s *nativeUiSessionService) BindNativeService(binding *nativeplugin.ServiceBinding) any {
	return s.service.BindNativeService(binding)
}
func (s *nativeUiSessionService) StatusFace() nativeplugin.NativeServiceFace {
	return s.service.StatusFace()
}
func (s *nativeUiSessionService) UiSessionSeat(binding *nativeplugin.ServiceBinding, id string, root bool) (map[string]any, error) {
	return s.service.UiSessionSeat(binding, id, root)
}
func (s *nativeUiSessionService) snapshot() nativeplugin.UiSessionSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.view
}

// refresh publishes immutable UI-owned facts to background loader/VM readers.
func (s *nativeUiSessionService) refresh() {
	a := s.desktop
	value := nativeplugin.UiSessionSnapshot{Pending: map[string]map[string]any{}, Status: map[string]map[string]any{}}
	for _, row := range a.sessionsCatalog().List() {
		id, _ := row["id"].(string)
		if id == "" {
			id, _ = row["sessionId"].(string)
		}
		if id == "" {
			continue
		}
		running := row["running"]
		if state, known := a.running[id]; known {
			running = state
		}
		unread, failed := a.sidebarSessionReading(id)
		value.Status[id] = map[string]any{"running": running, "completionUnread": unread, "completionFailed": failed}
	}
	for id := range a.pending {
		pending, kind := a.sessionPendingIndicator(id)
		if pending == nil {
			continue
		}
		value.Pending[id] = map[string]any{"key": kind + ":" + pending.ID, "kind": kind, "sessionId": id, "requestId": pending.ID, "label": pending.Label, "text": pending.Text}
	}
	marks := map[string]nativeUiSessionMarkSpec{}
	for path, reading := range a.nativeWorkspace.sidebar.reading {
		if reading == nil || !reading.ready || reading.client == nil {
			continue
		}
		if reading.client == a.client {
			value.ReadingReady = true
		}
		for id, record := range reading.items {
			marks[id] = nativeUiSessionMarkSpec{path: path, reading: reading, client: reading.client, completedTurn: record.CompletedTurn}
		}
		for _, session := range a.sidebarProjectSessions(path) {
			if session.ID == "" {
				continue
			}
			if _, known := marks[session.ID]; !known {
				marks[session.ID] = nativeUiSessionMarkSpec{path: path, reading: reading, client: reading.client}
			}
		}
	}
	s.mu.Lock()
	s.view = value
	s.marks = marks
	s.mu.Unlock()
}
func (s *nativeUiSessionService) access(id, action string) bool {
	if id == "" || action == "" {
		return false
	}
	s.mu.RLock()
	_, known := s.view.Status[id]
	s.mu.RUnlock()
	return known
}
func (s *nativeUiSessionService) prepareMark(id string, unread bool) (func(context.Context) (any, error), error) {
	s.mu.RLock()
	spec, known := s.marks[id]
	s.mu.RUnlock()
	if known {
		path, reading, client := spec.path, spec.reading, spec.client
		action := sidebarReadAction{Type: "unread"}
		if !unread {
			turn := spec.completedTurn
			action = sidebarReadAction{Type: "read", ThroughTurn: &turn}
		}
		return func(ctx context.Context) (any, error) {
			if _, err := client.Call(ctx, "sessionStatus", "mark", id, action); err != nil {
				return nil, err
			}
			raw, err := client.Call(ctx, "sessionStatus", "snapshot")
			if err != nil {
				return nil, err
			}
			items, err := decodeSidebarReading(raw)
			if err != nil {
				return nil, err
			}
			return nativeUiSessionMark{id: id, path: path, reading: reading, client: client, items: items}, nil
		}, nil
	}
	if id == "" {
		return nil, errors.New("Session identity is required")
	}
	return nil, fmt.Errorf("reading state for Session %q is unavailable; reload the Session before marking it", id)
}
func (s *nativeUiSessionService) applyMark(value any) {
	result, ok := value.(nativeUiSessionMark)
	if !ok {
		return
	}
	current := s.desktop.nativeWorkspace.sidebar.reading[result.path]
	if current != result.reading || current.client != result.client {
		return
	}
	if result.id == current.selected {
		current.entered = ""
	}
	current.items = result.items
	current.ready = true
	current.err = nil
	s.desktop.refreshNativeUiSession()
}
