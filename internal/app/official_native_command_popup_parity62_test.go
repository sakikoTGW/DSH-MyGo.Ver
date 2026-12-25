package app

import (
	"fmt"
	"testing"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

// Pinned alpha.2 PopupSelectView.tsx:99-145: Tab settles the filtered
// highlight, Shift+Tab dismisses, and entering a row changes the highlight.
const popupOptions62 = `()=>[{id:'alpha',label:'Alpha model',detail:'First choice'},{id:'beta',label:'Beta model',detail:'Second choice'},{id:'gamma',label:'Gamma model',detail:'Third choice'}]`

func popupFixture62(t *testing.T, options string) (*desktop, *nativeplugin.Runtime, *ui.Tester) {
	t.Helper()
	a := &desktop{sessionID: "popup-parity62", draft: "/choose suffix"}
	runtime := nativeCommandProductRuntime(t, a, fmt.Sprintf(`globalThis.__np={apply:function(ctx){ctx.commandUi.register({name:'choose',ui:{kind:'popupSelect',searchLabels:()=>({placeholder:'Search models',empty:'No models',noResults:'No matching models'}),options:%s,onSelect:async(option,session)=>ctx.log('picked:'+session.sessionId+':'+option.id)}})}}`, options))
	items := a.slashMenuItems("choose", true)
	if len(items) != 1 {
		t.Fatalf("choose command missing: %+v", items)
	}
	a.applyComposerTriggerPick(ui.Element{}, &composerTriggerMenu{trigger: '/', items: items, pick: 0, start: 0, end: 7})
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Children(func() {
			ui.Spacer(c)
			input := ui.TextInput(c.Key("composer62"), &a.draft).Label("Composer").FillWidth().Height(38)
			if a.focusInput {
				input.Focus()
				a.focusInput = false
			}
		})
		a.nativeCommandPopup(c)
	}, 700, 600)
	view.SetLocale("en-US")
	view.Frame()
	return a, runtime, view
}

func popupState62(t *testing.T, a *desktop, runtime *nativeplugin.Runtime) nativeplugin.CommandPopupState {
	t.Helper()
	state, err := runtime.CommandPopup(a.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func popupMove62(t *testing.T, view *ui.Tester, label string) {
	t.Helper()
	box, ok := view.Find(label)
	if !ok {
		t.Fatalf("row %q missing: %v", label, view.Texts())
	}
	view.Move(box.X+box.W/2, box.Y+box.H/2)
	view.Frame()
}

func TestNativeCommandPopupTabSettlesFilteredHighlightParity62(t *testing.T) {
	for _, filtered := range []bool{false, true} {
		t.Run(fmt.Sprint("filtered=", filtered), func(t *testing.T) {
			a, runtime, view := popupFixture62(t, popupOptions62)
			if !view.Focused("Search models") {
				t.Fatal("popup did not focus its search input")
			}
			if filtered {
				view.Type("Beta")
				view.Frame()
				if view.HasText("Alpha model") || view.HasText("Gamma model") {
					t.Fatalf("search did not filter the real popup: %v", view.Texts())
				}
			} else {
				view.Key(0, ui.KeyDown)
				view.Frame()
			}
			nativeCommandEvidence(t, view, fmt.Sprint("parity62-tab-before-filtered-", filtered))
			view.Key(0, ui.KeyTab)
			view.Frame()
			state := popupState62(t, a, runtime)
			if state.Open || a.draft != " suffix" || nativeCommandRichPickLogCount(runtime, "picked:popup-parity62:beta") != 1 {
				t.Fatalf("Tab did not settle Beta once and consume only its trigger: state=%+v draft=%q problems=%v", state, a.draft, runtime.Problems())
			}
			view.Frame()
			if !view.Focused("Composer") {
				t.Fatal("selection did not restore composer focus")
			}
		})
	}
}

func TestNativeCommandPopupShiftTabDismissesParity62(t *testing.T) {
	for _, tc := range []struct{ name, options, query string }{
		{"ready", popupOptions62, ""},
		{"pending", `()=>new Promise(()=>{})`, ""},
		{"failed", `()=>Promise.reject(new Error('Options failed'))`, ""},
		{"empty", `()=>[]`, ""},
		{"no-results", popupOptions62, "unmatched"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, runtime, view := popupFixture62(t, tc.options)
			if tc.query != "" {
				view.Type(tc.query)
				view.Frame()
			}
			view.Key(ui.Shift, ui.KeyTab)
			view.Frame()
			state := popupState62(t, a, runtime)
			if state.Open || a.draft != "/choose suffix" {
				t.Fatalf("Shift+Tab must close without consuming the draft: state=%+v draft=%q", state, a.draft)
			}
			view.Frame()
			if !view.Focused("Composer") {
				t.Fatal("Shift+Tab did not restore composer focus")
			}
			for _, id := range []string{"alpha", "beta", "gamma"} {
				if nativeCommandRichPickLogCount(runtime, "picked:popup-parity62:"+id) != 0 {
					t.Fatal("dismissal selected an option")
				}
			}
		})
	}
}

func TestNativeCommandPopupMouseEntryAndKeyboardParity62(t *testing.T) {
	for _, keyboard := range []bool{false, true} {
		t.Run(fmt.Sprint("keyboard=", keyboard), func(t *testing.T) {
			a, runtime, view := popupFixture62(t, popupOptions62)
			popupMove62(t, view, "Beta model")
			if state := popupState62(t, a, runtime); state.Active != 1 {
				t.Fatalf("entering Beta did not highlight it: %+v", state)
			}
			nativeCommandEvidence(t, view, "parity62-hover-beta")
			want := "beta"
			if keyboard {
				view.Key(0, ui.KeyDown)
				view.Frame()
				view.Frame()
				if state := popupState62(t, a, runtime); state.Active != 2 {
					t.Fatalf("parked mouse reclaimed the keyboard highlight: %+v", state)
				}
				// Moving inside the same row is not another mouse-enter.
				box, _ := view.Find("Beta model")
				view.Move(box.X+3, box.Y+box.H/2)
				view.Frame()
				if state := popupState62(t, a, runtime); state.Active != 2 {
					t.Fatalf("motion inside Beta reclaimed the keyboard highlight: %+v", state)
				}
				nativeCommandEvidence(t, view, "parity62-keyboard-gamma-pointer-beta")
				want = "gamma"
			}
			view.Key(0, ui.KeyEnter)
			view.Frame()
			if state := popupState62(t, a, runtime); state.Open || nativeCommandRichPickLogCount(runtime, "picked:popup-parity62:"+want) != 1 {
				t.Fatalf("Enter did not settle the visible highlight %s: state=%+v problems=%v", want, state, runtime.Problems())
			}
		})
	}
}

func TestNativeCommandPopupTabWithoutOptionsTraversesParity62(t *testing.T) {
	for _, tc := range []struct{ name, options, query string }{
		{"pending", `()=>new Promise(()=>{})`, ""},
		{"failed", `()=>Promise.reject(new Error('Options failed'))`, ""},
		{"empty", `()=>[]`, ""},
		{"no-results", popupOptions62, "unmatched"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, runtime, view := popupFixture62(t, tc.options)
			if tc.query != "" {
				view.Type(tc.query)
				view.Frame()
			}
			searchFocused := view.Focused("Search models")
			view.Key(0, ui.KeyTab)
			view.Frame()
			if state := popupState62(t, a, runtime); !state.Open || a.draft != "/choose suffix" {
				t.Fatalf("Tab without selectable rows must leave the card open and retain the draft: state=%+v draft=%q", state, a.draft)
			}
			if searchFocused && view.Focused("Search models") {
				t.Fatal("Tab without rows was consumed instead of traversing focus")
			}
			if tc.name == "failed" {
				reachable := view.Focused("Retry")
				for i := 0; i < 3 && !reachable; i++ {
					view.Key(0, ui.KeyTab)
					view.Frame()
					reachable = view.Focused("Retry")
				}
				if !reachable {
					t.Fatalf("failed popup's retry button is not reachable by Tab: %v", view.Texts())
				}
			}
		})
	}
}

func TestNativeCommandPopupTabRespectsConfirmationParity62(t *testing.T) {
	a, runtime, view := popupFixture62(t, `()=>[{id:'beta',label:'Beta model',confirmation:{title:'Apply Beta?',description:'Changes this session.',acknowledgeLabel:'I understand',cancelLabel:'Back',confirmLabel:'Apply model'}}]`)
	view.Key(0, ui.KeyTab)
	view.Frame()
	state := popupState62(t, a, runtime)
	if !state.Open || state.Confirming == nil || !view.HasText("Apply Beta?") || a.draft != "/choose suffix" {
		t.Fatalf("Tab must open the option's confirmation before consuming: state=%+v draft=%q texts=%v", state, a.draft, view.Texts())
	}
	if nativeCommandRichPickLogCount(runtime, "picked:popup-parity62:beta") != 0 {
		t.Fatal("Tab bypassed confirmation")
	}
	nativeCommandEvidence(t, view, "parity62-tab-confirmation")
	if err := view.Click("I understand"); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("Apply model"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if state := popupState62(t, a, runtime); state.Open || a.draft != " suffix" || nativeCommandRichPickLogCount(runtime, "picked:popup-parity62:beta") != 1 {
		t.Fatalf("confirmation did not settle once: state=%+v draft=%q problems=%v", state, a.draft, runtime.Problems())
	}
}
