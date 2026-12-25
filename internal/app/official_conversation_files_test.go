package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenConversationFileFallsBackWithoutNativeWorkspace(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "conversation note.txt")
	const content = "conversation file preview\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{filepath.Base(path), path} {
		t.Run(target, func(t *testing.T) {
			a := &desktop{}
			a.project.Path = root
			a.openConversationFile(nil, target)
			if !a.previewOpen {
				t.Fatalf("fallback preview did not open: %q", a.notice)
			}
			if !filepath.IsAbs(a.previewTitle) || a.previewTitle != path {
				t.Fatalf("preview title = %q, want absolute path %q", a.previewTitle, path)
			}
			if a.previewText != content {
				t.Fatalf("preview text = %q, want %q", a.previewText, content)
			}
		})
	}
}

func TestOpenConversationFileDirectoryUsesExternalPath(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{name: "opened"},
		{name: "failed", err: errors.New("directory handler refused")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opened := externalOpenSpy(t, tc.err)
			root := t.TempDir()
			path := filepath.Join(root, "folder")
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			a := &desktop{sessionID: "conversation"}
			a.project.Path = root
			a.openConversationFile(nil, "folder")
			if len(*opened) != 1 || (*opened)[0] != path {
				t.Fatalf("external directory targets = %q, want [%q]", *opened, path)
			}
			if a.previewOpen {
				t.Fatal("directory opened a document preview")
			}
			if tc.err != nil && !strings.Contains(a.notice, tc.err.Error()) {
				t.Fatalf("directory failure notice = %q, want %q", a.notice, tc.err)
			}
			if tc.err == nil && a.notice != "" {
				t.Fatalf("unexpected directory notice: %q", a.notice)
			}
		})
	}
}
