package app

import (
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// alpha.2 url.ts:32 uses WHATWG URL, which recovers slash/backslash separators
// before an explicit HTTP(S) authority. Path and bare-host backslashes are separate.
func TestBrowserAuthoritySeparatorsCanonicalizeExplicitHTTP(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{`https:\example.com/a`, "https://example.com/a"},
		{`https:\\example.com/a`, "https://example.com/a"},
		{`http:\example.com`, "http://example.com/"},
		{`https:/\example.com/a`, "https://example.com/a"},
		{`https:\/example.com/a`, "https://example.com/a"},
		{`https:/\/\Example.COM:00443/a`, "https://example.com/a"},
		{`HTTP:/\Example.COM:80/a?q=1#x`, "http://example.com/a?q=1#x"},
		{`https:\/example.com:00443/a%2fb?next=http://other:080/#Port:443`, "https://example.com/a%2fb?next=http://other:080/#Port:443"},
		{`http:\[::1]:00080/a`, "http://[::1]/a"},
		{`https:\example.com/a//b%2fc?path=\kept`, `https://example.com/a//b%2fc?path=\kept`},
		{`https://example.com/a%5Cb`, "https://example.com/a%5Cb"},
		{`https://example.com/a?q=\kept`, `https://example.com/a?q=\kept`},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, failure := browserPanelAddress(tc.input)
			if failure != "" || got != tc.want {
				t.Fatalf("address %q = %q, %q; want %q", tc.input, got, failure, tc.want)
			}
			if again, failure := browserPanelAddress(got); failure != "" || again != got {
				t.Fatalf("canonical address changed on reparse: %q, %q", again, failure)
			}
		})
	}
}

func TestBrowserAuthoritySeparatorsPreserveAddressRefusals(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  browserAddressFailure
	}{
		{`https:\user:pass@example.com/a`, browserFailureCredentials},
		{`https:\example.com:65536/`, browserFailureInvalid},
		{`https:\`, browserFailureInvalid},
		{`https:\/?q=1`, browserFailureInvalid},
		{`file:\C:/notes.md`, browserFailureProtocol},
		{`javascript:\alert(1)`, browserFailureProtocol},
		{`https:\example.com:-1/`, browserFailureInvalid},
		{`https:\example.com:port/`, browserFailureInvalid},
	} {
		t.Run(tc.input, func(t *testing.T) {
			if target, failure := browserPanelAddress(tc.input); target != "" || failure != tc.want {
				t.Fatalf("address %q = %q, %q; want refusal %q", tc.input, target, failure, tc.want)
			}
		})
	}
}

func browserAuthorityScreenshot(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate browser authority evidence root")
	}
	path := filepath.Join(filepath.Dir(source), "..", "..", ".research", "evidence", "parity45", "browser-authority-backslash", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	encodeErr := png.Encode(file, view.Image())
	closeErr := file.Close()
	if encodeErr != nil {
		t.Fatal(encodeErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}

// The native input and Go controls are real; the page records LoadURL calls.
// This verifies UI dispatch and refusals without launching WebView2 or a window.
func TestBrowserAuthoritySeparatorsHeadlessInputAndRefusal(t *testing.T) {
	a := rightbarFixture(t)
	tab := browserRefreshTab(t, a)
	a.rightbarPanelOwner().selectTab(tab.id)
	page := &browserHostTestPage{}
	tab.browser.page = page
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { browserPanelBody(a, c) })
	}, 1100, 300)
	view.SetLocale("zh-CN")
	view.Frame()
	submit := func(input string) {
		t.Helper()
		if err := view.Click("输入 HTTP(S) 地址"); err != nil {
			t.Fatal(err)
		}
		view.Key(ui.Cmd, ui.KeyA)
		view.Type(input)
		view.Frame()
		if err := view.Click("前往"); err != nil {
			t.Fatal(err)
		}
		view.Frame()
	}
	submit(`HTTPS:/\/Example.COM:00443/a%5Cb?path=\kept#Anchor`)
	const want = `https://example.com/a%5Cb?path=\kept#Anchor`
	if len(page.loads) != 1 || page.URL() != want || tab.browser.address != want || tab.browser.restoreURL != want {
		browserAuthorityScreenshot(t, view, "red-authority-input.png")
		t.Fatalf("Go did not dispatch the canonical authority: loads=%v address=%q checkpoint=%q", page.loads, tab.browser.address, tab.browser.restoreURL)
	}
	browserAuthorityScreenshot(t, view, "01-canonical-authority.png")
	for _, tc := range []struct{ input, message, image string }{
		{`https:\user:pass@example.com/a`, "地址不能包含用户名或密码。", "02-credentials-refused.png"},
		{`https:\example.com:65536/`, "这个地址无效或过长。", "03-invalid-port-refused.png"},
	} {
		submit(tc.input)
		if len(page.loads) != 1 || tab.browser.target != want || tab.browser.restoreURL != want || !view.HasText(tc.message) {
			t.Fatalf("refused authority navigated, replaced the checkpoint or omitted notice: input=%q loads=%v target=%q checkpoint=%q texts=%v", tc.input, page.loads, tab.browser.target, tab.browser.restoreURL, view.Texts())
		}
		browserAuthorityScreenshot(t, view, tc.image)
	}
}

func TestBrowserAuthoritySeparatorsRefusalNeverCreatesGuest(t *testing.T) {
	a := rightbarFixture(t)
	tab := browserRefreshTab(t, a)
	a.rightbarPanelOwner().selectTab(tab.id)
	created := 0
	tab.browser.newPage = func(*desktop, string) (*mygo.WebView, browserPage, error) {
		created++
		return nil, &browserHostTestPage{}, nil
	}
	t.Cleanup(tab.browser.dispose)
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Children(func() { browserPanelBody(a, c) })
	}, 1100, 300)
	view.SetLocale("zh-CN")
	view.Frame()
	if err := view.Click("输入 HTTP(S) 地址"); err != nil {
		t.Fatal(err)
	}
	view.Type(`https:\user:pass@example.com/a`)
	view.Frame()
	if err := view.Click("前往"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if created != 0 || tab.browser.page != nil || tab.browser.target != "" || tab.browser.restoreURL != "" || !view.HasText("地址不能包含用户名或密码。") {
		browserAuthorityScreenshot(t, view, "red-credential-input.png")
		t.Fatalf("refused authority created a guest or lost the correct notice: created=%d target=%q texts=%v", created, tab.browser.target, view.Texts())
	}
	browserAuthorityScreenshot(t, view, "04-credentials-no-guest.png")
}
