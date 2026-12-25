package app

import (
	"encoding/json"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
)

func TestPluginInventoryTimeoutWaitsForHostAndClearsOnResult(t *testing.T) {
	now := time.Now()
	a := &desktop{}
	var reply func(json.RawMessage, error)
	a.plugins.call = func(_, _ string, _ []any, done func(json.RawMessage, error)) { reply = done }
	a.loadPlugins()
	a.plugins.LoadingSince = now.Add(-20 * time.Second)
	a.checkPluginInventoryTimeout(now)
	if !a.plugins.Loading || a.plugins.Error != "" {
		t.Fatal("timed out while Host was connecting")
	}
	a.admin.client = &dsh.Client{}
	a.admin.connectedAt = now.Add(-3 * time.Second)
	a.checkPluginInventoryTimeout(now)
	if !a.plugins.Loading {
		t.Fatal("timed out before connected budget elapsed")
	}
	a.checkPluginInventoryTimeout(now.Add(6 * time.Second))
	if a.plugins.Loading || a.plugins.Error == "" {
		t.Fatal("connected request did not time out")
	}
	reply(json.RawMessage(`{"managementAvailable":false}`), nil)
	if a.plugins.Error != "" || a.plugins.Status != "unavailable" {
		t.Fatalf("unavailable result: %+v", a.plugins)
	}
}

func TestPluginInventorySuccessClearsTimeout(t *testing.T) {
	a := &desktop{}
	var callbacks []func(json.RawMessage, error)
	a.plugins.call = func(_, _ string, _ []any, done func(json.RawMessage, error)) { callbacks = append(callbacks, done) }
	a.loadPlugins()
	callbacks[0](json.RawMessage(`{"managementAvailable":true}`), nil)
	callbacks[1](json.RawMessage(`[]`), nil)
	a.plugins.Error = "插件清单读取超时"
	callbacks[2](json.RawMessage(`[]`), nil)
	if a.plugins.Error != "" || a.plugins.Status != "ready" {
		t.Fatalf("successful result: %+v", a.plugins)
	}
}
