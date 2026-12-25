package app

import (
	"flag"
	"io"
	"path/filepath"
	"testing"
)

func TestRuntimeRelaunchArgsFollowRegisteredFlagParsing(t *testing.T) {
	target := filepath.Join(t.TempDir(), "new runtime")
	for _, tc := range []struct {
		name, wantProject, wantState string
		args, wantTail               []string
	}{
		{
			name:        "flag-shaped runtime token is the project value",
			args:        []string{"-project", "-runtime", "-state", "data"},
			wantProject: "-runtime",
			wantState:   "data",
		},
		{
			name:        "runtime assignment token is the project value",
			args:        []string{"-project", "--runtime=old", "-state", "data"},
			wantProject: "--runtime=old",
			wantState:   "data",
		},
		{
			name:     "replacement precedes flag terminator",
			args:     []string{"-runtime", "old", "--", "positional"},
			wantTail: []string{"positional"},
		},
		{
			name:     "replacement precedes positional stop",
			args:     []string{"-runtime", "old", "positional", "-project", "later"},
			wantTail: []string{"positional", "-project", "later"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := runtimeRelaunchArgs(tc.args, target, "")
			set := flag.NewFlagSet("relaunch", flag.ContinueOnError)
			set.SetOutput(io.Discard)
			values := registerAppFlags(set)
			if err := set.Parse(args); err != nil {
				t.Fatalf("rewritten arguments cannot be parsed: %v; args=%v", err, args)
			}
			if *values.project != tc.wantProject || *values.state != tc.wantState || *values.runtimeDir != target {
				t.Fatalf("parsed launch values = project %q, state %q, runtime %q; want %q, %q, %q; args=%v",
					*values.project, *values.state, *values.runtimeDir, tc.wantProject, tc.wantState, target, args)
			}
			gotTail := set.Args()
			if len(gotTail) != len(tc.wantTail) {
				t.Fatalf("positional tail = %v, want %v", gotTail, tc.wantTail)
			}
			for index, value := range tc.wantTail {
				if gotTail[index] != value {
					t.Fatalf("positional tail = %v, want %v", gotTail, tc.wantTail)
				}
			}
		})
	}
}
