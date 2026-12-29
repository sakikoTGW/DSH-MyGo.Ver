package app

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"dsh-mygo/internal/host/dsh"
)

type adminRequest struct {
	service, method string
	args            []any
	done            func(json.RawMessage, error)
}

type administration struct {
	epoch       uint64
	client      *dsh.Client
	connectedAt time.Time
	connecting  bool
	queue       []adminRequest
	error       string
}

// adminCall dispatches only the official service contract supported by the
// native adapter. Session-owned operations stay with their workspace runtime.
func (a *desktop) adminCall(service, method string, args []any, done func(json.RawMessage, error)) {
	if a.hostsAreClosing() {
		if done != nil {
			done(nil, fmt.Errorf("Host is stopping for restart"))
		}
		return
	}
	request := adminRequest{service, method, args, done}
	switch service {
	case "session", "schedule", "modelSelection", "permissions", "agentPreset", "permissionPresets", "agentPresets", "subagent", "subagents", "jobs", "fileUploads":
		if a.client == nil {
			done(nil, fmt.Errorf("请先打开工作区，等待 DSH 连接完成"))
			return
		}
		a.runAdminRequest(a.client, request)
	default:
		if a.admin.client != nil {
			a.runAdminRequest(a.admin.client, request)
			return
		}
		a.admin.queue = append(a.admin.queue, request)
		if !a.admin.connecting {
			a.connectAdministration()
		}
	}
}

// Management is a role of the selected workspace connection. Requests made
// while the window is opening join the same startup as the session list.
func (a *desktop) connectAdministration() {
	if a.hostsAreClosing() || a.appContext().Err() != nil || shellWindow.quitting() || a.admin.connecting || a.admin.client != nil {
		return
	}
	if a.client != nil {
		a.bindAdministration(a.client)
		return
	}
	if a.ctx == nil || a.window == nil || a.project.Path == "" {
		a.failAdministration(fmt.Errorf("管理运行时尚未初始化。"))
		return
	}
	a.admin.connecting, a.admin.error = true, ""
	if a.connecting {
		return
	}
	runtime, err := a.startProjectRuntime(a.project.Path)
	if err != nil {
		a.failAdministration(err)
		return
	}
	a.connecting = runtime.client == nil
	if runtime.client != nil {
		a.client = runtime.client
		a.bindAdministration(runtime.client)
	}
}

func (a *desktop) failAdministration(err error) {
	a.admin.connecting, a.admin.error = false, err.Error()
	queued := a.admin.queue
	a.admin.queue = nil
	for _, request := range queued {
		if request.done != nil {
			request.done(nil, err)
		}
	}
}

func (a *desktop) bindAdministration(client *dsh.Client) {
	if client == nil || client == a.admin.client {
		return
	}
	queued := a.admin.queue
	a.admin = administration{client: client, connectedAt: time.Now(), epoch: a.admin.epoch + 1}
	// An isolated workspace can remain alive in the background. Its watchers
	// publish their initial frames only once, even if this view is recreated.
	if r := a.runtimes[a.project.Path]; r != nil && r.client == client {
		if r.capabilities != nil {
			a.acceptAccountNoticeCapabilities(r.capabilities)
		}
		if r.connectors != nil {
			a.applyConnectorAccounts(r.connectors)
		}
	}
	for _, request := range queued {
		a.runAdminRequest(client, request)
	}
}

func (a *desktop) detachAdministration(client *dsh.Client) {
	if client == nil || client != a.admin.client {
		return
	}
	a.admin.client = nil
	a.settings.webProviders = nil
	a.admin.connecting = false
	a.admin.error = "与设置服务的连接已断开，请重试。"
	a.closePlatformView()
	a.disposeConnectorAccountUI()
	a.account.loaded = false
	a.account.error = a.admin.error
	a.accountStreamsFailed(json.RawMessage(`{"stream":"connection","code":"account/disconnected"}`))
}

// Only these services use the management dispatcher. Generic Remote, terminal,
// optional features and session operations keep their project restrictions.
func managementService(service string) bool {
	switch service {
	case "account", "credentials", "settings", "llm", "pluginInventory", "pluginManager", "pluginMarket", "connectorAccounts":
		return true
	}
	return false
}

func (a *desktop) runAdminRequest(client *dsh.Client, request adminRequest) {
	generation := a.workspaceGeneration
	call := client.Call
	if managementService(request.service) && client == a.admin.client {
		call = client.AdminCall
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 60*time.Second)
		defer cancel()
		raw, err := call(ctx, request.service, request.method, request.args...)
		if a.ctx.Err() != nil || request.done == nil {
			return
		}
		a.updateRuntimeUI(func() {
			if a.workspaceGeneration == generation {
				request.done(raw, err)
			}
		})
	}()
}

// A single reader owns Events(). Route global signals here before session
// handling so an install log, credential change or account update is seen once.
func (a *desktop) dispatchHostEvent(r *projectRuntime, event dsh.Event) {
	selected := r.client == a.client && r.client != nil
	if event.Type == "native/cua-preview" {
		if selected {
			a.handleComputerPreview(event)
		}
		return
	}
	if event.Type == "native/session-result" || event.Type == "native/session-start" {
		a.applyBackgroundActivity(r, event)
		return
	}
	switch event.Type {
	case "account-capabilities":
		r.capabilities = event.Raw
	case "connector-accounts":
		r.connectors = event.Raw
	}
	if !runtimeEventApplies(selected, event) {
		return
	}
	if selected && a.admin.client == r.client {
		switch event.Type {
		case "platform-invalidated":
			a.acceptPlatformEvent(r.client, event)
			return
		case "account-capabilities":
			a.acceptAccountNoticeCapabilities(event.Raw)
			return
		case "account-stream-failed":
			a.accountStreamsFailed(event.Raw)
			return
		case "account":
			a.account.loaded = true
			a.acceptAccount(event.Raw)
			return
		case "plugin-manager/changed", "plugin-manager/install-state", "plugin-manager/install-log", "plugin-market/changed":
			a.pluginsChanged(event.Type, event.Raw)
			return
		case "settings/document-updated":
			a.settingsDocumentChanged()
			return
		case "web/providers-changed":
			if catalog := a.settings.webProviders; catalog != nil {
				catalog.stale = true
			}
			return
		case "deepseek-account/session-expired":
			a.accountSessionExpired()
			return
		}
	}
	a.invalidateMentionIndexForEvent(r.client, event)
	a.applySessionEvent(r, event)
}
