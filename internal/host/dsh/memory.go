package dsh

import (
	"strconv"
	"strings"
)

// A single, documented Node option for transient allocations during profile
// startup. No DSH imports, package files or controller lifecycles are changed.
const compactYoungOption = "--max-semi-space-size=8"

func (cfg Config) nodeArguments() []string {
	args := make([]string, 0, 3)
	if cfg.HeapMB != 0 {
		args = append(args, "--max-old-space-size="+strconv.Itoa(cfg.HeapMB))
	}
	if cfg.CompactYoungGeneration && cfg.Unified && !cfg.Administration {
		args = append(args, compactYoungOption)
	}
	return append(args, cfg.BridgePath)
}

func (cfg Config) rejectedMemoryOption(stderr string) bool {
	return cfg.CompactYoungGeneration && cfg.Unified && !cfg.Administration &&
		strings.HasSuffix(strings.TrimSpace(stderr), "bad option: "+compactYoungOption)
}
