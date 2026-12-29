package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func onboardingWelcomeDesktop(t *testing.T) *desktop {
	t.Helper()
	a := &desktop{ctx: context.Background(), stateDir: t.TempDir()}
	a.account.loaded = true
	a.account.view = &accountView{Status: "signed-out"}
	a.admin.connecting = true
	return a
}

func onboardingWelcomeView(a *desktop, width, height int, locale string) *ui.Tester {
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		c.Root().Font(c.Theme().Font).FontSize(c.Theme().FontSize)
		a.welcomeView(c)
	}, width, height)
	view.SetLocale(locale)
	view.Frame()
	return view
}

func takeWelcomeRequest(t *testing.T, a *desktop, service, method string) adminRequest {
	t.Helper()
	if len(a.admin.queue) != 1 {
		t.Fatalf("pending requests = %d, want one %s/%s", len(a.admin.queue), service, method)
	}
	r := a.admin.queue[0]
	a.admin.queue = nil
	if r.service != service || r.method != method {
		t.Fatalf("request = %s/%s, want %s/%s", r.service, r.method, service, method)
	}
	return r
}

func welcomeAcceptReference(t *testing.T, a *desktop, ref string, writable bool) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"namespaces": []any{map[string]any{"ns": "llm-deepseek", "value": map[string]any{"apiKeyEnv": ref}}}})
	if err != nil {
		t.Fatal(err)
	}
	takeWelcomeRequest(t, a, "settings", "describe").done(raw, nil)
	raw, _ = json.Marshal(map[string]any{ref: map[string]any{"writable": writable, "configured": false}})
	takeWelcomeRequest(t, a, "credentials", "describe").done(raw, nil)
}

func TestOnboardingKeyInkInBothThemes(t *testing.T) {
	for _, theme := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
		a := onboardingWelcomeDesktop(t)
		a.welcomePage = "key"
		a.welcomeKeyForm().errorKey = "welcomeKeyInvalid"
		v := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(theme)
			a.welcomeView(c)
		}, 520, 600)
		v.SetLocale("zh-CN")
		v.Frame()
		img := v.Image()
		ink := onboardingRGBA(welcomeColorsFor(theme.Dark).primary)
		for _, key := range []string{"welcomeKeyTitle", "welcomeKeyInvalid"} {
			box, ok := v.Find(onboardingZh[key])
			if !ok || box.X+box.W > 520 {
				t.Fatalf("%s missing or clipped: %+v", key, box)
			}
			visible := false
			for y := box.Y; !visible && y < box.Y+box.H; y++ {
				for x := box.X; x < box.X+box.W; x++ {
					if onboardingNear(onboardingPixel(img, x, y), ink, 48) {
						visible = true
						break
					}
				}
			}
			if !visible {
				t.Errorf("%s has no primary ink (dark=%t)", key, theme.Dark)
			}
		}
	}
}

func TestOnboardingWelcomeKeyEntryAndBack(t *testing.T) {
	for _, failed := range []bool{false, true} {
		t.Run(fmt.Sprint(failed), func(t *testing.T) {
			a := onboardingWelcomeDesktop(t)
			if failed {
				a.welcomePage, a.account.error = "account", "login failed"
			}
			view := onboardingWelcomeView(a, 1024, 680, "zh")
			if err := view.Click("添加 API Key"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			if a.welcomePage != "key" || a.welcomeDismissed || a.panel != "" || !view.HasText(onboardingZh["welcomeKeyTitle"]) {
				t.Fatalf("API Key did not open its own page: page=%s dismissed=%v panel=%s", a.welcomePage, a.welcomeDismissed, a.panel)
			}
			if !view.Focused(onboardingZh["welcomeKeyPlaceholder"]) {
				t.Fatal("API key input did not receive focus")
			}
			view.Type("sk-fixture-visible-only-as-password")
			if strings.Contains(strings.Join(view.Texts(), " "), "sk-fixture-visible-only-as-password") {
				t.Fatal("password appeared as rendered text")
			}
			if err := view.Click(onboardingZh["welcomeKeyBack"]); err != nil {
				t.Fatal(err)
			}
			if a.welcomePage != "entry" || a.welcomeDismissed || a.welcomeKeyForm().draft != "" {
				t.Fatal("back did not clear the draft and return to login")
			}
		})
	}
}

func TestOnboardingWelcomeKeyValidationAndRetry(t *testing.T) {
	a := onboardingWelcomeDesktop(t)
	a.openWelcomeKey()
	view := onboardingWelcomeView(a, 1024, 680, "zh")
	for _, invalid := range []string{"", "sk with-space", "DEEPSEEK_API_KEY=sk-fixture", "\"sk-fixture\"", "'sk-fixture'", "密钥"} {
		a.welcomeKeyForm().draft = invalid
		a.saveWelcomeKey()
		view.Frame()
		if a.welcomeKeyForm().errorKey == "" || len(a.admin.queue) != 0 || a.welcomeDismissed {
			t.Fatalf("invalid paste was accepted: %q", invalid)
		}
	}
	a.welcomeKeyForm().draft = " sk-fixture-secret "
	if err := view.Click(onboardingZh["welcomeKeySave"]); err != nil {
		t.Fatal(err)
	}
	a.saveWelcomeKey()
	a.leaveWelcomeKey(true)
	a.leaveWelcomeKey(false)
	if a.welcomePage != "key" || a.welcomeDismissed || !a.welcomeKeyForm().busy {
		t.Fatal("pending save allowed navigation or duplicate save")
	}
	welcomeAcceptReference(t, a, "CUSTOM_DEEPSEEK_KEY", true)
	r := takeWelcomeRequest(t, a, "credentials", "set")
	if len(r.args) != 2 || r.args[0] != "CUSTOM_DEEPSEEK_KEY" || r.args[1] != "sk-fixture-secret" {
		t.Fatal("save ignored the live settings reference or did not trim the key")
	}
	r.done(nil, errors.New("sensitive diagnostic sk-fixture-secret"))
	view.Frame()
	if !view.HasText(onboardingZh["welcomeKeyFailed"]) || a.welcomeDismissed || a.welcomeKeyForm().draft == "" || strings.Contains(strings.Join(view.Texts(), " "), "sensitive diagnostic") {
		t.Fatal("write failure lost retry state or leaked Host diagnostics")
	}
	if err := view.Click(onboardingZh["welcomeKeySave"]); err != nil {
		t.Fatal(err)
	}
	welcomeAcceptReference(t, a, "REVISED_DEEPSEEK_KEY", true)
	r = takeWelcomeRequest(t, a, "credentials", "set")
	if r.args[0] != "REVISED_DEEPSEEK_KEY" {
		t.Fatal("retry did not re-read the settings reference")
	}
	r.done(json.RawMessage("null"), nil)
	if !a.welcomeDismissed || a.welcomeKeyForm().draft != "" || a.welcomeKeyForm().busy {
		t.Fatal("accepted secret did not clear the form and enter the workspace")
	}
}

func TestOnboardingWelcomeKeyUnavailableAndReadOnly(t *testing.T) {
	for _, state := range []string{"missing", "readonly", "host-failed"} {
		t.Run(state, func(t *testing.T) {
			a := onboardingWelcomeDesktop(t)
			a.openWelcomeKey()
			a.welcomeKeyForm().draft = "sk-fixture"
			a.saveWelcomeKey()
			switch state {
			case "missing":
				takeWelcomeRequest(t, a, "settings", "describe").done(json.RawMessage(`{"namespaces":[]}`), nil)
			case "readonly":
				welcomeAcceptReference(t, a, "READONLY_KEY", false)
			case "host-failed":
				takeWelcomeRequest(t, a, "settings", "describe").done(nil, errors.New("unavailable"))
			}
			view := onboardingWelcomeView(a, 1024, 680, "zh")
			if a.welcomeKeyForm().busy || a.welcomeKeyForm().errorKey == "" || a.welcomeDismissed || len(a.admin.queue) != 0 || !view.HasText(onboardingZh[a.welcomeKeyForm().errorKey]) {
				t.Fatal("unavailable Host or read-only credential was not visibly contained")
			}
		})
	}
}

func TestOnboardingWelcomeKeyPresenceAndKeyboard(t *testing.T) {
	t.Run("configured key bypasses welcome", func(t *testing.T) {
		a := onboardingWelcomeDesktop(t)
		a.client = &dsh.Client{}
		if !a.welcomeActive() || !a.welcomeActive() {
			t.Fatal("fresh welcome hidden before metadata read")
		}
		takeWelcomeRequest(t, a, "settings", "describe").done(json.RawMessage(`{"namespaces":[{"ns":"llm-deepseek","value":{"apiKeyEnv":"PERSISTED"}}]}`), nil)
		takeWelcomeRequest(t, a, "credentials", "describe").done(json.RawMessage(`{"PERSISTED":{"configured":true,"writable":false}}`), nil)
		if a.welcomeActive() {
			t.Fatal("configured key did not bypass welcome after restart")
		}
	})
	t.Run("enter submits and later clears", func(t *testing.T) {
		a := onboardingWelcomeDesktop(t)
		a.openWelcomeKey()
		view := onboardingWelcomeView(a, 1024, 680, "zh")
		view.Type("sk-keyboard-fixture")
		view.Key(0, ui.KeyEnter)
		if !a.welcomeKeyForm().busy {
			t.Fatal("Enter did not submit the form")
		}
		takeWelcomeRequest(t, a, "settings", "describe").done(nil, errors.New("offline"))
		view.Frame()
		if err := view.Click(onboardingZh["welcomeKeyLater"]); err != nil {
			t.Fatal(err)
		}
		if !a.welcomeDismissed || a.welcomeKeyForm().draft != "" || len(a.admin.queue) != 0 {
			t.Fatal("later did not clear the draft without storing it")
		}
	})
}

func TestOnboardingWelcomeKeyWindow(t *testing.T) {
	for _, size := range [][2]int{{800, 600}, {1024, 680}, {1448, 838}} {
		for _, locale := range []string{"zh", "en"} {
			t.Run(fmt.Sprintf("%dx%d-%s", size[0], size[1], locale), func(t *testing.T) {
				a := onboardingWelcomeDesktop(t)
				a.openWelcomeKey()
				a.welcomeKeyForm().errorKey = "welcomeKeyInvalid"
				view := onboardingWelcomeView(a, size[0], size[1], locale)
				copy := onboardingZh
				if locale == "en" {
					copy = onboardingEn
				}
				field, ok := view.AccessByRole(ui.RoleTextField, copy["welcomeKeyPlaceholder"])
				if !ok {
					t.Fatal("no password field")
				}
				for _, key := range []string{"welcomeKeySave", "welcomeKeyLater", "welcomeKeyBack"} {
					r := onboardingButtonBounds(t, view, copy[key])
					if r.X < 0 || r.Y < 40 || r.X+r.W > float32(size[0]) || r.Y+r.H > float32(size[1])-16 || r.H < 44 {
						t.Fatalf("%s is clipped or too small: %+v", key, r)
					}
				}
				errInfo, ok := view.Find(copy["welcomeKeyInvalid"])
				if !ok {
					t.Fatal("error missing")
				}
				save := onboardingButtonBounds(t, view, copy["welcomeKeySave"])
				if field.Bounds.Y < 40 || errInfo.Y < field.Bounds.Y+field.Bounds.H || errInfo.Y+errInfo.H > save.Y-16 {
					t.Fatalf("field/error overlaps window chrome or actions: field=%+v error=%+v save=%+v", field.Bounds, errInfo, save)
				}
				t.Logf("window=%dx%d input=%+v error=%+v actionsGap=%.1f bottomClearance=%.1f", size[0], size[1], field.Bounds, errInfo, save.Y-errInfo.Y-errInfo.H, float32(size[1])-onboardingButtonBounds(t, view, copy["welcomeKeyBack"]).Y-44)
				if dir := os.Getenv("DSH_MYGO_ONBOARDING_SHOTS"); dir != "" {
					if err := os.MkdirAll(dir, 0700); err != nil {
						t.Fatal(err)
					}
					path := filepath.Join(dir, fmt.Sprintf("welcome-key-%dx%d-%s.png", size[0], size[1], locale))
					file, err := os.Create(path)
					if err != nil {
						t.Fatal(err)
					}
					err = png.Encode(file, view.Image())
					file.Close()
					if err != nil {
						t.Fatal(err)
					}
					t.Logf("screenshot: %s", path)
				}
			})
		}
	}
}

func TestOnboardingWelcomeKeyInstalledPersistence(t *testing.T) {
	runtimeRoot := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if runtimeRoot == "" {
		t.Skip("set DSH_MYGO_RUNTIME_ROOT for real credential persistence")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	state := t.TempDir()
	cfg := dsh.Config{RuntimeRoot: runtimeRoot, StateDir: state, ManagementStateDir: state, WorkingDirectory: t.TempDir(), Administration: true}
	client, err := dsh.New(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	a := onboardingWelcomeDesktop(t)
	a.openWelcomeKey()
	a.welcomeKeyForm().draft = "sk-onboarding-fixture-never-a-real-key"
	ref := ""
	a.modelEditor.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if service == "credentials" && method == "set" {
			ref = args[0].(string)
		}
		raw, err := client.Call(ctx, service, method, args...)
		done(raw, err)
	}
	a.saveWelcomeKey()
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	if !a.welcomeDismissed || a.welcomeKeyForm().errorKey != "" || ref == "" {
		t.Fatalf("real Host rejected welcome save: %s", a.welcomeKeyForm().errorKey)
	}
	client, err = dsh.New(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	raw, err := client.Call(ctx, "credentials", "describe", []string{ref})
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]nativeModelCredential
	if json.Unmarshal(raw, &saved) != nil || !saved[ref].Configured || strings.Contains(string(raw), "sk-onboarding-fixture-never-a-real-key") {
		t.Fatal("reopened Host did not retain secret metadata privately")
	}
	reopened := onboardingWelcomeDesktop(t)
	reopened.client, reopened.modelEditor.call = client, a.modelEditor.call
	if reopened.welcomeActive() {
		t.Fatal("real persisted credential did not admit the next welcome launch")
	}
	t.Log("API Key saved through real settings/credentials SDK and remained configured after Host restart; next welcome launch bypassed")
}
