package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/nativeplugin"
)

// replaceCatalogBackendForGenerationTest exercises the production update path
// when present while keeping this regression executable against the pre-fix tree.
// The fallback deliberately reproduces the old refresh assignment so it remains
// a behavioral RED before the generation API exists.
func replaceCatalogBackendForGenerationTest(c *nativeSessionCatalog, client *dsh.Client, backend nativeSessionsBackend) {
	if updater, ok := any(c).(interface {
		updateBackend(*dsh.Client, nativeSessionsBackend)
	}); ok {
		updater.updateBackend(client, backend)
		return
	}
	c.mu.Lock()
	c.backend = backend
	c.mu.Unlock()
}

// A retained scope must reconnect through the catalog's replacement backend.
func TestNativeSessionScopeRefreshUsesReplacementBackend(t *testing.T) {
	oldConn := rootConnection(rootWireSnapshot(1, 2, false))
	newConn := rootConnection(rootWireSnapshot(3, 4, false))
	newConnected := make(chan struct{}, 1)
	oldBackend := &rootSessionBackend{connect: func(context.Context, string) (nativeSessionConnection, error) {
		return oldConn, nil
	}}
	newBackend := &rootSessionBackend{connect: func(context.Context, string) (nativeSessionConnection, error) {
		newConnected <- struct{}{}
		return newConn, nil
	}}
	c := rootCatalog(t, oldBackend)
	replaceCatalogBackendForGenerationTest(c, &dsh.Client{}, oldBackend)
	lease := rootRetain(t, c, "refresh-session", "existing-owner", true)
	rootReady(t, lease)

	// Client identity changes are the production refresh boundary.
	replaceCatalogBackendForGenerationTest(c, &dsh.Client{}, newBackend)

	freshLease := rootRetain(t, c, "refresh-session", "after-refresh", true)
	rootReady(t, freshLease)
	select {
	case <-newConnected:
		rootAwait(t, oldConn.closed, "old connection retired")
	case <-time.After(250 * time.Millisecond):
		t.Fatalf("retained scope stayed on old backend; open=%v", lease.Snapshot()["openState"])
	}
	if got := rootSeqs(freshLease.Events().Snapshot()); len(got) != 2 || got[0] != 3 || got[1] != 4 {
		t.Fatalf("replacement backend snapshot=%v, want [3 4]", got)
	}
	freshLease.Release()
	lease.Release()
}

// A slow Connect that returns after replacement must be discarded, and a new
// Connect should proceed without the catalog update waiting on the old call.
func TestNativeSessionScopeReplacementDiscardsLateConnect(t *testing.T) {
	started := make(chan struct{})
	unblock := make(chan struct{})
	var unblockOnce sync.Once
	t.Cleanup(func() { unblockOnce.Do(func() { close(unblock) }) })
	oldConn := rootConnection(rootWireSnapshot(1, 1, false))
	newConn := rootConnection(rootWireSnapshot(2, 2, false))
	newConnected := make(chan struct{}, 1)
	oldBackend := &rootSessionBackend{connect: func(context.Context, string) (nativeSessionConnection, error) {
		close(started)
		<-unblock // Intentionally ignore cancellation to exercise a late success.
		return oldConn, nil
	}}
	newBackend := &rootSessionBackend{connect: func(context.Context, string) (nativeSessionConnection, error) {
		newConnected <- struct{}{}
		return newConn, nil
	}}
	c := rootCatalog(t, oldBackend)
	replaceCatalogBackendForGenerationTest(c, &dsh.Client{}, oldBackend)
	lease := rootRetain(t, c, "late-connect", "owner", true)
	rootAwait(t, started, "old Connect entered")

	updated := make(chan struct{})
	go func() {
		replaceCatalogBackendForGenerationTest(c, &dsh.Client{}, newBackend)
		close(updated)
	}()
	select {
	case <-updated:
	case <-time.After(250 * time.Millisecond):
		t.Fatal("backend replacement waited for blocked Connect")
	}
	unblockOnce.Do(func() { close(unblock) })
	rootAwait(t, oldConn.closed, "late old connection closed")
	select {
	case <-newConnected:
	case <-time.After(3 * time.Second):
		t.Fatal("replacement Connect did not start")
	}
	rootReady(t, lease)
	if got := rootSeqs(lease.Events().Snapshot()); len(got) != 1 || got[0] != 2 {
		t.Fatalf("late connection published stale snapshot: %v", got)
	}
	lease.Release()
}

// Calls already in flight are canceled by replacement and cannot publish their
// old success into prompt/submission state after the new generation is current.
func TestNativeSessionScopeReplacementDiscardsLateCall(t *testing.T) {
	started := make(chan struct{})
	unblock := make(chan struct{})
	var unblockOnce sync.Once
	t.Cleanup(func() { unblockOnce.Do(func() { close(unblock) }) })
	oldBackend := &rootSessionBackend{call: func(context.Context, string, string, []any) (any, error) {
		close(started)
		<-unblock // Intentionally ignore cancellation and return success late.
		return map[string]any{"accepted": true}, nil
	}}
	newBackend := &rootSessionBackend{call: func(context.Context, string, string, []any) (any, error) {
		return map[string]any{"accepted": true}, nil
	}}
	c := rootCatalog(t, oldBackend)
	oldClient := &dsh.Client{}
	replaceCatalogBackendForGenerationTest(c, oldClient, oldBackend)
	lease := rootRetain(t, c, "late-call", "owner", false)
	rootReady(t, lease)
	callDone := make(chan error, 1)
	go func() {
		_, err := lease.(interface {
			Call(context.Context, string, []any) (any, error)
		}).Call(context.Background(), "prompt", []any{"normal", map[string]any{"text": "hello"}})
		callDone <- err
	}()
	rootAwait(t, started, "old call entered")
	replaceCatalogBackendForGenerationTest(c, &dsh.Client{}, newBackend)
	unblockOnce.Do(func() { close(unblock) })
	select {
	case err := <-callDone:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("late call error=%v, want context canceled", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("late call did not settle")
	}
	snapshot := lease.Snapshot()
	if snapshot["promptAttempted"] == true || snapshot["promptError"] != nil || snapshot["awaitingFirstTurn"] == true {
		t.Fatalf("late call changed prompt state after replacement: %v", snapshot)
	}
	lease.Release()
}

// An unchanged Client identity is deliberately a no-op even if a caller builds
// another backend wrapper around it.
func TestNativeSessionCatalogSameClientReplacementIsNoop(t *testing.T) {
	oldBackend := &rootSessionBackend{call: func(context.Context, string, string, []any) (any, error) { return "old", nil }}
	otherBackend := &rootSessionBackend{call: func(context.Context, string, string, []any) (any, error) { return "other", nil }}
	client := &dsh.Client{}
	c := rootCatalog(t, oldBackend)
	replaceCatalogBackendForGenerationTest(c, client, oldBackend)
	lease := rootRetain(t, c, "same-client", "owner", false)
	rootReady(t, lease)
	replaceCatalogBackendForGenerationTest(c, client, otherBackend)
	result, err := lease.(interface {
		Call(context.Context, string, []any) (any, error)
	}).Call(context.Background(), "probe", nil)
	if err != nil {
		t.Fatal(err)
	}
	value, _ := result.(map[string]any)
	if value["ok"] != true || value["value"] != "old" {
		t.Fatalf("same-client backend changed: %v", result)
	}
	lease.Release()
}

// A nil transition retires the live connection; a later non-nil Client can
// restore it for the same retained lease.
func TestNativeSessionCatalogNilBackendTransitionCanReconnect(t *testing.T) {
	oldConn := rootConnection(rootWireSnapshot(1, 1, false))
	newConn := rootConnection(rootWireSnapshot(2, 2, false))
	newConnected := make(chan struct{}, 1)
	oldBackend := &rootSessionBackend{connect: func(context.Context, string) (nativeSessionConnection, error) { return oldConn, nil }}
	newBackend := &rootSessionBackend{connect: func(context.Context, string) (nativeSessionConnection, error) {
		newConnected <- struct{}{}
		return newConn, nil
	}}
	c := rootCatalog(t, oldBackend)
	replaceCatalogBackendForGenerationTest(c, &dsh.Client{}, oldBackend)
	lease := rootRetain(t, c, "nil-transition", "owner", true)
	rootReady(t, lease)
	replaceCatalogBackendForGenerationTest(c, nil, nil)
	rootAwait(t, oldConn.closed, "connection closed on nil backend")
	replaceCatalogBackendForGenerationTest(c, &dsh.Client{}, newBackend)
	select {
	case <-newConnected:
	case <-time.After(3 * time.Second):
		t.Fatal("nil-to-client transition did not reconnect")
	}
	rootReady(t, lease)
	rootEventually(t, "replacement snapshot", func() bool {
		got := rootSeqs(lease.Events().Snapshot())
		return len(got) == 1 && got[0] == 2
	})
	if got := rootSeqs(lease.Events().Snapshot()); len(got) != 1 || got[0] != 2 {
		t.Fatalf("reconnected snapshot=%v, want [2]", got)
	}
	lease.Release()
}

// AfterFunc stops construction after the backend snapshot and before the scope
// is registered, without replacing the Registry or observable implementations.
type nativeMaterializationBarrierContext57 struct {
	context.Context
	entered chan struct{}
	resume  <-chan struct{}
	once    sync.Once
}

// Hide the underlying cancelCtx so context.AfterFunc uses the barrier method.
func (c *nativeMaterializationBarrierContext57) Value(any) any { return nil }

func (c *nativeMaterializationBarrierContext57) AfterFunc(f func()) func() bool {
	c.once.Do(func() {
		close(c.entered)
		<-c.resume
	})
	return context.AfterFunc(c.Context, f)
}

func TestNativeSessionScopeMaterializationCallbacksCanReadCatalog(t *testing.T) {
	for _, name := range []string{"backend-change", "scope-opened"} {
		t.Run(name, func(t *testing.T) {
			oldConn := rootConnection(rootWireSnapshot(1, 1, false))
			newConn := rootConnection(rootWireSnapshot(7, 8, false))
			oldBackend := &rootSessionBackend{connect: func(context.Context, string) (nativeSessionConnection, error) {
				return oldConn, nil
			}}
			newBackend := &rootSessionBackend{connect: func(context.Context, string) (nativeSessionConnection, error) {
				return newConn, nil
			}}
			c := rootCatalog(t, oldBackend)
			replaceCatalogBackendForGenerationTest(c, &dsh.Client{}, oldBackend)
			resume := make(chan struct{})
			var resumeOnce sync.Once
			release := func() { resumeOnce.Do(func() { close(resume) }) }
			defer release()
			barrier := &nativeMaterializationBarrierContext57{Context: c.ctx, entered: make(chan struct{}), resume: resume}
			c.ctx = barrier
			c.rows = []map[string]any{{"id": "s1", "title": "One"}}

			listed := make(chan map[string]any, 1)
			stop := c.Subscribe(func() {
				snapshot := c.ListSnapshot()
				select {
				case listed <- snapshot:
				default:
				}
			})
			t.Cleanup(stop)
			opened := make(chan struct{}, 1)
			if name == "scope-opened" {
				// This existing callback also must run outside Registry.mu.
				c.scopeOpened = func(*nativeSessionScope) {
					_ = c.ListSnapshot()
					select {
					case opened <- struct{}{}:
					default:
					}
				}
			}

			returned := make(chan nativeplugin.SessionLease, 1)
			failed := make(chan error, 1)
			go func() {
				lease, err := c.Retain("s1", "materialization-callback", true, nil)
				if err != nil {
					failed <- err
					return
				}
				returned <- lease
			}()
			rootAwait(t, barrier.entered, "constructor after backend snapshot")
			replaceCatalogBackendForGenerationTest(c, &dsh.Client{}, newBackend)
			release()

			var lease nativeplugin.SessionLease
			select {
			case lease = <-returned:
			case err := <-failed:
				t.Fatal(err)
			case <-time.After(3 * time.Second):
				// No Release cleanup may wait on the blocked Registry mutex.
				t.Fatal("Retain blocked during materialization callback")
			}
			t.Cleanup(lease.Release)
			rootReady(t, lease)
			rootAssertSeqs(t, lease, 7, 8)
			select {
			case snapshot := <-listed:
				ids, _ := snapshot["ids"].([]any)
				if len(ids) != 1 || ids[0] != "s1" {
					t.Fatalf("list callback snapshot=%v, want s1", snapshot)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("catalog subscriber did not finish synchronous ListSnapshot")
			}
			if name == "scope-opened" {
				rootAwait(t, opened, "scopeOpened synchronous ListSnapshot")
			}
		})
	}
}

type nativeGenerationSlowClose57 struct {
	*rootSessionConnection
	entered chan struct{}
	resume  <-chan struct{}
	once    sync.Once
}

func (c *nativeGenerationSlowClose57) Close() error {
	c.once.Do(func() { close(c.entered) })
	<-c.resume
	return c.rootSessionConnection.Close()
}

func TestNativeSessionScopeReplacementLateConnectSlowCloseDoesNotBlock(t *testing.T) {
	connectEntered := make(chan struct{}, 1)
	connectResume := make(chan struct{})
	closeResume := make(chan struct{})
	var connectOnce, closeOnce sync.Once
	releaseConnect := func() { connectOnce.Do(func() { close(connectResume) }) }
	releaseClose := func() { closeOnce.Do(func() { close(closeResume) }) }
	defer func() { releaseConnect(); releaseClose() }()
	oldConn := &nativeGenerationSlowClose57{
		rootSessionConnection: rootConnection(rootWireSnapshot(900, 900, false)),
		entered:               make(chan struct{}),
		resume:                closeResume,
	}
	newConn := rootConnection(rootWireSnapshot(7, 8, false))
	newConnected := make(chan struct{}, 1)
	oldBackend := &rootSessionBackend{connect: func(context.Context, string) (nativeSessionConnection, error) {
		select {
		case connectEntered <- struct{}{}:
		default:
		}
		<-connectResume
		return oldConn, nil
	}}
	newBackend := &rootSessionBackend{connect: func(context.Context, string) (nativeSessionConnection, error) {
		select {
		case newConnected <- struct{}{}:
		default:
		}
		return newConn, nil
	}}
	c := rootCatalog(t, oldBackend)
	replaceCatalogBackendForGenerationTest(c, &dsh.Client{}, oldBackend)
	lease := rootRetain(t, c, "s1", "late-connect-slow-close", true)
	rootAwait(t, connectEntered, "old Connect entered")
	replaceCatalogBackendForGenerationTest(c, &dsh.Client{}, newBackend)
	releaseConnect()
	rootAwait(t, oldConn.entered, "stale connection Close entered")

	// A replacement must become usable while retiring the old resource is blocked.
	rootAwait(t, newConnected, "replacement Connect while stale Close is blocked")
	rootReady(t, lease)
	rootAssertSeqs(t, lease, 7, 8)
	releaseClose()
	rootAwait(t, oldConn.closed, "stale connection Close completed")
}

var _ nativeSessionsBackend = (*rootSessionBackend)(nil)
