package app

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Pinned alpha.2 commands/src/builtin.ts:43-48 only resolves aliases to an
// effective first-party definition. ui-commands/presentation.ts:57-63 applies
// the same identity to the localized face, independently of the registered name.
func commandCatalogFixture49(t *testing.T) commandCleanupFixture {
	t.Helper()
	f := newCommandCleanupFixture(t)
	f.a.sending = make(map[string]bool)
	// A regression taking the command branch must not hold teardown on its RPC.
	if err := os.WriteFile(f.bridge+".settle", []byte("success"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.view = ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Background(c.Theme().Background).Gap(12).Children(func() {
			for _, message := range f.a.transcript.rows {
				f.a.userTextView(c, message)
				f.a.referenceSummaryView(c, message)
			}
			if f.a.notice != "" {
				appText(c, f.a.notice)
			}
			ui.Spacer(c)
			f.a.composerCard(c)
		})
		f.a.nativePluginOverlays(c)
	}, 1000, 700)
	f.view.SetLocale("zh-CN")
	f.a.focusInput = true
	f.view.Frame()
	return f
}

type commandCatalogEnvelope49 struct {
	draft      workspace.DraftSnapshot
	prompt     string
	attachment *composerAttachment
}

func commandCatalogDraft49(t *testing.T, f commandCleanupFixture, line string) commandCatalogEnvelope49 {
	t.Helper()
	attachment := f.staged("keep-report.pdf", "receipt-parity49")
	f.view.Frame()
	f.view.Type(line + " 😀 @参考")
	f.view.Frame()
	if err := f.view.Click("参考会话"); err != nil {
		t.Fatalf("insert a real reference atom: %v; texts=%q", err, f.view.Texts())
	}
	f.view.Frame()
	f.view.Type(" tail")
	f.view.Frame()
	f.view.Move(2, 2)
	f.view.Key(0, ui.KeyEscape)
	f.view.Frame()
	before := commandCatalogEnvelope49{f.a.composerDraftSnapshot(), f.a.composerPromptText(), attachment}
	if !strings.HasPrefix(before.draft.Text, line+" 😀 ") || len(before.draft.References) != 1 || before.draft.References[0].ID != "reference-1" {
		t.Fatalf("fixture lost its original text/reference: %+v", before.draft)
	}
	return before
}

func commandCatalogAssertOrdinary49(t *testing.T, f commandCleanupFixture, before commandCatalogEnvelope49) {
	t.Helper()
	// This flag is set by the real sendWithGesture handoff, before the remote
	// response. The fake bridge replaces only the remote transport boundary.
	if !f.a.sending[f.a.sessionID] {
		t.Fatalf("Enter did not reach ordinary submission: notice=%q draft=%q", f.a.notice, f.a.draft)
	}
	var sent struct {
		SessionID   string              `json:"sessionId"`
		Prompt      string              `json:"prompt"`
		Mode        string              `json:"mode"`
		Attachments []dsh.AttachmentRef `json:"attachments"`
	}
	wire := composerWireRequest(t, f.bridge+".jsonl", "send")
	if err := json.Unmarshal(wire, &sent); err != nil {
		t.Fatal(err)
	}
	if sent.SessionID != f.a.sessionID || sent.Prompt != before.prompt || sent.Mode != "queue" || len(sent.Attachments) != 1 || sent.Attachments[0].Type != "file" || sent.Attachments[0].ReceiptID != before.attachment.ReceiptID {
		t.Fatalf("ordinary handoff changed the original envelope: %s; want prompt=%q", wire, before.prompt)
	}
	if f.a.notice != "" || !reflect.DeepEqual(f.a.composerDraftSnapshot(), before.draft) || !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{before.attachment}) || !f.view.HasText(before.attachment.Name) {
		t.Fatalf("ordinary handoff refused/changed its still-unsettled envelope: notice=%q draft=%+v files=%+v", f.a.notice, f.a.composerDraftSnapshot(), f.a.composerAttachmentList())
	}
	if calls := commandCleanupExecuteCalls(t, f.bridge); calls != 0 {
		t.Fatalf("ordinary slash prompt reached Host commands/execute %d time(s)", calls)
	}
	t.Logf("real ordinary send: session=%s mode=%s prompt=%q receipt=%s; Host executes=0", sent.SessionID, sent.Mode, sent.Prompt, before.attachment.ReceiptID)
}

func TestCommandCatalogIdentityMissingAliasOrdinaryHandoff(t *testing.T) {
	for _, tc := range []struct {
		name, line string
		commands   []dsh.CommandDescriptor
	}{
		{name: "empty-plan", line: "/计划 details"},
		{name: "third-party-goal", line: "/目标 details", commands: []dsh.CommandDescriptor{{Name: "goal", DefinitionID: "third-party/goal", Description: "Third-party goal", Input: &dsh.CommandInput{Attachments: true}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := commandCatalogFixture49(t)
			f.commands(tc.commands...)
			before := commandCatalogDraft49(t, f, tc.line)
			commandCleanupImage(t, f.view, "catalog-"+tc.name+"-before-enter")
			f.view.Key(0, ui.KeyEnter)
			f.view.Frame()
			commandCleanupImage(t, f.view, "catalog-"+tc.name+"-after-enter")
			commandCatalogAssertOrdinary49(t, f, before)
		})
	}
}

func TestCommandCatalogIdentityRenamedAndExactScopedEnter(t *testing.T) {
	for _, tc := range []struct {
		name, token, want string
		commands          []dsh.CommandDescriptor
	}{
		{name: "renamed-zh", token: "目标", want: "objective", commands: []dsh.CommandDescriptor{{Name: "objective", DefinitionID: "@deepseek-ai/dsh-command-goal", Input: &dsh.CommandInput{Attachments: true}}}},
		{name: "renamed-en", token: "goal", want: "objective", commands: []dsh.CommandDescriptor{{Name: "objective", DefinitionID: "@deepseek-ai/dsh-command-goal", Input: &dsh.CommandInput{Attachments: true}}}},
		{name: "exact-scoped", token: "goal", want: "goal", commands: []dsh.CommandDescriptor{{Name: "goal", DefinitionID: "third-party/goal", Input: &dsh.CommandInput{Attachments: true}}, {Name: "objective", DefinitionID: "@deepseek-ai/dsh-command-goal", Input: &dsh.CommandInput{Attachments: true}}}},
		{name: "exact-localized", token: "目标", want: "目标", commands: []dsh.CommandDescriptor{{Name: "目标", DefinitionID: "third-party/localized-goal", Input: &dsh.CommandInput{Attachments: true}}, {Name: "objective", DefinitionID: "@deepseek-ai/dsh-command-goal", Input: &dsh.CommandInput{Attachments: true}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := commandCatalogFixture49(t)
			f.commands(tc.commands...)
			f.staged("host.pdf", "receipt-host-identity")
			f.view.Frame()
			f.view.Type("/" + tc.token + " details")
			f.view.Frame()
			f.view.Key(0, ui.KeyEscape)
			f.view.Frame()
			f.view.Key(0, ui.KeyEnter)
			args := f.submitted(t)
			var line string
			var attachments []dsh.AttachmentRef
			if len(args) != 3 || json.Unmarshal(args[1], &line) != nil || line != "/"+tc.want+" details" || json.Unmarshal(args[2], &attachments) != nil || len(attachments) != 1 || attachments[0].ReceiptID != "receipt-host-identity" {
				t.Fatalf("catalog identity did not preserve canonical command envelope: %s", args)
			}
			f.settle(t, "success")
			if calls := commandCleanupExecuteCalls(t, f.bridge); calls != 1 || f.a.sending[f.a.sessionID] || f.a.draft != "" || len(f.a.composerAttachmentList()) != 0 || f.a.notice != "" {
				t.Fatalf("canonical command did not settle exactly once: calls=%d draft=%q notice=%q", calls, f.a.draft, f.a.notice)
			}
			commandCleanupImage(t, f.view, "catalog-"+tc.name+"-canonical-settled")
			t.Logf("typed /%s -> canonical /%s details; exact scoped names win; Host executes=1", tc.token, tc.want)
		})
	}
}

// A ready snapshot survives disconnect, but never follows another Session or
// a replacement connection (ui-commands/directory.ts:55-58,78-87,136-140).
func TestCommandCatalogIdentitySnapshotOwnership(t *testing.T) {
	for _, change := range []string{"session", "connection", "reattached"} {
		t.Run(change, func(t *testing.T) {
			f := commandCatalogFixture49(t)
			const previous = "previous-connection-command"
			f.commands(dsh.CommandDescriptor{Name: previous, DefinitionID: "third-party/previous", Description: "Previous connection catalog"})
			f.view.Type("/")
			f.view.Frame()
			if !f.view.HasText(previous) {
				t.Fatal("fixture did not render its real ready catalog row")
			}
			oldClient := f.a.client
			f.a.client = nil
			f.view.Frame()
			if !f.view.HasText(previous) {
				t.Fatal("disconnect dropped the last real directory snapshot")
			}
			commandCleanupImage(t, f.view, "catalog-disconnected-before-"+change)
			if change == "session" {
				if !f.a.activateComposerSession("two", false) {
					t.Fatal(f.a.notice)
				}
				f.a.sessionID, f.a.focusInput = "two", true
				f.view.Frame()
				f.view.Type("/")
				f.view.Frame()
			} else {
				bridge := f.bridge
				f.a.client = oldClient
				if change == "connection" {
					client, logPath := composerWireBridge(t)
					f.a.client = client
					bridge = strings.TrimSuffix(logPath, ".jsonl")
				}
				f.view.Frame()
				commandCleanupWait(t, f.view, func() bool {
					return commandDirectoryListCalls(t, bridge) == 1 && !f.view.HasText(previous)
				})
			}
			commandCleanupImage(t, f.view, "catalog-reset-after-"+change)
			if f.view.HasText(previous) {
				t.Fatalf("%s change retained the previous catalog row: %q", change, f.view.Texts())
			}
		})
	}
}

func TestCommandCatalogIdentityWhitespaceGrammar(t *testing.T) {
	commands := []dsh.CommandDescriptor{{Name: "objective", DefinitionID: "@deepseek-ai/dsh-command-goal", Input: &dsh.CommandInput{}}}
	for _, tc := range []struct {
		name, draft, want string
		ok                bool
	}{
		{"carriage-return", "/目标\rnotes", "/objective\rnotes", true},
		{"paragraph-separator", "/目标\u2029notes", "/objective\u2029notes", true},
		{"nbsp", "/目标\u00a0notes", "/objective\u00a0notes", true},
		{"bom", "/目标\ufeffnotes", "/objective\ufeffnotes", true},
		{"outer-bom-nbsp", "\ufeff\u00a0/目标\u2028notes\u00a0\ufeff", "/objective\u2028notes", true},
		{"nel-is-not-js-whitespace", "/目标\u0085notes", "", false},
		{"outer-nel-is-not-trimmed", "\u0085/目标 notes", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			line, name, ok := hostCommandLine(tc.draft, commands)
			if line != tc.want || ok != tc.ok || ok && name != "objective" {
				t.Fatalf("ECMAScript command boundary changed: input=%q line=%q name=%q ok=%v; want line=%q ok=%v", tc.draft, line, name, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestCommandCatalogIdentityMenuFaceAndRenamedClaim(t *testing.T) {
	f := commandCatalogFixture49(t)
	commands := []dsh.CommandDescriptor{
		{Name: "compact", DefinitionID: "@deepseek-ai/dsh-command-compact"},
		{Name: "goal", DefinitionID: "third-party/goal", Description: "Third-party goal stays raw", Input: &dsh.CommandInput{}},
		{Name: "objective", DefinitionID: "@deepseek-ai/dsh-command-goal", Description: "Host objective description", Input: &dsh.CommandInput{Attachments: true}},
	}
	f.commands(commands...)
	// A real client file contribution must retain its own face when Host faces
	// start using DefinitionID. Its existing source/section is not changed here.
	nativeCommandProductRuntime(t, f.a, `globalThis.__np={apply:function(ctx){ctx.commandUi.register({name:'file',label:'文件',description:'Client file contribution',icon:'paperclip-outline-regular',ui:{kind:'action',run:()=>{}}})}}`)
	f.view.Type("/")
	f.view.Frame()
	commandCleanupImage(t, f.view, "catalog-identity-menu")
	items := hostSlashCandidates(commands, "", true, false, "")
	if got := triggerCommandNames(items); !reflect.DeepEqual(got, []string{"goal", "compact", "objective"}) {
		t.Fatalf("DefinitionID changed registered-name section ordering: %v", got)
	}
	raw, renamed := items[0], items[2]
	if raw.name != "goal" || raw.description != "Third-party goal stays raw" || raw.alias != "" || raw.icon != "" || raw.section != sectionAdd || raw.claim != "/goal " {
		t.Errorf("third-party goal inherited a first-party face or claim: %+v", raw)
	}
	if renamed.name != "目标" || renamed.description != "设置或查看长期任务目标" || renamed.alias != "objective" || renamed.icon != "goal-outline-regular" || renamed.section != sectionCommands || renamed.command != "objective" || renamed.claim != "/目标 " {
		t.Errorf("renamed first-party definition lost its localized face/registered identity: %+v", renamed)
	}
	for _, text := range []string{"goal", "Third-party goal stays raw", "目标", "objective", "设置或查看长期任务目标", "文件", "Client file contribution"} {
		if !f.view.HasText(text) {
			t.Errorf("real composer menu omitted %q: %q", text, f.view.Texts())
		}
	}
	if t.Failed() {
		return
	}
	if err := f.view.Click("目标"); err != nil {
		t.Fatal(err)
	}
	f.view.Frame()
	if f.a.draft != "/目标 " || commandCleanupExecuteCalls(t, f.bridge) != 0 {
		t.Fatalf("renamed menu pick did not claim its localized token: %q", f.a.draft)
	}
	f.view.Type("details")
	f.view.Frame()
	f.view.Key(0, ui.KeyEnter)
	args := f.submitted(t)
	var line string
	if len(args) != 3 || json.Unmarshal(args[1], &line) != nil || line != "/objective details" {
		t.Fatalf("renamed first-party claim did not execute its registered name: %s", args)
	}
	f.settle(t, "success")
	commandCleanupImage(t, f.view, "catalog-renamed-menu-claim-canonical-settled")
}
