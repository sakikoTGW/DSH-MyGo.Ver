package app

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTerminalGuideScrollAndChooseWithoutLaunch(t *testing.T) {
	for _, size := range [][2]int{{320, 260}, {640, 520}} {
		w, h := size[0], size[1]
		name := fmt.Sprintf("shells-%d", w)
		t.Run(name, func(t *testing.T) {
			tab := &rightbarTabRecord{}
			state := &tab.terminal
			for i := 1; i <= 20; i++ {
				state.shells = append(state.shells, terminalShell{Name: fmt.Sprintf("开发环境 %02d", i), Path: fmt.Sprintf("virtual-shell-%d", i)})
			}
			state.shellMenu = true
			state.shellPath = state.shells[0].Path
			a := &desktop{}
			v := ui.NewTester(func(c *ui.Context) {
				if w == 320 {
					c.SetTheme(ui.LightTheme())
				} else {
					c.SetTheme(workbenchTheme)
				}
				c.Root().Background(c.Theme().Background)
				ui.Column(c).Fill().Children(func() { terminalPanelGuide(a, c, tab) })
			}, w, h)
			v.SetLocale("zh-CN")
			v.Frame()
			v.Frame()
			readingShot(t, v, name)
			current, ok := v.AccessByRole(ui.RoleButton, "新建终端")
			if !ok || current.Offscreen {
				t.Fatal("missing launcher")
			}
			v.Scroll(60, float32(h)-60, 0, 10000)
			v.Frame()
			readingShot(t, v, name+"-end")
			last := state.shells[19]
			r, ok := v.Find(last.Name)
			if !ok || r.H < 28 || r.Y+r.H > float32(h) {
				t.Fatalf("cannot reach final shell: %+v", r)
			}
			if after, ok := v.AccessByRole(ui.RoleButton, "新建终端"); !ok || after.Bounds != current.Bounds {
				t.Fatal("launcher moved while scrolling the shell list")
			}
			v.ClickAt(r.X+r.W/2, r.Y+r.H/2)
			v.Frame()
			if state.shellPath != last.Path || state.shellMenu || state.notice != "" || state.starting || state.id != "" {
				t.Fatal("choosing a shell should only change the selection")
			}
		})
	}
}
