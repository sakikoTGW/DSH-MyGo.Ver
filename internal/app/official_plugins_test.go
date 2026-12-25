package app

import (
	"context"
	"dsh-mygo/internal/host/dsh"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func pluginTestDesktop() *desktop {
	a := &desktop{}
	a.plugins.Status = "ready"
	a.plugins.Inventory.ManagementAvailable = true
	a.settings.loaded = true
	return a
}
func pluginTestView(a *desktop, w, h int) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Background(workbenchTheme.Background).Font(workbenchTheme.Font).FontSize(14).Children(func() { a.pluginsView(c) })
	}, w, h)
}

// DSH_PLUGIN_NATIVE_EVIDENCE opts into read-only calls to the real installed
// official SDK profile and software-raster snapshots. This does not launch a
// native window or use a browser; no package is installed, removed, or toggled.
func TestPluginLiveNativeEvidence(t *testing.T) {
	out := os.Getenv("DSH_PLUGIN_NATIVE_EVIDENCE")
	runtimeRoot := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if out == "" || runtimeRoot == "" {
		t.Skip("set DSH_PLUGIN_NATIVE_EVIDENCE and DSH_MYGO_RUNTIME_ROOT for live native snapshots")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	state, project := t.TempDir(), t.TempDir()
	client, err := dsh.New(ctx, dsh.Config{RuntimeRoot: runtimeRoot, StateDir: state, ManagementStateDir: state, WorkingDirectory: project, Administration: true})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	a := &desktop{}
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if !(service == "pluginInventory" && method == "list" || service == "pluginManager" && (method == "listBundles" || method == "listPlugins" || method == "registries") || service == "pluginMarket" && (method == "listIndexes" || method == "search")) {
			done(nil, fmt.Errorf("visual evidence disallows mutations: %s.%s", service, method))
			return
		}
		raw, err := client.Call(ctx, service, method, args...)
		done(raw, err)
	}
	a.loadPlugins()
	if a.plugins.Status != "ready" {
		t.Fatalf("live admin inventory not ready: %s %s", a.plugins.Status, a.plugins.Error)
	}
	settingsRaw, err := client.Call(ctx, "settings", "describe")
	if err != nil {
		t.Fatal(err)
	}
	var described settingsDescribeView
	if err = json.Unmarshal(settingsRaw, &described); err != nil {
		t.Fatal(err)
	}
	a.settings.loaded, a.settings.writable, a.settings.namespaces = true, described.Writable, described.Namespaces
	if len(a.plugins.Inventory.Entries) == 0 || len(a.plugins.Bundles) == 0 {
		t.Fatal("live official SDK returned no plugin inventory")
	}
	if err = os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	capture := func(name string, view *ui.Tester) {
		t.Helper()
		view.Frame()
		f, err := os.Create(filepath.Join(out, name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err = png.Encode(f, view.Image()); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	v := pluginTestView(a, 1090, 790)
	capture("installed", v)
	if err = v.Click("更多"); err != nil {
		t.Fatal(err)
	}
	capture("more", v)
	official := a.plugins.listedBundles(true)
	if len(official) > 0 {
		a.plugins.Detail = official[0].Name
		v.Frame()
		capture("detail", v)
		a.plugins.Detail = ""
		a.plugins.More = false
	}
	a.plugins.Tab = "discover"
	a.loadPluginIndexes()
	v.Frame()
	capture("discover", v)
	a.plugins.SourcesOpen = true
	v.Frame()
	capture("sources", v)
	a.plugins.SourcesOpen = false
	a.plugins.Tab = "installed"
	a.plugins.Install = pluginInstall{Open: true, Enabled: true}
	v.Frame()
	capture("install", v)
	a.plugins.Install.Open = false
	inventory := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Scroll(c).Fill().Background(workbenchTheme.Background).Padding(28, 48).Children(func() { a.pluginsInventoryView(c) })
	}, 1090, 790)
	capture("inventory", inventory)
	t.Logf("real Host bundles=%d entries=%d sources=%d; native software screenshots: %s", len(a.plugins.Bundles), len(a.plugins.Inventory.Entries), len(a.plugins.Indexes), out)
}
func TestPluginInventoryJoinsExactEntryIdentity(t *testing.T) {
	var inventory pluginInventory
	if err := json.Unmarshal([]byte(`{"managementAvailable":true,"entries":[{"entryId":"live-a","moduleName":"same-module","enabled":true,"fiberPhase":"active"},{"entryId":"live-b","moduleName":"same-module","enabled":false,"fiberPhase":null}]}`), &inventory); err != nil {
		t.Fatal(err)
	}
	p := pluginState{Inventory: inventory, Entries: inventory.Entries}
	bundle := pluginBundle{Rows: []pluginBundleRow{{RowID: "first", EntryID: "live-a", ModuleName: "same-module"}, {RowID: "second", EntryID: "live-b", ModuleName: "same-module"}, {RowID: "not-live", ModuleName: "same-module"}}}
	if got := pluginEntryState(p.entry(bundle.Rows[0])); got != "运行中" {
		t.Fatalf("active exact entry lost: %s", got)
	}
	if got := pluginEntryState(p.entry(bundle.Rows[1])); got != "已关闭" {
		t.Fatalf("disabled sibling borrowed state: %s", got)
	}
	if e := p.entry(bundle.Rows[2]); e.Enabled || e.FiberPhase != "" {
		t.Fatalf("unmounted entry acquired a fabricated phase: %+v", e)
	}
	if got := pluginPartsSummary(bundle, &p); got != "共 3 个 · 1 运行中 · 2 已停用" {
		t.Fatal(got)
	}
}
func TestPluginPageUsesOfficialBundleVisibilityAndOrder(t *testing.T) {
	p := pluginState{Bundles: []pluginBundle{
		{Name: "@deepseek-ai/dsh-base", Official: true, Installed: true},
		{Name: "dsh-tauri-extension", Installed: true},
		{Name: "@deepseek-ai/dsh-subagent-codex", Official: true},
		{Name: "@deepseek-ai/dsh-experimental-auto-review", Official: true},
		{Name: "@deepseek-ai/new-official-bundle", Official: true},
		{Name: "@deepseek-ai/dsh-experimental-agent-team-profile", Official: true},
		{Name: "my-community-plugin", Installed: true},
	}}
	got := p.listedBundles(true)
	if len(got) != 3 || got[0].Name != "@deepseek-ai/dsh-experimental-auto-review" || got[1].Name != "@deepseek-ai/new-official-bundle" {
		t.Fatalf("official main-list order/filter: %+v", got)
	}
	mine := p.listedBundles(false)
	if len(mine) != 1 || mine[0].Name != "my-community-plugin" {
		t.Fatalf("tauri/builtin leaked into installed cards: %+v", mine)
	}
	p.More = true
	got = p.listedBundles(true)
	if len(got) != 4 || got[3].Name != "@deepseek-ai/dsh-subagent-codex" {
		t.Fatalf("held-back catalog not reachable through More: %+v", got)
	}
}
func TestPluginInstalledDetailShowsAuthoritativeStates(t *testing.T) {
	a := pluginTestDesktop()
	a.plugins.Bundles = []pluginBundle{{Name: "@deepseek-ai/test-bundle", Official: true, Installed: true, Availability: "installation", Enabled: true, Version: "1.2.3", Meta: pluginMeta{Title: pluginText(`{"en":"Test bundle","zh":"测试插件"}`), Description: pluginText(`"来自实际包元数据"`)}, Rows: []pluginBundleRow{{RowID: "loader-a", EntryID: "entry-a", ModuleName: "@deepseek-ai/test-module"}}}}
	a.plugins.Entries = []pluginEntry{{EntryID: "entry-a", Enabled: true, FiberPhase: "failed", ReadOnlyReason: "unaddressable"}}
	v := pluginTestView(a, 1024, 768)
	if err := v.Click("查看 测试插件"); err != nil {
		t.Fatalf("detail not clickable: %v; %v", err, v.Texts())
	}
	if !v.HasText("包含的组件") || !v.HasText("异常") || !v.HasText("@deepseek-ai/test-module") || !v.HasText("来源信息") {
		t.Fatalf("detail omitted actual host facts: %v", v.Texts())
	}
	// The UI may not optimistically turn a locked Loader entry on or call a writer.
	writes := 0
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) { writes++ }
	if _, ok := v.Find("启用组件 @deepseek-ai/test-module"); !ok {
		t.Fatal("read-only component switch absent")
	}
	_ = v.Click("启用组件 @deepseek-ai/test-module")
	if writes != 0 {
		t.Fatal("read-only row invoked a mutation")
	}
}
func TestPluginManagementUnavailableIsNotInventedAsWritable(t *testing.T) {
	a := &desktop{}
	calls := []string{}
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		calls = append(calls, service+"."+method)
		done(json.RawMessage(`{"managementAvailable":false,"entries":[{"entryId":"builtin","moduleName":"@deepseek-ai/real-built-in","enabled":true,"fiberPhase":"active"}]}`), nil)
	}
	a.loadPlugins()
	if a.plugins.Status != "unavailable" || len(calls) != 1 {
		t.Fatalf("unmanaged deployment queried mutable packages: %v %+v", calls, a.plugins)
	}
	v := pluginTestView(a, 820, 540)
	if err := v.Click("全局插件 · 1"); err != nil {
		t.Fatal(err)
	}
	if !v.HasText("本部署没有可管理的 profile，无法安装或启停插件。") || !v.HasText("real-built-in") {
		t.Fatalf("unavailable page hid inventory or reason: %v", v.Texts())
	}
	for _, forbidden := range []string{"GenUI", "DSH-MyGo", "内置", "dsh-ui 围栏", "@changfenhuang/dsh-genui"} {
		if v.HasText(forbidden) {
			t.Fatalf("no-profile page listed %q although it is not a MyGo built-in: %v", forbidden, v.Texts())
		}
	}
	if !v.HasText("DSH 插件清单") {
		t.Fatal("the no-profile reason is not attached to the DSH inventory")
	}
	pluginHomeEvidence(t, "plugins-no-profile", v)
	if err := v.Click("命令面板"); err != nil {
		t.Fatalf("no-profile page lost command access: %v", err)
	}
	if !a.paletteOpen {
		t.Fatal("no-profile command entry did not open the palette")
	}
}
func TestPluginFailedRefreshRetainsLastKnownPackages(t *testing.T) {
	a := pluginTestDesktop()
	a.plugins.Bundles = []pluginBundle{{Name: "existing", Installed: true}}
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		done(nil, errors.New("Host disconnected"))
	}
	a.loadPlugins()
	if len(a.plugins.Bundles) != 1 || a.plugins.Error != "Host disconnected" || a.plugins.Status != "error" {
		t.Fatalf("failed refresh erased inventory: %+v", a.plugins)
	}
}
func TestPluginMutationWaitsForHostAndReloadsProjection(t *testing.T) {
	a := pluginTestDesktop()
	a.plugins.Bundles = []pluginBundle{{Name: "managed", Installed: true, Enabled: true}}
	var settle func(json.RawMessage, error)
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		switch service + "." + method {
		case "pluginManager.setBundleEnabled":
			if len(args) != 2 || args[0] != "managed" || args[1] != false {
				t.Fatalf("wrong mutation target: %v", args)
			}
			settle = done
		case "pluginInventory.list":
			done(json.RawMessage(`{"managementAvailable":true,"entries":[]}`), nil)
		case "pluginManager.listBundles":
			done(json.RawMessage(`[{"name":"managed","installed":true,"enabled":true}]`), nil)
		case "pluginManager.listPlugins":
			done(json.RawMessage(`[]`), nil)
		default:
			t.Fatalf("unexpected call %s.%s", service, method)
		}
	}
	a.setPluginBundle(a.plugins.Bundles[0], false)
	if !a.plugins.Bundles[0].Enabled || !a.plugins.Busy["managed"] {
		t.Fatal("UI optimistically replaced Host enablement")
	}
	settle(json.RawMessage(`{"changed":true,"application":"restart-required","restartReason":"no-hmr","stage":"enable","target":"managed","enabled":false}`), nil)
	if !strings.Contains(a.plugins.Notice, "请重启 DSH") || !a.plugins.Bundles[0].Enabled {
		t.Fatalf("restart requirement confused with live state: %+v", a.plugins)
	}
}
func TestPluginInstallRequiresInspectionAndExplicitConfirmation(t *testing.T) {
	a := pluginTestDesktop()
	installed := 0
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		switch service + "." + method {
		case "pluginManager.registries":
			done(json.RawMessage(`{"registry":"https://registry.npmjs.org/","fallbackRegistries":[],"resolved":"https://registry.npmjs.org/"}`), nil)
		case "pluginManager.inspect":
			done(json.RawMessage(`{"status":"accepted","kind":"registry","name":"@deepseek-ai/example","version":"1.0.0","bundle":true,"registry":"https://registry.npmjs.org/"}`), nil)
		case "pluginManager.installBundle":
			installed++
			options, ok := args[1].(map[string]any)
			if !ok || options["requestId"] == "" || options["enabled"] != true {
				t.Fatalf("install missing official options: %#v", args)
			}
			done(json.RawMessage(`{"changed":true,"application":"applied","stage":"enable","target":"@deepseek-ai/example","bundle":"@deepseek-ai/example","version":"1.0.0"}`), nil)
		case "pluginInventory.list":
			done(json.RawMessage(`{"managementAvailable":true,"entries":[]}`), nil)
		case "pluginManager.listBundles":
			done(json.RawMessage(`[]`), nil)
		case "pluginManager.listPlugins":
			done(json.RawMessage(`[]`), nil)
		default:
			t.Fatalf("unexpected call %s.%s", service, method)
		}
	}
	a.openPluginInstall("@deepseek-ai/example", nil, true, false)
	a.runPluginInstall(nil)
	if installed != 0 {
		t.Fatal("uninspected package installed")
	}
	a.inspectPlugin()
	if installed != 0 || a.plugins.Install.Inspection == nil {
		t.Fatal("inspection skipped explicit source confirmation")
	}
	v := pluginTestView(a, 1024, 768)
	if !v.HasText("插件在本机以你的权限运行。请确认你信任它的来源") {
		t.Fatalf("installation source confirmation absent: %v", v.Texts())
	}
	a.runPluginInstall(nil)
	if installed != 1 || a.plugins.Install.Phase != "applied" {
		t.Fatalf("confirmed install failed: %d %+v", installed, a.plugins.Install)
	}
}
func TestPluginRefusedInstallAndUnknownResultStayExplicit(t *testing.T) {
	a := pluginTestDesktop()
	a.plugins.Install = pluginInstall{Spec: "missing", RequestID: "request-1"}
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if method == "inspect" {
			done(json.RawMessage(`{"status":"refused","problem":"not-a-bundle","reason":"dsh.bundle.patch missing"}`), nil)
		} else {
			done(json.RawMessage(`null`), nil)
		}
	}
	a.inspectPlugin()
	if a.plugins.Install.Inspection != nil || !strings.Contains(a.plugins.Install.Error, "没有声明组合包") {
		t.Fatal(a.plugins.Install.Error)
	}
	a.reconcilePluginInstall()
	if a.plugins.Install.Phase != "unconfirmed" || !strings.Contains(a.plugins.Install.Error, "后端当前没有此安装任务") {
		t.Fatalf("unknown Host install was marked successful: %+v", a.plugins.Install)
	}
}
func TestPluginMarketSearchKeepsExactPageAndInstallSource(t *testing.T) {
	a := pluginTestDesktop()
	a.plugins.IndexURL = "https://market.example/index.json"
	next := 30
	a.plugins.Market = pluginMarketResult{FetchedAt: 123, NextOffset: &next}
	a.plugins.MarketQuery = "search words"
	a.plugins.MarketSort = "relevance"
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if service != "pluginMarket" || method != "search" {
			t.Fatalf("unexpected call %s.%s", service, method)
		}
		query := args[1].(map[string]any)
		if query["offset"] != 30 || query["fetchedAt"] != int64(123) || query["text"] != "search words" {
			t.Fatalf("pagination lost search/document identity: %#v", query)
		}
		done(json.RawMessage(`{"url":"https://market.example/index.json","title":{"en":"Catalog","zh":"官方索引"},"metadata":{"categories":{},"labels":{},"sortKeys":{}},"fetchedAt":123,"entries":[{"name":"@deepseek-ai/example","versions":[{"version":"2.0.0","source":{"type":"git","url":"https://example.com/repo","commit":"0123456789012345678901234567890123456789"},"install":{"spec":"git+https://example.com/repo#0123456789012345678901234567890123456789"},"compatibility":{"compatible":true}}],"defaultVersion":"2.0.0","installation":{"status":"not-installed"}}],"total":31,"nextOffset":null}`), nil)
	}
	a.searchPluginMarket(true, false)
	if len(a.plugins.Market.Entries) != 1 || a.plugins.Market.NextOffset != nil {
		t.Fatal("market page did not settle")
	}
	e := a.plugins.Market.Entries[0]
	v := e.presentedVersion()
	if v == nil || !strings.HasPrefix(v.Install.Spec, "git+https://") {
		t.Fatal("exact indexed Git commit was replaced by guessed npm spec")
	}
	if got := a.plugins.Market.Title.text(); got != "官方索引" {
		t.Fatal(got)
	}
}
func TestPluginIndexSourcesRejectCredentialsFragmentsAndDuplicates(t *testing.T) {
	for _, s := range []string{"file:///C:/index.json", "https://user:secret@example.com/index.json", "https://example.com/index.json#fragment", "not a URL"} {
		if _, err := pluginValidateIndex(s, nil); err == nil {
			t.Fatalf("unsafe/non-index URL accepted: %q", s)
		}
	}
	source, err := pluginValidateIndex(" https://example.com/index.json ", nil)
	if err != nil || source != "https://example.com/index.json" {
		t.Fatal(source, err)
	}
	if _, err = pluginValidateIndex(source, []pluginIndex{{URL: source}}); err == nil {
		t.Fatal("duplicate source accepted")
	}
}
func TestPluginDialogsAndPageFitNativeViewport(t *testing.T) {
	for _, size := range [][2]int{{1448, 794}, {1024, 724}, {540, 540}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			a := pluginTestDesktop()
			a.plugins.Install = pluginInstall{Open: true, Spec: "@deepseek-ai/example", Enabled: true}
			v := pluginTestView(a, size[0], size[1])
			bounds, ok := v.Find("包名或地址")
			if !ok {
				t.Fatalf("install input absent: %v", v.Texts())
			}
			if bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > float32(size[0])+1 || bounds.Y+bounds.H > float32(size[1])+1 {
				t.Fatalf("install input clipped at viewport: %+v", bounds)
			}
		})
	}
}

func TestPluginInventoryLoadingPaintsSkeleton(t *testing.T) {
	a := pluginTestDesktop()
	a.plugins.Loading = true
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Background(workbenchTheme.Background).Children(func() { a.pluginsInventoryView(c) })
	}, 560, 420)
	view.SetLocale("zh-CN")
	if view.HasText("正在读取插件…") {
		t.Fatalf("loading inventory still renders a sentence: %q", view.Texts())
	}
	artifact := filepath.Join(t.ArtifactDir(), "plugin-inventory-loading.png")
	t.Logf("artifact=%s", artifact)
	if out := os.Getenv("DSH_PLUGIN_SKELETON_OUT"); out != "" {
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err == nil {
			if file, err := os.Create(out); err == nil {
				_ = png.Encode(file, view.Image())
				_ = file.Close()
			}
		}
	}
	shot, err := os.Create(artifact)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(shot, view.Image()); err != nil {
		_ = shot.Close()
		t.Fatal(err)
	}
	if err := shot.Close(); err != nil {
		t.Fatal(err)
	}
}

// skeletonInkDiff is the channel distance above which a pixel counts as painted
// on the page background; the fill, the hairline stroke and the bars all sit at
// least 16 levels away from it.
const skeletonInkDiff = 6

func skeletonInk(p, bg color.RGBA) bool {
	diff := func(a, b uint8) int {
		if a > b {
			return int(a) - int(b)
		}
		return int(b) - int(a)
	}
	return diff(p.R, bg.R) > skeletonInkDiff || diff(p.G, bg.G) > skeletonInkDiff || diff(p.B, bg.B) > skeletonInkDiff
}

// skeletonRuns returns the inclusive [start,end] runs, in image coordinates, of
// the rows (byRow) or columns of region that hold at least one painted pixel.
func skeletonRuns(img *image.RGBA, bg color.RGBA, region image.Rectangle, byRow bool) [][2]int {
	var runs [][2]int
	n := region.Dy()
	if !byRow {
		n = region.Dx()
	}
	start := -1
	for i := 0; i < n; i++ {
		ink := false
		if byRow {
			for x := region.Min.X; x < region.Max.X && !ink; x++ {
				ink = skeletonInk(img.RGBAAt(x, region.Min.Y+i), bg)
			}
		} else {
			for y := region.Min.Y; y < region.Max.Y && !ink; y++ {
				ink = skeletonInk(img.RGBAAt(region.Min.X+i, y), bg)
			}
		}
		if ink && start < 0 {
			start = i
		}
		if !ink && start >= 0 {
			base := region.Min.Y
			if !byRow {
				base = region.Min.X
			}
			runs = append(runs, [2]int{base + start, base + i - 1})
			start = -1
		}
	}
	if start >= 0 {
		base, last := region.Min.Y, n-1
		if !byRow {
			base, last = region.Min.X, n-1
		}
		runs = append(runs, [2]int{base + start, base + last})
	}
	return runs
}

// skeletonBarRows returns the runs of rows inside card whose width-wise bar
// count reaches the bar threshold — the 0.4 title bar covers well under half the
// card, the 0.8 description bar more. The bar is --dsw-alias-bg-skeleton over the
// card fill (8% white over #2c2c2e in the workbench theme), the stroke is 20%
// white, so the bar channel sits between the fill and the hairline.
func skeletonBarRows(img *image.RGBA, card image.Rectangle) [][2]int {
	var runs [][2]int
	start := -1
	for y := card.Min.Y + 1; y < card.Max.Y-1; y++ {
		painted := 0
		for x := card.Min.X + 2; x < card.Max.X-2; x++ {
			if p := img.RGBAAt(x, y); p.R >= 52 && p.R <= 76 {
				painted++
			}
		}
		bar := painted > card.Dx()/4
		if bar && start < 0 {
			start = y
		}
		if !bar && start >= 0 {
			runs = append(runs, [2]int{start, y - 1})
			start = -1
		}
	}
	if start >= 0 {
		runs = append(runs, [2]int{start, card.Max.Y - 2})
	}
	return runs
}

// skeletonBarWidth returns the painted span of one bar row.
func skeletonBarWidth(img *image.RGBA, y, x0, x1 int) (first, last int) {
	first, last = -1, -1
	for x := x0; x < x1; x++ {
		if p := img.RGBAAt(x, y); p.R >= 52 && p.R <= 76 {
			if first < 0 {
				first = x
			}
			last = x
		}
	}
	return first, last
}

// The inventory's loading grid keeps the official card geometry, measured on
// the rendered frame (PluginInventorySettingsTab.module.css:89-96 `.cards` and
// :402-422 `.skeletonCard`/`.skeletonBar` with base.css:18,22 `--dsw-radius-xs`
// 4px and `--dsw-radius-xl` 20px): four cards in two columns at a 10px gap,
// 15/14 padding, an 8px gap between a 40%/14px bar and an 80%/12px bar, a 20px
// corner radius, and a 0.5px hairline on the settings-card fill.
func TestPluginInventorySkeletonKeepsInventoryGridGeometry(t *testing.T) {
	a := pluginTestDesktop()
	a.plugins.Loading = true
	const width, height = 640, 300
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Background(workbenchTheme.Background).Children(func() { a.pluginInventorySkeleton(c) })
	}, width, height)
	view.SetLocale("zh-CN")
	img := view.Image()
	bg := img.RGBAAt(0, 0)
	rows := skeletonRuns(img, bg, img.Bounds(), true)
	if len(rows) != 2 {
		t.Fatalf("skeleton rows = %v, want two card rows: %v", rows, view.Texts())
	}
	if got := rows[0][1] - rows[0][0] + 1; got != 65 {
		t.Fatalf("card height = %d, want 65 (15+14+8+12+15 plus the 0.5px hairline): %v", got, rows)
	}
	if got := rows[1][0] - rows[0][1] - 1; got != 10 {
		t.Fatalf("row gap = %d, want the 10px cards gap: %v", got, rows)
	}
	cardRow := image.Rect(0, rows[0][0], width, rows[0][1]+1)
	columns := skeletonRuns(img, bg, cardRow, false)
	if len(columns) != 2 {
		t.Fatalf("skeleton columns = %v, want two cards per row", columns)
	}
	if got, want := columns[0][1]-columns[0][0]+1, (width-10)/2; got != want {
		t.Fatalf("card width = %d, want %d (two columns with the 10px gap)", got, want)
	}
	if got := columns[1][0] - columns[0][1] - 1; got != 10 {
		t.Fatalf("column gap = %d, want 10", got)
	}
	card := image.Rect(columns[0][0], rows[0][0], columns[0][1]+1, rows[0][1]+1)
	bars := skeletonBarRows(img, card)
	if len(bars) != 2 {
		t.Fatalf("skeleton bars = %v, want the 0.4 title bar and the 0.8 description bar", bars)
	}
	if got := bars[0][1] - bars[0][0] + 1; got != 14 {
		t.Fatalf("title bar height = %d, want 14 (.skeletonBar): %v", got, bars)
	}
	if got := bars[1][1] - bars[1][0] + 1; got != 12 {
		t.Fatalf("description bar height = %d, want 12 (.skeletonBar + .skeletonBar): %v", got, bars)
	}
	if got := bars[1][0] - bars[0][1] - 1; got != 8 {
		t.Fatalf("bar gap = %d, want the 8px .skeletonCard gap: %v", got, bars)
	}
	if got := bars[0][0] - card.Min.Y; got < 15 || got > 17 {
		t.Fatalf("title bar top = %d from the card top, want the 15px padding: %v", got, bars)
	}
	inner := float32(card.Dx() - 28)
	// The percent widths land on fractional pixels; the bound allows one
	// anti-aliased edge pixel on either side of each bar.
	first, last := skeletonBarWidth(img, (bars[0][0]+bars[0][1])/2, card.Min.X, card.Max.X)
	if got, want := float32(last-first+1), 0.4*inner; got < want-2.5 || got > want+2.5 {
		t.Fatalf("title bar width = %v, want 40%% of the %vpx content box: %v", got, inner, bars)
	}
	first, last = skeletonBarWidth(img, (bars[1][0]+bars[1][1])/2, card.Min.X, card.Max.X)
	if got, want := float32(last-first+1), 0.8*inner; got < want-2.5 || got > want+2.5 {
		t.Fatalf("description bar width = %v, want 80%% of the %vpx content box: %v", got, inner, bars)
	}
	// The corner arc keeps the hairline off the top row's ends. A radius r leaves
	// its first painted pixel at r-sqrt(2r-1) of the top row — 14 for
	// `--dsw-radius-xl` 20 and 8 for the 12px block radius — so the inset names
	// the radius the CSS asks for.
	firstInk, lastInk := -1, -1
	for x := card.Min.X; x < card.Max.X; x++ {
		if skeletonInk(img.RGBAAt(x, card.Min.Y), bg) {
			if firstInk < 0 {
				firstInk = x
			}
			lastInk = x
		}
	}
	if firstInk < 0 {
		t.Fatalf("no hairline on the card's top row: %v", bars)
	}
	if got := firstInk - card.Min.X; got < 13 || got > 15 {
		t.Fatalf("top-left corner inset = %d, want the 20px radius's 14: %v", got, columns)
	}
	if got := card.Max.X - 1 - lastInk; got < 13 || got > 15 {
		t.Fatalf("top-right corner inset = %d, want the 20px radius's 14: %v", got, columns)
	}
}

// ui-settings-plugins renders the 内置插件 settings page as a heading, its intro
// and the contributed tab panel (PluginsSettingsSection.tsx:47-51), so the page
// carries no toolbar of its own: Refresh and Add plugin sit on the plugin
// manager page's own head (PluginManagerPage.tsx:1700-1731) and 来源信息 on a
// bundle's page (:356-370 SourceSection). The 0.2.2 baseline
// (official-reference/web-baseline/15-settings-builtin-0.2.2.png) shows the
// inventory page in both its loading and its loaded state without either.
func TestSettingsBuiltinPluginsPageHasNoToolbar(t *testing.T) {
	for _, test := range []struct {
		name    string
		loading bool
	}{
		{"loaded", false},
		{"loading", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := settingsPagesFixture(t)
			// Official ui-settings-plugins registers the settings section as "plugins"; its
			// MyGo body renders the built-in inventory under that registered route.
			a.settings.active = "plugins"
			a.plugins.Loading, a.plugins.Status = test.loading, "ready"
			view := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				ui.Column(c).Fill().Background(workbenchTheme.Background).Children(func() { a.settingsDialogView(c) })
			}, 1100, 860)
			view.SetLocale("zh-CN")
			for _, label := range []string{"刷新", "添加插件", "来源信息"} {
				if _, shown := view.Find(label); shown {
					t.Fatalf("the 内置插件 settings page offers %q, which the official page does not: %v", label, view.Texts())
				}
			}
			// The tab panel itself stays: the catalog once the Host answered, the
			// skeleton grid while it has not.
			if shown := view.HasText("搜索插件"); shown == test.loading {
				t.Fatalf("loading=%t page shows the catalog=%t: %v", test.loading, shown, view.Texts())
			}
			pluginHomeEvidence(t, "settings-builtin-plugins-"+test.name, view)
		})
	}
}
