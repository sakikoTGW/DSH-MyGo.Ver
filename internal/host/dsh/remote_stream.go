package dsh

import (
	"context"
	"errors"
	"sync"
	"time"
)

// RemoteStream is one pull-driven Typert stream on the existing request channel.
// Only Next reads the Host iterator; no unbounded downlink queue is introduced.
type RemoteStream struct {
	client   *Client
	id       string
	ctx      context.Context
	cancel   context.CancelFunc
	nextMu   sync.Mutex
	once     sync.Once
	closeErr error
}

// Stream opens a generated Remote using its positional invocation envelope.
// Cancellation and every subsequent operation use Call's request-cancel path.
func (c *Client) Stream(ctx context.Context, envelope map[string]any) (*RemoteStream, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	lifetime, cancel := context.WithCancel(ctx)
	stream := &RemoteStream{client: c, id: randomID(), ctx: lifetime, cancel: cancel}
	_, err := c.Call(lifetime, "remote", "streamOpen", map[string]any{"streamId": stream.id, "envelope": envelope})
	if err != nil {
		cancel()
		return nil, err
	}
	context.AfterFunc(lifetime, func() { _ = stream.Close() })
	return stream, nil
}

// CarrierDone identifies the real existing bridge process generation.
func (s *RemoteStream) CarrierDone() <-chan struct{} { return s.client.done }

// Next reads exactly one item. done is true only at ordinary end of stream.
func (s *RemoteStream) Next(ctx context.Context) (value any, done bool, err error) {
	s.nextMu.Lock()
	defer s.nextMu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	read, cancel := context.WithCancelCause(s.ctx)
	stop := context.AfterFunc(ctx, func() { cancel(context.Cause(ctx)) })
	defer stop()
	defer cancel(nil)
	decoded, err := s.client.CallValue(read, "remote", "streamNext", s.id)
	if err != nil {
		return nil, false, err
	}
	result, ok := decoded.(map[string]any)
	if !ok {
		return nil, false, errors.New("dsh: invalid Remote stream result")
	}
	done, ok = result["done"].(bool)
	if !ok {
		return nil, false, errors.New("dsh: invalid Remote stream done flag")
	}
	if done {
		_ = s.Close()
	}
	return result["value"], done, nil
}

func (s *RemoteStream) Send(ctx context.Context, values ...any) error {
	return s.control(ctx, "streamSend", values...)
}
func (s *RemoteStream) End(ctx context.Context) error { return s.control(ctx, "streamEnd") }
func (s *RemoteStream) control(ctx context.Context, method string, args ...any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	operation, cancel := context.WithCancelCause(s.ctx)
	stop := context.AfterFunc(ctx, func() { cancel(context.Cause(ctx)) })
	defer stop()
	defer cancel(nil)
	positional := append([]any{s.id}, args...)
	_, err := s.client.Call(operation, "remote", method, positional...)
	return err
}

// Close aborts the Host invocation and returns its iterator, including when a
// Next is blocked. It is independent of that cancelled read's request lifetime.
func (s *RemoteStream) Close() error {
	if s == nil {
		return nil
	}
	s.once.Do(func() {
		reason, hasReason := requestCancelReason(s.ctx)
		s.cancel()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		args := []any{s.id}
		if hasReason {
			args = append(args, map[string]any{"value": reason})
		}
		_, s.closeErr = s.client.Call(ctx, "remote", "streamClose", args...)
		if errors.Is(s.closeErr, context.Canceled) {
			s.closeErr = nil
		}
	})
	return s.closeErr
}
