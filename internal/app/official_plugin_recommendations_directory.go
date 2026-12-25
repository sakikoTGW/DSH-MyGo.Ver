package app

import (
	"encoding/json"
	"strings"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// pluginCardDirectory is the current Host description for one logged card.
type pluginCardDirectory struct {
	State       string
	Reason      string
	Title       pluginText
	Description pluginText
	Enabled     bool
	Client      *dsh.Client
	Phase       string
	Revision    uint64
}

func (a *desktop) loadPluginCardDirectory(card actionCard, draft *actionCardDraft) {
	lookup := &pluginCardDirectory{State: "loading", Client: a.client, Phase: draft.Decision, Revision: a.plugins.Revision}
	draft.PluginDirectory = lookup
	a.callActionCardHost("pluginRecommendations", "describe", []any{a.sessionID, card.ID}, func(raw json.RawMessage, err error) {
		if draft.PluginDirectory != lookup {
			return
		}
		if err != nil {
			lookup.State = "error"
			return
		}
		var result struct {
			Status      string
			Reason      string
			Title       pluginText
			Description pluginText
			Enabled     *bool
		}
		if json.Unmarshal(raw, &result) != nil {
			lookup.State = "error"
			return
		}
		switch result.Status {
		case "available", "installable":
			// An uninstalled official connector has catalog text but no enabled flag.
			if (result.Status == "available" && result.Enabled == nil) || strings.TrimSpace(result.Title.text()) == "" {
				lookup.State = "error"
				return
			}
			lookup.State, lookup.Title, lookup.Description = result.Status, result.Title, result.Description
			lookup.Enabled = result.Status == "available" && *result.Enabled
		case "refused":
			lookup.State, lookup.Reason = "refused", result.Reason
		default:
			lookup.State = "error"
		}
	})
}

func (a *desktop) openPluginCardDetails(bundle pluginBundle) {
	found := false
	for index := range a.plugins.Bundles {
		if a.plugins.Bundles[index].Name == bundle.Name {
			a.plugins.Bundles[index] = bundle
			found = true
			break
		}
	}
	if !found {
		a.plugins.Bundles = append(a.plugins.Bundles, bundle)
	}
	a.plugins.Detail = bundle.Name
	a.plugins.Scroll = ui.ScrollState{}
	a.panel = "plugins"
}

func (a *desktop) loadPluginRecommendationDetails(name string) {
	if bundle := a.plugins.bundle(name); bundle != nil {
		a.openPluginCardDetails(*bundle)
		return
	}
	a.pluginCall("pluginManager", "listBundles", nil, func(raw json.RawMessage, err error) {
		if err != nil {
			return
		}
		var bundles []pluginBundle
		if pluginDecode(raw, &bundles) != nil {
			return
		}
		for _, bundle := range bundles {
			if bundle.Name == name {
				a.openPluginCardDetails(bundle)
				return
			}
		}
	})
}
