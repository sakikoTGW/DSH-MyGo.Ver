package app

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui"
)

// This form keeps the secret only in memory until the existing credentials service
// accepts it. The settings namespace owns the reference, as welcome-backend.ts does.
type onboardingWelcomeKey struct {
	draft, errorKey             string
	busy                        bool
	presenceChecked, configured bool
}

var onboardingWelcomeKeyOwner struct {
	owner *desktop
	form  *onboardingWelcomeKey
}

func (a *desktop) welcomeKeyForm() *onboardingWelcomeKey {
	if onboardingWelcomeKeyOwner.owner != a {
		onboardingWelcomeKeyOwner.owner = a
		onboardingWelcomeKeyOwner.form = &onboardingWelcomeKey{}
	}
	return onboardingWelcomeKeyOwner.form
}

func (a *desktop) openWelcomeKey() {
	s := a.welcomeKeyForm()
	s.draft, s.errorKey = "", ""
	a.welcomePage = "key"
}

var onboardingKeyAssignment = regexp.MustCompile(`^[A-Z][A-Z0-9_]*=[^=]`)

func onboardingKeyValidation(value string) string {
	if value == "" {
		return "welcomeKeyBlank"
	}
	for _, ch := range value {
		if ch < 0x21 || ch > 0x7e {
			return "welcomeKeyInvalid"
		}
	}
	if onboardingKeyAssignment.MatchString(value) || len(value) > 1 &&
		(value[0] == '\'' || value[0] == '"' || value[0] == 96) && value[len(value)-1] == value[0] {
		return "welcomeKeyInvalid"
	}
	return ""
}

func (a *desktop) describeWelcomeKey(done func(string, nativeModelCredential, string)) {
	fail := func(key string) { done("", nativeModelCredential{}, key) }
	a.modelCall("settings", "describe", nil, func(raw json.RawMessage, err error) {
		var settings settingsDescribeView
		if err != nil || json.Unmarshal(raw, &settings) != nil {
			fail("welcomeKeyFailed")
			return
		}
		ref := ""
		for _, ns := range settings.Namespaces {
			if ns.NS == "llm-deepseek" {
				var provider struct {
					APIKeyEnv string `json:"apiKeyEnv"`
				}
				if json.Unmarshal(ns.Value, &provider) == nil {
					ref = strings.TrimSpace(provider.APIKeyEnv)
				}
				break
			}
		}
		if ref == "" {
			fail("welcomeKeyUnavailable")
			return
		}
		a.modelCall("credentials", "describe", []any{[]string{ref}}, func(raw json.RawMessage, err error) {
			var metadata map[string]nativeModelCredential
			if err != nil || json.Unmarshal(raw, &metadata) != nil {
				fail("welcomeKeyFailed")
				return
			}
			credential, known := metadata[ref]
			if !known {
				fail("welcomeKeyFailed")
				return
			}
			done(ref, credential, "")
		})
	})
}

// Welcome reads presence only, so a saved key also admits the next application
// launch without ever returning its value to this surface.
func (a *desktop) checkWelcomeKeyPresence() {
	s := a.welcomeKeyForm()
	if s.presenceChecked {
		return
	}
	s.presenceChecked = true
	a.describeWelcomeKey(func(_ string, credential nativeModelCredential, errorKey string) {
		s.configured = errorKey == "" && credential.Configured
	})
}

func (a *desktop) saveWelcomeKey() {
	s := a.welcomeKeyForm()
	if s.busy {
		return
	}
	a.trackWelcomeEvent("api_key_save_click", "")
	value := strings.TrimSpace(s.draft)
	if s.errorKey = onboardingKeyValidation(value); s.errorKey != "" {
		return
	}
	s.busy = true
	fail := func(key string) { s.busy, s.errorKey = false, key }
	// Re-read live settings on every attempt: never write a guessed reference.
	a.describeWelcomeKey(func(ref string, credential nativeModelCredential, errorKey string) {
		if errorKey != "" {
			fail(errorKey)
			return
		}
		if !credential.Writable {
			fail("welcomeKeyReadOnly")
			return
		}
		a.modelCall("credentials", "set", []any{ref, value}, func(_ json.RawMessage, err error) {
			if err != nil {
				// Host diagnostics can contain a credential; show only owned copy.
				fail("welcomeKeyFailed")
				return
			}
			s.busy, s.draft, s.errorKey = false, "", ""
			s.presenceChecked, s.configured = true, true
			a.welcomePage, a.welcomeDismissed = "entry", true
			a.modelEditor.credentialsLoaded, a.modelEditor.loaded = false, false
		})
	})
}

func (a *desktop) leaveWelcomeKey(enter bool) {
	s := a.welcomeKeyForm()
	if s.busy {
		return
	}
	s.draft, s.errorKey = "", ""
	a.welcomePage = "entry"
	if enter {
		a.welcomeDismissed = true
	}
}

// The native form uses welcome.css's 440px field, 48px input, 20/32 heading,
// and 240x44 actions. Scroll the form at short heights; keep actions accessible.
func (a *desktop) welcomeKeyPage(c *ui.Context) {
	s := a.welcomeKeyForm()
	width := min(float32(440), max(float32(0), c.Root().Bounds().W-48))
	height := max(float32(320), c.Root().Bounds().H-40-232)
	ui.Scroll(c.Key("welcome-key-scroll")).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MinHeight(height).Padding(24).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
			ui.Image(c, officialIcon("wordmark")).Width(min(float32(472), width)).Height(40).Fit(ui.Contain).TextColor(ui.Hex("#f9fafb"))
			ui.Box(c).Height(24)
			ui.Column(c).Width(width).AlignItems(ui.Center).Children(func() {
				appText(c, onboardingText(c, "welcomeKeyTitle")).FontSize(20).FixedLineHeight(32).TextColor(ui.Hex("#f9fafb")).TextAlign(ui.Center).FillWidth()
				ui.Box(c).Height(8)
				appText(c, onboardingText(c, "welcomeKeyDescription")).FontSize(16).FixedLineHeight(24).TextColor(ui.Hex("#cfd3d6")).TextAlign(ui.Center).FillWidth()
				ui.Box(c).Height(40)
				before := s.draft
				input := ui.TextInput(c.Key("welcome-key-input"), &s.draft).Password().AutoFocus().Label(onboardingText(c, "welcomeKeyPlaceholder")).
					Placeholder(onboardingText(c, "welcomeKeyPlaceholder")).FillWidth().Height(48).FontSize(14).Padding(7, 14).Radius(12).
					Background(ui.Transparent).TextColor(ui.Hex("#f9fafb")).Border(1, ui.Hex("#82858c")).Disabled(s.busy)
				if input.Focused() {
					input.Border(1, ui.Hex("#f9fafb"))
				}
				if before != s.draft {
					s.errorKey = ""
				}
				if input.Submitted() {
					a.saveWelcomeKey()
				}
				ui.Column(c).FillWidth().MinHeight(52).Padding(8, 0, 0).Children(func() {
					if s.errorKey != "" {
						appText(c, onboardingText(c, s.errorKey)).FontSize(14).FixedLineHeight(22).TextColor(ui.Hex("#f9fafb")).FillWidth().Role(ui.RoleAlert).Label(onboardingText(c, s.errorKey))
					}
				})
			})
		})
	})
	ui.Column(c).FillWidth().Padding(24, 24, 32).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(240).Gap(16).Children(func() {
			label := "welcomeKeySave"
			if s.busy {
				label = "welcomeKeySaving"
			}
			if welcomePrimary(c, onboardingText(c, label)).Disabled(s.busy || strings.TrimSpace(s.draft) == "").Clicked() {
				a.saveWelcomeKey()
			}
			if welcomeSecondary(c, onboardingText(c, "welcomeKeyLater")).Disabled(s.busy).Clicked() {
				a.leaveWelcomeKey(true)
			}
			if welcomeSecondary(c, onboardingText(c, "welcomeKeyBack")).Disabled(s.busy).Background(ui.Transparent).Border(0, ui.Transparent).Clicked() {
				a.leaveWelcomeKey(false)
			}
		})
	})
}
