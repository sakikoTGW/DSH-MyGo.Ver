package app

import (
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// settingsSelectsFixture is the settings document the composer seats and the
// General page read: the four shipped presets and a value for every General
// preference row.
func settingsSelectsFixture(t *testing.T) *desktop {
	t.Helper()
	a := &desktop{stateDir: t.TempDir(), panel: "settings"}
	a.settings.loaded, a.settings.writable = true, true
	a.settings.active = "general"
	a.settings.drafts = map[string]map[string]any{
		"ui-theme": {"preference": "dark", "fontSize": float64(14)},
	}
	a.settings.namespaces = []settingsNamespaceView{
		{NS: "permission", Revision: 1, Value: json.RawMessage(`{"defaultPreset":"workspace-write"}`)},
		{NS: "locale", Revision: 1, Value: json.RawMessage(`{"preference":"zh"}`)},
		{NS: "ui-theme", Revision: 1, Value: json.RawMessage(`{"preference":"dark","fontSize":14}`)},
		{NS: "ui-chat", Revision: 1, Value: json.RawMessage(`{"transcriptView":"standard","collapseTiming":"completion","foldedReplies":"all","linkOpening":"sidebar","performanceUsage":"detailed"}`)},
		{NS: "ui-conversation", Revision: 1, Value: json.RawMessage(`{"busyEnter":"queue"}`)},
		{NS: "ui-settings", Revision: 1, Value: json.RawMessage(`{"enabled":true}`)},
		{NS: "action-cards", Revision: 1, Value: json.RawMessage(`{"enabled":true}`)},
		{NS: "session-log-deepseek", Revision: 1, Value: json.RawMessage(`{"enabled":true}`)},
	}
	a.settings.permissionsLoaded = true
	a.settings.permissions = permissionCatalogView{
		DefaultPreset: "workspace-write",
		Options: []permissionOptionView{
			{Value: "read-only", Name: "read-only"},
			{Value: "workspace-write", Name: "workspace-write"},
			{Value: "danger-full-access", Name: "danger-full-access"},
			{Value: "auto", Name: "auto"},
		},
		DefaultOptions: []permissionOptionView{
			{Value: "read-only", Name: "read-only"},
			{Value: "workspace-write", Name: "workspace-write"},
			{Value: "danger-full-access", Name: "danger-full-access"},
		},
	}
	a.sessionMeta.PermissionPreset = "workspace-write"
	return a
}

// settingsModelCatalog builds a one-provider catalog of n models; the first
// model carries two reasoning levels.
func settingsModelCatalog(t *testing.T, n int) modelCatalogView {
	t.Helper()
	groups := make([]map[string]any, 0, 1)
	models := make([]map[string]any, 0, n)
	names := []string{"DeepSeek-V4.1-Flash", "DeepSeek-V4.1-Pro", "DeepSeek-Coder", "DeepSeek-Lite", "DeepSeek-Reasoner", "DeepSeek-Math"}
	for i := 0; i < n; i++ {
		name := names[i]
		model := map[string]any{"id": "deepseek-" + string(rune('a'+i)), "name": name}
		if i == 0 {
			model["reasoning"] = map[string]any{
				"defaultEffort": "high",
				"efforts":       []map[string]any{{"id": "high", "name": "High"}, {"id": "low", "name": "Low"}},
			}
		}
		models = append(models, model)
	}
	groups = append(groups, map[string]any{"id": "deepseek-official", "name": "DeepSeek", "models": models})
	data, err := json.Marshal(map[string]any{
		"default": map[string]any{"provider": "deepseek-official", "model": "deepseek-a"},
		"groups":  groups,
	})
	if err != nil {
		t.Fatal(err)
	}
	var catalog modelCatalogView
	if err := json.Unmarshal(data, &catalog); err != nil {
		t.Fatal(err)
	}
	return catalog
}

// The permission trigger is PermissionSelect's 28px chip: padding 0 4 0 12,
// gap 4, a 220px cap, radius 8, 13/20 weight 500 label-secondary, with the
// Medium mode glyph and the label-caption chevron.
func TestSettingsPermissionSelectTrigger(t *testing.T) {
	a := settingsSelectsFixture(t)
	view := ui.NewTester(func(c *ui.Context) { a.permissionMenu(c) }, 600, 120)
	view.SetLocale("zh-CN")
	if !view.HasText("工作区内修改") {
		t.Fatalf("permission trigger is missing its preset label: %v", view.Texts())
	}
	info, ok := view.AccessByRole(ui.RoleButton, "工作区内修改")
	if !ok {
		t.Fatalf("permission trigger has no button role: %v", view.AccessAll())
	}
	if info.Bounds.H != 28 {
		t.Fatalf("permission trigger is %v high, want the official 28", info.Bounds.H)
	}
	if info.Bounds.W > 220 {
		t.Fatalf("permission trigger is %v wide, want at most 220", info.Bounds.W)
	}
	if label, ok := view.Find("工作区内修改"); !ok {
		t.Fatalf("permission label has no box: %v", view.Texts())
	} else if label.H > 28 {
		t.Fatalf("permission label box is %v high, want it inside the 28px chip", label.H)
	}
}

// settingsComposerSeat renders fn at the bottom of the window, where the
// composer's seats live, so their menus have room above them.
func settingsComposerSeat(t *testing.T, fn func(*ui.Context), width, height int) *ui.Tester {
	t.Helper()
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Justify(ui.End).Children(func() { fn(c) })
	}, width, height)
	view.SetLocale("zh-CN")
	return view
}

// One permission row per catalog option: 34px high, the trailing check on the
// current preset, the Auto row's EXP badge, and the card above the trigger.
func TestSettingsPermissionMenuRows(t *testing.T) {
	a := settingsSelectsFixture(t)
	view := settingsComposerSeat(t, a.permissionMenu, 600, 400)
	if err := view.Click("工作区内修改"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	for _, label := range []string{"仅可查看", "工作区内修改", "完全权限", "自动审查"} {
		info, ok := view.AccessByRole(ui.RoleMenuItemRadio, label)
		if !ok {
			t.Fatalf("permission menu row %q is missing: %v", label, view.Texts())
		}
		if info.Bounds.H != 34 {
			t.Fatalf("permission menu row %q is %v high, want the official 34", label, info.Bounds.H)
		}
		if label == "工作区内修改" && !info.Checked {
			t.Fatal("the current preset row does not carry the selected check")
		}
		if label != "工作区内修改" && info.Checked {
			t.Fatalf("permission menu row %q is checked although it is not the current preset", label)
		}
	}
	if !view.HasText("EXP") {
		t.Fatalf("the Auto row is missing its EXP badge: %v", view.Texts())
	}
	trigger, _ := view.AccessByRole(ui.RoleButton, "工作区内修改")
	row, _ := view.AccessByRole(ui.RoleMenuItemRadio, "仅可查看")
	if row.Bounds.Y+row.Bounds.H > trigger.Bounds.Y {
		t.Fatalf("permission menu starts at y=%v, below the trigger top %v", row.Bounds.Y, trigger.Bounds.Y)
	}
}

// The model trigger is ModelSelect's 28px chip (padding 0 4 0 8, gap 4, a
// 360px cap), and its card is the MenuSurface dropdown: the root cells drill
// into the provider-grouped model list with its search row.
func TestSettingsModelSelectCard(t *testing.T) {
	a := settingsSelectsFixture(t)
	a.sessionID = "model-picker-root"
	a.sessionMeta.Team = &sessionTeam{}
	a.settings.models, a.settings.modelsLoaded = settingsModelCatalog(t, 6), true
	a.sessionMeta.ModelSelection = &sessionModelSelection{Next: &sessionSelectedModel{
		Provider: "deepseek-official", Model: "deepseek-a", ReasoningEffort: "high",
	}}
	view := ui.NewTester(func(c *ui.Context) { a.modelMenu(c) }, 800, 500)
	view.SetLocale("zh-CN")
	info, ok := view.AccessByRole(ui.RoleButton, "选择模型，当前 DeepSeek-V4.1-Flash，推理等级 High")
	if !ok {
		t.Fatalf("model trigger has no accessible name: %v", view.AccessAll())
	}
	if info.Bounds.H != 28 {
		t.Fatalf("model trigger is %v high, want the official 28", info.Bounds.H)
	}
	if info.Bounds.W > 360 {
		t.Fatalf("model trigger is %v wide, want at most 360", info.Bounds.W)
	}
	view.ClickAt(info.Bounds.X+info.Bounds.W/2, info.Bounds.Y+info.Bounds.H/2)
	view.Frame()
	for _, label := range []string{"模型", "推理等级", "智能体团队协作"} {
		if !view.HasText(label) {
			t.Fatalf("model card root pane is missing %q: %v", label, view.Texts())
		}
	}
	if err := view.Click("模型"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	search, ok := view.AccessByRole(ui.RoleTextField, "搜索模型…")
	if !ok {
		t.Fatalf("model pane has no search row: %v", view.AccessAll())
	}
	modelRow, ok := view.AccessByRole(ui.RoleMenuItemRadio, "DeepSeek-V4.1-Pro")
	if !ok {
		t.Fatalf("model pane is missing the catalog rows: %v", view.Texts())
	}
	if modelRow.Bounds.H != 34 {
		t.Fatalf("model row is %v high, want the official 34", modelRow.Bounds.H)
	}
	// Selection is the trailing check, not a fill (ModelSelect.module.css:284-288,
	// :331-341): the model in use is checked, every other row is not.
	current, ok := view.AccessByRole(ui.RoleMenuItemRadio, "DeepSeek-V4.1-Flash")
	if !ok {
		t.Fatalf("model pane is missing the selected model row: %v", view.Texts())
	}
	if !current.Checked {
		t.Fatal("the model in use carries no trailing check")
	}
	if modelRow.Checked {
		t.Fatal("a model that is not in use is checked")
	}
	if !view.HasText("DeepSeek") {
		t.Fatalf("model pane is missing its provider heading: %v", view.Texts())
	}
	view.ClickAt(search.Bounds.X+search.Bounds.W/2, search.Bounds.Y+search.Bounds.H/2)
	view.Frame()
	view.Type("pro")
	view.Frame()
	if view.HasText("DeepSeek-Coder") {
		t.Fatalf("search did not filter the model list: %v", view.Texts())
	}
	if !view.HasText("DeepSeek-V4.1-Pro") {
		t.Fatalf("search hid the matching model: %v", view.Texts())
	}
}

// The General page is the official settings.general.item column: the rows stack
// with no gap, each owns 16px vertical padding and a 0.5 CSS px bottom hairline,
// and the page opens at its first row. At 1.5x the current native raster draws
// the row rules at these device rows:
//
//	231  权限             ui-permission-presets/src/client/index.ts:171-172 (order -20), PermissionRow.tsx
//	334  语言             locale/src/client/index.ts:624-625 (order 0)
//	555  外观             ui-theme/src/client/index.ts:632-633 (order 10), AppearanceRow.tsx:42-60
//	670  字号大小         ui-theme/src/client/index.ts:641-642 (order 11), FontSizeRow.tsx
//	786  工作步骤展示     ui-chat/src/client/apply.ts:214-215 (order 12), TranscriptViewRow.tsx:65-72
//	901  工作步骤收起时机 ui-chat/src/client/settings/TranscriptViewRow.tsx:73-80
//	1017 收起后显示的回复 ui-chat/src/client/settings/TranscriptViewRow.tsx:81-90
//	1129 显示代码工作视图 ui-settings-general/src/client/index.ts:87 (order 15), DeveloperToolsRow.module.css:1-18
//
// The rules are asserted against these measured offsets, with a 3 device px
// tolerance for layout rounding; 快捷键 follows at order 16 (ui-shortcuts/src/client/index.ts:43).
func TestSettingsGeneralRowRhythm(t *testing.T) {
	a := settingsSelectsFixture(t)
	view := ui.NewTester(a.view, 1448, 838)
	view.SetLocale("zh-CN")
	view.SetScale(1.5)
	screen := view.Image()
	if screen.Bounds().Dx() != 2172 || screen.Bounds().Dy() != 1257 {
		t.Fatalf("render is %v, want the 2172x1257 device frame", screen.Bounds().Size())
	}
	want := []float32{231, 334, 553, 668, 783, 898, 1012, 1124}
	rules := separatorRows(screen)
	if len(rules) < len(want) {
		t.Fatalf("found %d row rules %v, want at least %d", len(rules), rules, len(want))
	}
	for i, y := range want {
		if delta := rules[i] - y; delta < -3 || delta > 3 {
			t.Fatalf("row rule %d is at %.0f device px (want %.0f ±3): %v", i, rules[i], y, rules)
		}
	}
	if rows := ruleThickness(screen, want[4]); rows != 1 {
		t.Fatalf("row rule covers %d device rows, want 1 (0.5 CSS px at 1.5x)", rows)
	}
	// The restored rows are the official ones, and the order-15 rows follow.
	for _, check := range []struct {
		role  ui.Role
		label string
	}{
		{ui.RolePopUpButton, "权限"},
		{ui.RolePopUpButton, "工作步骤展示"},
		{ui.RolePopUpButton, "工作步骤收起时机"},
		{ui.RolePopUpButton, "收起后显示的回复"},
		{ui.RoleToggleButton, "浅色"},
		{ui.RoleToggleButton, "深色"},
		{ui.RoleToggleButton, "跟随系统"},
		{ui.RoleSwitch, "显示代码工作视图"},
	} {
		if _, ok := view.AccessByRole(check.role, check.label); !ok {
			t.Fatalf("the General page is missing the %q row: %v", check.label, view.AccessAll())
		}
	}
	if _, ok := view.AccessByRole(ui.RoleMenuButton, "语言: 中文"); !ok {
		t.Fatalf("the General page is missing the 语言 row: %v", view.AccessAll())
	}
	for _, label := range []string{"字号大小", "仅影响会话内容的字号", "快捷键", "编辑快捷键"} {
		if !view.HasText(label) {
			t.Fatalf("the General page is missing %q: %v", label, view.Texts())
		}
	}
	// checkTheme's English pass looks for the same Appearance row: its copy is
	// ui-theme's appearance.title/light/dark/system in locale/en.json and the
	// settings runner clicks those labels.
	english := ui.NewTester(a.view, 1448, 838)
	english.SetLocale("en-US")
	english.Frame()
	for _, label := range []string{"Permission", "Language", "Appearance", "Light", "Dark", "System", "Show coding view"} {
		if !english.HasText(label) {
			t.Fatalf("the English General page is missing %q: %v", label, english.Texts())
		}
	}
	shot := filepath.Join(t.ArtifactDir(), "settings-general-rows.png")
	t.Logf("settings dialog artifact: %s", shot)
	file, err := os.Create(shot)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, screen); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

// The settings dialog renders the options column from x=777 to x=1641 device
// pixels at 1448x838 DIP and 1.5 device pixels per DIP; its rows paint the
// theme border (a near-neutral grey above the #2c2c2e fill, below label ink)
// across that whole span.
const (
	settingsRuleLeft  = 790
	settingsRuleRight = 1630
	settingsRuleStep  = 2
	// 70% of the sampled span: a row rule, not a control or a label run.
	settingsRuleQuorum = (settingsRuleRight - settingsRuleLeft) / settingsRuleStep * 7 / 10
)

func settingsRulePixels(screen *image.RGBA, y int) int {
	if y < screen.Bounds().Min.Y || y >= screen.Bounds().Max.Y {
		return 0
	}
	wide := 0
	for x := settingsRuleLeft; x < settingsRuleRight; x += settingsRuleStep {
		r, g, b, _ := screen.At(x, y).RGBA()
		r8, g8, b8 := uint8(r>>8), uint8(g>>8), uint8(b>>8)
		// The rule is the theme border (12% white) over the #2c2c2e dialog
		// fill: a near-neutral grey above the fill and below any label ink.
		if r8 > 48 && r8 < 110 && r8 == g8 && (int(b8)-int(r8) == 0 || int(b8)-int(r8) == 1) {
			wide++
		}
	}
	return wide
}

// The dialog surface follows --dsw-alias-bg-layer-2 (SettingsRoot.module.css:123):
// #2c2c2e in dark and #ffffff in light, and the selected navigation cell uses
// --dsw-specific-sidebar-nav-item-active (SettingsRoot.module.css:198-200):
// #43454a dark, #ebeef2 light — not the palette's activeRow.
func TestSettingsDialogSurfaceColors(t *testing.T) {
	for _, tc := range []struct {
		name             string
		light            bool
		layer, navActive [3]uint8
	}{
		{"dark", false, [3]uint8{0x2c, 0x2c, 0x2e}, [3]uint8{0x43, 0x45, 0x4a}},
		{"light", true, [3]uint8{0xff, 0xff, 0xff}, [3]uint8{0xeb, 0xee, 0xf2}},
	} {
		a := settingsSelectsFixture(t)
		if tc.light {
			a.settings.theme = "light"
			a.settings.drafts = map[string]map[string]any{"ui-theme": {"preference": "light", "fontSize": float64(14)}}
			for i := range a.settings.namespaces {
				if a.settings.namespaces[i].NS == "ui-theme" {
					a.settings.namespaces[i].Value = json.RawMessage(`{"preference":"light","fontSize":14}`)
				}
			}
		}
		view := ui.NewTester(a.view, 1448, 838)
		view.SetLocale("zh-CN")
		view.SetScale(1.5)
		screen := view.Image()
		if got := pixelAt(screen, 1080, 300); got != tc.layer {
			t.Fatalf("%s dialog fill is %v, want %v", tc.name, got, tc.layer)
		}
		info, ok := view.AccessByRole(ui.RoleButton, "通用设置")
		if !ok {
			t.Fatalf("%s: settings navigation has no 通用设置 cell: %v", tc.name, view.Texts())
		}
		x := int((info.Bounds.X+4)*1.5) + 2
		y := int((info.Bounds.Y+info.Bounds.H/2)*1.5) + 2
		if got := pixelAt(screen, x, y); got != tc.navActive {
			t.Fatalf("%s navigation selection is %v, want %v", tc.name, got, tc.navActive)
		}
		shot := filepath.Join(t.ArtifactDir(), "settings-general-"+tc.name+".png")
		t.Logf("%s settings dialog artifact: %s", tc.name, shot)
		file, err := os.Create(shot)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(file, screen); err != nil {
			_ = file.Close()
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

// applyClientPreferences publishes the shell colour globals from the official
// aliases before the host display palette runs, so the fallback is never a
// literal of our own: sidebar fill #1b1b1c/#f9fafb, nav-item-active
// #43454a/#ebeef2, label-secondary #cfd3d6/#61666b, label-caption
// #81858c/#adb2b8 (design-platform.css:250,260,320,322,402,412,471,473).
func TestSettingsClientChromeGlobals(t *testing.T) {
	oldRail, oldChrome, oldRow := railBackground, railChromeBackground, activeRow
	oldSecondary, oldCaption := labelSecondary, labelCaption
	t.Cleanup(func() {
		railBackground, railChromeBackground, activeRow = oldRail, oldChrome, oldRow
		labelSecondary, labelCaption = oldSecondary, oldCaption
	})
	for _, tc := range []struct {
		theme                         string
		rail, nav, secondary, caption ui.Color
	}{
		{"dark", ui.Hex("#1b1b1c"), ui.Hex("#43454a"), ui.Hex("#cfd3d6"), ui.Hex("#81858c")},
		{"light", ui.Hex("#f9fafb"), ui.Hex("#ebeef2"), ui.Hex("#61666b"), ui.Hex("#adb2b8")},
	} {
		a := &desktop{stateDir: t.TempDir()}
		a.settings.theme, a.settings.locale = tc.theme, "zh-CN"
		view := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(workbenchTheme)
			a.applyClientPreferences(c)
			ui.Box(c).Fill()
		}, 400, 300)
		if railBackground != tc.rail || railChromeBackground != tc.rail {
			t.Fatalf("%s sidebar fill = %v, want %v (--dsw-specific-sidebar-fill)", tc.theme, railBackground, tc.rail)
		}
		if activeRow != tc.nav {
			t.Fatalf("%s activeRow = %v, want %v (--dsw-specific-sidebar-nav-item-active)", tc.theme, activeRow, tc.nav)
		}
		if labelSecondary != tc.secondary || labelCaption != tc.caption {
			t.Fatalf("%s labels = %v/%v, want %v/%v", tc.theme, labelSecondary, labelCaption, tc.secondary, tc.caption)
		}
		_ = view
	}
}

// pixelAt samples one device pixel of the rendered frame, away from the
// rounded corners of the boxes it probes.
func pixelAt(screen *image.RGBA, x, y int) [3]uint8 {
	r, g, b, _ := screen.At(x, y).RGBA()
	return [3]uint8{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)}
}

// separatorRows finds the first device row of every row rule in the dialog.
func separatorRows(screen *image.RGBA) []float32 {
	rows := make([]float32, 0, 16)
	for y := screen.Bounds().Min.Y; y < screen.Bounds().Max.Y; y++ {
		if settingsRulePixels(screen, y) < settingsRuleQuorum {
			continue
		}
		if len(rows) > 0 && y == int(rows[len(rows)-1])+1 {
			continue
		}
		rows = append(rows, float32(y))
	}
	return rows
}

// ruleThickness counts the device rows one rule covers.
func ruleThickness(screen *image.RGBA, y float32) int {
	rows := 0
	for dy := -1; dy <= 3; dy++ {
		if settingsRulePixels(screen, int(y)+dy) >= settingsRuleQuorum {
			rows++
		}
	}
	return rows
}
