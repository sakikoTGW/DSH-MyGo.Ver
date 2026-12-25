package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Pinned alpha.2 BrowserController.ts:117-120,163-167 clears an edited
// address draft as soon as Back or Forward is commanded, before the carrier
// reports its next navigation event. The native panel must keep the existing
// checkpoint/title and expose the command's loading state meanwhile.
func TestBrowserHistoryCommandsResetAddressDraftParity63(t *testing.T) {
	for _, tc := range []struct {
		name  string
		label string
		back  bool
	}{
		{name: "back", label: "后退", back: true},
		{name: "forward", label: "前进"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := rightbarFixture(t)
			tab := browserRefreshTab(t, a)
			state := &tab.browser
			const current = "https://history.example/current"
			const draft = "https://unsubmitted.example/never-load"
			const title = "Current history title"
			page := &browserRefreshTestPage{url: current, back: tc.back, forward: !tc.back}
			state.page = page
			state.target, state.address = current, current
			state.restoreURL, state.restoreTitle = current, title
			state.title = title
			state.notice = browserNotice{address: browserFailureInvalid}
			t.Cleanup(state.dispose)

			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				browserPanelToolbar(a, c, state)
			}, 1100, 72)
			view.SetLocale("zh-CN")
			view.Frame()
			field, ok := view.AccessByRole(ui.RoleTextField, "输入 HTTP(S) 地址")
			if !ok {
				t.Fatal("browser address input is missing")
			}
			view.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
			view.Key(ui.Cmd, ui.KeyA)
			view.Type(draft)
			view.Frame()
			field, ok = view.AccessByRole(ui.RoleTextField, "输入 HTTP(S) 地址")
			if !ok || field.Value != draft {
				t.Fatalf("draft setup failed: exists=%v value=%q", ok, field.Value)
			}

			if err := view.Click(tc.label); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			field, ok = view.AccessByRole(ui.RoleTextField, "输入 HTTP(S) 地址")
			if !ok || field.Value != current {
				t.Fatalf("%s left an unsubmitted draft after the command: exists=%v value=%q want=%q", tc.label, ok, field.Value, current)
			}
			calls := page.forwardCalls
			if tc.back {
				calls = page.backCalls
			}
			if calls != 1 || !state.loading || state.notice != (browserNotice{}) {
				t.Fatalf("%s state: calls=%d loading=%v notice=%+v", tc.label, calls, state.loading, state.notice)
			}
			if state.target != current || state.restoreURL != current || state.restoreTitle != title || state.title != title || len(page.loads) != 0 {
				t.Fatalf("%s changed checkpoint/title or loaded a new URL: target=%q checkpoint=%q restoreTitle=%q title=%q loads=%v", tc.label, state.target, state.restoreURL, state.restoreTitle, state.title, page.loads)
			}
			browserHistoryParity63Screenshot(t, view, tc.name+"-after-command")
		})
	}
}

func browserHistoryParity63Screenshot(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_BROWSER_HISTORY63_EVIDENCE")
	if directory == "" {
		directory = filepath.Join(t.ArtifactDir(), "browser-history-draft")
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(directory, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}
