package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPocketBarTooltipsStayOffSingleRow(t *testing.T) {
	for _, dock := range []bool{false, true} {
		s := &shelfController{app: &desktop{}}
		s.compact = dock
		s.app.settings.locale = "zh-CN"
		s.pocket.layout, s.pocket.page = defaultPocketLayout(), "home"
		s.pocket.layout.Detached = true
		v := ui.NewTester(s.pocketBar, s.pocketWidth(), shelfBarHeight)
		labels := []string{"移动 Pocket", "关闭 Pocket"}
		if dock {
			labels = append(labels, "常用 · 暂存板", "常用 · 提示词", "常用 · 音乐", "所有应用")
		} else {
			labels = append(labels, "暂存板", "收藏夹", "提示词", "音乐", "常用栏")
		}
		before := v.Texts()
		for _, label := range labels {
			control, ok := v.Access(label)
			if !ok || control.Bounds.W <= 0 || control.Bounds.H <= 0 {
				t.Fatalf("missing bar control %q in dock=%t", label, dock)
			}
			if label == "移动 Pocket" && !strings.Contains(control.Description, "右键选项") {
				t.Fatalf("lost accessible drag help: %q", control.Description)
			}
			r := control.Bounds
			v.Move(r.X+r.W/2, r.Y+r.H/2)
			v.Advance(time.Second)
			v.Frame()
			if _, shown := v.AccessByRole(ui.RoleTooltip, ""); shown || !slices.Equal(before, v.Texts()) {
				t.Fatalf("hovering %q added text over the bar: %v", label, v.Texts())
			}
		}
	}
}

func TestPocketBarTooltipsRemainInDrawer(t *testing.T) {
	s := &shelfController{app: &desktop{}}
	s.app.settings.locale = "zh-CN"
	s.pocket.layout = defaultPocketLayout()
	v := ui.NewTester(s.pocketBar, shelfWidth, shelfMinHeight)
	v.Move(shelfTestCenter(t, v, "移动 Pocket"))
	v.Advance(time.Second)
	v.Frame()
	if !v.HasText("右键选项") {
		t.Fatalf("expanded Pocket lost its drag help: %v", v.Texts())
	}
}
