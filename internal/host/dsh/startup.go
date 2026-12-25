package dsh

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// StartupTimeout is the wall-clock budget a caller should give New before the
// runtime counts as failed to start. It is exported so the shell uses one
// number instead of inventing a second deadline.
const StartupTimeout = 2 * time.Minute

// startupExitGrace bounds the wait for a killed bridge to actually exit, so a
// retry cannot race a still-running child on the same state directory.
const startupExitGrace = 5 * time.Second

// StartupProgress is one startup phase reported by the bridge. The callback may
// run on the reader goroutine, and phases arrive in the order the bridge sent
// them.
type StartupProgress struct {
	// Phase is one of bootstrap, profile, plugins, history, administration,
	// services, extensions, or ready once the runtime is up.
	Phase string
	// Elapsed is the time since New began this startup.
	Elapsed time.Duration
}

// startupSummary is the on-disk record of the latest startup. It never carries
// credentials, environment values, or stderr lines.
type startupSummary struct {
	Phase     string           `json:"phase"`
	ElapsedMs int64            `json:"elapsedMs"`
	Success   bool             `json:"success"`
	Error     string           `json:"error,omitempty"`
	UpdatedAt string           `json:"updatedAt"`
	StartupMs map[string]int64 `json:"startupMs,omitempty"`
}

// startupRecorder tracks the latest phase, forwards progress, and mirrors a
// summary into <StateDir>/adapter/startup.json. Persistence failures are
// ignored: startup diagnostics must never keep the runtime from starting.
type startupRecorder struct {
	mu        sync.Mutex
	started   time.Time
	phase     string
	elapsed   time.Duration
	path      string
	onStartup func(StartupProgress)
	bridgeMs  map[string]int64
}

// These cumulative marks use the Node process clock. ElapsedMs includes Go
// preparation and pipe delivery, and remains the end-to-end measurement.
func (r *startupRecorder) recordBridgeTimes(raw json.RawMessage) {
	if r == nil || len(raw) == 0 {
		return
	}
	var marks map[string]int64
	if json.Unmarshal(raw, &marks) != nil {
		return
	}
	times := make(map[string]int64)
	for _, phase := range []string{"bootstrap", "profile", "plugins", "history", "administration", "services", "extensions", "flush", "ready"} {
		if ms, ok := marks[phase]; ok && ms >= 0 {
			times[phase] = ms
		}
	}
	r.mu.Lock()
	r.bridgeMs = times
	r.mu.Unlock()
}

func newStartupRecorder(cfg Config, started time.Time) *startupRecorder {
	return &startupRecorder{
		started:   started,
		phase:     "bootstrap",
		path:      filepath.Join(cfg.StateDir, "adapter", "startup.json"),
		onStartup: cfg.OnStartup,
	}
}

// record advances the phase, persists it, then reports it. The callback runs
// after the write so a callback that cancels the context still leaves the
// summary on disk.
func (r *startupRecorder) record(phase string) {
	if r == nil || phase == "" {
		return
	}
	r.mu.Lock()
	r.phase = phase
	r.elapsed = time.Since(r.started)
	progress := StartupProgress{Phase: phase, Elapsed: r.elapsed}
	callback := r.onStartup
	r.mu.Unlock()
	r.persist(false, "")
	if callback != nil {
		callback(progress)
	}
}

// finish writes the final summary. A nil error means the runtime reached ready.
func (r *startupRecorder) finish(err error) {
	if r == nil {
		return
	}
	if err == nil {
		r.mu.Lock()
		r.phase = "ready"
		r.elapsed = time.Since(r.started)
		r.mu.Unlock()
		r.persist(true, "")
		return
	}
	r.mu.Lock()
	r.elapsed = time.Since(r.started)
	r.mu.Unlock()
	r.persist(false, redactURLCredentials(err.Error()))
}

// snapshot returns the latest phase and its elapsed time.
func (r *startupRecorder) snapshot() (string, time.Duration) {
	if r == nil {
		return "bootstrap", 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.phase, r.elapsed
}

// persist writes the summary. The explicit-bridge test and import paths never
// run prepareBridge's adapter write, so the directory may not exist yet.
func (r *startupRecorder) persist(success bool, failure string) {
	if r == nil || r.path == "" {
		return
	}
	r.mu.Lock()
	summary := startupSummary{
		Phase:     r.phase,
		ElapsedMs: time.Since(r.started).Milliseconds(),
		Success:   success,
		Error:     failure,
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
		StartupMs: r.bridgeMs,
	}
	r.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return
	}
	data, err := json.Marshal(summary)
	if err != nil {
		return
	}
	_ = os.WriteFile(r.path, append(data, '\n'), 0o600)
}
