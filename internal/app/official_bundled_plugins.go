package app

import (
	"embed"
	"os"
	"path/filepath"
)

// bundledPlugins carries the native plugins this shell ships by default. They are
// ordinary plugins in every other respect: the files land in
// `<stateDir>/native-plugins/<id>/` on first launch, where the user can edit,
// disable or delete them, and a plugin from the community uses the same layout.
//
//go:embed bundled-plugins
var bundledPlugins embed.FS

// installBundledNativePlugins copies the shipped plugins into the plugin
// directory once. An existing plugin directory is never overwritten, so a user's
// edit survives an upgrade.
func installBundledNativePlugins(stateDir string) {
	target := nativePluginStateDir(stateDir)
	if target == "" {
		return
	}
	entries, err := bundledPlugins.ReadDir("bundled-plugins")
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(target, entry.Name())
		if _, err := os.Stat(filepath.Join(dir, "plugin.ir.json")); err == nil {
			continue
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			continue
		}
		files, err := bundledPlugins.ReadDir("bundled-plugins/" + entry.Name())
		if err != nil {
			continue
		}
		for _, file := range files {
			if file.IsDir() {
				continue
			}
			data, err := bundledPlugins.ReadFile("bundled-plugins/" + entry.Name() + "/" + file.Name())
			if err != nil {
				continue
			}
			_ = os.WriteFile(filepath.Join(dir, file.Name()), data, 0o600)
		}
	}
}
