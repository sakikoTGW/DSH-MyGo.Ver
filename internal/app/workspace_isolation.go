package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
)

const (
	isolationPluginName = "mygo.workspace-isolation"
	isolationPluginDir  = "workspace-isolation"
	isolationChoiceFile = ".mygo-isolation-v1"
)

// The old placeholder was automatically loaded. Its presence (or absence of
// .mygo-disabled) was never consent to switch data directories. Use a positive,
// versioned opt-in, read once before opening any store or starting either Host.
func workspaceIsolationEnabled(dir string) (bool, error) {
	data, err := os.ReadFile(filepath.Join(dir, isolationChoiceFile))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	switch string(data) {
	case "isolated\n":
		return true, nil
	case "shared\n":
		return false, nil
	default:
		return false, fmt.Errorf("工作区隔离配置无效，请检查 %s", filepath.Join(dir, isolationChoiceFile))
	}
}

func saveWorkspaceIsolation(dir string, enabled bool) error {
	mode := "shared\n"
	if enabled {
		mode = "isolated\n"
	}
	return writeStateFile(filepath.Join(dir, isolationChoiceFile), []byte(mode), 0600)
}

// The legacy migration scans runtimes/. Its inputs must never include the new
// homes. A digest of the canonical path avoids lossy session-directory keys.
func (a *desktop) sessionDataRoot() string {
	if !a.isolateWorkspaces {
		return a.stateDir
	}
	return filepath.Join(a.stateDir, "isolated-workspaces")
}

func (a *desktop) workspaceDataRoot(path string) string {
	if !a.isolateWorkspaces {
		return a.stateDir
	}
	key := filepath.Clean(path)
	if runtime.GOOS == "windows" {
		key = strings.ToLower(key)
	}
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(a.sessionDataRoot(), hex.EncodeToString(sum[:16]))
}

func (a *desktop) workspaceHome(path string) string {
	return runtimeStateDir(a.workspaceDataRoot(path), path)
}

func (a *desktop) workspaceAdminHome(path string) string {
	return filepath.Join(a.workspaceDataRoot(path), "admin")
}

func (a *desktop) workspaceHostConfig(path string, admin bool) dsh.Config {
	cfg := dsh.Config{
		RuntimeRoot: a.runtimeDir, NodePath: a.node, WorkingDirectory: path,
		StateDir: a.workspaceHome(path), ManagementStateDir: a.workspaceAdminHome(path),
		Administration: admin, Unified: !admin, PermissionMode: a.permissionMode,
		CompactYoungGeneration:     a.memoryPlugin && !admin,
		InheritProviderCredentials: a.providerEnv && !a.isolateWorkspaces,
	}
	if admin {
		cfg.StateDir = cfg.ManagementStateDir
	}
	return cfg
}

// Seed only the folder list on first use. Never give an isolated Host a
// shared session ID, draft, attachment, credential or pinned-session index.
// The original workspace.json stays intact for switching back.
func (a *desktop) openWorkspaceStore() (*workspace.Store, error) {
	path := filepath.Join(a.sessionDataRoot(), "workspace.json")
	if a.isolateWorkspaces {
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			shared, err := workspace.Open(filepath.Join(a.stateDir, "workspace.json"))
			if err != nil {
				return nil, err
			}
			seed := shared.Snapshot()
			for i, p := range seed.Projects {
				seed.Projects[i] = workspace.Project{Path: p.Path, Name: p.Name, CreatedAt: p.CreatedAt}
			}
			body, err := json.Marshal(seed)
			if err != nil {
				return nil, err
			}
			if err := writeStateFile(path, body, 0600); err != nil {
				return nil, err
			}
		}
	}
	return workspace.Open(path)
}

// A background project may still have a running task. Drop only its foreground
// bindings. The runtime table retains ownership of the single project Host.
func (a *desktop) switchWorkspaceServices(next *dsh.Client) {
	a.workspaceGeneration++
	a.shellEstablished = a.shellEstablished || a.client != nil
	a.client = next
	a.admin = administration{epoch: a.admin.epoch + 1}
	a.closePlatformView()
	a.disposeConnectorAccountUI()
	if a.account.timer != nil {
		a.account.timer.Stop()
	}
	a.resetAccountBonuses()
	a.resetAccountNotifications()
	a.account = accountState{publicUI: a.account.publicUI, detailsGeneration: a.account.detailsGeneration + 1}
	a.plugins = pluginState{Revision: a.plugins.Revision + 1, MarketRevision: a.plugins.MarketRevision + 1}
	// Keep desktop preferences, not the previous Host's settings document,
	// pending credential edits, model list or permission catalog.
	s := &a.settings
	*s = settingsState{
		revision: s.revision + 1, modelsRevision: s.modelsRevision + 1,
		modelsInitializeGeneration: s.modelsInitializeGeneration + 1,
		theme:                      s.theme, locale: s.locale, developerTools: s.developerTools,
		sessionNotifications: s.sessionNotifications,
		trajectoryAlways:     s.trajectoryAlways,
		updateChannel:        s.updateChannel, updateStatus: s.updateStatus, updateLatest: s.updateLatest, updateError: s.updateError,
		runtimeDirPreference: s.runtimeDirPreference, pendingRuntimeDir: s.pendingRuntimeDir,
		openInAppChoice: s.openInAppChoice, creationInfoDismissed: s.creationInfoDismissed,
	}
	a.modelEditor, a.modelPicker = modelEditorState{}, modelPickerState{}
	a.permissionGate, a.team = permissionGateState{}, teamState{}
	a.toolSchemas, a.toolSchemaLoading, a.toolSchemaError = nil, nil, nil
	if a.nativeConfigForms != nil {
		a.nativeConfigForms.changeWorkspace()
	}
	if a.account.publicUI != nil {
		a.publishAccountUI(true)
	}
	a.bindAdministration(next)
	a.publishNativeRemoteGeneration()
	invalidateHostCommands()
}
