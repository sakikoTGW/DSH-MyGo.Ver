package dsh

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"
)

// SessionTurnWindow asks the Host to stop at a Turn start after both minima.
type SessionTurnWindow struct {
	MinMessages int `json:"minMessages"`
	MinTurns    int `json:"minTurns"`
}

// SessionPageRequest addresses a page within this connection's durable journal.
// A nil ThroughSeq pins the read to this owner's latest observed cursor.
type SessionPageRequest struct {
	BeforeSeq   *int64             `json:"beforeSeq,omitempty"`
	ThroughSeq  *int64             `json:"throughSeq,omitempty"`
	MaxMessages int                `json:"maxMessages,omitempty"`
	TurnWindow  *SessionTurnWindow `json:"turnWindow,omitempty"`
}

// SessionHistoryPage preserves every Host record, including event metadata.
type SessionHistoryPage struct {
	Records []json.RawMessage `json:"records"`
	HasMore bool              `json:"hasMore"`
}

// SessionConnectionOptions controls only this owner's journal connection.
type SessionConnectionOptions struct {
	Connect     *bool
	MaxMessages int
}

// SessionConnection owns an independent follow generation. Snapshot is the
// opening Host frame: header, cursor, records, hasMore, projections and assistantStream.
// Events never consume Client.Events or select/open the foreground Session.
// Use CurrentSnapshot when another goroutine can reconnect this owner.
type SessionConnection struct {
	SessionID   string
	Snapshot    json.RawMessage
	id          string
	client      *Client
	mu          sync.Mutex
	queue       []Event
	queuedBytes int
	wake        chan struct{}
	stop        chan struct{}
	done        chan struct{}
	out         chan Event
	closed      bool
	overflowed  bool
	once        sync.Once
}

// PrepareDraftSession is the composer's detached create. Plugin-created
// sessions do not imply that a user is getting ready to send a message.
func (c *Client) PrepareDraftSession(ctx context.Context, cwd string) (Session, error) {
	var session Session
	err := c.call(ctx, command{Op: "session-create", CWD: cwd, WarmDraft: true}, &session)
	return session, err
}

// CreateDetached creates or reuses a blank Session without starting any follower.
// An empty sessionID asks the Host to mint the identity.
func (c *Client) CreateDetached(ctx context.Context, cwd, sessionID, preset string) (Session, error) {
	var session Session
	err := c.call(ctx, command{Op: "session-create", CWD: cwd, SessionID: sessionID, AgentPreset: preset}, &session)
	return session, err
}

// RetainSession opens a passive, independently owned Session journal.
func (c *Client) RetainSession(ctx context.Context, id string) (*SessionConnection, error) {
	return c.RetainSessionWith(ctx, id, SessionConnectionOptions{})
}

// RetainSessionWith can capture an opening snapshot without retaining a follower.
// The caller context owns the reference until Close or context cancellation.
func (c *Client) RetainSessionWith(ctx context.Context, id string, options SessionConnectionOptions) (*SessionConnection, error) {
	if id == "" {
		return nil, &RequestError{Code: "native/bad-request", Message: "session id is required"}
	}
	if c == nil || c.closed.Load() {
		return nil, errors.New("dsh: client is closed")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	connected := options.Connect == nil || *options.Connect
	s := &SessionConnection{SessionID: id, id: randomID(), client: c, wake: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{}), out: make(chan Event)}
	c.sessionsMu.Lock()
	if c.sessionConnections == nil {
		c.sessionConnections = make(map[string]*SessionConnection)
	}
	c.sessionConnections[s.id] = s
	c.sessionsMu.Unlock()
	go s.pump()
	var snapshot json.RawMessage
	if err := c.call(ctx, command{Op: "session-attach", SessionID: id, StreamID: s.id, Args: []any{map[string]any{"connected": connected, "maxMessages": options.MaxMessages}}}, &snapshot); err != nil {
		_ = s.Close()
		return nil, err
	}
	s.mu.Lock()
	s.Snapshot = append(json.RawMessage(nil), snapshot...)
	s.mu.Unlock()
	go func() {
		select {
		case <-ctx.Done():
			_ = s.Close()
		case <-s.done:
		case <-c.done:
			s.closeLocal()
		}
	}()
	return s, nil
}

// CurrentSnapshot returns a detached copy of the latest opening snapshot.
func (s *SessionConnection) CurrentSnapshot() json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append(json.RawMessage(nil), s.Snapshot...)
}

// Events yields this owner's snapshots, durable events, assistant frames and projections.
func (s *SessionConnection) Events() <-chan Event {
	if s == nil {
		return nil
	}
	return s.out
}

// SetConnected detaches/reopens only this owner. Disconnected owners can still Page.
// Reconnection replaces the opening snapshot and also publishes it on Events.
func (s *SessionConnection) SetConnected(ctx context.Context, connected bool) error {
	s.mu.Lock()
	closed := s.closed
	overflowed := s.overflowed
	s.mu.Unlock()
	if closed {
		return context.Canceled
	}
	if connected && overflowed {
		return &RequestError{Code: "session/consumer-overflow", Message: "Acquire a new Session reference to restore history"}
	}
	var snapshot json.RawMessage
	if err := s.client.call(ctx, command{Op: "session-connect", SessionID: s.SessionID, StreamID: s.id, Args: []any{connected}}, &snapshot); err != nil {
		return err
	}
	if len(snapshot) > 0 && string(snapshot) != "null" {
		s.mu.Lock()
		s.Snapshot = append(json.RawMessage(nil), snapshot...)
		s.mu.Unlock()
	}
	return nil
}

// Page reads full Host history without consulting the foreground follow cursor.
func (s *SessionConnection) Page(ctx context.Context, request SessionPageRequest) (SessionHistoryPage, error) {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return SessionHistoryPage{}, context.Canceled
	}
	var page SessionHistoryPage
	err := s.client.call(ctx, command{Op: "session-page", SessionID: s.SessionID, StreamID: s.id, Args: []any{request}}, &page)
	return page, err
}

// SessionCall invokes an exact Session operation, returning the Host value.
// prompt arguments are [content, mode, requestId?]; AbortSignal is represented by ctx.
// beginSubmission is client-local and must be implemented by the owning UI session.
// readAttachment returns verified image metadata and base64 data from the Host.
func (c *Client) SessionCall(ctx context.Context, id, method string, args []any) (any, error) {
	if id == "" || method == "" {
		return nil, &RequestError{Code: "native/bad-request", Message: "session id and method are required"}
	}
	var value any
	err := c.call(ctx, command{Op: "session-call", SessionID: id, Method: method, Args: args}, &value)
	return value, err
}

// Close releases only this owner's journal and reference. It is idempotent.
func (s *SessionConnection) Close() error {
	if s == nil {
		return nil
	}
	var err error
	s.once.Do(func() {
		s.closeLocal()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		err = s.client.call(ctx, command{Op: "session-detach", StreamID: s.id}, nil)
	})
	return err
}
func (s *SessionConnection) closeLocal() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.queue = nil
	s.queuedBytes = 0
	close(s.stop)
	s.mu.Unlock()
	s.client.sessionsMu.Lock()
	delete(s.client.sessionConnections, s.id)
	s.client.sessionsMu.Unlock()
}
func (s *SessionConnection) push(event Event) {
	s.mu.Lock()
	if s.closed || s.overflowed {
		s.mu.Unlock()
		return
	}
	size := len(event.Raw) + len(event.Text) + 256
	// An abandoned owner cannot block readline or grow without bound. It gets a
	// terminal error and can acquire a fresh durable Host snapshot.
	if s.queuedBytes+size > 32<<20 || len(s.queue) >= 8192 {
		s.overflowed = true
		s.queue = []Event{{SessionID: s.SessionID, Type: "error", Status: "error", Error: &RuntimeError{Code: "session/consumer-overflow", Message: "Session consumer exceeded its buffer; acquire a new reference to restore history"}}}
		s.queuedBytes = 256
		s.mu.Unlock()
		select {
		case s.wake <- struct{}{}:
		default:
		}
		go s.detachOverflow()
		return
	}
	s.queue = append(s.queue, event)
	s.queuedBytes += size
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}
func (s *SessionConnection) detachOverflow() {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = s.SetConnected(ctx, false)
}
func (s *SessionConnection) pump() {
	defer close(s.out)
	defer close(s.done)
	for {
		s.mu.Lock()
		if len(s.queue) > 0 {
			event := s.queue[0]
			s.queue[0] = Event{}
			s.queue = s.queue[1:]
			s.queuedBytes -= len(event.Raw) + len(event.Text) + 256
			s.mu.Unlock()
			select {
			case s.out <- event:
			case <-s.stop:
				return
			}
			continue
		}
		s.mu.Unlock()
		select {
		case <-s.wake:
		case <-s.stop:
			return
		}
	}
}
func (c *Client) routeSessionEvent(message response) {
	c.sessionsMu.Lock()
	s := c.sessionConnections[message.ID]
	c.sessionsMu.Unlock()
	if s == nil {
		return
	}
	var event Event
	if err := json.Unmarshal(message.Event, &event); err != nil {
		s.push(Event{SessionID: s.SessionID, Type: "error", Error: &RuntimeError{Code: "bridge/protocol", Message: err.Error()}})
		return
	}
	s.push(c.redactEventDiagnostics(event))
}
