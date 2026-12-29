//go:build !dsh_reference

package app

import (
	"fmt"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Use the same catalogue for a cold open, edits, unchanged results and a
// complete CPU-rendered search panel. No network, disk search or real input.
func searchBenchmarkDesktop() *desktop {
	a := &desktop{workspaceSessions: map[string][]dsh.Session{}}
	for p := range 6 {
		path := fmt.Sprintf("project-%d", p)
		a.projects = append(a.projects, workspace.Project{Path: path, Name: fmt.Sprintf("项目 %d", p)})
		for i := range 500 {
			title := fmt.Sprintf("第 %d 期 Café 界面改进和验收", i)
			if i%10 == 0 {
				title = fmt.Sprintf("搜索功能测试 Search %d", i)
			}
			a.workspaceSessions[path] = append(a.workspaceSessions[path], dsh.Session{
				ID: fmt.Sprintf("session-%d-%d", p, i), Title: title, UpdatedAt: int64((i*311 + p*7) % 3000),
			})
		}
	}
	a.project = a.projects[0]
	a.sessions = a.workspaceSessions[a.project.Path]
	a.openGlobalSearch()
	return a
}

func BenchmarkGlobalSearch(b *testing.B) {
	for _, test := range []string{"Open", "Typing", "Unchanged", "PanelFrame"} {
		b.Run(test, func(b *testing.B) {
			a := searchBenchmarkDesktop()
			b.ReportAllocs()
			if test == "PanelFrame" {
				v := ui.NewTester(a.globalSearchView, 1000, 720)
				v.SetLocale("zh-CN")
				v.Frame()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					v.Frame()
				}
				return
			}
			once := false
			ui.NewTester(func(c *ui.Context) {
				if once {
					return
				}
				once = true
				s := &a.globalSearch
				s.tab = searchChats
				s.query = "搜索"
				a.searchEntries(c)
				queries := []string{"搜", "搜索", "搜索功", "搜索功能", "搜索功能 测试"}
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if test == "Open" {
						a.openGlobalSearch()
					}
					if test == "Typing" {
						s.query = queries[i%len(queries)]
					}
					items, _, _ := a.searchEntries(c)
					if (test != "Open" && items.len() != 300) || items.len() == 0 {
						b.Fatal(items.len())
					}
				}
				b.StopTimer()
			}, 800, 600).Frame()
		})
	}
}
