package app

import (
	"bytes"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

func newHostDisplaySettingsTester(a *desktop, zoom *float32) *ui.Tester {
	view := ui.NewTester(func(c *ui.Context) {
		c.SetMenuPresentation(ui.PopoverMenus)
		ui.Column(c).Fill().Padding(20).Children(func() { a.hostDisplaySettingsView(c) })
		if zoom != nil {
			*zoom = c.Zoom()
		}
	}, 1280, 1100)
	view.SetLocale("en")
	return view
}

func readDisplayUIFile(t *testing.T, a *desktop) hostDisplayPreferences {
	t.Helper()
	p, err := loadHostDisplayPreferences(a.stateDir)
	if err != nil {
		t.Fatal(err)
	}
	if p != a.hostDisplay {
		t.Fatalf("readback %+v differs from UI state %+v", p, a.hostDisplay)
	}
	return p
}

func clickDisplayControl(t *testing.T, view *ui.Tester, role ui.Role, name string) {
	t.Helper()
	info, ok := view.AccessByRole(role, name)
	if !ok || info.Disabled {
		t.Fatalf("control %q absent/disabled: %+v", name, info)
	}
	r := info.Bounds
	view.ClickAt(r.X+r.W/2, r.Y+r.H/2)
}

func TestHostDisplaySettingsUISelectAndSwitchesPersistWithoutProviderChanges(t *testing.T) {
	a := &desktop{stateDir: t.TempDir()}
	providerPath := a.nativeHostProfilePath()
	provider := []byte("plugins:\n  model-service:\n    providers:\n      keep:\n        apiKey: unchanged\n")
	if err := os.MkdirAll(filepath.Dir(providerPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(providerPath, provider, 0o600); err != nil {
		t.Fatal(err)
	}
	view := newHostDisplaySettingsTester(a, nil)
	clickDisplayControl(t, view, ui.RolePopUpButton, "Palette")
	if err := view.Click("nord"); err != nil {
		t.Fatal(err)
	}
	if p := readDisplayUIFile(t, a); p.Palette != "nord" || p.Zoom != 1 || p.Opacity != 100 {
		t.Fatalf("palette selection changed unrelated fields: %+v", p)
	}
	clickDisplayControl(t, view, ui.RoleSwitch, "Terminal mode")
	if p := readDisplayUIFile(t, a); !p.Terminal || p.Palette != "nord" || !a.sidebarCollapsed {
		t.Fatalf("terminal switch was not saved/applied: %+v", p)
	}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		clickDisplayControl(t, view, ui.RoleSwitch, "Transparency")
		p := readDisplayUIFile(t, a)
		if !p.Transparency || p.Opacity != 80 || !p.Blur || !p.SidebarOnly || !p.Terminal || p.Palette != "nord" {
			t.Fatalf("transparency preset/preservation failed: %+v", p)
		}
		clickDisplayControl(t, view, ui.RoleSwitch, "Blur")
		clickDisplayControl(t, view, ui.RoleSwitch, "Sidebar only")
		p = readDisplayUIFile(t, a)
		if p.Blur || p.SidebarOnly || p.Opacity != 80 || !p.Transparency || p.Palette != "nord" {
			t.Fatalf("individual switches did not preserve other fields: %+v", p)
		}
		if !view.HasText("Native transparency requires a full quit and restart. Blur depends on system support; the current window is not updated live.") {
			t.Fatal("missing restart/platform explanation")
		}
	}
	after, err := os.ReadFile(providerPath)
	if err != nil || !bytes.Equal(after, provider) {
		t.Fatalf("provider file changed: %q, %v", after, err)
	}
	entries, err := os.ReadDir(filepath.Join(a.stateDir, "admin"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("display UI wrote files outside own configuration: %v, %v", entries, err)
	}
}

func TestHostDisplaySettingsUIAllEightPaletteSelections(t *testing.T) {
	a := &desktop{stateDir: t.TempDir()}
	view := newHostDisplaySettingsTester(a, nil)
	for _, name := range []string{"nord", "solarized", "forest", "amber", "github", "github-dimmed", "github-high-contrast", "default"} {
		clickDisplayControl(t, view, ui.RolePopUpButton, "Palette")
		if err := view.Click(name); err != nil {
			t.Fatalf("select %s: %v", name, err)
		}
		if p := readDisplayUIFile(t, a); p.Palette != name {
			t.Fatalf("palette = %q, want %q", p.Palette, name)
		}
	}
}

func TestHostDisplaySettingsUISlidersHaveRealRangesAndPersist(t *testing.T) {
	a := &desktop{stateDir: t.TempDir()}
	p := hostDisplayPreferences{Palette: "forest", Terminal: true, Transparency: true, Opacity: 80, Blur: true, SidebarOnly: true, Zoom: 1}
	if err := saveHostDisplayPreferences(a.stateDir, p); err != nil {
		t.Fatal(err)
	}
	var zoom float32
	view := newHostDisplaySettingsTester(a, &zoom)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		info, ok := view.AccessByRole(ui.RoleSlider, "Opacity")
		if !ok || info.Min != 20 || info.Max != 100 || info.Step != 1 {
			t.Fatalf("opacity slider range: %+v", info)
		}
		r := info.Bounds
		view.Press(r.X+r.W/2, r.Y+r.H/2)
		view.Move(r.X+r.W/3, r.Y+r.H/2)
		view.Release(r.X+r.W/3, r.Y+r.H/2)
		if got := readDisplayUIFile(t, a); got.Opacity <= 20 || got.Opacity >= 80 || got.Palette != "forest" {
			t.Fatalf("opacity drag did not persist a new value: %+v", got)
		}
		clickDisplayControl(t, view, ui.RoleSlider, "Opacity")
		view.Key(0, ui.KeyHome)
		if got := readDisplayUIFile(t, a); got.Opacity != 20 || got.Palette != "forest" || !got.Blur || !got.SidebarOnly {
			t.Fatalf("opacity lower boundary/preservation failed: %+v", got)
		}
		view.Key(0, ui.KeyEnd)
		if got := readDisplayUIFile(t, a); got.Opacity != 100 {
			t.Fatalf("opacity upper boundary not saved: %+v", got)
		}
	}
	info, ok := view.AccessByRole(ui.RoleSlider, "Zoom")
	if !ok || info.Min != 0.5 || info.Max != 2 || info.Step != 0.1 {
		t.Fatalf("zoom slider range: %+v", info)
	}
	clickDisplayControl(t, view, ui.RoleSlider, "Zoom")
	view.Key(0, ui.KeyHome)
	view.Key(0, ui.KeyRight)
	got := readDisplayUIFile(t, a)
	if got.Zoom != 0.6 || math.Abs(float64(zoom)-0.6) > 1e-6 || got.Palette != "forest" || !got.Terminal {
		t.Fatalf("zoom step/file/native context mismatch: %+v, native=%v", got, zoom)
	}
	view.Key(0, ui.KeyEnd)
	if got := readDisplayUIFile(t, a); got.Zoom != 2 || zoom != 2 {
		t.Fatalf("zoom upper boundary not applied: %+v native=%v", got, zoom)
	}
}

func TestHostDisplaySettingsUIPreservesLatestDiskFields(t *testing.T) {
	a := &desktop{stateDir: t.TempDir()}
	view := newHostDisplaySettingsTester(a, nil)
	fresh := defaultHostDisplayPreferences()
	fresh.Palette, fresh.Opacity, fresh.Zoom = "amber", 37, 0.8
	if err := saveHostDisplayPreferences(a.stateDir, fresh); err != nil {
		t.Fatal(err)
	}
	clickDisplayControl(t, view, ui.RoleSwitch, "Terminal mode")
	got := readDisplayUIFile(t, a)
	fresh.Terminal = true
	if got != fresh {
		t.Fatalf("UI patch overwrote a newer disk setting: %+v want %+v", got, fresh)
	}
	fresh.Terminal = false
	if err := saveHostDisplayPreferences(a.stateDir, fresh); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("Reload display preferences"); err != nil {
		t.Fatal(err)
	}
	if got := readDisplayUIFile(t, a); got.Terminal || a.sidebarCollapsed {
		t.Fatalf("reload did not restore terminal sidebar state: %+v, collapsed=%v", got, a.sidebarCollapsed)
	}
}

func TestHostDisplaySettingsUIInvalidFileCannotBeOverwritten(t *testing.T) {
	a := &desktop{stateDir: t.TempDir()}
	path := hostDisplayPreferencesPath(a.stateDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	broken := []byte(`{"palette":"unknown"}`)
	if err := os.WriteFile(path, broken, 0o600); err != nil {
		t.Fatal(err)
	}
	view := newHostDisplaySettingsTester(a, nil)
	info, ok := view.AccessByRole(ui.RoleSwitch, "Terminal mode")
	if !ok || !info.Disabled || a.hostDisplayError == "" {
		t.Fatalf("invalid config not surfaced/disabled: %+v error=%q", info, a.hostDisplayError)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, broken) {
		t.Fatalf("invalid config was overwritten: %q, %v", after, err)
	}
	if err := saveHostDisplayPreferences(a.stateDir, defaultHostDisplayPreferences()); err != nil {
		t.Fatal(err)
	}
	if err := view.Click("Reload display preferences"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	info, ok = view.AccessByRole(ui.RoleSwitch, "Terminal mode")
	if !ok || info.Disabled || a.hostDisplayError != "" {
		t.Fatalf("reload did not recover: %+v error=%q", info, a.hostDisplayError)
	}
}

func TestHostDisplaySettingsFollowSystemTextScale(t *testing.T) {
	outDir := os.Getenv("DSH_AUDIT_SCALE_OUT")
	render := func(scale float32, palette string) (*ui.Tester, string) {
		t.Helper()
		a := &desktop{stateDir: t.TempDir()}
		a.settings.theme = "dark"
		a.hostDisplay = defaultHostDisplayPreferences()
		a.hostDisplay.Palette = palette
		a.hostDisplayLoaded = true
		view := ui.NewTesterWith(func(c *ui.Context) {
			c.SetTheme(workbenchTheme)
			a.applyClientPreferences(c)
			a.applyHostDisplayPreferences(c)
			ui.Scroll(c).Fill().Children(func() {
				ui.Column(c).FillWidth().Padding(20).Children(func() { a.hostDisplaySettingsView(c) })
			})
		}, 572, 560, ui.TesterOptions{Preferences: ui.Preferences{TextScale: scale}})
		view.SetLocale("en")
		view.Frame()
		if outDir != "" {
			if err := os.MkdirAll(outDir, 0o755); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(outDir, fmt.Sprintf("display-settings-scale-%.0f.png", scale*100))
			file, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(file, view.Image()); err != nil {
				file.Close()
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			t.Logf("text scale %.0f%% screenshot: %s", scale*100, path)
		}
		return view, "Hide the sidebar while keeping the original fonts. Use the top-left sidebar button to reveal it."
	}

	normal, description := render(1, "github-high-contrast")
	large, _ := render(1.5, "github-high-contrast")
	for _, text := range []string{"Palette", "Terminal mode", "Opacity", "Zoom", description} {
		normalBounds, normalOK := normal.Find(text)
		largeBounds, largeOK := large.Find(text)
		if !normalOK || !largeOK || largeBounds.H < normalBounds.H*1.45 {
			t.Errorf("text %q did not follow 150%% system text scale: normal=%+v (found=%v), large=%+v (found=%v)", text, normalBounds, normalOK, largeBounds, largeOK)
		}
	}
	normalPercent, normalPercentOK := normal.Find("100%")
	largePercent, largePercentOK := large.Find("100%")
	if !normalPercentOK || !largePercentOK || largePercent.H > normalPercent.H*1.8 {
		t.Errorf("scaled percentage label wrapped: normal=%+v (found=%v), large=%+v (found=%v)", normalPercent, normalPercentOK, largePercent, largePercentOK)
	}
	for _, item := range []struct {
		role ui.Role
		name string
	}{{ui.RolePopUpButton, "Palette"}, {ui.RoleButton, "Reload display preferences"}} {
		normalControl, normalOK := normal.AccessByRole(item.role, item.name)
		largeControl, largeOK := large.AccessByRole(item.role, item.name)
		if !normalOK || !largeOK || largeControl.Bounds.H < normalControl.Bounds.H*1.45 {
			t.Errorf("control %q did not leave room for 150%% text: normal=%+v (found=%v), large=%+v (found=%v)", item.name, normalControl.Bounds, normalOK, largeControl.Bounds, largeOK)
		}
	}
	paletteNormal, paletteNormalOK := normal.AccessByRole(ui.RolePopUpButton, "Palette")
	paletteLarge, paletteLargeOK := large.AccessByRole(ui.RolePopUpButton, "Palette")
	if !paletteNormalOK || !paletteLargeOK || paletteLarge.Bounds.W < paletteNormal.Bounds.W*1.45 {
		t.Errorf("palette selector did not leave room for the longest 150%% option: normal=%+v (found=%v), large=%+v (found=%v)", paletteNormal.Bounds, paletteNormalOK, paletteLarge.Bounds, paletteLargeOK)
	}
	for _, item := range []struct {
		role ui.Role
		name string
	}{{ui.RoleSwitch, "Terminal mode"}, {ui.RoleSwitch, "Transparency"}, {ui.RoleSlider, "Opacity"}, {ui.RoleSwitch, "Blur"}, {ui.RoleSwitch, "Sidebar only"}, {ui.RoleSlider, "Zoom"}} {
		normalControl, normalOK := normal.AccessByRole(item.role, item.name)
		largeControl, largeOK := large.AccessByRole(item.role, item.name)
		if !normalOK || !largeOK || math.Abs(float64(largeControl.Bounds.H-normalControl.Bounds.H)) > 0.01 {
			t.Errorf("native control %q changed its own drawing size under text scale: normal=%+v (found=%v), large=%+v (found=%v)", item.name, normalControl.Bounds, normalOK, largeControl.Bounds, largeOK)
		}
	}
	large.Scroll(286, 280, 0, 480)
	button, ok := large.AccessByRole(ui.RoleButton, "Reload display preferences")
	if !ok || button.Offscreen || button.Bounds.Y+button.Bounds.H > 560 {
		t.Errorf("scaled display settings action was not reachable by scrolling: found=%v offscreen=%v bounds=%+v", ok, button.Offscreen, button.Bounds)
	}
	if outDir != "" {
		path := filepath.Join(outDir, "display-settings-scale-150-bottom.png")
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, large.Image()); err != nil {
			file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		t.Logf("text scale 150%% scrolled screenshot: %s", path)
	}
}
