package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"dsh-mygo/internal/core/sessionlayer"
	"dsh-mygo/internal/core/sessionstate"
	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/nativeplugin"
)

type nativeOlderRequest struct {
	before int64
	epoch  uint64
	done   chan struct{}
	cancel context.CancelFunc
	page   *dsh.SessionHistoryPage
	err    error
	jump   bool
	target int64
}

type nativeSessionScope struct {
	id                      string
	catalog                 *nativeSessionCatalog
	backend                 nativeSessionsBackend
	backendGeneration       uint64
	backendCtx              context.Context
	backendCancel           context.CancelFunc
	ctx                     context.Context
	cancel                  context.CancelFunc
	stopParent              func() bool
	connectionMu            sync.Mutex
	feedMu                  sync.Mutex
	mu                      sync.Mutex
	conn                    nativeSessionConnection
	connected               bool
	activated               bool
	disposed                bool
	openErr                 error
	state                   map[string]any
	stateSource             *sessionstate.MapSource
	events                  *sessionstate.Window
	assistant               sessionstate.Assistant
	projections             *sessionstate.Projections
	submissions             *sessionstate.Submissions
	retention               sessionlayer.Info
	epoch                   uint64
	older                   *nativeOlderRequest
	stopEvents              func()
	connectionWake          chan struct{}
	connectionVersion       uint64
	connectionActiveVersion uint64
	connectionDesired       bool
	connectionCancel        context.CancelFunc
	readySignal             chan struct{}
	storeGeneration         uint64
	storeDisposers          map[*nativeplugin.Runtime]func()
}

func nativeColdSessionSnapshot(id string) map[string]any {
	return map[string]any{"sessionId": id, "pendingSubmissions": []any{}, "running": false, "subagent": nil, "removed": false, "openState": "cold", "openError": nil, "hasMore": false, "historyWasPartial": false, "loadingOlder": false, "historyLoadStatus": "idle", "promptError": nil, "blank": true, "lastAgentError": nil, "promptAttempted": false, "awaitingFirstTurn": false}
}
func newNativeSessionScope(ctx context.Context, c *nativeSessionCatalog, id string, backend nativeSessionsBackend, generation uint64) *nativeSessionScope {
	ctx, cancel := context.WithCancel(ctx)
	backendCtx, backendCancel := context.WithCancel(ctx)
	s := &nativeSessionScope{id: id, catalog: c, backend: backend, backendGeneration: generation, backendCtx: backendCtx, backendCancel: backendCancel, ctx: ctx, cancel: cancel, state: nativeColdSessionSnapshot(id), events: sessionstate.NewWindow(), projections: sessionstate.NewProjections()}
	s.connectionWake = make(chan struct{}, 1)
	s.readySignal = make(chan struct{})
	s.stateSource = sessionstate.NewMapSource(s.state)
	s.submissions = sessionstate.NewSubmissions(func() { s.publish() })
	s.submissions.SetAcceptedObserver(func() {
		s.mu.Lock()
		s.state["blank"] = false
		s.state["promptAttempted"] = true
		s.mu.Unlock()
		s.publish()
	})
	s.stopParent = context.AfterFunc(c.ctx, cancel)
	s.stopEvents = s.events.Subscribe(func(map[string]any) { s.publish() })
	return s
}

// rebindBackend advances this scope without waiting for connectionMu or SDK I/O.
// The worker owns reconnecting; this method only invalidates old work and publishes
// the new desired state.
func (s *nativeSessionScope) rebindBackend(backend nativeSessionsBackend, generation uint64) {
	s.mu.Lock()
	if s.disposed || generation <= s.backendGeneration {
		s.mu.Unlock()
		return
	}
	if !s.activated {
		// Materialization holds Registry.mu; even beginFeed's drain may reenter it.
		s.backend = backend
		s.backendGeneration = generation
		oldBackendCancel := s.backendCancel
		s.backendCtx, s.backendCancel = context.WithCancel(s.ctx)
		s.mu.Unlock()
		if oldBackendCancel != nil {
			oldBackendCancel()
		}
		return
	}
	s.mu.Unlock()

	end := s.beginFeed()
	s.mu.Lock()
	if s.disposed || generation <= s.backendGeneration {
		s.mu.Unlock()
		end()
		return
	}
	s.backend = backend
	s.backendGeneration = generation
	backendCtx, backendCancel := context.WithCancel(s.ctx)
	oldBackendCancel := s.backendCancel
	s.backendCtx = backendCtx
	s.backendCancel = backendCancel
	s.connectionVersion++
	connectionCancel := s.connectionCancel
	s.connectionCancel = nil
	conn := s.conn
	s.conn = nil
	s.connected = false
	s.connectionActiveVersion = 0
	s.openErr = nil
	s.invalidateHistoryLocked()
	s.state["openError"] = nil
	s.state["promptError"] = nil
	s.state["awaitingFirstTurn"] = false
	if s.connectionDesired {
		s.state["openState"] = "loading"
	} else {
		s.state["openState"] = "cold"
	}
	s.mu.Unlock()
	if conn != nil {
		s.events.Clear()
		s.assistant.Reset()
	}
	s.publish()
	end()
	if oldBackendCancel != nil {
		oldBackendCancel()
	}
	if connectionCancel != nil {
		connectionCancel()
	}
	if conn != nil {
		go func() { _ = conn.Close() }()
	}
	select {
	case s.connectionWake <- struct{}{}:
	default:
	}
}

func (s *nativeSessionScope) Snapshot() map[string]any { return s.stateSource.Snapshot() }
func (s *nativeSessionScope) publish() {
	s.mu.Lock()
	hasMore := s.events.HasMore()
	pending := s.submissions.Snapshot()
	if s.disposed {
		s.mu.Unlock()
		return
	}
	s.state["hasMore"] = hasMore
	if hasMore {
		s.state["historyWasPartial"] = true
	}
	s.state["pendingSubmissions"] = pending
	snapshot := sessionstate.CloneValue(s.state).(map[string]any)
	notify := s.stateSource.Store(snapshot)
	close(s.readySignal)
	s.readySignal = make(chan struct{})
	s.mu.Unlock()
	notify()
	s.catalog.notifyCatalog()
}
func (s *nativeSessionScope) invalidateHistoryLocked() {
	s.epoch++
	if s.older != nil {
		s.older.cancel()
		s.older = nil
	}
	s.state["historyLoadStatus"] = "idle"
	s.state["loadingOlder"] = false
}
func (s *nativeSessionScope) setConnected(connected bool) error {
	return s.setConnectedContext(s.ctx, connected, 0)
}
func (s *nativeSessionScope) setConnectedContext(ctx context.Context, connected bool, version uint64) error {
	s.connectionMu.Lock()
	defer s.connectionMu.Unlock()
	end := s.beginFeed()
	s.mu.Lock()
	if s.disposed || s.ctx.Err() != nil || (version > 0 && s.connectionVersion != version) {
		s.mu.Unlock()
		end()
		return context.Canceled
	}
	if connected && s.connected && s.connectionActiveVersion == version {
		s.mu.Unlock()
		end()
		return nil
	}
	generation := s.backendGeneration
	backend := s.backend
	s.invalidateHistoryLocked()
	if !connected {
		conn := s.conn
		s.conn = nil
		s.connected = false
		s.connectionActiveVersion = 0
		s.openErr = nil
		s.state["openState"] = "cold"
		s.state["openError"] = nil
		s.mu.Unlock()
		s.events.Clear()
		s.assistant.Reset()
		s.publish()
		end()
		if conn != nil {
			return conn.Close()
		}
		return nil
	}
	s.state["openState"] = "loading"
	s.state["openError"] = nil
	s.openErr = nil
	s.mu.Unlock()
	s.publish()
	end()

	var conn nativeSessionConnection
	var err error
	if backend == nil {
		err = errors.New("sessions: no runtime connected")
	} else {
		conn, err = backend.Connect(ctx, s.id)
	}
	var snapshot []byte
	if err == nil && conn != nil {
		snapshot = append([]byte(nil), conn.CurrentSnapshot()...)
	}
	end = s.beginFeed()
	s.mu.Lock()
	if s.disposed || s.ctx.Err() != nil || s.backendGeneration != generation || (version > 0 && s.connectionVersion != version) {
		s.mu.Unlock()
		end()
		if conn != nil {
			go func() { _ = conn.Close() }()
		}
		return context.Canceled
	}
	if err != nil {
		s.openErr = err
		s.state["openState"] = "error"
		s.state["openError"] = nativeSessionFailure(err)
		s.mu.Unlock()
		s.publish()
		end()
		return err
	}
	if conn == nil {
		err = errors.New("sessions: backend returned no connection")
		s.openErr = err
		s.state["openState"] = "error"
		s.state["openError"] = nativeSessionFailure(err)
		s.mu.Unlock()
		s.publish()
		end()
		return err
	}
	s.conn = conn
	s.connected = true
	s.connectionActiveVersion = version
	s.mu.Unlock()
	end()

	s.applyFrameFrom(conn, snapshot)
	end = s.beginFeed()
	s.mu.Lock()
	current := !s.disposed && s.backendGeneration == generation && s.conn == conn && s.connected && s.connectionActiveVersion == s.connectionVersion && s.ctx.Err() == nil
	if current {
		s.state["openState"] = "open"
		s.openErr = nil
	}
	s.mu.Unlock()
	if current {
		s.publish()
	}
	end()
	if !current {
		return context.Canceled
	}
	go s.follow(conn)
	return nil
}
func (s *nativeSessionScope) WaitReady(ctx context.Context, opts sessionlayer.Options) error {
	if !opts.Connection {
		return ctx.Err()
	}
	for {
		s.mu.Lock()
		if s.disposed {
			s.mu.Unlock()
			return context.Canceled
		}
		err := s.openErr
		ready := s.connected && s.connectionActiveVersion == s.connectionVersion && s.state["openState"] == "open"
		changed := s.readySignal
		s.mu.Unlock()
		if err != nil {
			return err
		}
		if ready {
			return ctx.Err()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
	}
}
func (s *nativeSessionScope) RetentionChanged(info sessionlayer.Info) {
	endIntent := s.beginFeed()
	s.mu.Lock()
	previous := s.retention
	s.retention = info
	if s.disposed {
		s.mu.Unlock()
		endIntent()
		return
	}
	start := !s.activated
	s.activated = true
	desired := info.ConnectionCount > 0
	retry := desired && info.ConnectionCount > previous.ConnectionCount && s.openErr != nil
	transition := desired != s.connectionDesired || retry
	var cancel context.CancelFunc
	if transition {
		s.connectionVersion++
		s.connectionDesired = desired
		cancel = s.connectionCancel
		if desired {
			s.openErr = nil
			s.state["openError"] = nil
			s.state["openState"] = "loading"
		}
	}
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if transition {
		s.publish()
	}
	endIntent()
	if start {
		// Registry serializes this generation's lifecycle outside its mutex.
		s.catalog.mu.Lock()
		current := s.catalog.scopes[s.id] == s
		opened := s.catalog.scopeOpened
		s.catalog.mu.Unlock()
		if current && opened != nil {
			opened(s)
		}
		go s.reconcileConnections()
	}
	if transition {
		select {
		case s.connectionWake <- struct{}{}:
		default:
		}
	}
	if previous.RetainedFacets["conversation"] > 0 && info.RetainedFacets["conversation"] == 0 {
		s.consumeOlder()
		end := s.beginFeed()
		s.mu.Lock()
		busy := s.older != nil || s.state["openState"] != "open"
		s.mu.Unlock()
		if !busy {
			s.events.BufferOlder()
			s.publish()
		}
		end()
	}
	s.catalog.notifyRetention(s.id)
}

// One worker owns connection attempts; a reference only submits its intent.
func (s *nativeSessionScope) reconcileConnections() {
	var applied uint64
	for {
		s.mu.Lock()
		version, desired := s.connectionVersion, s.connectionDesired
		s.mu.Unlock()
		if version == applied {
			select {
			case <-s.ctx.Done():
				return
			case <-s.connectionWake:
				continue
			}
		}
		if s.ctx.Err() != nil {
			return
		}
		if applied > 0 || !desired {
			_ = s.setConnected(false)
		}
		if desired {
			ctx, cancel := context.WithCancel(s.ctx)
			s.mu.Lock()
			if s.connectionVersion != version || s.disposed {
				s.mu.Unlock()
				cancel()
				continue
			}
			s.connectionCancel = cancel
			s.mu.Unlock()
			if err := s.setConnectedContext(ctx, true, version); err != nil {
				cancel()
			}
		}
		applied = version
	}
}
func (s *nativeSessionScope) Dispose() {
	s.cancel()
	s.mu.Lock()
	backendCancel := s.backendCancel
	s.backendCancel = nil
	s.mu.Unlock()
	if backendCancel != nil {
		backendCancel()
	}
	if s.stopParent != nil {
		s.stopParent()
	}
	end := s.beginFeed()
	s.mu.Lock()
	if s.disposed {
		s.mu.Unlock()
		end()
		return
	}
	s.disposed = true
	s.invalidateHistoryLocked()
	conn := s.conn
	s.conn = nil
	s.mu.Unlock()
	s.submissions.Dispose()
	if s.stopEvents != nil {
		s.stopEvents()
	}
	s.events.Close()
	s.stateSource.Close()
	s.projections.Close()
	end()
	if conn != nil {
		_ = conn.Close()
	}
	s.catalog.mu.Lock()
	if s.catalog.scopes[s.id] == s {
		delete(s.catalog.scopes, s.id)
	}
	closed := s.catalog.scopeClosed
	s.catalog.mu.Unlock()
	s.catalog.notifyRetention(s.id)
	if closed != nil {
		closed(s)
	}
}
func (s *nativeSessionScope) follow(conn nativeSessionConnection) {
	for event := range conn.Events() {
		if event.Error != nil {
			end := s.beginFeed()
			s.mu.Lock()
			current := !s.disposed && s.connected && s.conn == conn && s.connectionActiveVersion == s.connectionVersion && s.ctx.Err() == nil
			if current {
				if event.Error.Code == "agent/error" {
					s.state["lastAgentError"] = event.Error.Message
				} else {
					s.openErr = &dsh.RequestError{Code: event.Error.Code, Message: event.Error.Message, Details: event.Error.Details}
					s.state["openState"] = "error"
					s.state["openError"] = nativeSessionFailure(s.openErr)
				}
			}
			s.mu.Unlock()
			if current {
				s.publish()
			}
			end()
			continue
		}
		if event.Type == "status" {
			raw, _ := json.Marshal(map[string]any{"type": "status", "running": event.Status == "running"})
			s.applyFrameFrom(conn, raw)
		} else {
			s.applyFrameFrom(conn, event.Raw)
		}
	}
	end := s.beginFeed()
	s.mu.Lock()
	current := !s.disposed && s.connected && s.conn == conn && s.connectionActiveVersion == s.connectionVersion && s.ctx.Err() == nil
	if current {
		s.openErr = errors.New("sessions: journal stream closed")
		s.state["openState"] = "error"
		s.state["openError"] = nativeSessionFailure(s.openErr)
	}
	s.mu.Unlock()
	if current {
		s.publish()
	}
	end()
}
func nativeSessionNumber(value any) int64 {
	switch v := value.(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()
		return n
	}
	return 0
}
func (s *nativeSessionScope) beginFeed() func() {
	s.feedMu.Lock()
	flushEvents := s.events.DeferNotifications()
	flushState := s.stateSource.DeferNotifications()
	flushProjections := s.projections.DeferNotifications()
	flushCatalog := s.catalog.changed.DeferNotifications()
	return func() { s.feedMu.Unlock(); flushEvents(); flushProjections(); flushState(); flushCatalog() }
}
func (s *nativeSessionScope) applyFrame(raw json.RawMessage) { s.applyFrameFrom(nil, raw) }
func (s *nativeSessionScope) applyFrameFrom(owner nativeSessionConnection, raw json.RawMessage) {
	end := s.beginFeed()
	defer end()
	s.mu.Lock()
	valid := !s.disposed && s.ctx.Err() == nil && (owner == nil || s.conn == owner && s.connected && s.connectionActiveVersion == s.connectionVersion)
	s.mu.Unlock()
	if !valid {
		return
	}
	s.applyFrameLocked(raw)
}
func (s *nativeSessionScope) applyFrameLocked(raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	var frame map[string]any
	if json.Unmarshal(raw, &frame) != nil {
		return
	}
	kind, _ := frame["type"].(string)
	switch kind {
	case "snapshot":
		var payload struct {
			Records         []json.RawMessage `json:"records"`
			HasMore         bool              `json:"hasMore"`
			AssistantStream json.RawMessage   `json:"assistantStream"`
		}
		if json.Unmarshal(raw, &payload) != nil {
			return
		}
		s.mu.Lock()
		s.invalidateHistoryLocked()
		s.mu.Unlock()
		s.events.ReplaceAssistant(payload.Records, payload.HasMore, &s.assistant, payload.AssistantStream)
		if s.events.Err() != nil {
			s.restartAssistant()
			return
		}
		if block, ok := frame["projections"].(map[string]any); ok {
			values, _ := block["values"].(map[string]any)
			if values != nil {
				s.projections.Baseline(values, nativeSessionNumber(block["asOfSeq"]))
			}
		}
		for _, record := range payload.Records {
			var row struct {
				Event json.RawMessage `json:"event"`
			}
			if json.Unmarshal(record, &row) == nil {
				s.submissions.Observe(row.Event)
			}
		}
		if header, ok := frame["header"].(map[string]any); ok {
			s.applySummary(header)
		}
		if value, ok := frame["running"].(bool); ok {
			s.mu.Lock()
			s.state["running"] = value
			s.mu.Unlock()
		}
		s.applyProjectionState()
		s.publish()
	case "assistant-stream":
		encoded, _ := json.Marshal(frame["frame"])
		if s.events.ApplyAssistantFrame(&s.assistant, encoded) {
			s.restartAssistant()
		}
	case "projection-baseline":
		if block, ok := frame["projections"].(map[string]any); ok {
			if values, ok := block["values"].(map[string]any); ok {
				s.projections.Baseline(values, nativeSessionNumber(block["asOfSeq"]))
			}
		}
		s.applyProjectionState()
		s.publish()
	case "projection":
		seq := nativeSessionNumber(frame["seq"])
		if changes, ok := frame["changes"].([]any); ok {
			for _, item := range changes {
				if change, ok := item.(map[string]any); ok {
					key, _ := change["key"].(string)
					value, exists := change["val"]
					if !exists {
						value = change["value"]
					}
					s.projections.Apply(key, value, seq)
				}
			}
		} else if key, ok := frame["key"].(string); ok {
			s.projections.Apply(key, frame["value"], seq)
		}
		s.applyProjectionState()
		s.publish()
	case "status":
		s.applySummary(frame)
		s.publish()
	case "header":
		s.applySummary(frame)
		s.publish()
	default:
		accepted, rebaseline := s.events.AppendAssistantEvent(&s.assistant, raw)
		if !accepted {
			return
		}
		if rebaseline {
			s.restartAssistant()
		}
		if envelope, ok := frame["event"].(map[string]any); ok {
			frame = envelope
			kind, _ = frame["type"].(string)
		}
		s.mu.Lock()
		switch kind {
		case "turn/start":
			s.state["running"] = true
			s.state["blank"] = false
			s.state["awaitingFirstTurn"] = false
		case "turn/end", "turn/finish":
			s.state["running"] = false
		case "agent/error":
			s.state["lastAgentError"] = frame["data"]
		case "session/removed":
			s.state["removed"] = true
		}
		s.mu.Unlock()
		s.submissions.Observe(raw)
		s.publish()
	}
}
func (s *nativeSessionScope) applySummary(summary map[string]any) {
	s.mu.Lock()
	if running, ok := summary["running"].(bool); ok {
		s.state["running"] = running
	}
	if blank, ok := summary["blank"].(bool); ok {
		if blank != true || s.state["promptAttempted"] != true {
			s.state["blank"] = blank
		}
	}
	s.mu.Unlock()
}
func (s *nativeSessionScope) applyProjectionState() {
	values := s.projections.Values()
	if metadata, ok := values["sessionListMetadata"].(map[string]any); ok {
		s.applySummary(metadata)
	}
	if identity, ok := values["subagent"].(map[string]any); ok {
		s.mu.Lock()
		s.state["subagent"] = map[string]any{"address": identity}
		s.mu.Unlock()
	}
	if inbox := values["inbox"]; inbox != nil {
		s.submissions.ObserveInbox(inbox, s.projections.SeqOf("inbox"))
	}
}
func nativeSessionFailure(err error) map[string]any {
	if err == nil {
		return nil
	}
	code := "session/operation-failed"
	var request *dsh.RequestError
	if errors.As(err, &request) {
		code = request.Code
	}
	return map[string]any{"code": code, "message": err.Error()}
}
func (s *nativeSessionScope) operationContext(ctx context.Context) (context.Context, func()) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.ctx, cancel)
	return ctx, func() { stop(); cancel() }
}
func nativeSessionSubmissionInput(value any) sessionstate.SubmissionInput {
	input, _ := value.(map[string]any)
	mode, _ := input["mode"].(string)
	text, _ := input["text"].(string)
	var attachments []any
	switch value := input["attachments"].(type) {
	case []any:
		attachments = value
	case []map[string]any:
		attachments = make([]any, len(value))
		for index := range value {
			attachments[index] = value[index]
		}
	}
	onAccept, _ := input["onAccept"].(func(any))
	var accepted func()
	if onAccept != nil {
		accepted = func() { onAccept(nil) }
	}
	onRetire, _ := input["onRetire"].(func(any))
	var retired func(sessionstate.SubmissionRetirement)
	if onRetire != nil {
		retired = func(outcome sessionstate.SubmissionRetirement) {
			value := map[string]any{"reason": outcome.Reason}
			if outcome.Reason == "observed" {
				attachments := outcome.Attachments
				if attachments == nil {
					attachments = []any{}
				}
				value["attachments"] = attachments
			}
			onRetire(value)
		}
	}
	return sessionstate.SubmissionInput{
		Mode: mode, Text: text, Attachments: attachments,
		OnAccept: accepted, OnRetire: retired,
	}
}

func (s *nativeSessionScope) Call(ctx context.Context, method string, args []any) (any, error) {
	if method == "beginSubmission" {
		s.mu.Lock()
		running, _ := s.state["running"].(bool)
		disposed := s.disposed
		s.mu.Unlock()
		if disposed {
			return nil, context.Canceled
		}
		if len(args) == 0 {
			return nil, errors.New("beginSubmission: input required")
		}
		input := nativeSessionSubmissionInput(args[0])
		requestID := s.submissions.Begin(input, running)
		return map[string]any{
			"requestId": requestID,
			"abandon":   func() { s.submissions.Fail(requestID) },
		}, nil
	}
	if method == "consumeOlder" {
		return s.consumeOlder(), nil
	}
	ctx, done := s.operationContext(ctx)
	defer done()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch method {
	case "loadOlder":
		deferConsumption := false
		if len(args) > 0 {
			if opts, ok := args[0].(map[string]any); ok {
				deferConsumption, _ = opts["deferConsumption"].(bool)
			}
		}
		return nil, s.loadOlder(ctx, deferConsumption)
	case "loadThrough":
		if len(args) == 0 {
			return nil, errors.New("loadThrough: seq required")
		}
		return nil, s.loadThrough(ctx, nativeSessionNumber(args[0]))
	}
	s.mu.Lock()
	backend := s.backend
	generation := s.backendGeneration
	backendCtx := s.backendCtx
	disposed := s.disposed
	s.mu.Unlock()
	if disposed {
		return nil, context.Canceled
	}
	if backend == nil {
		return nil, errors.New("sessions: no runtime connected")
	}
	callCtx, cancelCall := context.WithCancel(ctx)
	stopBackend := context.AfterFunc(backendCtx, cancelCall)
	defer func() {
		stopBackend()
		cancelCall()
	}()
	if err := callCtx.Err(); err != nil {
		return nil, err
	}
	requestID := ""
	backendArgs := args
	if method == "prompt" {
		if len(args) > 3 {
			requestID, _ = args[3].(string)
		}
		if len(args) >= 2 {
			backendArgs = []any{args[0], args[1]}
			if requestID != "" {
				backendArgs = append(backendArgs, requestID)
			}
		}
		end := s.beginFeed()
		s.mu.Lock()
		if s.disposed || s.backendGeneration != generation {
			s.mu.Unlock()
			end()
			return nil, context.Canceled
		}
		s.state["promptError"] = nil
		s.state["lastAgentError"] = nil
		if s.state["blank"] == true {
			s.state["awaitingFirstTurn"] = true
		}
		s.mu.Unlock()
		s.publish()
		end()
	}
	value, callErr := backend.Call(callCtx, s.id, method, backendArgs)
	end := s.beginFeed()
	s.mu.Lock()
	if s.disposed || s.backendGeneration != generation {
		s.mu.Unlock()
		end()
		return nil, context.Canceled
	}
	if err := callCtx.Err(); err != nil {
		callErr = err
	}
	if s.disposed || s.backendGeneration != generation {
		s.mu.Unlock()
		end()
		return nil, context.Canceled
	}
	if callErr != nil {
		if method == "prompt" || method == "cancel" {
			op := "send"
			if method == "cancel" {
				op = "stop"
			}
			s.state["promptError"] = map[string]any{"op": op, "error": nativeSessionFailure(callErr)}
			if method == "prompt" {
				s.state["awaitingFirstTurn"] = false
			}
		}
		s.mu.Unlock()
		if method == "prompt" {
			s.submissions.Fail(requestID)
		}
		if method == "prompt" || method == "cancel" {
			s.publish()
		}
		end()
		return map[string]any{"ok": false, "error": nativeSessionFailure(callErr)}, nil
	}
	switch method {
	case "prompt":
		s.state["promptAttempted"] = true
		s.state["blank"] = false
		s.mu.Unlock()
		s.submissions.Accept(requestID)
		s.publish()
	case "rename":
		s.mu.Unlock()
		if result, ok := value.(map[string]any); ok {
			s.projections.Apply("title", result["title"], nativeSessionNumber(result["seq"]))
			s.catalog.notifyCatalog()
		}
	case "readAttachment":
		s.mu.Unlock()
		if result, ok := value.(map[string]any); ok {
			if encoded, ok := result["data"].(string); ok {
				data, decodeErr := base64.StdEncoding.DecodeString(encoded)
				if decodeErr != nil {
					end()
					return nil, fmt.Errorf("decode attachment: %w", decodeErr)
				}
				result["data"] = data
			}
		}
	default:
		s.mu.Unlock()
	}
	end()
	return map[string]any{"ok": true, "value": value}, nil
}
