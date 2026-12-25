package app

import (
	"reflect"
	"testing"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

// Pinned alpha.2 packages/client/ui-commands/src/client/service.ts:337-345
// resolves Enter through the registered name, regardless of its display label.
func nativeCommandAliasFixture(t *testing.T, logic string) (*desktop, *nativeplugin.Runtime, *ui.Tester) {
	t.Helper()
	a, _ := composerPersistenceFixture(t)
	a.focusInput = true
	a.settings.locale = "en-US"
	previous := captureHostCommandCache()
	t.Cleanup(func() { restoreHostCommandCache(previous) })
	seedHostCommandCache(a.sessionID, nil)
	runtime := nativeCommandProductRuntime(t, a, logic)
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Background(workbenchTheme.Background).Children(func() {
			if a.notice != "" {
				appText(c, a.notice)
			}
			ui.Spacer(c)
			a.composerCard(c)
		})
		a.nativePluginOverlays(c)
	}, 1000, 480)
	view.SetLocale("en-US")
	view.Frame()
	return a, runtime, view
}

func nativeCommandAliasEnter(view *ui.Tester, line string) {
	view.Type(line)
	view.Frame()
	// Bare Enter must reach command adjudication rather than pick a menu row.
	view.Key(0, ui.KeyEscape)
	view.Frame()
	view.Key(0, ui.KeyEnter)
	view.Frame()
}

func nativeCommandAliasLogCount(runtime *nativeplugin.Runtime, message string) int {
	count := 0
	for _, problem := range runtime.Problems() {
		if problem.Code == "plugin_log" && problem.Message == message {
			count++
		}
	}
	return count
}

func TestNativeCommandDisplayLabelIsNotEnterAlias(t *testing.T) {
	a, runtime, view := nativeCommandAliasFixture(t, `globalThis.__np={apply:function(ctx){
		ctx.commandUi.register({name:'parity-action',label:'DisplayAction',ui:{kind:'action',run:session=>ctx.log('activated:'+session.sessionId)}});
	}}`)
	attachment := &composerAttachment{Name: "keep-report.pdf", ReceiptID: "keep-receipt", Size: 7, MediaType: "application/pdf"}
	a.composerFiles = map[string][]*composerAttachment{a.sessionID: {attachment}}
	view.Frame()
	nativeCommandAliasEnter(view, "/DisplayAction")
	nativeCommandEvidence(t, view, "alias-action-label-enter")
	if count := nativeCommandAliasLogCount(runtime, "activated:one"); count != 0 {
		t.Fatalf("display label /DisplayAction activated registered command /parity-action %d time(s); draft=%q", count, a.draft)
	}
	if a.draft != "/DisplayAction" {
		t.Fatalf("unmatched display label changed the draft: %q", a.draft)
	}
	t.Logf("label Enter: activations=0, draft=%q, rendered=%q", a.draft, view.Texts())

	view.Key(ui.Cmd, ui.KeyA)
	view.Key(0, ui.KeyBackspace)
	nativeCommandAliasEnter(view, "/parity-action")
	view.Frame()
	view.Frame()
	nativeCommandEvidence(t, view, "alias-action-name-enter")
	if count := nativeCommandAliasLogCount(runtime, "activated:one"); count != 1 || a.draft != "" {
		t.Fatalf("registered name must activate once and consume its token: activations=%d draft=%q", count, a.draft)
	}
	if files := a.composerAttachmentList(); !reflect.DeepEqual(files, []*composerAttachment{attachment}) || !view.HasText("keep-report.pdf") {
		t.Fatalf("native action changed staged attachments: %+v; rendered=%q", files, view.Texts())
	}
	t.Logf("name Enter: activations=1, draft consumed, attachment retained; rendered=%q", view.Texts())
}

func TestNativeCommandDisplayLabelKeepsCanonicalPopupFlow(t *testing.T) {
	a, runtime, view := nativeCommandAliasFixture(t, `globalThis.__np={apply:function(ctx){
		ctx.commandUi.register({name:'parity-popup',label:'DisplayPopup',ui:{kind:'popupSelect',options:async(session)=>{ctx.log('opened:'+session.sessionId);return [{id:'apply',label:'Apply choice'}]},onSelect:async(option,session)=>ctx.log('selected:'+session.sessionId)}});
	}}`)
	nativeCommandAliasEnter(view, "/DisplayPopup")
	nativeCommandEvidence(t, view, "alias-popup-label-enter")
	popup, err := runtime.CommandPopup(a.sessionID)
	if err != nil || popup.Open || nativeCommandAliasLogCount(runtime, "opened:one") != 0 || a.draft != "/DisplayPopup" {
		t.Fatalf("display label activated its native popup: popup=%+v error=%v draft=%q", popup, err, a.draft)
	}
	t.Logf("popup label Enter: activations=0, draft=%q", a.draft)

	view.Key(ui.Cmd, ui.KeyA)
	view.Key(0, ui.KeyBackspace)
	nativeCommandAliasEnter(view, "/parity-popup")
	view.Frame()
	popup, err = runtime.CommandPopup(a.sessionID)
	if err != nil || !popup.Open || popup.Command != "parity-popup" || a.draft != "/parity-popup" || nativeCommandAliasLogCount(runtime, "opened:one") != 1 || !view.HasText("Apply choice") {
		t.Fatalf("registered name did not open its native popup once while retaining its token: popup=%+v error=%v draft=%q rendered=%q", popup, err, a.draft, view.Texts())
	}
	nativeCommandEvidence(t, view, "alias-popup-name-open")
	if err := view.Click("Apply choice"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	view.Frame()
	popup, err = runtime.CommandPopup(a.sessionID)
	if err != nil || popup.Open || a.draft != "" || nativeCommandAliasLogCount(runtime, "selected:one") != 1 {
		t.Fatalf("native popup selection did not settle once and consume its token: popup=%+v error=%v draft=%q problems=%v", popup, err, a.draft, runtime.Problems())
	}
	nativeCommandEvidence(t, view, "alias-popup-name-selected")
	t.Log("popup name Enter: opened once, selected once, token consumed after selection")
}
