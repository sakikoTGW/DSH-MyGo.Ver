package app

import (
	"context"
	"dsh-mygo/internal/host/dsh"
	"errors"
)

// startProjectRuntime runs on the UI owner. Foreground and plugin navigation
// share this one startup and the existing project runtime table.
func (a *desktop) startProjectRuntime(path string, aliases ...string) (*projectRuntime, error) {
	if path == "" {
		return nil, errors.New("Workspace directory is required")
	}
	if a.hostsAreClosing() {
		return nil, errors.New("Host is stopping for restart")
	}
	if runtime := a.runtimes[path]; runtime != nil {
		return runtime, nil
	}
	// Shared mode reuses a Host even during its cold start. An isolated workspace can only
	// reuse its own runtime, including a startup already in progress.
	if a.isolateWorkspaces {
		aliases = nil
	}
	var shared *projectRuntime
	for _, existing := range a.runtimes {
		if !a.isolateWorkspaces && existing.client != nil {
			shared = existing
			break
		}
		if !a.isolateWorkspaces && existing.ready != nil {
			shared = existing
		}
	}
	if shared != nil {
		a.runtimes[path] = shared
		for _, alias := range aliases {
			a.runtimes[alias] = shared
		}
		return shared, nil
	}
	config, err := loadHostApplicationConfig(a.stateDir)
	if err != nil {
		return nil, err
	}
	if a.runtimes == nil {
		a.runtimes = map[string]*projectRuntime{}
	}
	if a.running == nil {
		a.running = map[string]bool{}
	}
	if a.sending == nil {
		a.sending = map[string]bool{}
	}
	if a.pending == nil {
		a.pending = map[string]*interaction{}
	}
	runtime := &projectRuntime{active: map[string]struct{}{}, ready: make(chan struct{}), startupErr: context.Canceled}
	a.runtimes[path] = runtime
	for _, alias := range aliases {
		a.runtimes[alias] = runtime
	}
	cfg := a.workspaceHostConfig(path, false)
	cfg.HeapMB, cfg.ProxyURL = config.HeapMB, config.ProxyURL
	cfg.OnStartup = func(progress dsh.StartupProgress) {
		a.updateRuntimeUI(func() {
			if a.runtimes[path] == runtime && runtime.client == nil {
				runtime.startupPhase = progress.Phase
			}
		})
	}
	missing := a.runtimeMissing()
	a.hostStarts.Add(1)
	go func() {
		defer a.hostStarts.Done()
		defer close(runtime.ready)
		ctx, cancel := context.WithTimeout(a.appContext(), dsh.StartupTimeout)
		defer cancel()
		var client *dsh.Client
		err := missing
		if err == nil {
			client, err = dsh.New(ctx, cfg)
		}
		installed := false
		a.onRuntimeUI(func() {
			if a.appContext().Err() != nil || a.hostsAreClosing() || a.runtimes[path] != runtime {
				return
			}
			runtime.startupErr = err
			selected := a.runtimes[a.project.Path] == runtime
			if err != nil {
				a.detachProjectRuntime(runtime)
				if selected {
					a.connecting = false
					a.failAdministration(err)
					// Provisioning owns its progress and failure notice. This
					// startup future may settle after the download already failed.
					var missing runtimeMissingError
					if !errors.As(err, &missing) || !missing.provisioning {
						a.notice = hostStartFailureNotice(err)
						a.startupHelp = startupRecoveryFor(err, cfg.NodePath, a.notice)
					}
				}
			} else {
				installed = true
				runtime.client = client
				go a.follow(path, runtime)
				if selected {
					a.client, a.connecting = client, false
					a.finishStartupRecovery()
					// Ask this Host for the real catalog before queuing history and
					// waiting for the first connected frame to draw the picker.
					a.loadModelCatalog()
					a.bindAdministration(client)
					a.publishNativeRemoteGeneration()
					a.refreshNativeSessionCatalog()
					a.loadProject()
					a.trackAppLaunch()
				}
			}
			a.refreshNativeWorkspaces()
			if a.window != nil {
				a.window.Invalidate()
			}
		})
		if client != nil && !installed {
			_ = client.Close()
		}
	}()
	return runtime, nil
}

// detachProjectRuntime removes every workspace binding for this startup or client.
func (a *desktop) detachProjectRuntime(runtime *projectRuntime) []string {
	var paths []string
	for path, owner := range a.runtimes {
		if owner == runtime {
			delete(a.runtimes, path)
			paths = append(paths, path)
		}
	}
	return paths
}

// runtimeMissingError is the startup failure of a shell that found no kernel:
// the bare exe copied without the release bundle's runtime folder, on a
// machine with no installed DSH. Its text tells the user what to download.
type runtimeMissingError struct {
	text         string
	provisioning bool
}

func (e runtimeMissingError) Error() string { return e.text }

// runtimeMissing runs on the UI owner, where the locale is read.
func (a *desktop) runtimeMissing() error {
	if a.runtimeDir != "" {
		return nil
	}
	// A released shell downloads the kernel its channel publishes and restarts
	// with it; only a build without a feed keeps the manual instructions.
	if a.startRuntimeProvisioning() {
		return runtimeMissingError{text: nativeDesktopText(a.nativeLocale(), "runtimePreparing"), provisioning: true}
	}
	return runtimeMissingError{text: nativeDesktopText(a.nativeLocale(), "runtimeMissing")}
}

func hostStartFailureNotice(err error) string {
	var missing runtimeMissingError
	if errors.As(err, &missing) {
		return missing.text
	}
	return "DSH 启动失败。" + err.Error()
}

// prepareNativeWorkspaceHost captures a project-specific future on the UI
// thread. Worker cancellation cancels only that waiter, never the shared Host.
func (a *desktop) prepareNativeWorkspaceHost(path string) func(context.Context) (*dsh.Client, error) {
	runtime, err := a.startProjectRuntime(path)
	if err != nil {
		return func(context.Context) (*dsh.Client, error) { return nil, err }
	}
	ready := runtime.ready
	client := runtime.client
	return func(ctx context.Context) (*dsh.Client, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if client != nil {
			return client, nil
		}
		if ready == nil {
			return nil, errors.New("Workspace Host has no active startup")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ready:
		}
		if runtime.startupErr != nil {
			return nil, runtime.startupErr
		}
		if runtime.client == nil {
			return nil, errors.New("Workspace Host closed before it could be installed")
		}
		return runtime.client, nil
	}
}

func (a *desktop) updateRuntimeUI(fn func()) {
	a.onRuntimeUI(func() {
		fn()
		if a.window != nil {
			a.window.Invalidate()
		}
	})
}
