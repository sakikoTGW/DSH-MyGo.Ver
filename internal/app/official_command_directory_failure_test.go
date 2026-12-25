package app

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Fail the actual commands/list transport, then enter through the real cache
// publication path. No local submit or command-routing implementation is mocked.
func (f commandCleanupFixture) failCatalog(t *testing.T) string {
	t.Helper()
	if err := os.WriteFile(f.bridge+".catalog-error", []byte("command directory unavailable"), 0o600); err != nil {
		t.Fatal(err)
	}
	invalidateHostCommands()
	f.a.hostCommandSnapshot()
	var failure string
	commandCleanupWait(t, f.view, func() bool {
		hostCommandsCache.Lock()
		defer hostCommandsCache.Unlock()
		failure = hostCommandsCache.err
		return failure != "" && !hostCommandsCache.loading
	})
	if !strings.Contains(failure, "commands/list") || !strings.Contains(failure, "command directory unavailable") {
		t.Fatalf("did not publish the commands/list transport error: %q", failure)
	}
	return failure
}

func TestCommandDirectoryFailureBlocksRichEnterFallback(t *testing.T) {
	for _, draft := range []string{"/custom-command Review", "/review use the skill", "/plan Review", "/计划 Review"} {
		t.Run(draft, func(t *testing.T) {
			f := newCommandCleanupFixture(t)
			failure := f.failCatalog(t)
			f.view.Type(draft)
			f.view.Frame()
			item := f.staged("review.pdf", "uploaded-review")
			before := f.a.composerDraftSnapshot()
			menu := &composerTriggerMenu{submitCommand: func() bool {
				return f.a.submitHostCommandLine(ui.Element{}, nil)
			}}
			var state composerGestureState
			if !f.a.composerRichKey(menu, &state, ui.KeyEnter, 0) {
				t.Fatal("Enter was not handled")
			}
			if submit, _ := composerRichGesture(&state); submit {
				t.Fatalf("failed command directory downgraded %q to an ordinary prompt", draft)
			}
			if f.a.notice != failure {
				t.Fatalf("Enter lost the catalog failure: got %q, want %q", f.a.notice, failure)
			}
			if !reflect.DeepEqual(f.a.composerDraftSnapshot(), before) {
				t.Fatalf("failed directory changed the semantic draft: %q", f.a.draft)
			}
			if files := f.a.composerAttachmentList(); len(files) != 1 || files[0] != item || item.ReceiptID != "uploaded-review" {
				t.Fatalf("failed directory changed the uploaded attachment: %+v", files)
			}
			if calls := commandCleanupExecuteCalls(t, f.bridge); calls != 0 {
				t.Fatalf("failed directory guessed a command descriptor and executed: %d", calls)
			}
		})
	}
}

func TestCommandDirectoryFailureNativeEnterKeepsEnvelope(t *testing.T) {
	f := newCommandCleanupFixture(t)
	failure := f.failCatalog(t)
	f.view.Type("/plan Review the attached report")
	f.view.Frame()
	f.view.Key(0, ui.KeyEscape)
	f.view.Frame()
	item := f.staged("report.pdf", "uploaded-report")
	f.view.Frame()
	before := f.a.composerDraftSnapshot()
	f.view.Key(0, ui.KeyEnter)
	f.view.Frame()
	if f.a.notice != failure {
		t.Fatalf("native Enter replaced the catalog error: got %q, want %q", f.a.notice, failure)
	}
	if !reflect.DeepEqual(f.a.composerDraftSnapshot(), before) {
		t.Fatalf("native Enter changed the failed command draft: %q", f.a.draft)
	}
	if files := f.a.composerAttachmentList(); len(files) != 1 || files[0] != item || item.ReceiptID != "uploaded-report" {
		t.Fatalf("native Enter changed the ready attachment rail: %+v", files)
	}
	if got := strings.Count(strings.Join(f.view.Texts(), "\n"), failure); got != 1 {
		t.Fatalf("catalog error should appear once, got %d: %v", got, f.view.Texts())
	}
	if calls := commandCleanupExecuteCalls(t, f.bridge); calls != 0 {
		t.Fatalf("native Enter executed against a failed directory: %d", calls)
	}
	commandCleanupImage(t, f.view, "directory-failure-native-enter-keeps-envelope")
}

func TestCommandDirectoryReadyKeepsSkillPromptFallback(t *testing.T) {
	f := newCommandCleanupFixture(t)
	f.view.Type("/review use the skill on this file")
	f.view.Frame()
	before := f.a.composerDraftSnapshot()
	menu := &composerTriggerMenu{submitCommand: func() bool {
		return f.a.submitHostCommandLine(ui.Element{}, nil)
	}}
	var state composerGestureState
	f.a.composerRichKey(menu, &state, ui.KeyEnter, 0)
	if submit, _ := composerRichGesture(&state); !submit {
		t.Fatal("ready directory swallowed the ordinary slash skill prompt")
	}
	if f.a.notice != "" || !reflect.DeepEqual(f.a.composerDraftSnapshot(), before) {
		t.Fatalf("ordinary slash skill prompt changed before normal submission: notice=%q, draft=%q", f.a.notice, f.a.draft)
	}
	if calls := commandCleanupExecuteCalls(t, f.bridge); calls != 0 {
		t.Fatalf("ordinary slash skill prompt executed as a Host command: %d", calls)
	}
}

func TestCommandDirectoryFailureKeepsNonCommandFallback(t *testing.T) {
	f := newCommandCleanupFixture(t)
	f.failCatalog(t)
	for _, draft := range []string{"/", "/  ordinary text", "ordinary prompt"} {
		f.a.draft, f.a.notice = draft, ""
		if f.a.submitHostCommandLine(ui.Element{}, nil) || f.a.notice != "" {
			t.Fatalf("failed directory swallowed a draft with no slash command name: draft=%q notice=%q", draft, f.a.notice)
		}
	}
}
