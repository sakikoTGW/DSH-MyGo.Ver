package dsh

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestMemoryPluginNodeArguments(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config Config
		want   []string
	}{
		{"default", Config{Unified: true}, nil},
		{"standalone", Config{CompactYoungGeneration: true}, nil},
		{"administration", Config{CompactYoungGeneration: true, Administration: true}, nil},
		{"desktop", Config{CompactYoungGeneration: true, Unified: true}, []string{compactYoungOption}},
		{"explicit", Config{Unified: true, HeapMB: 2048}, []string{"--max-old-space-size=2048"}},
		{"both", Config{CompactYoungGeneration: true, Unified: true, HeapMB: 2048}, []string{"--max-old-space-size=2048", compactYoungOption}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := tc.config
			cfg.BridgePath = "my bridge.mjs"
			if got := cfg.nodeArguments(); !slices.Equal(got, append(tc.want, cfg.BridgePath)) {
				t.Fatal(got)
			}
			if cfg.rejectedMemoryOption("node.exe: bad option: "+compactYoungOption) != slices.Contains(tc.want, compactYoungOption) {
				t.Fatal("bad optional fallback")
			}
			for _, msg := range []string{"runtime exited", "node.exe: bad option: --other", "module not found: " + compactYoungOption} {
				if cfg.rejectedMemoryOption(msg) {
					t.Fatalf("unrelated failure retried: %q", msg)
				}
			}
		})
	}
}

func TestMemoryPluginNodeRejection(t *testing.T) {
	if findNodeBinary() == "" {
		t.Skip("Node unavailable")
	}
	script := writeBridgeFixture(t, `
import {appendFileSync} from "node:fs";
const compact = process.execArgv.includes("--max-semi-space-size=8");
appendFileSync("launch.log",compact ? "compact " : "stock");
if (compact) {
  process.stderr.write("node.exe: bad option: --max-semi-space-size=8\n", () => process.exit(9));
} else {
  emit({kind:"ready"});
  process.stdin.once("data",()=>process.exit(0));
}
`)
	cfg := startupTestConfig(t, script)
	cfg.Unified = true
	cfg.ManagementStateDir = startupTestDir(t)
	cfg.CompactYoungGeneration = true
	client, err := New(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	log, err := os.ReadFile(filepath.Join(cfg.WorkingDirectory, "launch.log"))
	if err != nil || string(log) != "compact stock" {
		t.Fatalf("unexpected launches %q %v", log, err)
	}
}
