package app

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"dsh-mygo/internal/features/sidebar/sidebarfiles"
)

// The pinned alpha2 search-rg.spec.ts repository-detection case leaves a file
// visible until .git exists. Additional marker and nested-repository cases use
// the installed rg 14.1.1 oracle recorded under parity46/files; that executable
// is not the pinned official packaged binary.
func TestFilesFallbackSearchRequiresGitRepository(t *testing.T) {
	cases := []struct {
		name      string
		workspace string
		files     map[string]string
		noIgnore  bool
		want      []string
	}{
		{
			name: "no repository leaves root and nested ignore rules inactive",
			files: map[string]string{
				".gitignore":         "SECRET.txt\nblocked/\n",
				"SECRET.txt":         "",
				"blocked/INSIDE.txt": "",
				"sub/.gitignore":     "NESTED.txt\n",
				"sub/NESTED.txt":     "",
			},
			want: []string{"SECRET.txt", "blocked/INSIDE.txt", "sub/NESTED.txt"},
		},
		{
			name:      "ancestor ignore without repository stays inactive",
			workspace: "workspace",
			files: map[string]string{
				".gitignore":               "ANCESTOR.txt\n",
				"workspace/.gitignore":     "SECRET.txt\n",
				"workspace/ANCESTOR.txt":   "",
				"workspace/SECRET.txt":     "",
				"workspace/sub/.gitignore": "NESTED.txt\n",
				"workspace/sub/NESTED.txt": "",
			},
			want: []string{"ANCESTOR.txt", "SECRET.txt", "sub/NESTED.txt"},
		},
		{
			name: "root git directory activates existing ignore sources",
			files: map[string]string{
				".git/info/exclude": "EXCLUDED.txt\n",
				".git/metadata.txt": "",
				".gitignore":        "SECRET.txt\n",
				"EXCLUDED.txt":      "",
				"SECRET.txt":        "",
				"VISIBLE.txt":       "",
				"sub/.gitignore":    "NESTED.txt\n",
				"sub/NESTED.txt":    "",
			},
			want: []string{"VISIBLE.txt"},
		},
		{
			name: "git file with missing gitdir target activates rules",
			files: map[string]string{
				".git":        "gitdir: ../missing-gitdir",
				".gitignore":  "SECRET.txt\n",
				"SECRET.txt":  "",
				"VISIBLE.txt": "",
			},
			want: []string{"VISIBLE.txt"},
		},
		{
			name: "git file contents are not parsed for detection",
			files: map[string]string{
				".git":        "arbitrary marker contents",
				".gitignore":  "SECRET.txt\n",
				"SECRET.txt":  "",
				"VISIBLE.txt": "",
			},
			want: []string{"VISIBLE.txt"},
		},
		{
			name:      "ancestor git directory activates workspace rules",
			workspace: "workspace",
			files: map[string]string{
				".git/config":           "",
				"workspace/.gitignore":  "SECRET.txt\n",
				"workspace/SECRET.txt":  "",
				"workspace/VISIBLE.txt": "",
			},
			want: []string{"VISIBLE.txt"},
		},
		{
			name: "nested repository applies own rules without nonrepository parent rules",
			files: map[string]string{
				".gitignore":       "OUTER.txt\nPARENT.txt\nrepo/\n",
				"OUTER.txt":        "",
				"plain/.gitignore": "PLAIN.txt\n",
				"plain/PLAIN.txt":  "",
				"repo/.git/config": "",
				"repo/.gitignore":  "INNER.txt\n",
				"repo/INNER.txt":   "",
				"repo/PARENT.txt":  "",
				"repo/VISIBLE.txt": "",
			},
			want: []string{"OUTER.txt", "plain/PLAIN.txt", "repo/PARENT.txt", "repo/VISIBLE.txt"},
		},
		{
			name:     "disabled ignore lists files in root and nested repositories",
			noIgnore: true,
			files: map[string]string{
				".git/info/exclude": "EXCLUDED.txt\n",
				".git/metadata.txt": "",
				".gitignore":        "SECRET.txt\n",
				"EXCLUDED.txt":      "",
				"SECRET.txt":        "",
				"repo/.git/config":  "",
				"repo/.gitignore":   "INNER.txt\n",
				"repo/INNER.txt":    "",
			},
			want: []string{"EXCLUDED.txt", "SECRET.txt", "repo/INNER.txt"},
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			fixture := filesRepositoryTempDir(t)
			writeFiles(t, fixture, test.files)
			root := filepath.Join(fixture, test.workspace)
			// A nil Host exercises the actual Files fallback dispatch.
			search := (&desktop{}).workspaceFilesSearch(root)
			answer, failure := search("session", sidebarfiles.WorkspaceSearchRequest{
				Query:            ".txt",
				IncludeHidden:    true,
				RespectGitignore: !test.noIgnore,
			}, nil)
			if failure != nil || answer.Incomplete || answer.Truncated {
				t.Fatalf("small filesystem search did not complete: answer=%+v failure=%+v", answer, failure)
			}
			got := make([]string, 0, len(answer.Matches))
			for _, match := range answer.Matches {
				got = append(got, match.Path)
			}
			sort.Strings(got)
			want := append([]string(nil), test.want...)
			sort.Strings(want)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("Files fallback matches=%v, want repository-scoped matches=%v", got, want)
			}
		})
	}
}

func filesRepositoryTempDir(t *testing.T) string {
	t.Helper()
	base := os.Getenv("DSH_FILES_REPOSITORY_TEMP_ROOT")
	if base == "" {
		base = os.TempDir()
	}
	if err := os.MkdirAll(base, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := os.MkdirTemp(base, "dsh-files-repository-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Errorf("remove owned repository fixture: %v", err)
		}
	})
	// TMP/TEMP can point into this checkout, so t.TempDir alone cannot create
	// a nonrepository fixture. Verify the explicit external base as well.
	for parent := filepath.Dir(root); ; parent = filepath.Dir(parent) {
		if _, err := os.Stat(filepath.Join(parent, ".git")); err == nil {
			t.Fatalf("fixture ancestor unexpectedly contains .git: %s", parent)
		} else if !os.IsNotExist(err) {
			t.Fatalf("cannot inspect fixture ancestor %s: %v", parent, err)
		}
		if filepath.Dir(parent) == parent {
			break
		}
	}
	return root
}
