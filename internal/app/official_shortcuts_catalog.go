package app

import "dsh-mygo/internal/core/shortcuts"

func officialShortcutDefinitions(platform string) []officialShortcutDefinition {
	if !mygoExtras {
		return shortcuts.Definitions(platform)
	}
	// A local MyGo command, alongside the unmodified DSH definitions.
	keys, _ := shortcuts.Normalize(&shortcuts.Binding{Code: "KeyB", Modifiers: []string{"primary", "shift"}}, platform)
	search, _ := shortcuts.Normalize(&shortcuts.Binding{Code: "KeyF", Modifiers: []string{"primary", "shift"}}, platform)
	return append(shortcuts.Definitions(platform), shortcuts.Definition{
		ID: "mygo.search", Label: "全局搜索", English: "Global search", Group: "application", Default: search,
	}, shortcuts.Definition{
		ID: "mygo.shelf", Label: "打开 Pocket", English: "Open Pocket", Group: "application", Default: keys,
	})
}
