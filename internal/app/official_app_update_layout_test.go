package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAppUpdateLongNoticeKeepsDecisionsVisible(t *testing.T) {
	for _, size := range [][2]int{{360, 420}, {520, 600}, {1280, 820}} {
		w, h := size[0], size[1]
		name := fmt.Sprintf("update-%d", w)
		t.Run(name, func(t *testing.T) {
			a := &desktop{}
			a.appUpdate = appUpdateState{show: true, mandatory: true, version: "1.2.3", ready: true,
				notes: strings.Repeat("修复多工作区之间切换时的文件预览问题。\n", 12) + "修复自动更新异常。"}
			a.updateContract.policy = desktopMandatoryPolicyState{Blocking: true, Page: "https://example.invalid/notes",
				Title: "需要更新到最新版本", Detail: strings.Repeat("本次更新调整了运行环境。请先保存正在编辑的内容，安装完成后应用会自动重启。", 18)}
			a.updateContract.confirmation = &desktopUpdateConfirmation{Active: true, Revision: 1, Version: a.appUpdate.version}
			v := ui.NewTester(func(c *ui.Context) {
				if w == 520 {
					c.SetTheme(ui.LightTheme())
				} else {
					c.SetTheme(workbenchTheme)
				}
				c.Root().Background(c.Theme().Background)
				a.appUpdateDialog(c)
			}, w, h)
			v.SetLocale("zh-CN")
			v.Frame()
			v.Frame()
			readingShot(t, v, name)
			title, ok := v.Find("请更新后继续使用")
			if !ok || title.Y < 12 || title.H < 18 {
				t.Errorf("missing update title: %+v", title)
			}
			for _, label := range []string{"刷新", "打开说明", "复制链接", "安装并重启", "稍后"} {
				b, ok := v.AccessByRole(ui.RoleButton, label)
				r := b.Bounds
				if !ok || b.Offscreen || r.W < 32 || r.H < 24 || r.X < 12 || r.X+r.W > float32(w)-12 || r.Y+r.H > float32(h)-12 {
					t.Errorf("update action %q clipped: %+v", label, r)
				}
			}
			v.Scroll(float32(w)/2, float32(h)/2, 0, 10000)
			v.Frame()
			readingShot(t, v, name+"-end")
			after, _ := v.Find("请更新后继续使用")
			notes, ok := v.Find(a.appUpdate.notes)
			if after != title || !ok || notes.H <= 18*6 || notes.Y+notes.H > float32(h)-32 {
				t.Errorf("release notes not fully scrollable: %+v title %+v", notes, after)
			}
			a.appUpdate.error = "暂时无法检查正在运行的任务，请稍后再试。"
			v.Frame()
			v.Frame()
			if failure, ok := v.Find(a.appUpdate.error); !ok || failure.H < 20 || failure.Y < title.Y || failure.Y+failure.H > float32(h)-32 {
				t.Errorf("new error hidden behind release notes: %+v", failure)
			}
			readingShot(t, v, name+"-error")
		})
	}
}
