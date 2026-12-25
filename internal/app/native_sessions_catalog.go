package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"dsh-mygo/internal/core/sessionlayer"
	"dsh-mygo/internal/core/sessionstate"
	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/nativeplugin"
)

// Each scope owns an SDK follower; the foreground UI owns a different one.
type nativeSessionConnection interface {
	CurrentSnapshot() json.RawMessage
	Events() <-chan dsh.Event
	SetConnected(context.Context, bool) error
	Page(context.Context, dsh.SessionPageRequest) (dsh.SessionHistoryPage, error)
	Close() error
}
type nativeSessionsBackend interface {
	Connect(context.Context, string) (nativeSessionConnection, error)
	Call(context.Context, string, string, []any) (any, error)
	Search(context.Context, string) (dsh.SessionSearchResult, error)
	Create(context.Context, string, string) (string, error)
	Fork(context.Context, string, int64) (string, error)
}
type nativeSessionsSDK struct{ client *dsh.Client }

func (b nativeSessionsSDK) Connect(ctx context.Context, id string) (nativeSessionConnection, error) {
	return b.client.RetainSession(ctx, id)
}
func (b nativeSessionsSDK) Call(ctx context.Context, id, method string, args []any) (any, error) {
	return b.client.SessionCall(ctx, id, method, args)
}
func (b nativeSessionsSDK) Search(ctx context.Context, query string) (dsh.SessionSearchResult, error) {
	return b.client.SearchSessions(ctx, query)
}
func (b nativeSessionsSDK) Create(ctx context.Context, cwd, preset string) (string, error) {
	session, err := b.client.CreateDetached(ctx, cwd, "", preset)
	return session.ID, err
}
func (b nativeSessionsSDK) Fork(ctx context.Context, id string, seq int64) (string, error) {
	if seq > 0 {
		return b.client.ForkSession(ctx, id, seq)
	}
	return b.client.ForkSession(ctx, id)
}

type nativeSessionCatalog struct {
	registry            *sessionlayer.Registry
	mu                  sync.Mutex
	ctx                 context.Context
	backend             nativeSessionsBackend
	backendClient       *dsh.Client
	backendGeneration   uint64
	cwd                 string
	active              string
	rows                []map[string]any
	scopes              map[string]*nativeSessionScope
	changed             *sessionstate.Value
	retention           map[string]*sessionstate.Value
	nextScopeGeneration uint64
	scopeOpened         func(*nativeSessionScope)
	scopeClosed         func(*nativeSessionScope)
}

func newNativeSessionCatalog(ctx context.Context, backend nativeSessionsBackend, cwd string) *nativeSessionCatalog {
	if ctx == nil {
		ctx = context.Background()
	}
	backendClient := (*dsh.Client)(nil)
	if sdk, ok := backend.(nativeSessionsSDK); ok {
		backendClient = sdk.client
	}
	c := &nativeSessionCatalog{registry: sessionlayer.New(), ctx: ctx, backend: backend, backendClient: backendClient, backendGeneration: 1, cwd: cwd, scopes: map[string]*nativeSessionScope{}, changed: sessionstate.NewValue(nil), retention: map[string]*sessionstate.Value{}}
	c.registry.SetMaterializer(func(ctx context.Context, id string, opts sessionlayer.Options) (any, any, error) {
		c.mu.Lock()
		backend := c.backend
		generation := c.backendGeneration
		c.nextScopeGeneration++
		storeGeneration := c.nextScopeGeneration
		c.mu.Unlock()
		s := newNativeSessionScope(ctx, c, id, backend, generation)
		s.storeGeneration = storeGeneration
		c.registerMaterializedScope(s, generation)
		return s, map[string]any{"sessionId": id}, nil
	})
	return c
}

// registerMaterializedScope closes the gap between taking the backend snapshot
// and making a new scope visible to updateBackend. A concurrently replaced
// backend is applied before Retain can deliver the first reference.
func (c *nativeSessionCatalog) registerMaterializedScope(s *nativeSessionScope, generation uint64) {
	c.mu.Lock()
	backend, currentGeneration := c.backend, c.backendGeneration
	if s.ctx.Err() == nil {
		c.scopes[s.id] = s
	}
	c.mu.Unlock()
	if currentGeneration > generation {
		s.rebindBackend(backend, currentGeneration)
	}
}

// updateBackend is the catalog's generation boundary. It publishes the new
// owner before asking scopes to cancel old work; it never waits for SDK I/O.
func (c *nativeSessionCatalog) updateBackend(client *dsh.Client, backend nativeSessionsBackend) {
	c.mu.Lock()
	if c.backendClient == client {
		c.mu.Unlock()
		return
	}
	c.backendClient = client
	c.backend = backend
	c.backendGeneration++
	generation := c.backendGeneration
	scopes := make([]*nativeSessionScope, 0, len(c.scopes))
	for _, scope := range c.scopes {
		scopes = append(scopes, scope)
	}
	c.mu.Unlock()
	for _, scope := range scopes {
		scope.rebindBackend(backend, generation)
	}
}

func (a *desktop) sessionsCatalog() *nativeSessionCatalog {
	if a.sessionCatalog == nil {
		var backend nativeSessionsBackend
		if a.client != nil {
			backend = nativeSessionsSDK{a.client}
		}
		a.sessionCatalog = newNativeSessionCatalog(a.appContext(), backend, a.project.Path)
		a.refreshNativeSessionCatalog()
	}
	a.installNativeSessionStoreScopes(a.sessionCatalog)
	return a.sessionCatalog
}
func (a *desktop) nativeSessionsCatalog() nativeplugin.SessionsCatalog { return a.sessionsCatalog() }

// Called on the UI thread; worker operations read only the catalog's owned copy.
func (a *desktop) refreshNativeSessionCatalog() {
	a.refreshNativeWorkspaces()
	defer a.refreshNativeUiSession()
	c := a.sessionCatalog
	if c == nil {
		return
	}
	rows := make([]map[string]any, 0, len(a.sessions))
	for _, session := range a.sessions {
		if session.ID == "" {
			continue
		}
		title := session.Title
		if title == "" {
			title = session.ID
		}
		rows = append(rows, map[string]any{"id": session.ID, "title": session.Title, "displayTitle": title, "cwd": session.CWD, "origin": session.Origin, "running": a.sessionRowRunning(session), "blank": session.Blank, "updatedAt": session.UpdatedAt})
	}
	client := a.client
	var backend nativeSessionsBackend
	if client != nil {
		backend = nativeSessionsSDK{client}
	}
	c.mu.Lock()
	c.cwd = a.project.Path
	c.active = a.sessionID
	c.rows = rows
	c.mu.Unlock()
	c.updateBackend(client, backend)
	c.notifyCatalog()
}
func (c *nativeSessionCatalog) notifyCatalog() { c.changed.Set(nil) }
func (c *nativeSessionCatalog) backendState() (nativeSessionsBackend, string, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.backend, c.cwd, c.active
}
func (c *nativeSessionCatalog) List() []map[string]any {
	c.mu.Lock()
	rows := make([]map[string]any, len(c.rows))
	scopes := make(map[string]*nativeSessionScope, len(c.scopes))
	for i, row := range c.rows {
		rows[i] = sessionstate.CloneValue(row).(map[string]any)
	}
	for id, scope := range c.scopes {
		scopes[id] = scope
	}
	c.mu.Unlock()
	for _, row := range rows {
		id, _ := row["id"].(string)
		row["retainedBy"] = c.RetainInfo(id)["retainedBy"]
		if scope := scopes[id]; scope != nil {
			snapshot := scope.Snapshot()
			row["running"] = snapshot["running"]
			row["blank"] = snapshot["blank"]
			if title, ok := scope.projections.Source("title").Snapshot().(string); ok {
				row["title"] = title
				row["displayTitle"] = title
			}
		}
	}
	return rows
}
func (c *nativeSessionCatalog) ListSnapshot() map[string]any {
	rows := c.List()
	ids := []any{}
	byID := map[string]any{}
	projections := map[string]any{}
	for _, row := range rows {
		id, _ := row["id"].(string)
		ids = append(ids, id)
		byID[id] = row
		c.mu.Lock()
		scope := c.scopes[id]
		c.mu.Unlock()
		if scope != nil {
			projections[id] = map[string]any{"values": scope.projections.Values(), "state": "ready", "error": nil}
		}
	}
	return map[string]any{"ids": ids, "byId": byID, "phase": "ready", "projectionsBySession": projections}
}
func (c *nativeSessionCatalog) Subscribe(f func()) func() {
	return c.changed.Subscribe(func(any) { f() })
}
func (c *nativeSessionCatalog) Snapshot(id string) (map[string]any, bool) {
	c.mu.Lock()
	scope := c.scopes[id]
	var row map[string]any
	for _, item := range c.rows {
		if item["id"] == id {
			row = item
			break
		}
	}
	c.mu.Unlock()
	if scope != nil {
		return scope.Snapshot(), true
	}
	if row == nil {
		return nil, false
	}
	snapshot := nativeColdSessionSnapshot(id)
	snapshot["running"] = row["running"]
	snapshot["blank"] = row["blank"]
	return snapshot, true
}
func (c *nativeSessionCatalog) Open(id string) error {
	lease, err := c.Retain(id, "sessions.open", true, nil)
	if err != nil {
		return err
	}
	defer lease.Release()
	select {
	case <-lease.Ready():
		return lease.(nativeplugin.SessionLeaseReadiness).Err()
	case <-c.ctx.Done():
		return c.ctx.Err()
	}
}
func (c *nativeSessionCatalog) Retain(id, source string, connection bool, facets []string) (nativeplugin.SessionLease, error) {
	if strings.TrimSpace(id) == "" {
		return nil, errors.New("sessions.retain: empty session id")
	}
	if err := c.ctx.Err(); err != nil {
		return nil, err
	}
	facetSet := map[string]bool{}
	for _, facet := range facets {
		if facet != "conversation" {
			return nil, errors.New("sessions.retain: unknown facet " + facet)
		}
		facetSet[facet] = true
	}
	ref := c.registry.Retain(id, sessionlayer.Options{Source: source, Connection: connection, Facets: facetSet})
	lease := newNativeSessionLease(c, ref)
	c.notifyRetention(id)
	return lease, nil
}
func (c *nativeSessionCatalog) Create(cwd, preset string) (string, error) {
	backend, defaultCWD, _ := c.backendState()
	if backend == nil {
		return "", errors.New("sessions.create: no runtime connected")
	}
	if strings.TrimSpace(cwd) == "" {
		cwd = defaultCWD
	}
	if cwd == "" {
		return "", errors.New("sessions.create: no workspace open")
	}
	ctx, cancel := context.WithTimeout(c.ctx, time.Minute)
	defer cancel()
	return backend.Create(ctx, cwd, preset)
}
func (c *nativeSessionCatalog) Fork(id string, seq int64) (string, error) {
	backend, _, active := c.backendState()
	if backend == nil {
		return "", errors.New("sessions.fork: no runtime connected")
	}
	if id == "" {
		id = active
	}
	ctx, cancel := context.WithTimeout(c.ctx, time.Minute)
	defer cancel()
	return backend.Fork(ctx, id, seq)
}
func (c *nativeSessionCatalog) Search(query string) (map[string]any, error) {
	return c.SearchContext(c.ctx, query)
}
func (c *nativeSessionCatalog) SearchContext(ctx context.Context, query string) (map[string]any, error) {
	backend, _, _ := c.backendState()
	if backend == nil {
		return nil, errors.New("sessions.search: no runtime connected")
	}
	if ctx == nil {
		ctx = c.ctx
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	stop := context.AfterFunc(c.ctx, cancel)
	defer stop()
	result, err := backend.Search(ctx, query)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return map[string]any{"ok": false, "error": nativeSessionFailure(err)}, nil
	}
	items := []any{}
	for _, item := range result.Items {
		items = append(items, map[string]any{"sessionId": item.SessionID, "snippet": item.Snippet})
	}
	return map[string]any{"ok": true, "value": map[string]any{"items": items, "hasMore": result.HasMore}}, nil
}
func (c *nativeSessionCatalog) RetainInfo(id string) map[string]any {
	info := c.registry.RetainInfo(id)
	retained := map[string]any{}
	for source, count := range info.RetainedBy {
		retained[source] = count
	}
	facets := map[string]any{}
	for facet, count := range info.RetainedFacets {
		facets[facet] = count
	}
	return map[string]any{"referenceCount": info.ReferenceCount, "retainedBy": retained, "connectionCount": info.ConnectionCount, "retainedFacets": facets}
}
func (c *nativeSessionCatalog) SubscribeRetainInfo(id string, f func()) func() {
	c.mu.Lock()
	source := c.retention[id]
	if source == nil {
		source = sessionstate.NewValue(nil)
		c.retention[id] = source
	}
	c.mu.Unlock()
	return source.Subscribe(func(any) { f() })
}
func (c *nativeSessionCatalog) notifyRetention(id string) {
	c.mu.Lock()
	source := c.retention[id]
	c.mu.Unlock()
	if source != nil {
		source.Set(nil)
	}
	c.notifyCatalog()
}
