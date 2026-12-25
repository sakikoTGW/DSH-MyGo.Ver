package app

import (
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestHostDisplayThemeFollowsSystemAccessibilityPreferences(t *testing.T) {
	render := func(prefs ui.Preferences) (*ui.Tester, ui.Theme) {
		t.Helper()
		a := &desktop{stateDir: t.TempDir()}
		a.settings.theme = "dark"
		var actual ui.Theme
		view := ui.NewTesterWith(func(c *ui.Context) {
			c.SetTheme(workbenchTheme)
			a.applyClientPreferences(c)
			a.applyHostDisplayPreferences(c)
			actual = *c.Theme()
			ui.Column(c).Fill().Padding(28).Gap(14).Background(c.Theme().Background).Children(func() {
				ui.Text(c, "系统辅助功能").FontSize(c.Theme().FontSize).TextColor(c.Theme().Text)
				ui.Text(c, "更清晰的边界与更大的文字").FontSize(c.Theme().FontSize).TextColor(c.Theme().TextMuted)
				ui.Box(c).Width(300).Height(44).Background(c.Theme().Surface).Border(1, c.Theme().Border).Center().Children(func() {
					ui.Text(c, "控件边界").FontSize(c.Theme().FontSize).TextColor(c.Theme().Text)
				})
			})
		}, 440, 240, ui.TesterOptions{Preferences: prefs})
		return view, actual
	}
	brandAccent := ui.Hex("#d61b7a")
	_, normal := render(ui.Preferences{TextScale: 1, Accent: brandAccent})
	accessibleView, accessible := render(ui.Preferences{HighContrast: true, TextScale: 1.5, Accent: brandAccent})
	if accessible.FontSize <= normal.FontSize {
		t.Errorf("system text scale did not reach the applied theme: normal=%v, accessible=%v", normal.FontSize, accessible.FontSize)
	}
	if accessible.Border == normal.Border || accessible.TextMuted == normal.TextMuted || accessible.Focus.A != 255 {
		t.Fatalf("high contrast did not strengthen theme roles: normal border/muted/focus=%v/%v/%d, accessible=%v/%v/%d", normal.Border, normal.TextMuted, normal.Focus.A, accessible.Border, accessible.TextMuted, accessible.Focus.A)
	}
	if accessible.Accent != normal.Accent {
		t.Fatalf("system accent replaced the explicit DSH palette accent: normal=%v accessible=%v", normal.Accent, accessible.Accent)
	}
	if output := os.Getenv("DSH_AUDIT_ACCESSIBILITY_THEME_SCREENSHOT"); output != "" {
		if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
			t.Fatal(err)
		}
		file, err := os.Create(output)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, accessibleView.Image()); err != nil {
			file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}

}

func hostDisplayRelativeLuminance(color ui.Color) float64 {
	linear := func(value uint8) float64 {
		channel := float64(value) / 255
		if channel <= 0.04045 {
			return channel / 12.92
		}
		return math.Pow((channel+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(color.R) + 0.7152*linear(color.G) + 0.0722*linear(color.B)
}

func TestHostDisplayPalettesChangeTheActualNativeTheme(t *testing.T) {
	for _, entry := range hostDisplayPalettes {
		for _, dark := range []bool{false, true} {
			t.Run(entry.Name+map[bool]string{true: "-dark", false: "-light"}[dark], func(t *testing.T) {
				oldRail, oldChrome, oldRow := railBackground, railChromeBackground, activeRow
				oldSecondary, oldCaption, oldMark := labelSecondary, labelCaption, documentMark
				t.Cleanup(func() {
					railBackground, railChromeBackground, activeRow = oldRail, oldChrome, oldRow
					labelSecondary, labelCaption, documentMark = oldSecondary, oldCaption, oldMark
				})
				stateDir := t.TempDir()
				preferences := defaultHostDisplayPreferences()
				preferences.Palette = entry.Name
				if err := saveHostDisplayPreferences(stateDir, preferences); err != nil {
					t.Fatal(err)
				}
				app := &desktop{stateDir: stateDir}
				app.prepareHostDisplayWindow("windows")
				if dark {
					app.settings.theme = "dark"
				} else {
					app.settings.theme = "light"
				}
				var got ui.Theme
				view := ui.NewTester(func(c *ui.Context) {
					if dark {
						c.SetTheme(workbenchTheme)
					} else {
						c.SetTheme(ui.LightTheme())
					}
					app.applyHostDisplayPreferences(c)
					got = *c.Theme()
					ui.Box(c).Fill()
				}, 800, 500)
				want, err := hostDisplayColors(entry.Name, dark)
				if err != nil {
					t.Fatal(err)
				}
				if got.Background != ui.Hex(want.Canvas) || got.Surface != ui.Hex(want.Surface) || got.Text != ui.Hex(want.Text) || got.TextMuted != ui.Hex(want.Muted) || got.Accent != ui.Hex(want.Accent) {
					t.Fatalf("native theme did not adopt %s roles: %+v; palette=%+v", entry.Name, got, want)
				}
				if want.Border != "" && got.Border != ui.Hex(want.Border) {
					t.Fatalf("native border = %+v, want %s", got.Border, want.Border)
				}
				contrastText := hostDisplayContrastingText(want.Accent)
				accentLuminance, textLuminance := hostDisplayRelativeLuminance(got.Accent), hostDisplayRelativeLuminance(contrastText)
				if accentLuminance > textLuminance {
					accentLuminance, textLuminance = textLuminance, accentLuminance
				}
				contrast := (textLuminance + 0.05) / (accentLuminance + 0.05)
				if got.AccentText != contrastText || contrast < 4.5 {
					t.Fatalf("accent text contrast = %.2f (%+v on %+v), want >= 4.5", contrast, got.AccentText, got.Accent)
				}
				view.Frame()
			})
		}
	}
}
