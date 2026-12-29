package dsh

import (
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestStartupReadAheadMixedProbes(t *testing.T) {
	for _, tc := range []struct{ scripts, packages, expectedScripts, expectedPackages int }{
		{0, 0, 4, 4}, {0, 1, 4, 4}, {1, 0, 4, 4}, {1, 1, 25, 25}, {0, 2, 4, 25}, {2, 0, 25, 25},
	} {
		t.Run(fmt.Sprintf("slowScripts=%d_slowManifests=%d", tc.scripts, tc.packages), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var scripts, manifests []string
				for i := 0; i < 25; i++ {
					scripts = append(scripts, fmt.Sprintf("s%d.js", i))
					manifests = append(manifests, fmt.Sprintf("m%d/package.json", i))
				}
				slow := map[string]bool{
					scripts[5]: tc.scripts > 0, manifests[5]: tc.packages > 0,
					scripts[15]: tc.scripts > 1, manifests[15]: tc.packages > 1,
				}
				seen := map[string]bool{}
				var mu sync.Mutex
				primeStartupFiles(t.Context(), append(scripts, manifests...), func(name string, _ []byte) bool {
					mu.Lock()
					if seen[name] {
						t.Errorf("duplicate %s", name)
					}
					seen[name] = true
					mu.Unlock()
					if slow[name] {
						time.Sleep(6 * time.Millisecond)
					}
					return true
				})
				n, m := 0, 0
				for name := range seen {
					if name[0] == 's' {
						n++
					} else {
						m++
					}
				}
				if n != tc.expectedScripts || m != tc.expectedPackages {
					t.Fatalf("read %d/%d, want %d/%d", n, m, tc.expectedScripts, tc.expectedPackages)
				}
			})
		})
	}
}
