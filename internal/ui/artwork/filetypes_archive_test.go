package artwork

import "testing"

func TestArchiveFileTypeSVG(t *testing.T) {
	const unknown = "bundle.zip.unknown"
	if got := ClassifyFileType(unknown); got != "other" {
		t.Fatalf("ClassifyFileType(%q) = %q, want other", unknown, got)
	}
	other := FileTypeSVG(unknown)
	archive := FileTypeSVG("bundle.zip")
	if other == nil || archive == nil || archive == other {
		t.Fatal("the bundled archive and other sheets must both load and be distinct")
	}
	for _, name := range []string{
		`C:\交付目录\项目 副本.ZIP`, "a.zipx", "a.7z", "a.RAR", "a.tar",
		"dist/data.tar.gz", "a.gzip", "a.tgz", "a.bz2", "a.tbz", "a.tbz2",
		"a.tar.xz", "a.txz", "a.tar.zst", "a.tzst", "a.lz4", "a.lzma", "a.cab", "a.jar",
	} {
		if got := ClassifyFileType(name); got != "archive" {
			t.Errorf("ClassifyFileType(%q) = %q, want archive", name, got)
		}
		if FileTypeSVG(name) != archive {
			t.Errorf("FileTypeSVG(%q) did not return the archive sheet", name)
		}
	}
}
