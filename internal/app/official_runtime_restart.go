package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo"
)

func (a *desktop) hostsAreClosing() bool {
	a.restartMu.Lock()
	defer a.restartMu.Unlock()
	return a.hostsClosing
}

func (a *desktop) onRuntimeUI(fn func()) {
	if a.runtimeUI != nil {
		a.runtimeUI(fn)
		return
	}
	if a.window == nil {
		fn()
		return
	}
	mygo.RunOnMain(fn)
}

// shutdownHostsForRestart runs off the UI thread and waits for every owned Host
// process, including a startup that was in flight when shutdown began.
func (a *desktop) shutdownHostsForRestart() error {
	var hosts []*dsh.Client
	snapshotted := false
	a.onRuntimeUI(func() {
		a.restartMu.Lock()
		if a.hostsClosing {
			hosts = append(hosts, a.restartClients...)
			a.restartMu.Unlock()
			snapshotted = true
			return
		}
		a.hostsClosing = true
		a.restartMu.Unlock()
		hosts = a.connectedHosts()
		a.restartClients = hosts
		a.client, a.admin.client = nil, nil
		a.admin.epoch++
		a.admin.connecting = false
		queued := a.admin.queue
		a.admin.queue = nil
		a.runtimes = make(map[string]*projectRuntime)
		a.connecting, a.opening, a.stopping = false, false, false
		a.selectRevision++
		a.refreshNativeSessionCatalog()
		for _, request := range queued {
			if request.done != nil {
				request.done(nil, errors.New("Host is stopping for restart"))
			}
		}
		snapshotted = true
	})
	if !snapshotted {
		return errors.New("the application closed before Host shutdown")
	}

	errs := make(chan error, len(hosts))
	for _, client := range hosts {
		go func(client *dsh.Client) {
			closeErr := client.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := client.WaitClosed(ctx); err != nil {
				errs <- errors.Join(closeErr, fmt.Errorf("Host process did not exit: %w", err))
				return
			}
			errs <- nil
		}(client)
	}
	var result error
	for range hosts {
		result = errors.Join(result, <-errs)
	}
	a.hostStarts.Wait()
	return result
}

// restoreHostsAfterRestartFailure reconnects only after the prior processes have
// exited. The selected project and session remain owned by the existing window.
func (a *desktop) restoreHostsAfterRestartFailure() {
	a.onRuntimeUI(func() {
		for _, client := range a.restartClients {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if err := client.WaitClosed(ctx); err != nil {
				a.notice = "Host 进程尚未结束，无法重新连接。"
				return
			}
		}
		a.restartClients = nil
		a.restartMu.Lock()
		a.hostsClosing = false
		a.restartMu.Unlock()
		a.running, a.sending = make(map[string]bool), make(map[string]bool)
		a.pending = make(map[string]*interaction)
		a.requestedSession = a.sessionID
		if a.window != nil && a.ctx != nil && a.ctx.Err() == nil {
			a.reconnect()
		}
	})
}
