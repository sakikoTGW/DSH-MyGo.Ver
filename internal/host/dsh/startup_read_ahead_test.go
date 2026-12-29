package dsh

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestStartupHintsOnlyContainInstalledBootFiles(t *testing.T) {
	var hints scriptHints
	if err := json.Unmarshal(bootHints, &hints); err != nil {
		t.Fatal(err)
	}
	scripts, manifests := startupProbeGroups(hints.Files)
	data := len(hints.Files) - len(scripts) - len(manifests)
	if hints.Version == "" || len(scripts) == 0 || len(scripts) > 2000 || len(manifests) == 0 || len(manifests) > 1000 || data > 256 {
		t.Fatalf("invalid hint set: %q (%d scripts, %d manifests, %d data)", hints.Version, len(scripts), len(manifests), data)
	}
	seen := map[string]bool{}
	for _, file := range hints.Files {
		if !fs.ValidPath(file) || strings.ContainsAny(file, "\\:") || seen[file] {
			t.Fatalf("invalid or duplicate startup path %q", file)
		}
		switch path.Ext(file) {
		case ".js", ".cjs", ".mjs", ".node", ".json", ".yaml", ".yml":
		default:
			t.Fatalf("unexpected startup file %q", file)
		}
		seen[file] = true
	}
}

func TestStartupReadAheadCoversColdInstallAndManifestOnlyUpdate(t *testing.T) {
	files := []string{"p0/table.json", "p1/cordis.patch.yml", "p2/addon.node"}
	for i := range 25 {
		files = append(files, fmt.Sprintf("p%d/index.js", i), fmt.Sprintf("p%d/package.json", i))
	}
	scripts, manifests := startupProbeGroups(files)
	for _, cold := range []string{".js", ".json", "none"} {
		t.Run(cold, func(t *testing.T) {
			var mu sync.Mutex
			seen := map[string]int{}
			primeStartupFiles(t.Context(), files, func(name string, _ []byte) bool {
				mu.Lock()
				seen[name]++
				mu.Unlock()
				if path.Ext(name) != cold {
					return false
				}
				if strings.HasPrefix(name, "p5/") || strings.HasPrefix(name, "p10/") {
					time.Sleep(6 * time.Millisecond)
				}
				return true
			})
			for _, name := range files[:3] {
				if (cold == ".js") != (seen[name] == 1) {
					t.Fatalf("unexpected data prefetch %q: %d", name, seen[name])
				}
			}
			for _, group := range [][]string{scripts, manifests} {
				for i, name := range group {
					want := 0
					if cold == ".js" || path.Ext(name) == cold || (i > 0 && i%5 == 0) {
						want = 1
					}
					if seen[name] != want {
						t.Fatalf("%s read %d times, want %d", name, seen[name], want)
					}
				}
			}
		})
	}
}

func TestStartupReadAheadSkipsUnavailableFilesAndStopsOnCancellation(t *testing.T) {
	files := make([]string, 128)
	for i := range files {
		files[i] = fmt.Sprintf("module-%d.js", i)
	}
	probes := 0
	primeStartupFiles(t.Context(), files, func(string, []byte) bool { probes++; return false })
	if probes != 4 {
		t.Fatalf("missing samples should leave the installation alone, got %d probes", probes)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var mu sync.Mutex
	seen := map[string]bool{}
	primeStartupFiles(ctx, files, func(file string, buf []byte) bool {
		mu.Lock()
		defer mu.Unlock()
		if len(buf) > 32<<10 {
			t.Errorf("unexpected prefetch block size %d", len(buf))
		}
		seen[file] = true
		if len(seen) <= 2 {
			time.Sleep(6 * time.Millisecond)
		} else {
			cancel()
		}
		return true
	})
	if len(seen) < 3 || len(seen) > 2+startupMaxWorkers {
		t.Fatalf("cancellation should stop after the in-flight reads, got %d files", len(seen))
	}
	primeStartupFiles(ctx, files, func(string, []byte) bool { t.Fatal("started after cancellation"); return false })
}
