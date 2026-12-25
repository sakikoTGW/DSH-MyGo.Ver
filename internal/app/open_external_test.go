package app

import (
	"encoding/json"
	"errors"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func externalOpenSpy(t *testing.T, fallbackErr error) *[]string {
	t.Helper()
	oldURL, oldPath, oldFallback := externalURLNative, externalPathNative, externalFallback
	t.Cleanup(func() { externalURLNative, externalPathNative, externalFallback = oldURL, oldPath, oldFallback })
	nativeErr := errors.New("local native handler refused")
	externalURLNative = func(string) error { return nativeErr }
	externalPathNative = func(string) error { return nativeErr }
	var opened []string
	externalFallback = func(target string) error {
		opened = append(opened, target)
		return fallbackErr
	}
	return &opened
}

func externalOpenEvidence(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("EXTERNAL_OPEN_EVIDENCE")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, view.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestExternalOpenFallbackContract(t *testing.T) {
	nativeErr, fallbackErr := errors.New("native refused"), errors.New("fallback refused")
	for _, tc := range []struct {
		name         string
		native       func(string) error
		fallbackErr  error
		wantFallback bool
		wantError    bool
	}{
		{"native accepted", func(string) error { return nil }, fallbackErr, false, false},
		{"fallback accepted", func(string) error { return nativeErr }, nil, true, false},
		{"both refused", func(string) error { return nativeErr }, fallbackErr, true, true},
		{"native panicked", func(string) error { panic("native unavailable") }, nil, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := "http://127.0.0.1:45678/authorize?state=local%20state&return=%2Fdone#local"
			fallbackCalled := false
			err := openExternalUsing(target, tc.native, func(got string) error {
				fallbackCalled = true
				if got != target {
					t.Fatalf("fallback changed the URL: %q", got)
				}
				return tc.fallbackErr
			})
			if fallbackCalled != tc.wantFallback || (err != nil) != tc.wantError {
				t.Fatalf("fallback=%v error=%v", fallbackCalled, err)
			}
			if tc.wantError && (!errors.Is(err, nativeErr) || !errors.Is(err, fallbackErr)) {
				t.Fatalf("lost one of the activation failures: %v", err)
			}
		})
	}
	for _, target := range []string{"", "  ", "http://127.0.0.1/\x00bad"} {
		opener := func(string) error { t.Fatal("invalid target reached a handler"); return nil }
		if openExternalUsing(target, opener, opener) == nil {
			t.Fatalf("invalid target accepted: %q", target)
		}
	}
	if openExternalUsing("http://127.0.0.1/", func(string) error { return nativeErr }, func(string) error { panic("fallback unavailable") }) == nil {
		t.Fatal("fallback panic was reported as success")
	}
}

func TestExternalOpenEntryPointsUseFallback(t *testing.T) {
	target := "http://127.0.0.1:45678/authorize?state=local&next=%2Fdone"
	for _, name := range []string{"account", "connector", "markdown", "plugin API"} {
		t.Run(name, func(t *testing.T) {
			opened := externalOpenSpy(t, nil)
			a := &desktop{}
			switch name {
			case "account":
				a.openAccountURL(target)
			case "connector":
				if err := openConnectorAccountURL(target); err != nil {
					t.Fatal(err)
				}
			case "markdown":
				a.markdownStyle().OnLink(target)
			case "plugin API":
				if err := a.nativePluginHostServices().OpenURL(target); err != nil {
					t.Fatal(err)
				}
			}
			if !reflect.DeepEqual(*opened, []string{target}) {
				t.Fatalf("fallback destinations: %q", *opened)
			}
			if a.account.error != "" || a.notice != "" {
				t.Fatalf("accepted fallback left an error: %q / %q", a.account.error, a.notice)
			}
		})
	}
}

func TestExternalOpenToolbarFailureIsVisibleAndRetryClearsIt(t *testing.T) {
	refused := errors.New("local fallback handler refused")
	opened := externalOpenSpy(t, refused)
	a := rightbarFixture(t)
	tab := selectRightbarKind(t, a, "browser")
	target := "http://127.0.0.1:45678/local"
	tab.browser.restoreURL = target
	view := renderRightbar(a)
	if err := view.Click("在系统浏览器中打开"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !strings.Contains(strings.Join(view.Texts(), "\n"), refused.Error()) {
		t.Fatalf("toolbar error invisible: %q", view.Texts())
	}
	externalOpenEvidence(t, view, "toolbar-failure")
	externalFallback = func(string) error { return nil }
	if err := view.Click("在系统浏览器中打开"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if tab.browser.notice.message != "" {
		t.Fatalf("successful retry retained error: %+v", tab.browser.notice)
	}
	if !reflect.DeepEqual(*opened, []string{target}) {
		t.Fatalf("wrong external destination: %q", *opened)
	}
}

func TestExternalOpenAccountErrorSurvivesPolling(t *testing.T) {
	externalOpenSpy(t, errors.New("local fallback handler refused"))
	a := accountTestDesktop()
	a.stateDir = t.TempDir()
	a.account.loaded, a.account.loginOpen = true, true
	raw := json.RawMessage(`{"status":"signed-out","attempt":{"id":"local-attempt","phase":"waiting-browser","authorizeUrl":"http://127.0.0.1:45678/authorize?state=OAUTH_STATE_SENTINEL&code=OAUTH_CODE_SENTINEL"}}`)
	accountTestBridge(t, a, map[string]func() (json.RawMessage, error){
		"startSignIn": func() (json.RawMessage, error) { return raw, nil },
	})
	a.startSignInAttempt()
	before := a.account.error
	if before == "" {
		t.Fatal("failed browser activation reported success")
	}
	debugLog, err := os.ReadFile(filepath.Join(a.stateDir, "signin-debug.log"))
	if err != nil {
		t.Fatalf("read sign-in diagnostic log: %v", err)
	}
	for _, secret := range []string{"OAUTH_STATE_SENTINEL", "OAUTH_CODE_SENTINEL", "/authorize?"} {
		if strings.Contains(string(debugLog), secret) {
			t.Fatalf("sign-in diagnostic log leaked %q", secret)
		}
	}
	a.acceptAccount(raw)
	if a.account.error != before {
		t.Fatalf("poll cleared activation failure: %q", a.account.error)
	}
	view := ui.NewTester(a.view, 1024, 768)
	view.SetLocale("zh-CN")
	if !view.HasText("登录失败") {
		t.Fatalf("login failure invisible: %q", view.Texts())
	}
	externalOpenEvidence(t, view, "account-failure")
	externalFallback = func(string) error { return nil }
	a.openAccountURL("http://127.0.0.1:45678/authorize")
	if a.account.error != "" {
		t.Fatalf("successful retry retained error: %q", a.account.error)
	}
}

func TestExternalOpenConnectorAutomaticFailureIsVisible(t *testing.T) {
	externalOpenSpy(t, errors.New("local fallback handler refused"))
	a, entry := connectorUIFixture(t)
	a.plugins.call = func(_, _ string, _ []any, done func(json.RawMessage, error)) {
		done(json.RawMessage(`"local-operation"`), nil)
	}
	a.runConnectorAccountCommand(entry, connectorCommand{Kind: "start", Operation: "connect"})
	entry.Operation = &connectorOperation{ID: "local-operation", AuthorizationURL: "http://127.0.0.1:45678/authorize"}
	a.applyConnectorAccounts(connectorWatchFrame(t, entry))
	view := renderConnectorUI(a, 720, a.connectorAccountOverlays)
	if !connectorUIHas(view, "The action did not finish") {
		t.Fatalf("automatic OAuth failure invisible: %q", view.Texts())
	}
	externalOpenEvidence(t, view, "connector-failure")
}

func TestExternalOpenMarkdownAndPluginFailureAreVisible(t *testing.T) {
	refused := errors.New("local fallback handler refused")
	externalOpenSpy(t, refused)
	a := &desktop{}
	target := "http://127.0.0.1:45678/local"
	a.markdownStyle().OnLink(target)
	if !strings.Contains(a.notice, refused.Error()) {
		t.Fatalf("markdown lost failure: %q", a.notice)
	}
	a.notice = ""
	err := a.nativePluginHostServices().OpenURL(target)
	if !errors.Is(err, refused) || !strings.Contains(a.notice, refused.Error()) {
		t.Fatalf("API lost failure: %v / %q", err, a.notice)
	}
}

func TestExternalOpenMarkdownFileURLDecodesLocalPath(t *testing.T) {
	opened := externalOpenSpy(t, errors.New("must not reach the system handler"))
	path := filepath.Join(t.TempDir(), "local note #1.md")
	if err := os.WriteFile(path, []byte("local file content"), 0600); err != nil {
		t.Fatal(err)
	}
	slashPath := filepath.ToSlash(path)
	if !strings.HasPrefix(slashPath, "/") {
		slashPath = "/" + slashPath
	}
	link := (&url.URL{Scheme: "file", Path: slashPath}).String()
	a := &desktop{}
	a.markdownStyle().OnLink(link)
	if !a.previewOpen || a.previewText != "local file content" || a.previewTitle != path {
		t.Fatalf("file URL did not preview local file: %q / %q / %q", a.previewTitle, a.previewText, a.notice)
	}
	if len(*opened) != 0 {
		t.Fatal("a previewable file launched a system handler")
	}
}

func TestExternalOpenLargeFileFailureUsesSameFallback(t *testing.T) {
	refused := errors.New("local fallback handler refused")
	opened := externalOpenSpy(t, refused)
	path := filepath.Join(t.TempDir(), "local large file.txt")
	if err := os.WriteFile(path, make([]byte, 2*1024*1024+1), 0600); err != nil {
		t.Fatal(err)
	}
	a := &desktop{}
	a.openFilePreview(path)
	if !reflect.DeepEqual(*opened, []string{path}) || !strings.Contains(a.notice, refused.Error()) {
		t.Fatalf("file opening failed silently: %q / %q", *opened, a.notice)
	}
}
