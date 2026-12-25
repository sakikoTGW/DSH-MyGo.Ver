package app

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

// Spec: fixed alpha.2 source at
// .research/benchmark-20261128/github-run-20261128/source-pinned/official-alpha2/deepseek-harness-4b399c39a6d1479cd84ca591b4d7c88e24d38a96/packages/client/ui-commands/src/client/service.ts:255-270.
// Menu dispatch invokes a contribution/decoration before Host claim or execute.
// A popup retains its trigger until selection; an action consumes only that span.
// These cases select the real composerCard slash menu, never a settlement helper.
func newNativeCommandRichPickFixture(t *testing.T, logic string) (commandCleanupFixture, *nativeplugin.Runtime) {
	t.Helper()
	f := newCommandCleanupFixture(t)
	// A wrong Host route must settle promptly instead of holding test teardown.
	if err := os.WriteFile(f.bridge+".settle", []byte("success"), 0o600); err != nil {
		t.Fatal(err)
	}
	previous := f.a.nativePlugins.Runtimes
	runtime := nativeCommandProductRuntime(t, f.a, logic)
	t.Cleanup(func() { f.a.nativePlugins.Runtimes = previous })
	// The runtime helper owns Close; no global slot or command registry is used.
	f.view = ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Children(func() {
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
	return f, runtime
}

func nativeCommandRichPickDraft(t *testing.T, f commandCleanupFixture, token string) (workspace.DraftSnapshot, string, *composerAttachment) {
	t.Helper()
	file := f.staged("keep-report.pdf", "receipt-rich-pick")
	f.view.Frame()
	f.view.Type(token + " suffix 😀 @参考")
	f.view.Frame()
	if err := f.view.Click("参考会话"); err != nil {
		t.Fatalf("insert the real session reference: %v; texts=%q", err, f.view.Texts())
	}
	f.view.Frame()
	f.view.Type(" tail")
	f.view.Frame()
	before := f.a.composerDraftSnapshot()
	if !strings.HasPrefix(before.Text, token+" suffix 😀 ") || len(before.References) != 1 || before.References[0].ID != "reference-1" {
		t.Fatalf("fixture lost its suffix or atomic reference: %+v", before)
	}
	prompt := f.a.composerPromptText()
	// Keep the earlier reference-menu pointer away from the slash rows.
	f.view.Move(2, 2)
	at := len([]rune(token))
	f.a.composerDraftDocument().SetSelection(at, at)
	f.a.focusInput = true
	f.view.Frame()
	return before, prompt, file
}

func nativeCommandRichPickMenu(t *testing.T, f commandCleanupFixture, via, first, target string) {
	t.Helper()
	if !f.view.HasText(first) || !f.view.HasText(target) {
		t.Fatalf("the real slash menu must show both native rows: %q", f.view.Texts())
	}
	switch via {
	case "click":
		if err := f.view.Click(target); err != nil {
			t.Fatalf("click the native slash row: %v; texts=%q", err, f.view.Texts())
		}
	case "highlight-enter":
		f.view.Key(0, ui.KeyDown)
		f.view.Frame()
		f.view.Key(0, ui.KeyEnter)
	default:
		t.Fatalf("unknown menu gesture %q", via)
	}
	f.view.Frame()
}

func nativeCommandRichPickLogCount(runtime *nativeplugin.Runtime, message string) int {
	count := 0
	for _, problem := range runtime.Problems() {
		if problem.Code == "plugin_log" && problem.Message == message {
			count++
		}
	}
	return count
}

func assertNativeCommandRichPickRail(t *testing.T, f commandCleanupFixture, file *composerAttachment) {
	t.Helper()
	if files := f.a.composerAttachmentList(); !reflect.DeepEqual(files, []*composerAttachment{file}) || file.ReceiptID != "receipt-rich-pick" || !f.view.HasText("keep-report.pdf") {
		t.Fatalf("native menu selection changed the attachment rail: %+v; texts=%q", files, f.view.Texts())
	}
	if calls := commandCleanupExecuteCalls(t, f.bridge); calls != 0 {
		t.Fatalf("native menu selection executed a Host command: %d", calls)
	}
	if f.a.notice != "" {
		t.Fatalf("native menu selection produced a Host/refusal notice: %q", f.a.notice)
	}
}

func TestNativeCommandRichPickPopupMenuRetainsTokenUntilSelection(t *testing.T) {
	for _, via := range []string{"click", "highlight-enter"} {
		t.Run(via, func(t *testing.T) {
			f, runtime := newNativeCommandRichPickFixture(t, `globalThis.__np={apply:function(ctx){
				ctx.commandUi.register({name:'rich-pick-popup-first',label:'Rich popup first',ui:{kind:'action',run:session=>ctx.log('wrong-popup-row:'+session.sessionId)}});
				ctx.commandUi.register({name:'rich-pick-popup-target',label:'Rich popup target',ui:{kind:'popupSelect',options:async()=>[{id:'keep',label:'Apply rich popup choice',payload:{id:'original-payload'}}],onSelect:async(option,session)=>ctx.log('rich-popup-selected:'+session.sessionId+':'+option.payload.id)}});
			}}`)
			const token = "/rich-pick-popup"
			before, prompt, file := nativeCommandRichPickDraft(t, f, token)
			nativeCommandRichPickMenu(t, f, via, "Rich popup first", "Rich popup target")
			popup, err := runtime.CommandPopup(f.a.sessionID)
			if err != nil || !popup.Open || popup.Command != "rich-pick-popup-target" {
				t.Fatalf("rich menu selection did not open its native popup: %+v; err=%v; draft=%q; notice=%q; Host execute=%d", popup, err, f.a.draft, f.a.notice, commandCleanupExecuteCalls(t, f.bridge))
			}
			if got := f.a.composerDraftSnapshot(); !reflect.DeepEqual(got, before) || f.a.composerPromptText() != prompt {
				t.Fatalf("opening a popup consumed the token/suffix/reference: before=%+v after=%+v", before, got)
			}
			if nativeCommandRichPickLogCount(runtime, "wrong-popup-row:"+f.a.sessionID) != 0 || nativeCommandRichPickLogCount(runtime, "rich-popup-selected:"+f.a.sessionID+":original-payload") != 0 {
				t.Fatal("opening the target popup invoked a command or selected an option")
			}
			assertNativeCommandRichPickRail(t, f, file)
			commandCleanupImage(t, f.view, "rich-pick-popup-"+via+"-open-keeps-token")
			commandCleanupWait(t, f.view, func() bool { return f.view.HasText("Apply rich popup choice") })
			if err := f.view.Click("Apply rich popup choice"); err != nil {
				t.Fatal(err)
			}
			f.view.Frame()
			popup, err = runtime.CommandPopup(f.a.sessionID)
			if err != nil || popup.Open || nativeCommandRichPickLogCount(runtime, "rich-popup-selected:"+f.a.sessionID+":original-payload") != 1 {
				t.Fatalf("popup choice did not settle once with its original payload/session: %+v; err=%v; problems=%v", popup, err, runtime.Problems())
			}
			want := workspace.DraftSnapshot{Text: strings.TrimPrefix(before.Text, token), References: append([]workspace.DraftReference(nil), before.References...)}
			for i := range want.References {
				want.References[i].Offset -= len([]rune(token))
			}
			if got := f.a.composerDraftSnapshot(); !reflect.DeepEqual(got, want) || f.a.composerPromptText() != strings.TrimPrefix(prompt, token) {
				t.Fatalf("popup selection changed more than its trigger span: got=%+v want=%+v", got, want)
			}
			assertNativeCommandRichPickRail(t, f, file)
			commandCleanupImage(t, f.view, "rich-pick-popup-"+via+"-selected-keeps-suffix")
		})
	}
}

func TestNativeCommandRichPickActionMenuConsumesOnlyTokenOnce(t *testing.T) {
	for _, via := range []string{"click", "highlight-enter"} {
		t.Run(via, func(t *testing.T) {
			f, runtime := newNativeCommandRichPickFixture(t, `globalThis.__np={apply:function(ctx){
				ctx.commandUi.register({name:'rich-pick-action-first',label:'Rich action first',ui:{kind:'action',run:session=>ctx.log('wrong-action-row:'+session.sessionId)}});
				ctx.commandUi.register({name:'rich-pick-action-target',label:'Rich action target',ui:{kind:'action',run:session=>ctx.log('rich-action:'+session.sessionId)}});
			}}`)
			const token = "/rich-pick-action"
			before, prompt, file := nativeCommandRichPickDraft(t, f, token)
			nativeCommandRichPickMenu(t, f, via, "Rich action first", "Rich action target")
			// Extra frames must not replay a queued pick or invoke the action twice.
			f.view.Frame()
			f.view.Frame()
			if got := nativeCommandRichPickLogCount(runtime, "rich-action:"+f.a.sessionID); got != 1 || nativeCommandRichPickLogCount(runtime, "wrong-action-row:"+f.a.sessionID) != 0 {
				t.Fatalf("rich action must run the selected callback once: target=%d; problems=%v; notice=%q; Host execute=%d", got, runtime.Problems(), f.a.notice, commandCleanupExecuteCalls(t, f.bridge))
			}
			want := workspace.DraftSnapshot{Text: strings.TrimPrefix(before.Text, token), References: append([]workspace.DraftReference(nil), before.References...)}
			for i := range want.References {
				want.References[i].Offset -= len([]rune(token))
			}
			if got := f.a.composerDraftSnapshot(); !reflect.DeepEqual(got, want) || f.a.composerPromptText() != strings.TrimPrefix(prompt, token) {
				t.Fatalf("action changed its suffix or reference identity: got=%+v want=%+v", got, want)
			}
			if refs := f.a.composerDraftReferences(); len(refs) != 1 || refs[0].ID != "reference-1" || refs[0].Kind != composerReferenceSession {
				t.Fatalf("action flattened or retargeted the reference atom: %+v", refs)
			}
			assertNativeCommandRichPickRail(t, f, file)
			commandCleanupImage(t, f.view, "rich-pick-action-"+via+"-keeps-suffix-reference-rail")
		})
	}
}
