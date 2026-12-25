package nativeplugin

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// load.go loads one plugin from disk: <dir>/plugin.ir.json and
// <dir>/logic.js, or the per-plugin directory a state root keeps
// (<stateDir>/native-plugins/<plugin>/).
//
// A damaged document, an unsupported version, or a missing logic module is a
// load failure with a code and a path; the application keeps running and shows
// the failure in its plugin list instead of crashing.

// File names a plugin directory carries.
const (
	IRFileName    = "plugin.ir.json"
	LogicFileName = "logic.js"
	// PluginsDirName is the subdirectory of a state root that holds plugins.
	PluginsDirName = "native-plugins"
)

// LoadFailure is one plugin that did not load, kept beside the ones that did.
type LoadFailure struct {
	Dir    string
	Plugin string
	Err    error
}

func (f LoadFailure) Error() string {
	return f.Dir + ": " + f.Err.Error()
}

// LoadDir loads one plugin directory.
func LoadDir(dir string, options Options) (*Runtime, error) {
	ir, source, document, err := readPlugin(dir)
	if err != nil {
		return nil, err
	}
	runtime, err := newRuntime(ir, source, options, document)
	if err != nil {
		return nil, err
	}
	runtime.pluginDir = dir
	return runtime, nil
}

// LoadDocument starts one plugin from an in-memory document and logic module, as
// LoadDir does for files. It reads the same extension members (per-slot dispatch
// options, declared services, static commands) out of the document bytes.
func LoadDocument(document, source []byte, options Options) (*Runtime, error) {
	ir, err := ParseIR(document)
	if err != nil {
		return nil, err
	}
	return newRuntime(ir, source, options, document)
}

// LoadFromStateDir loads <stateDir>/native-plugins/<plugin>/.
func LoadFromStateDir(stateDir, plugin string, options Options) (*Runtime, error) {
	if strings.TrimSpace(plugin) == "" {
		return nil, irError(CodeMissingPlugin, "plugin", "plugin directory name is required")
	}
	return LoadDir(filepath.Join(stateDir, PluginsDirName, plugin), options)
}

// LoadAll loads every plugin directory under <stateDir>/native-plugins. It
// returns the instances that loaded and one failure per plugin that did not, so
// one broken plugin never hides the others.
func LoadAll(stateDir string, options Options) ([]*Runtime, []LoadFailure) {
	if options.Host.CommandRegistrations == nil {
		options.Host.CommandRegistrations = &CommandRegistrations{}
	}
	root := filepath.Join(stateDir, PluginsDirName)
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, []LoadFailure{{Dir: root, Err: &Error{Code: CodeLoadFile, Path: root, Detail: err.Error()}}}
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	runtimes := make([]*Runtime, 0, len(names))
	failures := make([]LoadFailure, 0)
	for _, name := range names {
		dir := filepath.Join(root, name)
		runtime, err := LoadDir(dir, options)
		if err != nil {
			failures = append(failures, LoadFailure{Dir: dir, Plugin: name, Err: err})
			continue
		}
		runtimes = append(runtimes, runtime)
	}
	return runtimes, failures
}

// readPlugin reads and validates one plugin directory.
func readPlugin(dir string) (*IR, []byte, []byte, error) {
	irPath := filepath.Join(dir, IRFileName)
	document, err := os.ReadFile(irPath)
	if err != nil {
		return nil, nil, nil, &Error{Code: CodeLoadFile, Path: irPath, Detail: err.Error()}
	}
	ir, err := ParseIR(document)
	if err != nil {
		return nil, nil, nil, err
	}
	logicPath := filepath.Join(dir, ir.Plugin.Entry)
	source, err := os.ReadFile(logicPath)
	if err != nil {
		return nil, nil, nil, &Error{Code: CodeLoadFile, Path: logicPath, Detail: err.Error()}
	}
	return ir, source, document, nil
}

// Reload replaces the document and logic module of a running instance, as a
// plugin update does, keeping the host services and the slot registrations the
// caller owns.
func (r *Runtime) Reload(dir string) error {
	ir, source, document, err := readPlugin(dir)
	if err != nil {
		return err
	}
	if err := r.reload(ir, source, document); err != nil {
		return err
	}
	r.mu.Lock()
	r.pluginDir = dir
	r.mu.Unlock()
	return nil
}
