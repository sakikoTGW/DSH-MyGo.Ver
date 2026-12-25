package app

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

func popupRetryFixture64(t *testing.T) (*desktop, *nativeplugin.Runtime, *ui.Tester) {
	t.Helper()
	a := &desktop{sessionID: "popup-retry64", draft: "/choose suffix"}
	runtime := nativeCommandProductRuntime(t, a, `
globalThis.__popupOptionsPending = [];
globalThis.__popupOptionsAttempts = 0;
globalThis.__np = {
  apply: function(ctx) {
    ctx.commandUi.register({
      name: 'choose',
      ui: {
        kind: 'popupSelect',
        searchLabels: () => ({placeholder: 'Search models', empty: 'No models', noResults: 'No matching models'}),
        options: function() {
          globalThis.__popupOptionsAttempts++;
          return new Promise(function(resolve, reject) {
            globalThis.__popupOptionsPending.push({resolve: resolve, reject: reject});
          });
        },
        onSelect: async function(option, session) { ctx.log('picked:' + session.sessionId + ':' + option.id) }
      }
    });
    ctx.commandUi.register({
      name: 'settle-popup-options',
      ui: {
        kind: 'action',
        run: function() {
          var pending = globalThis.__popupOptionsPending.shift();
          if (!pending) throw new Error('no popup options request is pending');
          if (globalThis.__popupOptionsAttempts === 1) {
            pending.reject(new Error('catalog request failed'));
            return;
          }
          pending.resolve([
            {id: 'beta', label: 'Beta model'},
            {id: 'gamma', label: 'Gamma model'}
          ]);
        }
      }
    });
  }
};`)
	items := a.slashMenuItems("choose", true)
	if len(items) != 1 {
		t.Fatalf("choose command missing or fixture action leaked into filter: %+v", items)
	}
	a.applyComposerTriggerPick(ui.Element{}, &composerTriggerMenu{trigger: '/', items: items, pick: 0, start: 0, end: 7})
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.nativeCommandPopup(c)
	}, 700, 600)
	view.SetLocale("en-US")
	view.Frame()
	return a, runtime, view
}

func settlePopupOptions64(t *testing.T, a *desktop, runtime *nativeplugin.Runtime) {
	t.Helper()
	if err := runtime.ActivateCommand("settle-popup-options", a.sessionID, map[string]any{}); err != nil {
		t.Fatalf("settle popup options through native commandUi action: %v", err)
	}
}

func popupRetryEvidence64(t *testing.T, view *ui.Tester, stage string) {
	t.Helper()
	dir := os.Getenv("DSH_COMMAND_INPUT64_EVIDENCE")
	if dir == "" {
		dir = t.ArtifactDir()
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := strings.ReplaceAll(t.Name(), "/", "-") + "-" + stage + ".png"
	file, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, view.Image()), file.Close()); err != nil {
		t.Fatal(err)
	}
	t.Logf("native popup frame: %s", filepath.Join(dir, name))
}

func waitNativePopupStatus64(t *testing.T, a *desktop, runtime *nativeplugin.Runtime, want string) nativeplugin.CommandPopupState {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		state, err := runtime.CommandPopup(a.sessionID)
		if err != nil {
			t.Fatal(err)
		}
		if state.Status == want {
			return state
		}
		time.Sleep(time.Millisecond)
	}
	state, err := runtime.CommandPopup(a.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	t.Fatalf("popup stayed %q, want %q: %+v", state.Status, want, state)
	return state
}

func TestNativeCommandPopupPendingFailureRetryPreservesSearchParity64(t *testing.T) {
	for _, settleKey := range []string{"Enter", "Tab"} {
		t.Run(settleKey, func(t *testing.T) {
			a, runtime, view := popupRetryFixture64(t)
			pending := popupState62(t, a, runtime)
			if pending.Status != "pending" || !view.HasText("Search models") || !view.Focused("Search models") {
				t.Fatalf("search must be mounted and focused while options are pending: state=%+v texts=%v", pending, view.Texts())
			}
			popupRetryEvidence64(t, view, "pending")

			view.Type("Beta")
			view.Frame()
			if state := popupState62(t, a, runtime); state.Search != "Beta" || !view.Focused("Search models") {
				t.Fatalf("search typing was lost during pending state: state=%+v focused=%v", state, view.Focused("Search models"))
			}
			settlePopupOptions64(t, a, runtime)
			failed := waitNativePopupStatus64(t, a, runtime, "failed")
			view.Frame()
			if failed.Error != "catalog request failed" || failed.Search != "Beta" || !view.HasText("catalog request failed") || !view.HasText("Retry") || !view.Focused("Search models") {
				t.Fatalf("failure must retain focused search and expose retry: state=%+v texts=%v focused=%v", failed, view.Texts(), view.Focused("Search models"))
			}
			view.Type(" model")
			view.Frame()
			if state := popupState62(t, a, runtime); state.Search != "Beta model" || !view.Focused("Search models") {
				t.Fatalf("failed search no longer accepts typing at its retained caret: state=%+v texts=%v", state, view.Texts())
			}
			popupRetryEvidence64(t, view, "failed")
			view.Key(0, ui.KeyEnter)
			view.Frame()
			if state := popupState62(t, a, runtime); !state.Open || state.Status != "failed" || a.draft != "/choose suffix" {
				t.Fatalf("Enter during failed options consumed the draft or dismissed retry: state=%+v draft=%q", state, a.draft)
			}
			view.Key(0, ui.KeyTab)
			view.Frame()
			if !view.Focused("Retry") {
				t.Fatalf("Tab from failed search did not reach Retry: %v", view.AccessAll())
			}

			if err := view.Click("Retry"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			retrying := popupState62(t, a, runtime)
			if retrying.Status != "pending" || retrying.Error != "" || retrying.Search != "Beta model" || !view.HasText("Search models") {
				t.Fatalf("retry did not preserve the query and searchable control: state=%+v texts=%v", retrying, view.Texts())
			}
			settlePopupOptions64(t, a, runtime)
			ready := waitNativePopupStatus64(t, a, runtime, "ready")
			view.Frame()
			if ready.Search != "Beta model" || len(ready.Options) != 1 || ready.Options[0].ID != "beta" || !view.HasText("Beta model") || view.HasText("Gamma model") {
				t.Fatalf("ready retry did not preserve/filter the search: state=%+v texts=%v", ready, view.Texts())
			}
			popupRetryEvidence64(t, view, "ready")

			if !view.Focused("Search models") {
				if err := view.Click("Search models"); err != nil {
					t.Fatal(err)
				}
			}
			key := ui.KeyEnter
			if settleKey == "Tab" {
				key = ui.KeyTab
			}
			view.Key(0, key)
			view.Frame()
			settled := popupState62(t, a, runtime)
			if settled.Open || a.draft != " suffix" || nativeCommandRichPickLogCount(runtime, "picked:popup-retry64:beta") != 1 {
				t.Fatalf("%s did not select the refined row once: state=%+v draft=%q problems=%v", settleKey, settled, a.draft, runtime.Problems())
			}
		})
	}
}
