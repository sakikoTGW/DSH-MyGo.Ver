// Command check-architecture enforces the repository's package boundaries.
package main

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const module = "dsh-mygo/"

// families lists every package family under internal/. A new top-level
// directory must be registered here on purpose: the gate fails on anything
// unlisted rather than letting an unreviewed family grow its own rules.
var families = map[string]bool{
	"app": true, "core": true, "features": true, "host": true,
	"plugins": true, "ui": true, "platform": true, "testsupport": true,
	// importer reads DSH homes and plans an import. It is a standalone
	// utility: standard library plus its own decoding dependency.
	"importer": true,
	// sessionlog decodes one stored Session log for the read-only history
	// fallback. It knows the log format, not the application.
	"sessionlog": true,
}

var sourceRoots = map[string]bool{
	"cmd": true, "internal": true, "packages": true, "assets": true,
	"testdata": true, "tools": true, "scripts": true,
}

func main() {
	if err := check("."); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("GREEN architecture")
}

// importViolation checks both production and test files, including inactive
// build-tag variants, so platform-specific code cannot hide a reverse dependency.
func importViolation(source, target string) string {
	source = filepath.ToSlash(source)
	if !strings.HasPrefix(target, module) {
		if strings.HasPrefix(source, "internal/core/") || strings.HasPrefix(source, "internal/platform/") {
			if strings.Contains(strings.Split(target, "/")[0], ".") {
				return "core and platform packages depend only on the standard library and their own family"
			}
		}
		return ""
	}
	local := strings.TrimPrefix(target, module)
	if local == "internal/app" || strings.HasPrefix(local, "internal/app/") {
		if !strings.HasPrefix(source, "cmd/") && !strings.HasPrefix(source, "internal/app/") {
			return "only the command entry may import the application assembly"
		}
	}
	for _, family := range []string{"core", "platform"} {
		if strings.HasPrefix(source, "internal/"+family+"/") && !strings.HasPrefix(local, "internal/"+family+"/") {
			return family + " may import only its own family and the standard library"
		}
	}
	for _, family := range []string{"host", "ui", "plugins"} {
		if !strings.HasPrefix(source, "internal/"+family+"/") {
			continue
		}
		if strings.HasPrefix(local, "internal/features/") {
			return family + " cannot depend on application features"
		}
		if family == "host" && (strings.HasPrefix(local, "internal/ui/") || strings.HasPrefix(local, "internal/plugins/")) {
			return "host protocol packages cannot depend on rendering or plugin consumers"
		}
		if family == "ui" && strings.HasPrefix(local, "internal/host/") {
			return "shared UI cannot depend on host services"
		}
	}
	// Plugin categories are separate ownership layers. DSH client adapters
	// translate Host client contracts, the native runtime executes MyGo Plugin
	// packages, and MyGo Core features consume only the shared contracts.
	if strings.HasPrefix(source, "internal/plugins/dshclient/") && withinPackage(local, "internal/plugins/nativeplugin") {
		return "DSH client adapters cannot depend on the native plugin runtime"
	}
	if strings.HasPrefix(source, "internal/plugins/nativeplugin/") && withinPackage(local, "internal/plugins/dshclient") {
		return "the native plugin runtime cannot depend on DSH client adapters"
	}
	if strings.HasPrefix(source, "internal/features/") && (withinPackage(local, "internal/plugins/nativeplugin") || withinPackage(local, "internal/plugins/dshclient")) {
		return "MyGo Core features cannot depend on plugin runtimes; use internal/plugins/shared contracts"
	}
	return ""
}

func withinPackage(path, pkg string) bool {
	return path == pkg || strings.HasPrefix(path, pkg+"/")
}

func check(root string) error {
	var violations []string
	internal, err := os.ReadDir(filepath.Join(root, "internal"))
	if err != nil {
		return err
	}
	for _, entry := range internal {
		if !entry.IsDir() || !families[entry.Name()] {
			violations = append(violations, "internal/"+entry.Name()+": unknown architectural family")
		}
	}
	files := 0
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if relative == "." {
				return nil
			}
			// Hidden working directories, dependencies and build outputs are not
			// repository-owned source. Inspect every other directory so a new
			// top-level package cannot bypass the placement or dependency rules.
			if strings.HasPrefix(entry.Name(), ".") || entry.Name() == "node_modules" || entry.Name() == "vendor" || relative == "dist" || relative == "third_party" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		files++
		relative = filepath.ToSlash(relative)
		parts := strings.SplitN(relative, "/", 2)
		if len(parts) == 1 || !sourceRoots[parts[0]] {
			violations = append(violations, relative+": Go files belong in cmd, internal, packages, assets, testdata, tools or scripts")
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("%s: %w", relative, err)
		}
		for _, spec := range file.Imports {
			target, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			if reason := importViolation(relative, target); reason != "" {
				violations = append(violations, fmt.Sprintf("%s -> %s: %s", relative, target, reason))
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if files == 0 {
		return fmt.Errorf("architecture check found no Go sources")
	}
	if len(violations) != 0 {
		sort.Strings(violations)
		return fmt.Errorf("RED architecture:\n%s", strings.Join(violations, "\n"))
	}
	return nil
}
