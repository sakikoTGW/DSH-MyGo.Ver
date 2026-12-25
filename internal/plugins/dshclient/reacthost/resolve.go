package reacthost

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func readFileText(path string) (string, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return string(data), true
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// resolveModule finds a module id the way Node does: relative paths against the
// requiring file, bare ids by walking up node_modules from the modules root.
func resolveModule(modulesRoot string, id string, fromDir string) (string, error) {
	fromDir = filepath.FromSlash(fromDir)
	if strings.HasPrefix(id, ".") || filepath.IsAbs(id) {
		base := id
		if !filepath.IsAbs(base) {
			base = filepath.Join(fromDir, id)
		}
		for _, candidate := range []string{base, base + ".js", base + ".json", filepath.Join(base, "index.js")} {
			if fileExists(candidate) {
				return candidate, nil
			}
		}
		return "", fmt.Errorf("cannot resolve %q from %q", id, fromDir)
	}
	parts := strings.SplitN(id, "/", 2)
	pkgName := parts[0]
	sub := ""
	if strings.HasPrefix(pkgName, "@") && len(parts) > 1 {
		subParts := strings.SplitN(parts[1], "/", 2)
		pkgName = parts[0] + "/" + subParts[0]
		if len(subParts) > 1 {
			sub = subParts[1]
		}
	} else if len(parts) > 1 {
		sub = parts[1]
	}
	dir := fromDir
	for {
		pkgPath := filepath.Join(dir, "node_modules", filepath.FromSlash(pkgName))
		if !dirExists(pkgPath) && filepath.Clean(dir) == filepath.Clean(modulesRoot) {
			// The modules root is itself a node_modules directory.
			pkgPath = filepath.Join(dir, filepath.FromSlash(pkgName))
		}
		if dirExists(pkgPath) {
			if sub != "" {
				candidate := filepath.Join(pkgPath, filepath.FromSlash(sub))
				for _, entry := range []string{candidate, candidate + ".js", filepath.Join(candidate, "index.js")} {
					if fileExists(entry) {
						return entry, nil
					}
				}
			}
			if data, ok := readFileText(filepath.Join(pkgPath, "package.json")); ok {
				var manifest struct {
					Main    string         `json:"main"`
					Exports map[string]any `json:"exports"`
				}
				if json.Unmarshal([]byte(data), &manifest) == nil {
					if sub != "" && manifest.Exports != nil {
						if entry, ok := manifest.Exports["./"+sub].(string); ok {
							if p := filepath.Join(pkgPath, entry); fileExists(p) {
								return p, nil
							}
						}
					}
					if manifest.Main != "" {
						if p := filepath.Join(pkgPath, filepath.FromSlash(manifest.Main)); fileExists(p) {
							return p, nil
						}
					}
					if p := filepath.Join(pkgPath, "index.js"); fileExists(p) {
						return p, nil
					}
				}
			}
		}
		if filepath.Clean(dir) == filepath.Clean(modulesRoot) {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("module %q not found from %q", id, fromDir)
}
