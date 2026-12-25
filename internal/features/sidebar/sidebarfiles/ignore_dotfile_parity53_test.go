package sidebarfiles

import "testing"

// Expectations are checked against the fixed alpha2 @vscode/ripgrep 1.18.0
// platform binary (rg 15.0.0) in parity53/files/dotignore-oracle-after.json.
func TestFilesDotIgnoreMatcherPriorityNegationAndPruning(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		path  string
		isDir bool
		want  bool
	}{
		{"dotignore reads plain rule", map[string]string{".ignore": "blocked.txt\n"}, "blocked.txt", false, true},
		{"parent dotignore beats deeper git whitelist", map[string]string{".ignore": "blocked.txt\n", "sub/.gitignore": "!blocked.txt\n"}, "sub/blocked.txt", false, true},
		{"parent dotignore whitelist beats deeper git ignore", map[string]string{".ignore": "!revived.txt\n", "sub/.gitignore": "*.txt\n"}, "sub/revived.txt", false, false},
		{"nested dotignore negates parent", map[string]string{".ignore": "*.txt\n", "sub/.ignore": "!keep.txt\n"}, "sub/keep.txt", false, false},
		{"nested dotignore retains other parent exclusions", map[string]string{".ignore": "*.txt\n", "sub/.ignore": "!keep.txt\n"}, "sub/blocked.txt", false, true},
		{"dotignore crosses nested git marker", map[string]string{".ignore": "blocked.txt\n", "repo/.git/config": ""}, "repo/blocked.txt", false, true},
		{"child file cannot restore pruned parent", map[string]string{".ignore": "blocked/\n", "blocked/.ignore": "!keep.txt\n"}, "blocked/keep.txt", false, true},
		{"higher source restores gitignored parent before pruning", map[string]string{".gitignore": "blocked/\n", ".ignore": "!blocked/\n"}, "blocked/keep.txt", false, false},
		{"same file last match wins", map[string]string{".ignore": "*.txt\n!keep.txt\nkeep.txt\n"}, "keep.txt", false, true},
		{"anchor allows root path", map[string]string{".ignore": "*.txt\n!/root.txt\n"}, "root.txt", false, false},
		{"anchor does not allow nested path", map[string]string{".ignore": "*.txt\n!/root.txt\n"}, "sub/root.txt", false, true},
		{"directory-only rule keeps same-name file", map[string]string{".ignore": "blocked/\n"}, "blocked", false, false},
		{"directory-only rule excludes directory", map[string]string{".ignore": "blocked/\n"}, "blocked", true, true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			for name, text := range test.files {
				writeIgnoreFile(t, root, name, text)
			}
			matcher := NewIgnoreMatcher(root)
			if got := matcher.Ignored(test.path, test.isDir); got != test.want {
				t.Errorf("path=%q directory=%t ignored=%t, want pinned-rg ignored=%t", test.path, test.isDir, got, test.want)
			}
		})
	}
}
