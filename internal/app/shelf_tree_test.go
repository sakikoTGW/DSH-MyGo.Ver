package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"dsh-mygo/internal/features/shelf"
	"dsh-mygo/internal/features/sidebar/sidebarfiles"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestShelfTreePath(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "资料", "项目 图.png")
	for _, path := range []string{"资料/项目 图.png", file, filepath.ToSlash(file)} {
		if got := shelfTreePath(root, path); got != file {
			t.Errorf("path %q became %q, want %q", path, got, file)
		}
	}
	for _, path := range []string{
		"", "../other", "dir/../file", root + "/../file", root + "-other/doc",
		"https://example.org/file", "file:///tmp/file", "dsh:attachment", "note:stream",
		`\\server\share\file`, "//server/share/file", `\\?\C:\file`, `\\.\pipe\test`, `C:file`,
	} {
		if got := shelfTreePath(root, path); got != "" {
			t.Errorf("unsafe path %q became %q", path, got)
		}
	}
	for _, base := range []string{"", "relative", "https://example.org", `\\server\share`, "//server/share"} {
		if got := shelfTreePath(base, "file"); got != "" {
			t.Errorf("unsafe workspace %q yielded %q", base, got)
		}
	}
}

func TestShelfTreeRejectsRemoteSearchKeysBeforeBuildingRows(t *testing.T) {
	client := &fakeWorkspaceFilesSearchClient{result: dsh.WorkspaceFilesSearchResult{
		Matches: []dsh.WorkspaceFilesSearchMatch{
			{Path: "//host/share/report.txt", Kind: "file"},
			{Path: `\\host\share\report.txt`, Kind: "file"},
			{Path: "https://host/report.txt", Kind: "file"},
			{Path: "../report.txt", Kind: "file"},
			{Path: "host/share/report.txt", Kind: "file"},
		},
	}}
	search := workspaceFilesSearchWithClient(client, nil)
	answer, failure := search("session", sidebarfiles.WorkspaceSearchRequest{Query: "report"}, nil)
	if failure != nil || len(answer.Matches) != 1 || answer.Matches[0].Path != "host/share/report.txt" {
		t.Fatalf("wrong local search keys: %+v, failure=%v", answer, failure)
	}
}

func TestShelfTreeActions(t *testing.T) {
	for _, layout := range []string{"navigator", "compact"} {
		t.Run(layout, func(t *testing.T) {
			a := rightbarFixture(t)
			a.stateDir = t.TempDir()
			t.Cleanup(func() {
				for _, pane := range a.sidebarFiles {
					if pane.controller != nil {
						pane.controller.Close()
					}
				}
				if a.shelf != nil {
					a.shelf.dispose()
				}
			})
			dir := filepath.Join(a.project.Path, "资料")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			const file = "项目 图.png"
			if err := os.WriteFile(filepath.Join(dir, file), composerClipboardTestPNG(t), 0600); err != nil {
				t.Fatal(err)
			}
			pane := a.nativeWorkspace.sessions[a.sessionID]
			var received shelf.Collection
			v := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(workbenchTheme)
				ui.Column(c).Fill().Children(func() {
					target := ui.ButtonBase(c).Height(48).FillWidth().Shrink(0).Label("接收")
					if d, ok := ui.Drop[shelfDrag](target); ok {
						received = append(received, d.items...)
					}
					if layout == "navigator" {
						a.rightbarPane(c)
					} else if pane.file == "" {
						a.nativeWorkspacePathRow(c, pane)
						a.nativeWorkspaceTree(c, pane)
					} else {
						a.nativeWorkspacePreview(c, pane)
					}
				})
			}, 1400, 700)
			v.SetLocale("zh-CN")
			v.Frame()
			drag := func(name, path string, kind shelf.Kind) {
				t.Helper()
				received = nil
				shelfTestDrag(t, v, name, "接收")
				if len(received) != 1 || received[0].Path != path || received[0].Kind != kind ||
					received[0].Origin.Project != a.project.Path || received[0].Origin.Session != a.sessionID {
					t.Fatalf("drag %s: %+v", name, received)
				}
			}
			drag("资料", dir, shelf.Folder)
			if v.HasText(file) {
				t.Fatal("drag expanded the folder")
			}
			shelfClick(t, v, "资料")
			drag(file, filepath.Join(dir, file), shelf.Image)
			if pane.file != "" || a.rightbarPanel().active().kind != "files" {
				t.Fatal("drag opened the file")
			}
			if err := v.RightClick(file); err != nil {
				t.Fatal(err)
			}
			if menu := v.Menu(); !slices.Contains(menu, "复制文件路径") || !slices.Contains(menu, "加入暂存板") {
				t.Fatal(menu)
			}
			if err := v.ChooseMenuItem("加入暂存板"); err != nil {
				t.Fatal(err)
			}
			if item := collectedShelfSource(t, a, shelf.Image); item.Path != filepath.Join(dir, file) || item.Asset != "" {
				t.Fatalf("menu lost original path: %+v", item)
			}
			if layout == "compact" {
				shelfClick(t, v, "notes.md")
				if pane.file != "notes.md" || pane.text == "" {
					t.Fatal("ordinary click did not open file")
				}
				drag("notes.md", filepath.Join(a.project.Path, "notes.md"), shelf.File)
				if pane.file != "notes.md" {
					t.Fatal("drag closed preview")
				}
			}
		})
	}
}
