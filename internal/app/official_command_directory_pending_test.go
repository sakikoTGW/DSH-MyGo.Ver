package app

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Hold only the remote directory response. The real cache, Enter routing,
// semantic draft, attachment rail and command submission remain in use.
func (f commandCleanupFixture) holdDirectory(t *testing.T, keepReady bool) {
	t.Helper()
	if err := os.WriteFile(f.bridge+".catalog-hold", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Release both remote waits even when the deliberately red assertion fails.
		_ = os.WriteFile(f.bridge+".settle", []byte("success"), 0o600)
		_ = os.WriteFile(f.bridge+".catalog-release", nil, 0o600)
		commandCleanupWait(t, f.view, func() bool {
			hostCommandsCache.Lock()
			defer hostCommandsCache.Unlock()
			return !hostCommandsCache.loading
		})
	})
	if keepReady {
		hostCommandsCache.Lock()
		hostCommandsCache.fetchedAt = time.Now().Add(-hostCommandRefresh - time.Second)
		hostCommandsCache.Unlock()
	} else {
		invalidateHostCommands()
	}
}

func commandDirectoryListCalls(t *testing.T, bridge string) int {
	t.Helper()
	data, err := os.ReadFile(bridge + ".jsonl")
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	calls := 0
	for _, line := range strings.Split(string(data), "\n") {
		var request struct{ Service, Method string }
		if json.Unmarshal([]byte(line), &request) == nil && request.Service == "commands" && request.Method == "list" {
			calls++
		}
	}
	return calls
}

func (f commandCleanupFixture) directoryRequested(t *testing.T) {
	t.Helper()
	commandCleanupWait(t, f.view, func() bool {
		return commandDirectoryListCalls(t, f.bridge) == 1
	})
}

func (f commandCleanupFixture) releaseDirectory(t *testing.T, outcome string) string {
	t.Helper()
	marker := ""
	switch outcome {
	case "error":
		marker = ".catalog-error"
	case "empty":
		marker = ".catalog-empty"
	}
	if marker != "" {
		if err := os.WriteFile(f.bridge+marker, []byte("command directory unavailable"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(f.bridge+".catalog-release", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var failure string
	commandCleanupWait(t, f.view, func() bool {
		hostCommandsCache.Lock()
		defer hostCommandsCache.Unlock()
		failure = hostCommandsCache.err
		return !hostCommandsCache.loading && (hostCommandsCache.loaded || failure != "")
	})
	return failure
}

func TestCommandDirectoryColdAndPendingAwaitOrdinaryFallback(t *testing.T) {
	for _, pending := range []bool{false, true} {
		for _, draft := range []string{"/custom-command Review", "/review use the skill"} {
			name := "cold" + draft
			if pending {
				name = "pending" + draft
			}
			t.Run(name, func(t *testing.T) {
				f := newCommandCleanupFixture(t)
				t.Cleanup(func() { _ = os.WriteFile(f.bridge+".send-release", nil, 0o600) })
				if err := os.WriteFile(f.bridge+".send-hold", nil, 0o600); err != nil {
					t.Fatal(err)
				}
				f.a.sending = make(map[string]bool)
				f.view.Type(draft)
				f.view.Frame()
				item := f.staged("review.pdf", "uploaded-review")
				f.view.Frame()
				before := commandCatalogEnvelope49{f.a.composerDraftSnapshot(), f.a.composerPromptText(), item}
				f.holdDirectory(t, false)
				if pending {
					f.a.hostCommandSnapshot()
					f.directoryRequested(t)
				}
				for _, mods := range []ui.Modifiers{0, ui.Cmd, 0} {
					f.view.Key(mods, ui.KeyEnter)
					f.view.Frame()
					if f.a.sending[f.a.sessionID] {
						t.Fatalf("unready command directory downgraded %q to an ordinary prompt (mods=%v)", draft, mods)
					}
				}
				f.directoryRequested(t)
				if got := commandDirectoryListCalls(t, f.bridge); got != 1 {
					t.Fatalf("repeated Enter duplicated the directory request: %d", got)
				}
				if f.a.notice != "" || !reflect.DeepEqual(f.a.composerDraftSnapshot(), before.draft) {
					t.Fatalf("pending directory changed the draft or produced an error: draft=%q notice=%q", f.a.draft, f.a.notice)
				}
				if files := f.a.composerAttachmentList(); len(files) != 1 || files[0] != item {
					t.Fatalf("pending directory changed the ready attachment: %+v", files)
				}
				if failure := f.releaseDirectory(t, "empty"); failure != "" {
					t.Fatal(failure)
				}
				commandCleanupWait(t, f.view, func() bool { return f.a.sending[f.a.sessionID] })
				commandCatalogAssertOrdinary49(t, f, before)
				for range 3 {
					f.view.Frame()
				}
				if got := commandDirectorySendCalls(t, f.bridge); got != 1 {
					t.Fatalf("one waiting Enter sent %d ordinary prompts", got)
				}
				commandCleanupImage(t, f.view, "directory-"+name+"-ordinary-fallback")
			})
		}
	}
}

func TestCommandDirectoryNativeColdPendingResumesOriginalEnter(t *testing.T) {
	for _, tc := range []struct {
		name, token, want string
		pending           bool
	}{
		{"cold", "/plan", "/plan", false},
		{"pending", "/计划", "/plan", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newCommandCleanupFixture(t)
			f.view.Type(tc.token + " Review the attached report")
			f.view.Frame()
			f.view.Key(0, ui.KeyEscape)
			f.view.Frame()
			item := f.staged("report.pdf", "uploaded-report")
			f.view.Frame()
			before := f.a.composerDraftSnapshot()
			f.holdDirectory(t, false)
			if tc.pending {
				f.a.hostCommandSnapshot()
				f.directoryRequested(t)
			}
			f.view.Key(0, ui.KeyEnter)
			f.view.Frame()
			f.directoryRequested(t)
			if f.a.notice != "" || !reflect.DeepEqual(f.a.composerDraftSnapshot(), before) {
				t.Fatalf("native Enter guessed against the pending directory: notice=%q draft=%q", f.a.notice, f.a.draft)
			}
			if files := f.a.composerAttachmentList(); len(files) != 1 || files[0] != item {
				t.Fatalf("native Enter changed the pending attachment rail: %+v", files)
			}
			if got := commandCleanupExecuteCalls(t, f.bridge); got != 0 {
				t.Fatalf("native Enter executed before directory readiness: %d", got)
			}
			commandCleanupImage(t, f.view, "directory-"+tc.name+"-native-enter-keeps-envelope")
			if failure := f.releaseDirectory(t, "ready"); failure != "" {
				t.Fatal(failure)
			}
			args := f.submitted(t)
			var line string
			var attachments []dsh.AttachmentRef
			if len(args) != 3 || json.Unmarshal(args[1], &line) != nil || line != tc.want+" Review the attached report" || json.Unmarshal(args[2], &attachments) != nil || len(attachments) != 1 || attachments[0].ReceiptID != "uploaded-report" {
				t.Fatalf("original Enter did not resume with the captured command envelope: %s", args)
			}
			if got := commandCleanupExecuteCalls(t, f.bridge); got != 1 || commandDirectorySendCalls(t, f.bridge) != 0 {
				t.Fatalf("original Enter did not execute exactly once: commands=%d sends=%d", got, commandDirectorySendCalls(t, f.bridge))
			}
			if f.a.notice != "" || !reflect.DeepEqual(f.a.composerDraftSnapshot(), before) || !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{item}) {
				t.Fatal("command execution changed the envelope before Host settlement")
			}
			commandCleanupImage(t, f.view, "directory-"+tc.name+"-automatic-command-execution")
			f.settle(t, "success")
			if f.a.draft != "" || len(f.a.composerAttachmentList()) != 0 {
				t.Fatal("accepted resumed command kept the submitted envelope")
			}
			commandCleanupImage(t, f.view, "directory-"+tc.name+"-settled")
		})
	}
}

func TestCommandDirectoryPendingFailureReportsWithoutSecondEnter(t *testing.T) {
	f := newCommandCleanupFixture(t)
	f.view.Type("/plan Review the attached report")
	f.view.Frame()
	f.view.Key(0, ui.KeyEscape)
	f.view.Frame()
	item := f.staged("report.pdf", "uploaded-report")
	f.view.Frame()
	before := f.a.composerDraftSnapshot()
	f.holdDirectory(t, false)
	f.a.hostCommandSnapshot()
	f.directoryRequested(t)
	f.view.Key(0, ui.KeyEnter)
	f.view.Frame()
	if f.a.notice != "" {
		t.Fatalf("pending directory produced a speculative error: %q", f.a.notice)
	}
	failure := f.releaseDirectory(t, "error")
	if failure == "" {
		t.Fatal("directory transport failure was not published")
	}
	// The pending Enter's continuation runs on the UI owner after the cache
	// settles; wait for it to report before comparing notices.
	commandCleanupWait(t, f.view, func() bool { return f.a.notice != "" })
	if f.a.notice != failure || strings.Count(strings.Join(f.view.Texts(), "\n"), failure) != 1 {
		t.Fatalf("failed directory did not show exactly one original error without another Enter: notice=%q texts=%v", f.a.notice, f.view.Texts())
	}
	if !reflect.DeepEqual(f.a.composerDraftSnapshot(), before) {
		t.Fatal("failed directory changed the semantic draft")
	}
	if files := f.a.composerAttachmentList(); len(files) != 1 || files[0] != item {
		t.Fatalf("failed directory changed the ready attachment: %+v", files)
	}
	if got := commandCleanupExecuteCalls(t, f.bridge); got != 0 || commandDirectorySendCalls(t, f.bridge) != 0 {
		t.Fatalf("failed directory executed or downgraded a guessed command: execute=%d send=%d", got, commandDirectorySendCalls(t, f.bridge))
	}
	commandCleanupImage(t, f.view, "directory-pending-failed-keeps-envelope")
}

func TestCommandDirectoryReadySnapshotRefreshAllowsNativeEnter(t *testing.T) {
	f := newCommandCleanupFixture(t)
	f.commands(dsh.CommandDescriptor{Name: "refresh-command", Input: &dsh.CommandInput{Attachments: true}})
	f.view.Type("/refresh-command Review")
	f.view.Frame()
	f.view.Key(0, ui.KeyEscape)
	f.view.Frame()
	f.staged("review.pdf", "uploaded-review")
	f.view.Frame()
	f.holdDirectory(t, true)
	f.a.hostCommandSnapshot()
	f.directoryRequested(t)
	f.view.Key(0, ui.KeyEnter)
	f.view.Frame()
	if failure := f.releaseDirectory(t, "ready"); failure != "" {
		t.Fatal(failure)
	}
	// No second Enter: a ready snapshot must still admit during its refresh.
	args := f.submitted(t)
	var line string
	if len(args) != 3 || json.Unmarshal(args[1], &line) != nil || line != "/refresh-command Review" {
		t.Fatalf("ready snapshot was not used during background refresh: %s", args)
	}
	f.settle(t, "success")
	if f.a.draft != "" || len(f.a.composerAttachmentList()) != 0 {
		t.Fatal("ready-snapshot command did not settle normally")
	}
}

func TestCommandDirectoryColdPendingKeepsNonCommandFallback(t *testing.T) {
	for _, pending := range []bool{false, true} {
		f := newCommandCleanupFixture(t)
		f.holdDirectory(t, false)
		if pending {
			f.a.hostCommandSnapshot()
			f.directoryRequested(t)
		}
		for _, draft := range []string{"/", "/  ordinary text", "ordinary prompt"} {
			f.a.draft, f.a.notice = draft, ""
			if f.a.submitHostCommandLine(ui.Element{}, nil) || f.a.notice != "" {
				t.Fatalf("directory protection swallowed non-command input: draft=%q notice=%q", draft, f.a.notice)
			}
		}
	}
}
