package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestPocketWindowAndNavigation(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.launchPocket()
	if opt := s.windowOptions(mygo.Rectangle{Width: pocketBarWidth, Height: shelfBarHeight}); !opt.Frameless || !opt.Transparent || !opt.DisableResize || opt.Title != "MyGo Pocket" {
		t.Fatal(opt.Title)
	}
	v := ui.NewTester(s.view, pocketBarWidth, shelfBarHeight)
	for k, ic := range pocketIcons() {
		if ic == nil {
			t.Fatalf("missing %s", k)
		}
	}
	shelfTestImage(t, v, "pocket-dark")
	if r, ok := v.Find("关闭 Pocket"); !ok || r.X+r.W > pocketBarWidth-7 {
		t.Fatalf("clipped close button: %+v", r)
	}
	for _, key := range s.pocket.layout.Apps {
		x, y := shelfTestCenter(t, v, s.pocketName(key))
		if x < 24 || x > pocketBarWidth-24 || y > shelfBarHeight {
			t.Fatalf("%v: %v %v", key, x, y)
		}
	}
	s.app.settings.theme = "light"
	v.Frame()
	shelfTestImage(t, v, "pocket-light")
	shelfClick(t, v, "常用栏")
	v.SetSize(s.pocketWidth(), s.pocketHeight())
	v.Frame()
	if !s.compact || !s.pocket.layout.Folded || v.HasText("收藏夹") {
		t.Fatal(v.Texts())
	}
	shelfTestImage(t, v, "pocket-dock")
	shelfClick(t, v, "所有应用")
	v.SetSize(s.pocketWidth(), s.pocketHeight())
	v.Frame()
	shelfTestImage(t, v, "pocket-narrow")
	shelfClick(t, v, "音乐")
	v.SetSize(shelfMinWidth, s.pocketHeight())
	v.Frame()
	shelfTestImage(t, v, "pocket-music")
	if !v.HasText("选择或拖入音乐") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "收起音乐")
	if s.pocket.page != "home" {
		t.Fatal("second click didn't collapse")
	}
	v.SetSize(pocketBarWidth, s.pocketHeight())
	v.Frame()
	shelfClick(t, v, "提示词")
	v.SetSize(shelfWidth, s.pocketHeight())
	v.Frame()
	shelfClick(t, v, "新建")
	if s.entry == nil || s.entry.Kind != shelf.Prompt {
		t.Fatal(v.Texts())
	}
	s.entry.Text = "未写完的提示词"
	shelfClick(t, v, "返回 Pocket")
	shelfClick(t, v, "暂存板")
	if s.entry != nil {
		t.Fatal("editor leaked across apps")
	}
	shelfClick(t, v, "返回 Pocket")
	shelfClick(t, v, "提示词")
	if s.entry == nil || s.entry.Text != "未写完的提示词" {
		t.Fatal("unfinished edit lost")
	}
}

func TestPocketCaptionReopensOnlyBarAndKeepsEdit(t *testing.T) {
	for _, shortcut := range []string{"提示词", "常用 · 提示词"} {
		t.Run(shortcut, func(t *testing.T) {
			s := shelfDesktopFixture(t)
			caption := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				s.app.titleStripFrame(c, c.Theme().Background, true)
			}, 920, 80)
			shelfClick(t, caption, "Pocket")
			v := ui.NewTester(s.view, pocketBarWidth, shelfBarHeight)
			if shortcut != "提示词" {
				shelfClick(t, v, "常用栏")
			}
			shelfClick(t, v, shortcut)
			v.SetSize(shelfWidth, s.pocketHeight())
			v.Frame()
			shelfClick(t, v, "新建")
			if s.entry == nil {
				t.Fatal("prompt editor did not open")
			}
			s.entry.Text = "未写完的提示词"
			s.releaseViews() // Closing the tool window keeps the unsaved edit.

			shelfClick(t, caption, "Pocket")
			if s.pocket.page != "home" || s.pocketHeight() != shelfBarHeight || s.entry != nil {
				t.Fatalf("caption reopened editor: page=%q height=%d", s.pocket.page, s.pocketHeight())
			}
			v.SetSize(pocketBarWidth, shelfBarHeight)
			v.Frame()
			shelfClick(t, v, shortcut)
			if s.entry == nil || s.entry.Text != "未写完的提示词" || s.pocketHeight() <= shelfBarHeight {
				t.Fatal("explicit app click did not restore the unfinished edit")
			}
		})
	}
}

func TestPocketDropsAndDock(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.launchPocket()
	v := ui.NewTester(s.view, pocketBarWidth, shelfBarHeight)
	path := filepath.Join(s.app.project.Path, "日程.txt")
	if err := os.WriteFile(path, []byte("local"), 0600); err != nil {
		t.Fatal(err)
	}
	x, y := shelfTestCenter(t, v, "收藏夹")
	if !v.DropFiles(x, y, path) || len(s.book.Items) != 1 || !s.book.Items[0].Pinned {
		t.Fatal(s.book.Items, s.status)
	}
	v.Advance(5 * time.Second)
	shelfTestDrag(t, v, "收藏夹", "常用栏")
	if !slices.Equal(s.pocket.layout.Dock, []string{"shelf", "prompts", "music", "favorites"}) {
		t.Fatal("drag to dock", s.pocket.layout)
	}
	shelfTestDrag(t, v, "音乐", "暂存板")
	if s.pocket.layout.Apps[0] != "music" {
		t.Fatal("reorder", s.pocket.layout)
	}
	s.pocket.layout = s.pocket.layout.removeDock("shelf")
	s.reorderPocket("item:"+s.book.Items[0].ID, "", true)
	if l, err := s.files.loadPocketLayout(); err != nil || !slices.Equal(l.Dock, s.pocket.layout.Dock) || !slices.Equal(l.Apps, s.pocket.layout.Apps) {
		t.Fatal(l, err)
	}
	v.Frame()
	shelfClick(t, v, "常用栏")
	shelfClick(t, v, "常用 · 日程.txt")
	if s.previewID != s.book.Items[0].ID || s.compact || s.pocket.page != "" {
		t.Fatal(v.Texts())
	}
	s.openPocket("home")
	s.dropPocketApp("prompts", shelfDrag{items: shelf.Collection{shelf.Plain("逐句翻译")}})
	if s.entry == nil || s.entry.Text != "逐句翻译" || s.app.draft != "" {
		t.Fatal(s.entry, s.app.draft)
	}
}

func TestPocketGlassAndAccessibleFallback(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.launchPocket()
	v := ui.NewTester(s.view, pocketBarWidth, shelfBarHeight)
	check := func(opaque bool) {
		t.Helper()
		frame := v.Image()
		_, _, _, corner := frame.At(0, shelfBarHeight-1).RGBA()
		_, _, _, body := frame.At(32, 29).RGBA()
		if corner != 0 || body == 0 || (body == 65535) != opaque {
			t.Fatalf("unexpected glass alpha corner=%d pane=%d opaque=%t", corner, body, opaque)
		}
	}
	check(false)
	v.SetPreferences(ui.Preferences{ReduceTransparency: true, TextScale: 1})
	v.Frame()
	check(true)
	v.SetPreferences(ui.Preferences{HighContrast: true, TextScale: 1})
	v.Frame()
	check(true)
}

func TestPocketUsesDesktopPaletteWithoutClippingBar(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.app.hostDisplay = defaultHostDisplayPreferences()
	s.app.hostDisplayLoaded = true
	s.app.hostDisplay.Palette, s.app.hostDisplay.Zoom = "forest", 1.5
	s.launchPocket()
	var theme ui.Theme
	v := ui.NewTester(func(c *ui.Context) {
		s.view(c)
		theme = *c.Theme()
	}, pocketBarWidth, shelfBarHeight)
	for _, mode := range []string{"dark", "light"} {
		s.app.settings.theme = mode
		v.Frame()
		colors, err := hostDisplayColors(s.app.hostDisplay.Palette, mode == "dark")
		if err != nil || theme.Text != ui.Hex(colors.Text) || theme.Accent != ui.Hex(colors.Accent) || theme.Surface != ui.Hex(colors.Surface) {
			t.Fatalf("Pocket did not follow %s palette: %v", mode, err)
		}
		if r, ok := v.Find("关闭 Pocket"); !ok || r.X+r.W > pocketBarWidth || r.Y+r.H > shelfBarHeight {
			t.Fatalf("clipped bar in %s: %+v", mode, r)
		}
	}
}

func TestPocketDockContentSurvivesRestart(t *testing.T) {
	s := shelfDesktopFixture(t)
	s.launchPocket()
	v := ui.NewTester(s.view, pocketBarWidth, shelfBarHeight)
	shelfClick(t, v, "常用栏")
	path := filepath.Join(s.app.project.Path, "独立.txt")
	if err := os.WriteFile(path, []byte("a"), 0600); err != nil {
		t.Fatal(err)
	}
	if !v.DropFiles(118, 26, path) || len(s.book.Items) != 1 {
		t.Fatal(s.status, s.book.Items)
	}
	key := "item:" + s.book.Items[0].ID
	if !slices.Contains(s.pocket.layout.Dock, key) {
		t.Fatal(s.pocket.layout)
	}
	s.report("已保存", false)
	v.Frame()
	if _, ok := v.Find("常用 · 独立.txt"); !ok {
		t.Fatal("status hid a shortcut")
	}
	reopened := shelfStoreFixture(t, s.app.stateDir)
	reopened.initPocket()
	if !slices.Contains(reopened.pocketLayoutVisible().Dock, key) {
		t.Fatal(reopened.pocket.layout)
	}
	reopened.setPocketLayout(reopened.pocket.layout.removeDock(key))
	if len(reopened.book.Items) != 1 {
		t.Fatal("removing a shortcut removed its source")
	}
}

func TestPocketPlacementStaysAnchored(t *testing.T) {
	area := mygo.Rectangle{X: -1920, Y: -80, Width: 1920, Height: 1040}
	start := mygo.Rectangle{X: -680, Y: 650, Width: pocketBarWidth, Height: shelfBarHeight}
	for _, h := range []int{shelfHeight, pocketMusicHeight, shelfBarHeight} {
		next, top, right := pocketPlacement(start, area, shelfWidth, h)
		if top || !right || next.Y+next.Height != start.Y+start.Height || next.X+next.Width != start.X+start.Width || next.Height != h {
			t.Fatal(next)
		}
	}
	start.Y = -77
	if r, top, _ := pocketPlacement(start, area, shelfWidth, 590); !top || r.Y != start.Y {
		t.Fatal(r)
	}
}

func TestPocketBarPlacementAndMemory(t *testing.T) {
	area := mygo.Rectangle{Width: 1266, Height: 812}
	start := pocketStart(area, area)
	if start.X+start.Width > pocketBarWidth+8 || start.Y+start.Height > area.Height-60 {
		t.Fatal("covers main conversation or account", start)
	}
	if got := clampPocket(mygo.Rectangle{X: 2000, Y: -720, Width: 268, Height: 54}, area); got.X+got.Width != area.Width || got.Y != 0 {
		t.Fatal("disconnected monitor", got)
	}
	s := shelfDesktopFixture(t)
	s.initPocket()
	s.pocket.anchor = start
	s.pocket.saveAfter = time.Now()
	s.flushPocketPosition()
	l, err := s.files.loadPocketLayout()
	if err != nil || l.Position == nil || *l.Position != (pocketBarPosition{start.X, start.Y}) {
		t.Fatal(l, err)
	}
}
