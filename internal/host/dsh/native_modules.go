package dsh

import (
	"encoding/json"
	"sort"
)

// ModuleRelease is the release published by the official Host client module registry.
// A Client owns one Host process, so this identity is fixed at the ready handshake.
type ModuleRelease struct {
	Version string  `json:"version"`
	Commit  *string `json:"commit,omitempty"`
}

// PluginManagerAvailableAtStartup is only a routing hint. Each call still
// passes through the Host's current service and permission checks.
func (c *Client) PluginManagerAvailableAtStartup() bool {
	return c != nil && c.pluginManagerAvailable
}

// ModuleRelease returns this connection's booted Host identity. The second result
// is false only for a bridge predating release publication, never a disk estimate.
func (c *Client) ModuleRelease() (ModuleRelease, bool) {
	if c == nil || c.moduleRelease == nil {
		return ModuleRelease{}, false
	}
	release := *c.moduleRelease
	if release.Commit != nil {
		commit := *release.Commit
		release.Commit = &commit
	}
	return release, true
}

// ClientModules returns the sorted package ids whose client halves are active in
// this Host process. The bridge reports the official clientModules graph at the
// ready handshake and again on client-modules/changed.
func (c *Client) ClientModules() []string {
	if c == nil {
		return nil
	}
	c.moduleMu.RLock()
	defer c.moduleMu.RUnlock()
	modules := make([]string, 0, len(c.clientModules))
	for name := range c.clientModules {
		modules = append(modules, name)
	}
	sort.Strings(modules)
	return modules
}

// HasClientModule reports whether one package id is in the active graph. A nil
// client has no Host facts, so it reports false.
func (c *Client) HasClientModule(id string) bool {
	if c == nil || id == "" {
		return false
	}
	c.moduleMu.RLock()
	defer c.moduleMu.RUnlock()
	_, ok := c.clientModules[id]
	return ok
}

func (c *Client) setClientModules(modules []string) {
	if c == nil {
		return
	}
	current := make(map[string]struct{}, len(modules))
	for _, name := range modules {
		if name != "" {
			current[name] = struct{}{}
		}
	}
	c.moduleMu.Lock()
	c.clientModules = current
	c.moduleMu.Unlock()
}

func (c *Client) applyClientModulesEvent(raw []byte) {
	var update struct {
		Entries []string `json:"entries"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &update) != nil {
		return
	}
	c.setClientModules(update.Entries)
}
