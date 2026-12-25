package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDocumentOfficeSuffixes(t *testing.T) {
	for _, suffix := range []string{".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".odt", ".ods", ".odp"} {
		if !documentOfficeSuffixes[suffix] {
			t.Errorf("Office suffix %q is not recognized", suffix)
		}
		if documentPreviewBinarySuffixes[suffix] {
			t.Errorf("Office suffix %q still routes through the unsupported binary list", suffix)
		}
	}
	if !documentOfficeSuffixes[documentPreviewSuffix("Quarterly.DOCX")] {
		t.Fatal("Office suffix matching should be case-insensitive")
	}
}

func TestDocumentOfficePDFPathIsStableForUnchangedSource(t *testing.T) {
	source := filepath.Join(t.TempDir(), "quarterly report.docx")
	if err := os.WriteFile(source, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	first, err := documentOfficePDFPath(source)
	if err != nil {
		t.Fatal(err)
	}
	second, err := documentOfficePDFPath(source)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("cache output changed for the same source: %q != %q", first, second)
	}
	if filepath.Base(first) != "quarterly report.pdf" {
		t.Fatalf("PDF name = %q, want same base name with .pdf extension", filepath.Base(first))
	}
	if !strings.HasPrefix(filepath.Base(filepath.Dir(first)), "mygo-office-") {
		t.Fatalf("cache directory = %q, want mygo-office-<sha1>", filepath.Dir(first))
	}
}

func TestDocumentOfficeMissingSofficeFallsBack(t *testing.T) {
	source := filepath.Join(t.TempDir(), "report.docx")
	if err := os.WriteFile(source, []byte("fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	originalLookup := officeSofficeLookup
	officeSofficeLookup = func() (string, bool) { return "", false }
	t.Cleanup(func() { officeSofficeLookup = originalLookup })

	if _, err := officeConvertPDF(source, time.Second); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("officeConvertPDF error = %v, want missing soffice error", err)
	}
	message, canOpen := documentPreviewFallbackFor(source, nil)
	if message != "该格式文件暂时无法预览" || !canOpen {
		t.Fatalf("Office fallback = (%q, %t), want official unsupported copy and system opener", message, canOpen)
	}
}
