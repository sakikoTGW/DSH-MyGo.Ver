package sidebarfiles

import (
	"path/filepath"
	"testing"
)

// These expectations come from the physical-fixture pinned-rg oracle in
// .research/evidence/parity55/files/commondir-oracle.json. The exclude file is
// outside the worktree, but its patterns remain rooted at the worktree.
func TestFilesWorktreeExcludeMatcherParity55(t *testing.T) {
	for _, absolute := range []bool{false, true} {
		name := "relative"
		if absolute {
			name = "absolute"
		}
		t.Run(name, func(t *testing.T) {
			fixture := t.TempDir()
			root := filepath.Join(fixture, "workspace")
			metadata := filepath.Join(fixture, "metadata")
			common := filepath.Join(fixture, "common")
			gitdir, commondir := "../metadata", "../common"
			if absolute {
				gitdir, commondir = metadata, common
			}
			writeIgnoreFile(t, root, ".git", "gitdir: "+gitdir+"\n")
			writeIgnoreFile(t, metadata, "commondir", commondir+"\n")
			writeIgnoreFile(t, metadata, "info/exclude", "private.txt\n")
			writeIgnoreFile(t, common, "info/exclude", "/blocked.txt\npruned/\n!pruned/visible.txt\n*.log\n!keep.log\n")
			matcher := NewGitIgnoreMatcher(root)
			for _, check := range []struct {
				path string
				want bool
			}{
				{"blocked.txt", true},
				{"sub/blocked.txt", false},
				{"pruned/visible.txt", true},
				{"blocked.log", true},
				{"keep.log", false},
				{"private.txt", false},
			} {
				if got := matcher.Ignored(check.path, false); got != check.want {
					t.Errorf("path=%q ignored=%t, want pinned-rg ignored=%t", check.path, got, check.want)
				}
			}
		})
	}
}

// A search walk keeps the ignore-file snapshot it first read; a later walk must
// see real filesystem edits. Different names exercise the same source snapshot.
func TestFilesWorktreeExcludeWalkSnapshotParity55(t *testing.T) {
	for _, edit := range []string{"gitdir", "commondir", "exclude"} {
		t.Run(edit, func(t *testing.T) {
			fixture := t.TempDir()
			root := filepath.Join(fixture, "workspace")
			metadata := filepath.Join(fixture, "metadata")
			common := filepath.Join(fixture, "common")
			writeIgnoreFile(t, root, ".git", "gitdir: ../metadata\n")
			writeIgnoreFile(t, metadata, "commondir", "../common\n")
			writeIgnoreFile(t, common, "info/exclude", "*.txt\n")
			before := NewGitIgnoreMatcher(root)
			if !before.Ignored("first.txt", false) {
				t.Fatal("common exclude did not hide the first file before mutation")
			}
			switch edit {
			case "gitdir":
				writeIgnoreFile(t, root, ".git", "gitdir: ../other-metadata\n")
				writeIgnoreFile(t, filepath.Join(fixture, "other-metadata"), "commondir", "../other-common\n")
				writeIgnoreFile(t, filepath.Join(fixture, "other-common"), "info/exclude", "")
			case "commondir":
				writeIgnoreFile(t, metadata, "commondir", "../other-common\n")
				writeIgnoreFile(t, filepath.Join(fixture, "other-common"), "info/exclude", "")
			case "exclude":
				writeIgnoreFile(t, common, "info/exclude", "")
			}
			if !before.Ignored("second.txt", false) {
				t.Error("editing an ignore source changed the already-started walk")
			}
			if NewGitIgnoreMatcher(root).Ignored("second.txt", false) {
				t.Error("a fresh walk did not observe the edited ignore source")
			}
		})
	}
}
