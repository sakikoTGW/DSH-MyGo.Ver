package app

import (
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func workspaceEmptyShot61(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	root := os.Getenv("DSH_MYGO_WORKSPACE61_EVIDENCE")
	if root == "" {
		return
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(root, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWorkspaceEmptySessionStatesNativeParity61(t *testing.T) {
	for _, mode := range []struct{ id, label string }{{"workspace", "按工作区"}, {"workspace-tree", "按工作区树"}, {"flat", "单列表"}} {
		t.Run(mode.id+"-archived", func(t *testing.T) {
			f := newWorkspaceViewFixture56(t)
			f.a.archivedSessions = map[string]bool{}
			f.choose(t, mode.label)
			f.choose(t, "仅显示已归档")
			requireNativeWorkspaceText(t, f.view, "暂无已归档会话", true)
			requireNativeWorkspaceText(t, f.view, "暂无会话", false)
			if _, ok := f.view.AccessByRole(ui.RoleButton, "查看其他会话"); !ok {
				t.Fatal("archived-only empty view must offer the official recovery action")
			}
			requireWorkspaceViewRows56(t, f.view)
			if mode.id == "workspace" {
				workspaceEmptyShot61(t, f.view, "02-archived-empty")
			}
		})
		t.Run(mode.id+"-no-workspaces", func(t *testing.T) {
			f := newWorkspaceViewFixture56(t)
			f.choose(t, mode.label)
			f.a.project, f.a.projects = workspace.Project{}, nil
			f.a.sessions, f.a.workspaceSessions = nil, nil
			f.view.Frame()
			requireNativeWorkspaceText(t, f.view, "暂无会话", true)
			requireNativeWorkspaceText(t, f.view, "暂无工作区", false)
			if _, ok := f.view.AccessByRole(ui.RoleButton, "查看其他会话"); ok {
				t.Fatal("ordinary empty view must not offer the archived-filter action")
			}
		})
	}
	t.Run("flat-no-sessions", func(t *testing.T) {
		f := newWorkspaceViewFixture56(t)
		for path := range f.a.workspaceSessions {
			f.a.workspaceSessions[path] = []dsh.Session{}
		}
		f.a.sessions = nil
		f.choose(t, "单列表")
		requireNativeWorkspaceText(t, f.view, "暂无会话", true)
		requireWorkspaceViewRows56(t, f.view)
		workspaceEmptyShot61(t, f.view, "01-flat-empty")
	})
	for _, label := range []string{"按工作区", "按工作区树"} {
		t.Run(label+"-collapsed-is-not-empty", func(t *testing.T) {
			f := newWorkspaceViewFixture56(t)
			f.choose(t, label)
			f.a.workspaceCollapsed = map[string]bool{}
			for _, project := range f.a.projects {
				f.a.workspaceCollapsed[project.Path] = true
			}
			f.view.Frame()
			requireNativeWorkspaceText(t, f.view, "暂无会话", false)
			requireNativeWorkspaceText(t, f.view, "暂无已归档会话", false)
			if len(workspaceViewRows56(f.view)) == 0 {
				t.Fatal("collapsed workspace groups must remain visible")
			}
		})
	}
}

func TestWorkspaceArchivedEmptyRecoveryNativeParity61(t *testing.T) {
	for _, mode := range []string{"按工作区", "按工作区树", "单列表"} {
		for _, trigger := range []string{"mouse", "enter", "space"} {
			t.Run(mode+"-"+trigger, func(t *testing.T) {
				f := newWorkspaceViewFixture56(t)
				f.a.archivedSessions = map[string]bool{}
				f.a.sessionID = "view-a"
				f.choose(t, mode)
				f.choose(t, "仅显示已归档")
				if _, ok := f.view.AccessByRole(ui.RoleButton, "查看其他会话"); !ok {
					t.Fatal("missing recovery button")
				}
				project, client := f.a.project, f.a.client
				if trigger == "mouse" {
					clickNativeWorkspace(t, f.view, "查看其他会话")
				} else {
					for step := 0; step < 64 && !f.view.Focused("查看其他会话"); step++ {
						f.view.Key(0, ui.KeyTab)
						f.view.Frame()
					}
					if !f.view.Focused("查看其他会话") {
						t.Fatal("recovery button is not reachable by Tab")
					}
					key := ui.KeyEnter
					if trigger == "space" {
						key = ui.KeySpace
					}
					f.view.Key(0, key)
				}
				f.view.Frame()
				if got := f.a.workspaceViewArchivedFilter(); got != "default" {
					t.Fatalf("recovery filter = %q, want default", got)
				}
				if !reflect.DeepEqual(f.a.project, project) || f.a.client != client || f.a.sessionID != "view-a" || f.a.opening || f.a.connecting {
					t.Fatal("filter recovery must preserve the current project, connection, and session")
				}
				requireNativeWorkspaceText(t, f.view, "父会话甲", true)
				requireNativeWorkspaceText(t, f.view, "暂无已归档会话", false)
				if _, ok := f.view.AccessByRole(ui.RoleButton, "查看其他会话"); ok {
					t.Fatal("recovery button remained after restoring ordinary rows")
				}
				restored := &desktop{stateDir: f.a.stateDir}
				restored.loadSessionState()
				if restored.workspaceViewArchivedFilter() != "default" {
					t.Fatal("default filter was not saved")
				}
				if mode == "按工作区" && trigger == "mouse" {
					workspaceEmptyShot61(t, f.view, "03-restored-sessions")
				}
			})
		}
	}
}

func TestWorkspaceEmptySessionsLocaleNativeParity61(t *testing.T) {
	f := newWorkspaceViewFixture56(t)
	f.a.archivedSessions = map[string]bool{}
	f.choose(t, "单列表")
	f.choose(t, "仅显示已归档")
	f.view.SetLocale("en-US")
	f.view.Frame()
	requireNativeWorkspaceText(t, f.view, "No archived sessions yet", true)
	if _, ok := f.view.AccessByRole(ui.RoleButton, "View other sessions"); !ok {
		t.Fatal("empty recovery action must use the workspace locale")
	}
}
