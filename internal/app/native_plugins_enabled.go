package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"dsh-mygo/internal/plugins/nativeplugin"
)

// Keep the opt-out with the installed copy. Neither the bundle installer nor
// a modules refresh should ever execute a disabled plugin just to list it.
const nativePluginDisabledFile = ".mygo-disabled"

type nativePluginSummary struct {
	Name, Title, Description, DescriptionEN, Icon string
	HasSettings                                   bool
}

type nativePluginIndex struct {
	Dirs     map[*nativeplugin.Runtime]string
	Disabled map[string]nativePluginSummary
}

func nativePluginSummaryFor(runtime *nativeplugin.Runtime) nativePluginSummary {
	info := nativePluginSummary{Name: runtime.PluginName(), Title: nativePluginDisplayTitle(runtime)}
	for _, slot := range runtime.Slots() {
		if info.Icon == "" {
			info.Icon = strings.TrimSpace(slot.Icon)
		}
		if slot.Name == mygoFeatureSlot {
			info.HasSettings = true
		}
		if info.Description == "" && slot.Description != "" {
			info.Description, info.DescriptionEN = slot.Description, slot.DescriptionEN
		}
	}
	return info
}

func nativePluginScan(root string) ([]string, map[string]nativePluginSummary, error) {
	entries, err := os.ReadDir(root)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}
	var active []string
	disabled := make(map[string]nativePluginSummary)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		if entry.Name() == isolationPluginDir {
			enabled, err := workspaceIsolationEnabled(dir)
			if err != nil {
				return nil, nil, err
			}
			if enabled {
				active = append(active, dir)
			} else {
				disabled[dir] = nativePluginSummary{Name: isolationPluginName, Title: "工作区隔离", HasSettings: true}
			}
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, nativePluginDisabledFile))
		if errors.Is(err, os.ErrNotExist) {
			active = append(active, dir)
			continue
		}
		// Even an unreadable marker is an opt-out. Its payload supplies only
		// display metadata. The path always comes from the installed directory.
		var info nativePluginSummary
		if err != nil || json.Unmarshal(data, &info) != nil || info.Title == "" {
			info = nativePluginSummary{Name: entry.Name(), Title: entry.Name()}
		}
		disabled[dir] = info
	}
	return active, disabled, nil
}

func (a *desktop) attachNativePlugin(runtime *nativeplugin.Runtime, dir string) {
	state := &a.nativePlugins
	state.Runtimes = append(state.Runtimes, runtime)
	state.Dirs[runtime] = dir
	state.Revisions[runtime] = nativeModulesRevision(dir)
	state.SlotCleanups[runtime] = runtime.RegisterSlots()
	runtime.SetSession(a.sessionID)
	a.bindNativePluginStoreScopes(runtime)
}

func (state *nativePluginsState) detachNativePlugin(runtime *nativeplugin.Runtime) {
	if cleanup := state.SlotCleanups[runtime]; cleanup != nil {
		cleanup()
	}
	delete(state.SlotCleanups, runtime)
	delete(state.Dirs, runtime)
	delete(state.Revisions, runtime)
	delete(state.ReloadErrors, runtime)
	delete(state.Reloading, runtime)
	_ = runtime.Close()
}

// Change only this native instance. DSH profile bundles have their own Host
// switch. A failed write or failed activation leaves the old selection intact.
func (a *desktop) setNativePluginEnabled(dir string, enabled bool) error {
	state := &a.nativePlugins
	if dir == "" || state.Loading {
		return errors.New("插件目录暂不可用")
	}
	modules := a.nativeModulesFace()
	if !modules.observeRelease() {
		return errors.New("插件版本已变更，请刷新后重试")
	}
	if enabled {
		info, ok := state.Disabled[dir]
		if !ok {
			return nil
		}
		runtime, err := nativeplugin.LoadDir(dir, nativeplugin.Options{Host: a.nativePluginHostServices(), Session: nativePluginSessionID(a.sessionID)})
		if err != nil {
			return err
		}
		if filepath.Base(dir) == isolationPluginDir && runtime.PluginName() != isolationPluginName {
			_ = runtime.Close()
			return errors.New("工作区隔离插件标识不匹配")
		}
		if filepath.Base(dir) == memoryPluginDir && runtime.PluginName() != memoryPluginName {
			_ = runtime.Close()
			return errors.New("内存优化插件标识不匹配")
		}
		if err := saveNativePluginActivation(dir, info, true); err != nil {
			_ = runtime.Close()
			return err
		}
		delete(state.Disabled, dir)
		a.attachNativePlugin(runtime, dir)
	} else {
		i := slices.IndexFunc(state.Runtimes, func(r *nativeplugin.Runtime) bool { return state.Dirs[r] == dir })
		if i < 0 {
			return nil
		}
		runtime := state.Runtimes[i]
		info := nativePluginSummaryFor(runtime)
		if err := saveNativePluginActivation(dir, info, false); err != nil {
			return err
		}
		state.Disabled[dir] = info
		state.Runtimes = slices.Delete(state.Runtimes, i, i+1)
		state.detachNativePlugin(runtime)
	}
	a.syncNativeRightbarTab()
	modules.publishState()
	return nil
}

func saveNativePluginActivation(dir string, info nativePluginSummary, enabled bool) error {
	if filepath.Base(dir) == isolationPluginDir {
		return saveWorkspaceIsolation(dir, enabled)
	}
	marker := filepath.Join(dir, nativePluginDisabledFile)
	if enabled {
		if err := os.Remove(marker); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(info)
	if err != nil {
		return err
	}
	return writeStateFile(marker, data, 0600)
}
