package app

import (
	"errors"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"dsh-mygo/internal/features/sidebar/sidebarfiles"
)

// These expectations come from the real rg runs in parity52/files/parent-ignore-oracle.json.
// The oracle is an installed rg 14.1.1, not a verified pinned-alpha2 executable.
func TestFilesParentIgnoreFallbackSourcesAndPrecedence(t *testing.T) {
	cases := []struct {
		name      string
		workspace string
		files     map[string]string
		noIgnore  bool
		want      []string
	}{
		{
			name:      "parent gitignore and anchored rules",
			workspace: "workspace",
			files: map[string]string{
				".git/config":                 "",
				".gitignore":                  "parent.txt\n/workspace/anchored.txt\n",
				"workspace/parent.txt":        "parent rule",
				"workspace/anchored.txt":      "anchored parent rule",
				"workspace/nested/parent.txt": "nested parent rule",
				"workspace/keep.txt":          "visible",
				"outside.txt":                 "must never leave workspace",
			},
			want: []string{"keep.txt"},
		},
		{
			name:      "repository info exclude above workspace",
			workspace: "workspace",
			files: map[string]string{
				".git/info/exclude":      "excluded.txt\n",
				"workspace/excluded.txt": "repository exclude",
				"workspace/keep.txt":     "visible",
			},
			want: []string{"keep.txt"},
		},
		{
			name:      "workspace rules override and negate parent and exclude",
			workspace: "workspace",
			files: map[string]string{
				".git/info/exclude":      "excluded.txt\n",
				".gitignore":             "*.txt\n!keep.txt\n",
				"workspace/.gitignore":   "!revived.txt\n!excluded.txt\nlocal.txt\n",
				"workspace/keep.txt":     "visible",
				"workspace/revived.txt":  "workspace negation",
				"workspace/excluded.txt": "workspace negates repository exclude",
				"workspace/local.txt":    "workspace rule",
				"workspace/blocked.txt":  "parent rule",
			},
			want: []string{"excluded.txt", "keep.txt", "revived.txt"},
		},
		{
			name:      "multiple ancestor ignore files",
			workspace: "middle/workspace",
			files: map[string]string{
				".git/config":                 "",
				".gitignore":                  "parent.txt\n",
				"middle/.gitignore":           "middle.txt\n",
				"middle/workspace/parent.txt": "repository rule",
				"middle/workspace/middle.txt": "intermediate rule",
				"middle/workspace/keep.txt":   "visible",
			},
			want: []string{"keep.txt"},
		},
		{
			name:      "ignore disabled includes parent ignored files",
			workspace: "workspace",
			files: map[string]string{
				".git/config":                 "",
				".gitignore":                  "parent.txt\n/workspace/anchored.txt\n",
				"workspace/parent.txt":        "parent rule",
				"workspace/anchored.txt":      "anchored parent rule",
				"workspace/nested/parent.txt": "nested parent rule",
				"workspace/keep.txt":          "visible",
			},
			noIgnore: true,
			want:     []string{"anchored.txt", "keep.txt", "nested/parent.txt", "parent.txt"},
		},
		{
			name:      "no repository leaves ancestor and workspace rules inactive",
			workspace: "workspace",
			files: map[string]string{
				".gitignore":           "parent.txt\n",
				"workspace/.gitignore": "local.txt\n",
				"workspace/parent.txt": "no repository",
				"workspace/local.txt":  "no repository",
				"workspace/keep.txt":   "visible",
			},
			want: []string{"keep.txt", "local.txt", "parent.txt"},
		},
	}
	for _, fixture := range cases {
		t.Run(fixture.name, func(t *testing.T) {
			root := filesRepositoryTempDir(t)
			writeFiles(t, root, fixture.files)
			workspace := filepath.Join(root, filepath.FromSlash(fixture.workspace))
			request := sidebarfiles.WorkspaceSearchRequest{
				Query: ".txt", IncludeHidden: true, RespectGitignore: !fixture.noIgnore,
			}
			for _, route := range []string{"nil Host", "Host failure"} {
				t.Run(route, func(t *testing.T) {
					search := (&desktop{}).workspaceFilesSearch(workspace)
					var client *fakeWorkspaceFilesSearchClient
					if route == "Host failure" {
						client = &fakeWorkspaceFilesSearchClient{err: errors.New("workspace-file/search-failed: injected Host failure")}
						search = workspaceFilesSearchWithClient(client, (&desktop{}).localWorkspaceSearch(workspace))
					}
					answer, failure := search("parent-ignore-parity52", request, nil)
					if failure != nil || answer.Incomplete || answer.Truncated {
						t.Fatalf("real fallback search failed or returned partial results: answer=%+v failure=%+v", answer, failure)
					}
					if client != nil && (client.calls != 1 || client.sessionID != "parent-ignore-parity52" ||
						client.request.Query != request.Query || client.request.RespectGitignore != request.RespectGitignore) {
						t.Fatalf("Host failure route was not exercised: %+v", client)
					}
					got := make([]string, 0, len(answer.Matches))
					for _, match := range answer.Matches {
						if match.Kind != sidebarfiles.KindFile || strings.HasPrefix(match.Path, "../") || filepath.IsAbs(match.Path) {
							t.Errorf("expected a workspace-relative file result, got %+v", match)
						}
						got = append(got, match.Path)
					}
					sort.Strings(got)
					want := append([]string(nil), fixture.want...)
					sort.Strings(want)
					if !reflect.DeepEqual(got, want) {
						t.Errorf("fallback files=%v, want real-rg files=%v", got, want)
					}
				})
			}
		})
	}
}
