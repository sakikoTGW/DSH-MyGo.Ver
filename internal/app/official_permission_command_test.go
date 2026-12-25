package app

import (
	"context"
	"errors"
	"testing"

	"dsh-mygo/internal/host/dsh"
)

type fakePermissionPresetCommandClient struct {
	sessionID string
	line      string
	execution *dsh.CommandExecution
	err       error
}

func (f *fakePermissionPresetCommandClient) ExecuteCommand(_ context.Context, sessionID, line string, _ []dsh.AttachmentRef) (*dsh.CommandExecution, error) {
	f.sessionID, f.line = sessionID, line
	return f.execution, f.err
}

func TestPermissionPresetCommandUsesHostCommandAndOnlyUpdatesOnSuccess(t *testing.T) {
	for _, tc := range []struct {
		name      string
		execution *dsh.CommandExecution
		err       error
		want      string
		wantFail  bool
	}{
		{
			name: "command success",
			execution: &dsh.CommandExecution{Result: dsh.CommandResult{
				Kind: "success", Text: `{"currentValue":"danger-full-access"}`,
			}},
			want: "danger-full-access",
		},
		{
			name: "command result error",
			execution: &dsh.CommandExecution{Result: dsh.CommandResult{
				Kind: "error", Text: "preset unavailable",
			}},
			want: "workspace-write", wantFail: true,
		},
		{
			name: "command transport error",
			err:  errors.New("commands/execute unavailable"),
			want: "workspace-write", wantFail: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &fakePermissionPresetCommandClient{execution: tc.execution, err: tc.err}
			execution, err := executePermissionPresetCommand(context.Background(), client, "session-1", "danger-full-access")
			if client.sessionID != "session-1" || client.line != "/permission danger-full-access" {
				t.Fatalf("ExecuteCommand(session=%q, line=%q), want session-1 and /permission danger-full-access", client.sessionID, client.line)
			}

			a := &desktop{
				sessionID:    "session-1",
				sessionMeta:  sessionMeta{PermissionPreset: "workspace-write"},
				sessionMetas: map[string]*sessionMeta{"session-1": {PermissionPreset: "workspace-write"}},
			}
			a.applyPermissionPresetCommandResult("session-1", execution, err)
			if got := a.sessionMeta.PermissionPreset; got != tc.want {
				t.Fatalf("PermissionPreset = %q, want %q", got, tc.want)
			}
			if got := a.sessionMetas["session-1"].PermissionPreset; got != tc.want {
				t.Fatalf("cached PermissionPreset = %q, want %q", got, tc.want)
			}
			if tc.wantFail && a.notice == "" {
				t.Fatal("failed command produced no visible selection failure")
			}
			if !tc.wantFail && a.notice != "" {
				t.Fatalf("successful command left failure notice %q", a.notice)
			}
		})
	}
}

func TestPermissionPresetCommandPrefersPermissionProjection(t *testing.T) {
	a := &desktop{
		sessionID:   "session-1",
		sessionMeta: sessionMeta{PermissionPreset: "workspace-write"},
		sessionMetas: map[string]*sessionMeta{
			"session-1": {PermissionPreset: "workspace-write", seqs: map[string]int64{"permissions": 3}},
		},
	}
	a.applyPermissionPresetCommandResult("session-1", &dsh.CommandExecution{Result: dsh.CommandResult{
		Kind: "success", Text: `{"currentValue":"danger-full-access"}`,
	}}, nil)
	if got := a.sessionMeta.PermissionPreset; got != "workspace-write" {
		t.Fatalf("projection value was replaced by command text: got %q", got)
	}
	if a.notice != "" {
		t.Fatalf("successful projected command left failure notice %q", a.notice)
	}
}
