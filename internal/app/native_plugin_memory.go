package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"dsh-mygo/internal/plugins/nativeplugin"
)

const (
	memoryPluginName = "mygo.memory"
	memoryPluginDir  = "memory"
)

// The regular plugin VM starts after the window and may race the first Host.
// Read only this bundle's declarative contribution before starting either.
// No user-supplied command line, code or environment enters the Host.
func memoryPluginEnabled(stateDir string) bool {
	root := nativePluginStateDir(stateDir)
	if root == "" {
		return false
	}
	dir := filepath.Join(root, memoryPluginDir)
	if _, err := os.Lstat(filepath.Join(dir, nativePluginDisabledFile)); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	data, err := os.ReadFile(filepath.Join(dir, nativeplugin.IRFileName))
	if err != nil {
		return false
	}
	ir, err := nativeplugin.ParseIR(data)
	if err != nil || ir.Plugin.Name != memoryPluginName || ir.Plugin.Entry != nativeplugin.LogicFileName {
		return false
	}
	var declaration struct {
		Startup struct{ Host, FileResults string } `json:"mygoStartup"`
	}
	if json.Unmarshal(data, &declaration) != nil || declaration.Startup.Host != "compact-young-generation" || declaration.Startup.FileResults != "visible-rows" {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, nativeplugin.LogicFileName))
	return err == nil && info.Mode().IsRegular() && info.Size() != 0
}

func (a *desktop) searchMemoryEnabled() bool { return a.memoryPlugin }
