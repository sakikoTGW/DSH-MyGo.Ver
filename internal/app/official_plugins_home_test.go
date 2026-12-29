package app

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func pluginHomeNamespace(ns, label string) settingsNamespaceView {
	return settingsNamespaceView{
		NS: ns, Revision: 1, Value: json.RawMessage(`{"limit":2}`),
		Schema: json.RawMessage(`{"uid":1,"refs":{"1":{"type":"object","dict":{"limit":2}},"2":{"type":"number","meta":{"label":"` + label + `"}}}}`),
	}
}

func pluginHomeFixture() *desktop {
	a := pluginTestDesktop()
	a.settings.writable = true
	a.settings.namespaces = []settingsNamespaceView{
		pluginHomeNamespace("subagent", "委派数量"),
		pluginHomeNamespace("web", "网页搜索提供方"),
		pluginHomeNamespace("web-search-deepseek", "搜索次数"),
		pluginHomeNamespace("agent-loop", "并行工具调用数"),
		pluginHomeNamespace("pwsh-sandbox", "命令超时"),
	}
	a.plugins.Bundles = []pluginBundle{{
		Name: "@deepseek-ai/dsh-experimental-agent-team-profile", Official: true,
		Meta: pluginMeta{Title: pluginText(`"智能体团队"`), Description: pluginText(`"启用团队协作、团队工具、成员列表和共享任务看板。"`)},
	}}
	return a
}

// pluginHomeEvidence writes a native software-raster snapshot when
// DSH_PLUGIN_HOME_EVIDENCE names a directory; it launches no window.
func pluginHomeEvidence(t *testing.T, name string, v *ui.Tester) {
	t.Helper()
	out := os.Getenv("DSH_PLUGIN_HOME_EVIDENCE")
	if out == "" {
		return
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(out, name+".png")
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, v.Image()); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("native software screenshot: %s", file)
}

// The plugin page's configuration cards open the settings pages those plugins
// register (PluginManagerPage.tsx:655-687 renders an item's page through the
// shared settings.section view; README.zh.md:92,104), and closing Settings
// returns to the plugin list.
func TestPluginHomeConfigurationCardsOpenTheirSettingsPages(t *testing.T) {
	a := pluginHomeFixture()
	v := pluginTestView(a, 1168, 794)
	for _, test := range []struct{ card, id, field string }{
		{"子智能体", "subagent", "最大递归深度"},
		{"网页搜索与获取", "web-search", "网页搜索提供方"},
		{"Agent 循环", "agent-loop", "并行工具调用数"},
		{"终端", "shell", "命令超时"},
	} {
		if err := v.Click(test.card); err != nil {
			t.Fatalf("open %s: %v; %v", test.card, err, v.Texts())
		}
		if !a.settings.dialogOpen || a.settings.active != test.id || a.plugins.SettingsPage != test.id {
			t.Fatalf("%s opened settings=%q dialog=%t return=%q", test.card, a.settings.active, a.settings.dialogOpen, a.plugins.SettingsPage)
		}
		if !v.HasText(test.field) {
			t.Fatalf("%s did not open its settings page: %v", test.card, v.Texts())
		}
		pluginHomeEvidence(t, "plugins-settings-"+test.id, v)
		if err := v.Click("关闭"); err != nil {
			t.Fatalf("close %s settings: %v", test.card, err)
		}
		if a.settings.dialogOpen || a.plugins.SettingsPage != "" || !v.HasText("内置插件配置") || !v.HasText("实验性插件") {
			t.Fatalf("closing %s settings did not return to the plugin list: %v", test.card, v.Texts())
		}
	}
	if _, ok := v.Find("返回对话"); ok {
		t.Fatal("home added navigation absent from the official page")
	}
	if v.HasText("已安装插件") || v.HasText("暂无插件") {
		t.Fatalf("an empty installed group occupies the home: %v", v.Texts())
	}
	// Leave the pointer off the toolbar so the snapshot shows the idle fill.
	v.ClickAt(8, 780)
	pluginHomeEvidence(t, "plugins-home", v)
}

func TestPluginHomeAddSegmentsContrast(t *testing.T) {
	for _, theme := range []*ui.Theme{ui.LightTheme(), ui.DarkTheme()} {
		a := pluginHomeFixture()
		v := ui.NewTester(func(c *ui.Context) {
			c.SetTheme(theme)
			ui.Column(c).Fill().Children(func() { a.pluginsView(c) })
		}, 520, 600)
		v.SetLocale("zh-CN")
		v.Frame()
		img := v.Image()
		for _, name := range []string{"添加插件", "选择添加插件方式"} {
			box, ok := v.Find(name)
			if !ok || box.X+box.W > 520 {
				t.Fatalf("%s missing or clipped: %+v", name, box)
			}
			// The split button builds its chevron separately from the caption.
			// Verify foreground pixels inside each segment, away from the rim.
			count := 0
			for y := box.Y + 7; y < box.Y+box.H-7; y++ {
				for x := box.X + 7; x < box.X+box.W-7; x++ {
					if channelDistance(uint32(img.RGBAAt(int(x), int(y)).R), uint32(theme.Text.R)) > 100 {
						count++
					}
				}
			}
			if count < 4 {
				t.Errorf("%s lacks visible foreground (dark=%t)", name, theme.Dark)
			}
		}
	}
}

func TestPluginHomeToolbarActionsRemainReachable(t *testing.T) {
	t.Run("primary install", func(t *testing.T) {
		a := pluginHomeFixture()
		v := pluginTestView(a, 1168, 794)
		if err := v.Click("添加插件"); err != nil {
			t.Fatal(err)
		}
		if !a.plugins.Install.Open || !v.HasText("包名或地址") {
			t.Fatalf("primary action did not open install dialog: %v", v.Texts())
		}
	})
	t.Run("toolbar menu install", func(t *testing.T) {
		a := pluginHomeFixture()
		v := pluginTestView(a, 1168, 794)
		if err := v.Click("选择添加插件方式"); err != nil {
			t.Fatalf("open add menu: %v", err)
		}
		found := false
		for _, item := range v.Menu() {
			if item == "安装第三方插件" {
				found = true
			}
		}
		if !found {
			t.Fatalf("toolbar install menu = %v", v.Menu())
		}
		if err := v.ChooseMenuItem("安装第三方插件"); err != nil {
			t.Fatalf("choose install: %v", err)
		}
		if !a.plugins.Install.Open || !v.HasText("包名或地址") {
			t.Fatalf("toolbar menu did not open install dialog: %v", v.Texts())
		}
	})
	t.Run("refresh", func(t *testing.T) {
		a := pluginHomeFixture()
		a.admin.connecting = true
		calls := 0
		a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
			calls++
			switch service + "." + method {
			case "pluginInventory.list":
				done(json.RawMessage(`{"managementAvailable":true,"entries":[]}`), nil)
			case "pluginManager.listBundles":
				raw, _ := json.Marshal(a.plugins.Bundles)
				done(raw, nil)
			case "pluginManager.listPlugins":
				done(json.RawMessage(`[]`), nil)
			default:
				t.Fatalf("unexpected refresh call %s.%s", service, method)
			}
		}
		v := pluginTestView(a, 1168, 794)
		if err := v.Click("刷新"); err != nil {
			t.Fatal(err)
		}
		if calls != 3 || a.plugins.Status != "ready" {
			t.Fatalf("refresh did not reload authoritative projections: calls=%d status=%s", calls, a.plugins.Status)
		}
	})
}

// The plugin page's toolbar and tabs take the official geometry:
// PluginManagerPage.module.css:616-625 (32px refresh/add actions), :213-223
// (16px column gap), and SegmentedTabs.module.css:51-59 with README.zh.md:38
// (a 34px control, 30px tabs, 2px inset, 240px at rest).
func TestPluginHomeToolbarAndTabsFollowOfficialGeometry(t *testing.T) {
	a := pluginHomeFixture()
	a.plugins.Entries = []pluginEntry{{EntryID: "market", ModuleName: "@deepseek-ai/dsh-plugin-market", Enabled: true, FiberPhase: "active"}}
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		done(json.RawMessage(`[]`), nil)
	}
	v := pluginTestView(a, 1168, 794)
	refresh, ok := v.Find("刷新")
	if !ok || refresh.H != 32 || refresh.W < 40 {
		t.Fatalf("refresh action = %+v, want a 32px-tall labelled action: %v", refresh, v.Texts())
	}
	add, ok := v.Find("添加插件")
	if !ok || add.H != 32 {
		t.Fatalf("add action = %+v, want 32px tall: %v", add, v.Texts())
	}
	if gap := add.X - (refresh.X + refresh.W); gap != 16 {
		t.Fatalf("toolbar gap = %v, want 16px (PluginManagerPage.module.css:219)", gap)
	}
	tabs, ok := v.Find("插件视图")
	if !ok || tabs.H != 34 || tabs.W != 240 {
		t.Fatalf("segmented tabs = %+v, want 240x34 (SegmentedTabs.module.css:51-59)", tabs)
	}
	installed, ok := v.Find("已安装")
	if !ok || installed.H != 30 {
		t.Fatalf("installed tab = %+v, want a 30px tab in the 2px inset", installed)
	}
	if installed.X < tabs.X || installed.Y < tabs.Y || installed.Y+installed.H > tabs.Y+tabs.H {
		t.Fatalf("tab %+v does not sit inside its 34px control %+v", installed, tabs)
	}
	// Leave the pointer off the toolbar so the snapshot shows the idle fill.
	v.ClickAt(8, 780)
	pluginHomeEvidence(t, "plugins-home-tabs", v)
}

// A first read paints the official list skeleton instead of a sentence
// (PluginManagerPage.tsx:489-519,1802-1804; README.zh.md:46): one 48px group
// heading bar over four card rows at the real cards' 64px geometry.
func TestPluginHomeLoadingPaintsOfficialListSkeleton(t *testing.T) {
	a := pluginHomeFixture()
	a.plugins.Status, a.plugins.Loading = "loading", true
	v := pluginTestView(a, 1168, 794)
	group, ok := v.Find("正在读取插件…")
	if !ok {
		t.Fatalf("list skeleton is not announced: %v", v.Texts())
	}
	if group.H < 4*64 {
		t.Fatalf("skeleton = %+v, want a heading and four 64px card rows", group)
	}
	if _, shown := v.Find("内置插件配置"); shown {
		t.Fatalf("groups painted under the loading skeleton: %v", v.Texts())
	}
	if _, shown := v.Find("命令"); shown {
		t.Fatalf("the command group painted under the loading skeleton: %v", v.Texts())
	}
	pluginHomeEvidence(t, "plugins-home-loading", v)
}

// The official plugin item page leads with the 插件 crumb: a 12.5px
// label-tertiary button over the page whose chevron points back (DetailTop
// PluginManagerPage.tsx:505-524, item page :639-671; PluginManagerPage.module.css
// :1437-1463). Selecting it returns to the plugin list, the destination 关闭 also
// leaves the item page for (pluginSettingsOverlay asserts the panel).
func TestPluginItemPageLeadsWithThePluginCrumb(t *testing.T) {
	a := pluginHomeFixture()
	v := pluginTestView(a, 1168, 794)
	v.SetLocale("zh-CN")
	if _, shown := v.Find("返回插件"); shown {
		t.Fatalf("the plugin list shows an item crumb: %v", v.Texts())
	}
	if err := v.Click("子智能体"); err != nil {
		t.Fatal(err)
	}
	crumb, ok := v.Find("返回插件")
	if !ok {
		t.Fatalf("the item page has no 插件 crumb: %v", v.Texts())
	}
	pluginHomeEvidence(t, "plugins-item-crumb", v)
	if !v.HasText("插件") {
		t.Fatalf("the crumb does not render its 插件 label: %v", v.Texts())
	}
	body, ok := v.Find("最大递归深度")
	if !ok {
		t.Fatalf("the item page body is missing: %v", v.Texts())
	}
	if crumb.Y+crumb.H > body.Y {
		t.Fatalf("crumb %+v is not above the page body %+v", crumb, body)
	}
	if crumb.X != body.X {
		t.Fatalf("crumb starts at x=%v, want the page's own %v inset (PluginManagerPage.module.css:1420-1426)", crumb.X, body.X)
	}
	if crumb.W > 100 {
		t.Fatalf("item breadcrumb is stretched across the page: %+v", crumb)
	}
	if crumb.H != 20 {
		t.Fatalf("crumb height = %v, want one 20px line", crumb.H)
	}
	if err := v.Click("返回插件"); err != nil {
		t.Fatal(err)
	}
	if a.settings.dialogOpen || a.plugins.SettingsPage != "" || a.panel != "plugins" {
		t.Fatalf("crumb left dialogOpen=%t item=%q panel=%q", a.settings.dialogOpen, a.plugins.SettingsPage, a.panel)
	}
	if !v.HasText("内置插件配置") || !v.HasText("实验性插件") {
		t.Fatalf("the crumb did not return to the plugin list: %v", v.Texts())
	}
	if _, shown := v.Find("返回插件"); shown {
		t.Fatalf("the crumb survived the return: %v", v.Texts())
	}
}

// The official item page opens with DetailTop over its crumb: the .detailHead row
// holds the 48px artwork frame at the leading edge and the page's actions at the
// trailing one, 32px under the crumb, and the 20/28 name sits 20px under that row
// (PluginManagerPage.tsx:521-541,655-687; PluginManagerPage.module.css:1472-1495;
// CARD_ARTWORK_SIZE = 36 in a 48px frame, PluginManagerPage.tsx:210-228 with
// module.css:405-416). No shipped item registration contributes
// plugins.detail.actions, so nothing paints at the actions edge.
func TestPluginItemPageHeadFollowsOfficialDetailTop(t *testing.T) {
	for _, test := range []struct {
		card, title, description, body string
	}{
		{"子智能体", "子智能体", "设置子智能体的递归层级、数量和模型。", "最大递归深度"},
		{"网页搜索与获取", "网页搜索与获取", "选择网页搜索与网页获取使用的提供方。", "网页搜索提供方"},
		{"Agent 循环", "Agent 循环", "控制 Agent 派发工具调用的方式。", "并行工具调用数"},
		{"终端", "终端", "限制每条命令最多能跑多久、最多输出多少内容。", "命令超时（毫秒）"},
	} {
		t.Run(test.card, func(t *testing.T) {
			a := pluginHomeFixture()
			v := pluginTestView(a, 1168, 794)
			v.SetLocale("zh-CN")
			if err := v.Click(test.card); err != nil {
				t.Fatalf("open %s: %v", test.card, err)
			}
			crumb, ok := v.Find("返回插件")
			if !ok {
				t.Fatalf("the item page has no crumb: %v", v.Texts())
			}
			title, ok := v.AccessByRole(ui.RoleHeading, test.title)
			if !ok {
				t.Fatalf("the head shows no 20/28 %q title: %v", test.title, v.Texts())
			}
			desc, ok := v.Access(test.description)
			if !ok {
				t.Fatalf("the page's one-liner is missing: %v", v.Texts())
			}
			body, ok := v.Find(test.body)
			if !ok {
				t.Fatalf("the item page body is missing: %v", v.Texts())
			}
			// DetailTop orders the 20px crumb, the head row's 32px top margin, the
			// 48px icon frame, then .detailMain's 20px top margin above the title.
			headTop := crumb.Y + crumb.H + 32
			if title.Bounds.Y != headTop+48+20 {
				t.Fatalf("title top = %v, want crumb bottom + 32 + 48 + 20 = %v", title.Bounds.Y, headTop+48+20)
			}
			if title.Bounds.H != 28 {
				t.Fatalf("title line = %v, want the official 20/28 (module.css:1490-1495)", title.Bounds.H)
			}
			if title.Bounds.X != crumb.X || desc.Bounds.X != crumb.X {
				t.Fatalf("head x=%v/%v, want the page's %v inset", title.Bounds.X, desc.Bounds.X, crumb.X)
			}
			// The head band paints the 48px frame and nothing past it: the action
			// edge stays bare because official contributes no entry there.
			img := v.Image()
			bandTop := int(headTop)
			band := image.Rect(int(crumb.X), bandTop, int(crumb.X+title.Bounds.W), bandTop+48)
			background := img.At(band.Max.X-4, bandTop-16) // the panel fill in the crumb gap
			painted, pixels := pluginItemPaintBounds(img, band, background)
			icon := image.Rect(int(crumb.X), bandTop, int(crumb.X)+48, bandTop+48)
			if painted != icon || pixels == 0 {
				t.Fatalf("head band paints %v (%d px), want only the 48px icon frame %v", painted, pixels, icon)
			}
			inner := image.Rect(icon.Min.X+6, icon.Min.Y+6, icon.Max.X-6, icon.Max.Y-6)
			if _, artwork := pluginItemPaintBounds(img, inner, background); artwork < 60 {
				t.Fatalf("the 36px artwork paints %d px inside its 48px frame, want the item's artwork", artwork)
			}
			top, bottom := float32(bandTop), float32(bandTop+48)
			for _, info := range v.AccessAll() {
				if info.Role != ui.RoleButton || info.Bounds.Y >= bottom || info.Bounds.Y+info.Bounds.H <= top {
					continue
				}
				if info.Bounds.X+info.Bounds.W > crumb.X && info.Bounds.X < crumb.X+title.Bounds.W {
					t.Fatalf("the head renders the action %q; no item registration contributes plugins.detail.actions", info.Name)
				}
			}
			// .detailMain: the one-liner follows the title by 8px and the form
			// follows the one-liner (module.css:1482-1488,1502-1507).
			if gap := desc.Bounds.Y - (title.Bounds.Y + title.Bounds.H); gap != 8 {
				t.Fatalf("title-to-one-liner gap = %v, want 8", gap)
			}
			if body.Y <= desc.Bounds.Y {
				t.Fatalf("the form at %v does not follow the one-liner %v", body.Y, desc.Bounds.Y)
			}
			pluginHomeEvidence(t, "plugins-item-head-"+test.card, v)
		})
	}
}

// The item head belongs to the item page: a destination picked from the dialog's
// navigation replaces that page, so its crumb and head leave with it.
func TestPluginItemHeadLeavesWithTheItemPage(t *testing.T) {
	a := pluginHomeFixture()
	v := pluginTestView(a, 1168, 794)
	v.SetLocale("zh-CN")
	if err := v.Click("子智能体"); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.AccessByRole(ui.RoleHeading, "子智能体"); !ok {
		t.Fatalf("the item page has no head: %v", v.Texts())
	}
	if err := v.Click("通用设置"); err != nil {
		t.Fatal(err)
	}
	if _, ok := v.AccessByRole(ui.RoleHeading, "子智能体"); ok {
		t.Fatal("the item head survived a navigation to another settings page")
	}
	if _, ok := v.Find("返回插件"); ok {
		t.Fatal("the item crumb survived a navigation to another settings page")
	}
	if !v.HasText("通用设置") {
		t.Fatalf("the other settings page did not render: %v", v.Texts())
	}
}

// pluginItemPaintBounds returns the box and pixel count of everything in area
// that differs from ref, the panel fill behind the item page's head.
func pluginItemPaintBounds(img *image.RGBA, area image.Rectangle, ref color.Color) (image.Rectangle, int) {
	r0, g0, b0, _ := ref.RGBA()
	bounds := image.Rectangle{}
	count := 0
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			if x < 0 || y < 0 || x >= img.Rect.Dx() || y >= img.Rect.Dy() {
				continue
			}
			r, g, b, _ := img.At(x, y).RGBA()
			if channelDistance(r, r0) <= 0x320 && channelDistance(g, g0) <= 0x320 && channelDistance(b, b0) <= 0x320 {
				continue
			}
			count++
			if bounds.Empty() {
				bounds = image.Rect(x, y, x+1, y+1)
			} else {
				bounds = bounds.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return bounds, count
}

func channelDistance(a, b uint32) uint32 {
	if a > b {
		return a - b
	}
	return b - a
}

func TestPluginHomeOnlyRegistersServedConfigurationCards(t *testing.T) {
	for _, test := range []struct {
		name, ns, visible string
	}{
		{"no settings", "", ""},
		{"subagent model settings alone", "subagent-model-selection-settings", "子智能体"},
		{"web API alone does not register search", "web-deepseek-api", ""},
		{"web service settings", "web", "网页搜索与获取"},
		{"provider settings alone do not register search", "web-search-deepseek", ""},
		{"agent loop", "agent-loop", "Agent 循环"},
		{"Bash settings", "bash-sandbox", "终端"},
		{"PowerShell settings", "pwsh-sandbox", "终端"},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := pluginTestDesktop()
			if test.ns != "" {
				a.settings.namespaces = []settingsNamespaceView{pluginHomeNamespace(test.ns, "测试字段")}
			}
			v := pluginTestView(a, 1168, 794)
			for _, card := range []string{"子智能体", "网页搜索与获取", "Agent 循环", "终端"} {
				_, shown := v.Find(card)
				if shown != (test.visible == card) {
					t.Fatalf("namespace %s: card %s shown=%t; %v", test.ns, card, shown, v.Texts())
				}
			}
		})
	}
}

func TestPluginHomeMarketTabsFollowActiveHostService(t *testing.T) {
	for _, test := range []struct {
		name    string
		entry   pluginEntry
		visible bool
	}{
		{"installed package only", pluginEntry{}, false},
		{"disabled service", pluginEntry{ModuleName: "@deepseek-ai/dsh-plugin-market", FiberPhase: "active"}, false},
		{"pending service", pluginEntry{ModuleName: "@deepseek-ai/dsh-plugin-market", Enabled: true, FiberPhase: "pending"}, false},
		{"failed service", pluginEntry{ModuleName: "@deepseek-ai/dsh-plugin-market", Enabled: true, FiberPhase: "failed"}, false},
		{"active unrelated service", pluginEntry{ModuleName: "@example/plugin-market", Enabled: true, FiberPhase: "active"}, false},
		{"active market", pluginEntry{ModuleName: "@deepseek-ai/dsh-plugin-market", Enabled: true, FiberPhase: "active"}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := pluginTestDesktop()
			a.plugins.Bundles = []pluginBundle{{Name: "@deepseek-ai/dsh-experimental-plugin-market-bundle", Installed: true, Enabled: true, Official: true}}
			a.plugins.Entries = []pluginEntry{test.entry}
			a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
				if service != "pluginMarket" || method != "listIndexes" {
					t.Fatalf("unexpected navigation call %s.%s", service, method)
				}
				done(json.RawMessage(`[]`), nil)
			}
			v := pluginTestView(a, 1168, 794)
			_, shown := v.Find("发现")
			if shown != test.visible {
				t.Fatalf("Discover shown=%t want=%t; %v", shown, test.visible, v.Texts())
			}
			if !test.visible {
				return
			}
			if err := v.Click("发现"); err != nil {
				t.Fatal(err)
			}
			if !v.HasText("还没有插件市场") {
				t.Fatalf("Discover did not navigate to its real source state: %v", v.Texts())
			}
			if err := v.Click("已安装"); err != nil {
				t.Fatal(err)
			}
			a.plugins.Entries[0].Enabled = false
			v.Frame()
			if _, shown := v.Find("发现"); shown {
				t.Fatal("disabled Host service retained the Discover navigation")
			}
		})
	}
}

// The official PluginManagerPage toolbar is Refresh and Add plugin only; the
// installed list has no search affordance, and an installed bundle's detail stays
// reachable from the home list.
func TestPluginHomeHasNoSearchAndInstalledDetailRemainsReachable(t *testing.T) {
	a := pluginHomeFixture()
	a.plugins.Bundles = append(a.plugins.Bundles, pluginBundle{Name: "community-plugin", Installed: true, Version: "1.2.3", Meta: pluginMeta{Title: pluginText(`"社区插件"`)}})
	v := pluginTestView(a, 1168, 794)
	for _, label := range []string{"搜索插件", "搜索已安装插件", "关闭搜索"} {
		if _, shown := v.Find(label); shown {
			t.Fatalf("%q is not an official plugin-page affordance", label)
		}
	}
	if !v.HasText("已安装插件") {
		t.Fatal("a nonempty installed group was hidden")
	}
	if err := v.Click("查看 社区插件"); err != nil {
		t.Fatal(err)
	}
	if !v.HasText("community-plugin") || !v.HasText("来源信息") {
		t.Fatalf("installed detail did not open: %v", v.Texts())
	}
	if err := v.Click("返回插件"); err != nil {
		t.Fatal(err)
	}
	if _, shown := v.Find("查看 智能体团队"); !shown {
		t.Fatal("returning from a detail lost the home list")
	}
}
