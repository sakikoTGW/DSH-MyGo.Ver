package app

import (
	"encoding/json"
	"reflect"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Pinned alpha.2 ui-commands/service.ts:327-344 classifies a contribution
// before awaiting the Host directory. A nonbare contribution returns the
// ordinary submission outcome; a Host decoration still needs its descriptor.
func TestNativeCommandArguedFallbackBeforeHostDirectory(t *testing.T) {
	for _, state := range []string{"failed", "pending"} {
		for _, separator := range []struct{ name, text string }{
			{"space", " "}, {"tab", "\t"}, {"newline", "\n"},
			{"vertical-tab", "\v"}, {"form-feed", "\f"}, {"nbsp", "\u00a0"},
			{"bom", "\ufeff"}, {"line-separator", "\u2028"},
		} {
			t.Run(state+"/"+separator.name, func(t *testing.T) {
				f := commandCatalogFixture49(t)
				runtime := nativeCommandProductRuntime(t, f.a, `globalThis.__np={apply:function(ctx){ctx.commandUi.register({name:'choose',label:'Choose a native action',ui:{kind:'action',run:session=>ctx.log('choose-action:'+session.sessionId)}})}}`)
				if state == "failed" {
					f.failCatalog(t)
				} else {
					f.holdDirectory(t, false)
					f.a.hostCommandSnapshot()
					f.directoryRequested(t)
				}
				before := commandCatalogDraft49(t, f, "/choose"+separator.text+"notes")
				commandCleanupImage(t, f.view, "native-argued-"+state+"-"+separator.name+"-before-enter")
				f.view.Key(0, ui.KeyEnter)
				f.view.Frame()
				commandCleanupImage(t, f.view, "native-argued-"+state+"-"+separator.name+"-after-enter")
				if nativeCommandRichPickLogCount(runtime, "choose-action:one") != 0 {
					t.Fatal("argued contribution invoked its bare action")
				}
				if !f.a.sending[f.a.sessionID] {
					t.Fatalf("argued contribution did not hand off before the %s Host directory: notice=%q draft=%q", state, f.a.notice, f.a.draft)
				}
				if state == "pending" {
					// The transport fixture serializes requests. Release only after
					// observing the real ordinary-send handoff while list is pending.
					f.releaseDirectory(t, "empty")
				}
				commandCatalogAssertOrdinary49(t, f, before)
			})
		}
	}
}

func TestNativeCommandArguedFallbackBareKeepsActionAndAttachmentPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, spec, outer string
		attached          bool
		action            bool
	}{
		{name: "action-ready-attachment", attached: true, action: true, spec: "{kind:'action',run:session=>ctx.log('bare-action:'+session.sessionId)}"},
		{name: "action-outer-whitespace", outer: "\ufeff\u00a0", attached: true, action: true, spec: "{kind:'action',run:session=>ctx.log('bare-action:'+session.sessionId)}"},
		{name: "popup-bare", spec: "{kind:'popupSelect',options:async()=>[{id:'one',label:'Pick one'}],onSelect:async()=>{}}"},
		{name: "popup-refuses-attachment", attached: true, spec: "{kind:'popupSelect',options:async()=>[{id:'one',label:'Pick one'}],onSelect:async()=>{}}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := commandCatalogFixture49(t)
			runtime := nativeCommandProductRuntime(t, f.a, "globalThis.__np={apply:function(ctx){ctx.commandUi.register({name:'choose',label:'DisplayChoice',ui:"+tc.spec+"})}}")
			f.failCatalog(t)
			var files []*composerAttachment
			if tc.attached {
				files = append(files, f.staged("keep.pdf", "receipt-bare"))
			}
			f.view.Frame()
			f.view.Type(tc.outer + "/choose" + tc.outer)
			f.view.Frame()
			f.view.Key(0, ui.KeyEscape)
			f.view.Frame()
			f.view.Key(0, ui.KeyEnter)
			f.view.Frame()
			f.view.Frame()
			commandCleanupImage(t, f.view, "native-"+tc.name)
			popup, err := runtime.CommandPopup(f.a.sessionID)
			if err != nil {
				t.Fatal(err)
			}
			wantPopup := !tc.action && !tc.attached
			if popup.Open != wantPopup || nativeCommandRichPickLogCount(runtime, "bare-action:one") != boolCount49(tc.action) || f.a.sending[f.a.sessionID] || commandCleanupExecuteCalls(t, f.bridge) != 0 || !reflect.DeepEqual(f.a.composerAttachmentList(), files) {
				t.Fatalf("bare contribution changed dispatch/attachment policy: popup=%+v draft=%q files=%+v notice=%q", popup, f.a.draft, f.a.composerAttachmentList(), f.a.notice)
			}
			if tc.action {
				if f.a.draft != "" || f.a.notice != "" {
					t.Fatalf("bare action did not consume only its token: draft=%q notice=%q", f.a.draft, f.a.notice)
				}
			} else if f.a.draft != "/choose" || tc.attached && f.a.notice != "/choose 不接受附件，请先移除附件" {
				t.Fatalf("bare popup lost its token or attachment refusal: draft=%q notice=%q", f.a.draft, f.a.notice)
			}
		})
	}
}

func boolCount49(value bool) int {
	if value {
		return 1
	}
	return 0
}

func TestNativeCommandArguedFallbackDecorationUsesHostClaim(t *testing.T) {
	for _, tc := range []struct{ name, separator string }{{"space", " "}, {"nbsp", "\u00a0"}, {"bom", "\ufeff"}} {
		t.Run(tc.name, func(t *testing.T) {
			f := commandCatalogFixture49(t)
			f.commands(dsh.CommandDescriptor{Name: "native-test", DefinitionID: "third-party/decorated", Input: &dsh.CommandInput{Attachments: true}})
			runtime := commandCleanupNativeUI(t, f, true, false)
			f.staged("host.pdf", "receipt-decorated-argued")
			f.view.Frame()
			want := "/native-test" + tc.separator + "details"
			f.view.Type(want)
			f.view.Frame()
			f.view.Key(0, ui.KeyEscape)
			f.view.Frame()
			f.view.Key(0, ui.KeyEnter)
			f.view.Frame()
			commandCleanupImage(t, f.view, "native-decorated-argued-"+tc.name+"-after-enter")
			if f.a.sending[f.a.sessionID] {
				t.Fatal("Host-decorated argued input incorrectly took the contribution fallback")
			}
			args := f.submitted(t)
			var line string
			var attachments []dsh.AttachmentRef
			if len(args) != 3 || json.Unmarshal(args[1], &line) != nil || line != want || json.Unmarshal(args[2], &attachments) != nil || len(attachments) != 1 || attachments[0].ReceiptID != "receipt-decorated-argued" {
				t.Fatalf("decorated argued input lost its Host descriptor/envelope: %s", args)
			}
			f.settle(t, "success")
			popup, err := runtime.CommandPopup(f.a.sessionID)
			if err != nil || popup.Open || f.a.draft != "" || len(f.a.composerAttachmentList()) != 0 || commandCleanupExecuteCalls(t, f.bridge) != 1 {
				t.Fatalf("decorated argued command did not settle once through Host: popup=%+v error=%v draft=%q", popup, err, f.a.draft)
			}
			commandCleanupImage(t, f.view, "native-decorated-argued-"+tc.name+"-settled")
		})
	}
}

func TestNativeCommandArguedFallbackDecorationKeepsDirectoryGate(t *testing.T) {
	for _, state := range []string{"failed", "pending"} {
		t.Run(state, func(t *testing.T) {
			f := commandCatalogFixture49(t)
			commandCleanupNativeUI(t, f, true, false)
			if state == "failed" {
				f.failCatalog(t)
			} else {
				f.holdDirectory(t, false)
				f.a.hostCommandSnapshot()
				f.directoryRequested(t)
			}
			before := commandCatalogDraft49(t, f, "/native-test details")
			f.view.Key(0, ui.KeyEnter)
			f.view.Frame()
			commandCleanupImage(t, f.view, "native-decorated-argued-directory-"+state)
			if f.a.sending[f.a.sessionID] || commandCleanupExecuteCalls(t, f.bridge) != 0 || !reflect.DeepEqual(f.a.composerDraftSnapshot(), before.draft) || !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{before.attachment}) {
				t.Fatalf("Host decoration bypassed its %s directory gate: notice=%q draft=%q", state, f.a.notice, f.a.draft)
			}
		})
	}
}
