package sidebarfiles

import (
	"path/filepath"
	"testing"
)

func TestFilesGlobalConfigGrammarParity57(t *testing.T) {
	for _, test := range []struct {
		name, config, want string
	}{
		{"first key ignores section", "[other]\nExcludesFile = first.ignore\n[core]\nexcludesFile = second.ignore\n", "first.ignore"},
		{"quoted path without spaces", "[core]\nexcludesFile = \"CaseSensitive.ignore\"\n", "CaseSensitive.ignore"},
		{"quoted whitespace path is not captured", "[core]\nexcludesFile = \"space name/ignore\"\n", ""},
		{"tilde is expanded in captured path", "[core]\nexcludesFile = ~/ignore\n", "/private/home/ignore"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := parseGlobalGitExclude([]byte(test.config), "/private/home"); got != test.want {
				t.Errorf("global excludes path=%q, want pinned-rg value=%q", got, test.want)
			}
		})
	}
}

func TestFilesGlobalIgnoreSnapshotParity57(t *testing.T) {
	base := t.TempDir()
	root, home, xdg := filepath.Join(base, "workspace"), filepath.Join(base, "home"), filepath.Join(base, "xdg")
	writeIgnoreFile(t, home, ".gitconfig", "[core]\nexcludesFile = ~/first.ignore\n")
	writeIgnoreFile(t, home, "first.ignore", "/blocked.txt\n")
	writeIgnoreFile(t, xdg, "git/ignore", "default.txt\n")
	before := NewGlobalGitIgnoreMatcher(root, home, xdg)
	if !before.Ignored("blocked.txt", false) || before.Ignored("sub/blocked.txt", false) {
		t.Fatal("global anchor was not based at the search root")
	}
	writeIgnoreFile(t, home, ".gitconfig", "[core]\nexcludesFile = ~/missing.ignore\n")
	writeIgnoreFile(t, home, "first.ignore", "!blocked.txt\n")
	if !before.Ignored("blocked.txt", false) {
		t.Error("one search reread a config pointer or global ignore file")
	}
	fresh := NewGlobalGitIgnoreMatcher(root, home, xdg)
	if fresh.Ignored("blocked.txt", false) || fresh.Ignored("default.txt", false) {
		t.Error("a fresh search must use the changed pointer without falling through a missing selected source")
	}
}

func TestFilesAncestorIgnoreSnapshotParity57(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "workspace")
	writeIgnoreFile(t, base, ".ignore", "blocked.txt\n/workspace/anchored.txt\n")
	writeIgnoreFile(t, root, ".gitignore", "!blocked.txt\n")
	before := NewIgnoreMatcher(root)
	if !before.Ignored("blocked.txt", false) || !before.Ignored("anchored.txt", false) || before.Ignored("sub/anchored.txt", false) {
		t.Fatal("ancestor .ignore did not retain its own anchor and higher priority than descendant Git rules")
	}
	writeIgnoreFile(t, base, ".ignore", "!blocked.txt\nworkspace/\n")
	if !before.Ignored("blocked.txt", false) {
		t.Error("one search reread an ancestor .ignore")
	}
	fresh := NewIgnoreMatcher(root)
	if fresh.Ignored("blocked.txt", false) || fresh.Ignored("leaf.txt", false) || fresh.Ignored(".", true) {
		t.Error("fresh ancestor rules must apply without pruning the explicit search root")
	}
}
