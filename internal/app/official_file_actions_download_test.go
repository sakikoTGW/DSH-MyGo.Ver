package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// Exercise the delivered-file menu against real entries in Downloads. Windows
// reports access denied rather than file exists when CREATE_NEW meets a directory.
func TestDeliveredFileDownloadSkipsExistingNames(t *testing.T) {
	for _, kind := range []string{"file", "directory"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			original := []byte("original image bytes")
			if err := os.WriteFile(filepath.Join(root, "chart.png"), original, 0o600); err != nil {
				t.Fatal(err)
			}
			downloads := filepath.Join(root, "Downloads")
			if err := os.Mkdir(downloads, 0o700); err != nil {
				t.Fatal(err)
			}
			occupied := filepath.Join(downloads, "chart.png")
			preserved := occupied
			if kind == "directory" {
				if err := os.Mkdir(occupied, 0o700); err != nil {
					t.Fatal(err)
				}
				preserved = filepath.Join(occupied, "keep.txt")
			}
			if err := os.WriteFile(preserved, []byte("existing content"), 0o600); err != nil {
				t.Fatal(err)
			}

			a := &desktop{}
			a.fileActions.downloadsDir = func() (string, error) { return downloads, nil }
			a.project.Path = root
			view := deliveredFileActionView(a, "chart.png")
			view.Frame()
			if err := view.RightClick("chart.png"); err != nil {
				t.Fatal(err)
			}
			if err := view.ChooseMenuItem("下载"); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(downloads, "chart (1).png"))
			if err != nil || !bytes.Equal(data, original) {
				t.Errorf("numbered download = %q, error = %v, notice = %q", data, err, a.notice)
			}
			data, err = os.ReadFile(preserved)
			if err != nil || string(data) != "existing content" {
				t.Errorf("existing content = %q, error = %v", data, err)
			}
			if a.notice != "下载完成" {
				t.Errorf("download notice = %q", a.notice)
			}
			entries, err := os.ReadDir(downloads)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 2 {
				t.Errorf("Downloads contains %d entries, want preserved entry and numbered download", len(entries))
			}
		})
	}
}

func TestFileActionDownloadNumbersLongUnicodeName(t *testing.T) {
	root := t.TempDir()
	sourceName := strings.Repeat("图", 100) + ".png"
	source := filepath.Join(root, sourceName)
	if err := os.WriteFile(source, []byte("original bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	downloads := filepath.Join(root, "Downloads")
	if err := os.Mkdir(downloads, 0o700); err != nil {
		t.Fatal(err)
	}
	name := fileActionExportName(sourceName)
	occupied := filepath.Join(downloads, name)
	if err := os.WriteFile(occupied, []byte("preserve me"), 0o600); err != nil {
		t.Fatal(err)
	}
	firstNumbered := filepath.Join(downloads, strings.Repeat("图", 82)+" (1).png")
	if err := os.Mkdir(firstNumbered, 0o700); err != nil {
		t.Fatal(err)
	}

	saved, err := fileActionDownload(source, downloads, name)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(downloads, strings.Repeat("图", 82)+" (2).png")
	if saved != want {
		t.Fatalf("download path = %q, want %q", saved, want)
	}
	if base := filepath.Base(saved); len(base) > 255 || !utf8.ValidString(base) {
		t.Fatalf("download name is invalid or exceeds 255 bytes: %q (%d bytes)", base, len(base))
	}
	data, err := os.ReadFile(saved)
	if err != nil || string(data) != "original bytes" {
		t.Errorf("downloaded content = %q, error = %v", data, err)
	}
	data, err = os.ReadFile(occupied)
	if err != nil || string(data) != "preserve me" {
		t.Errorf("existing file content = %q, error = %v", data, err)
	}
	entries, err := os.ReadDir(firstNumbered)
	if err != nil || len(entries) != 0 {
		t.Errorf("existing directory entries = %v, error = %v", entries, err)
	}
}

func TestFileActionDownloadFailureLeavesNoOutput(t *testing.T) {
	for _, kind := range []string{"missing-source", "directory-source"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "source")
			if kind == "directory-source" {
				if err := os.Mkdir(source, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			downloads := filepath.Join(root, "Downloads")
			if saved, err := fileActionDownload(source, downloads, "output.png"); err == nil || saved != "" {
				t.Fatalf("failed download returned saved path %q and error %v", saved, err)
			}
			entries, err := os.ReadDir(downloads)
			if err != nil || len(entries) != 0 {
				t.Errorf("failed download left entries = %v, error = %v", entries, err)
			}
		})
	}
}
