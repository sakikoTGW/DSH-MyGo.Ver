package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestRuntimeDependencyScanChecksEveryOwner(t *testing.T) {
	// Exercise a small SDK, a full group of reads and a short final group.
	for _, count := range []int{1, 8, 17} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			root := t.TempDir()
			modules := filepath.Join(root, "node_modules")
			writeTestFile(t, filepath.Join(modules, "common", "package.json"), "{}")
			var last string
			for i := range count {
				owner := filepath.Join(modules, "@deepseek-ai", fmt.Sprintf("owner-%02d", i))
				writeTestFile(t, filepath.Join(owner, "package.json"),
					"\ufeff"+`{"dependencies":{"common":"*","@demo/private":"*"}}`)
				last = filepath.Join(owner, "node_modules", "@demo", "private", "package.json")
				if i < count-1 {
					writeTestFile(t, last, "{}")
				}
			}
			if checkRuntimeDependencies(root) {
				t.Fatal("accepted an owner missing its nested dependency")
			}
			writeTestFile(t, last, "{}")
			if !checkRuntimeDependencies(root) {
				t.Fatal("complete installation rejected after repair")
			}
			if err := os.Remove(filepath.Join(modules, "common", "package.json")); err != nil {
				t.Fatal(err)
			}
			if checkRuntimeDependencies(root) {
				t.Fatal("hoisted dependency verdict leaked into another scan")
			}
		})
	}
}

func TestRuntimeDependencyScanRetainsManifestAndCacheSemantics(t *testing.T) {
	root := t.TempDir()
	t.Cleanup(func() { runtimeDependencyVerdict.Delete(root) })
	if checkRuntimeDependencies(root) {
		t.Fatal("missing SDK scope was accepted")
	}
	scope := filepath.Join(root, "node_modules", "@deepseek-ai")
	for i := range 8 {
		writeTestFile(t, filepath.Join(scope, fmt.Sprint(i), "package.json"), "{}")
	}
	writeTestFile(t, filepath.Join(scope, "8", "package.json"), `{"dependencies":{"missing":"*","bad":42}}`)
	writeTestFile(t, filepath.Join(scope, "9", "README.md"), "")
	if !runtimeDependenciesSatisfied(root) {
		t.Fatal("missing or malformed manifests must still be skipped")
	}
	writeTestFile(t, filepath.Join(scope, "9", "package.json"), `{"dependencies":{"missing":"*"}}`)
	if checkRuntimeDependencies(root) || !runtimeDependenciesSatisfied(root) {
		t.Fatal("a direct rescan must see changes without rewriting the process verdict")
	}
}
