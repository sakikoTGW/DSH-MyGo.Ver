package app

import (
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Pinned ui-sidebar-browser/browser/url.ts:26-28 applies String.trim and
// String.length. The direct TypeScript oracle is retained with parity50 evidence.
func TestBrowserAddressGrammarUTF16Boundary(t *testing.T) {
	const prefix = "https://example.com/"
	for _, tc := range []struct {
		name, input string
		accepted    bool
	}{
		{"ascii-exact", prefix + strings.Repeat("a", 16384-len(prefix)), true},
		{"ascii-over", prefix + strings.Repeat("a", 16385-len(prefix)), false},
		{"bmp-exact", prefix + strings.Repeat("中", 16384-len(prefix)), true},
		{"bmp-over", prefix + strings.Repeat("中", 16385-len(prefix)), false},
		{"nonbmp-exact", prefix + strings.Repeat("😀", (16384-len(prefix))/2), true},
		{"nonbmp-over", prefix + "a" + strings.Repeat("😀", (16384-len(prefix))/2), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target, failure := browserPanelAddress(tc.input)
			if tc.accepted {
				if failure != "" || !strings.HasPrefix(target, prefix) {
					t.Fatalf("official UTF-16 boundary refused valid address: inputBytes=%d targetBytes=%d failure=%q", len(tc.input), len(target), failure)
				}
			} else if target != "" || failure != browserFailureInvalid {
				t.Fatalf("address beyond 16384 UTF-16 units was admitted: targetBytes=%d failure=%q", len(target), failure)
			}
		})
	}
}

func TestBrowserAddressGrammarECMAScriptTrim(t *testing.T) {
	for _, tc := range []struct {
		name, input, want string
		failure           browserAddressFailure
	}{
		{"nel-fragment-is-data", "https://example.com/#kept\u0085", "https://example.com/#kept%C2%85", ""},
		{"bom-and-nbsp-trim", "\ufeff\u00a0https://example.com/#kept\u00a0\ufeff", "https://example.com/#kept", ""},
		{"only-js-whitespace", " \t\u00a0\ufeff\u2028", "", browserFailureEmpty},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target, failure := browserPanelAddress(tc.input)
			if target != tc.want || failure != tc.failure {
				t.Fatalf("ECMAScript address trim changed content: target=%q failure=%q; want %q %q", target, failure, tc.want, tc.failure)
			}
		})
	}
}

// Input and Go run through the production native panel. Only the external page
// records navigation; no app window, WebView2 instance or network is started.
func TestBrowserAddressGrammarHeadlessNavigation(t *testing.T) {
	const prefix = "https://example.com/"
	const retained = "https://retained.example/document"
	for _, tc := range []struct {
		name, input, want, refusal string
	}{
		{"unicode-under-limit", prefix + strings.Repeat("中", 6000), prefix + strings.Repeat("%E4%B8%AD", 6000), ""},
		{"nel-fragment", prefix + "#kept\u0085", prefix + "#kept%C2%85", ""},
		{"nonbmp-over-limit", prefix + "a" + strings.Repeat("😀", (16384-len(prefix))/2), "", "这个地址无效或过长。"},
		{"protocol-control", "ftp://example.com/document", "", "只支持 HTTP 和 HTTPS 地址；本地文件请使用文档预览。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := rightbarFixture(t)
			tab := browserRefreshTab(t, a)
			a.rightbarPanelOwner().selectTab(tab.id)
			page := &browserHostTestPage{}
			state := &tab.browser
			state.page = page
			state.target, state.restoreURL, state.restoreTitle = retained, retained, "Retained document"
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				ui.Column(c).Fill().Background(c.Theme().Background).Children(func() { browserPanelBody(a, c) })
			}, 1100, 320)
			view.SetLocale("zh-CN")
			view.Frame()
			browserNoticeParityFillAddress(t, view, tc.input)
			browserAddressGrammarImage(t, view, tc.name+"-before-go")
			if err := view.Click("前往"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			browserAddressGrammarImage(t, view, tc.name+"-after-go")
			if tc.refusal == "" {
				if len(page.loads) != 1 || page.URL() != tc.want || state.target != tc.want || state.address != tc.want || state.restoreURL != tc.want || state.notice.address != "" {
					t.Fatalf("Go did not dispatch and retain the official target: loads=%d targetBytes=%d checkpointBytes=%d notice=%+v", len(page.loads), len(state.target), len(state.restoreURL), state.notice)
				}
				t.Logf("Go dispatched canonical target: inputBytes=%d targetBytes=%d", len(tc.input), len(tc.want))
			} else {
				field, exists := view.AccessByRole(ui.RoleTextField, "输入 HTTP(S) 地址")
				if len(page.loads) != 0 || state.target != retained || state.restoreURL != retained || state.restoreTitle != "Retained document" || !view.HasText(tc.refusal) || !exists || field.Value != tc.input {
					t.Fatalf("refused Go changed navigation/checkpoint or lost visible refusal/draft: loads=%d checkpoint=%q refusalVisible=%v fieldExists=%v", len(page.loads), state.restoreURL, view.HasText(tc.refusal), exists)
				}
				t.Log("refused Go preserved the previous navigation, checkpoint and address draft")
			}
		})
	}
}

func browserAddressGrammarImage(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_BROWSER_ADDRESS_GRAMMAR_EVIDENCE")
	if directory == "" {
		directory = filepath.Join(t.ArtifactDir(), "browser-address-grammar")
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, name+".png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(png.Encode(file, view.Image()), file.Close()); err != nil {
		t.Fatal(err)
	}
	t.Logf("native browser ui.Tester frame: %s", path)
}
