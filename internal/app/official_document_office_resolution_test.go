package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDocumentOfficeSofficeResolutionPriority(t *testing.T) {
	root := t.TempDir()
	configured := filepath.Join(root, "configured", "soffice.exe")
	preferred := filepath.Join(root, "preferred", "soffice.exe")
	pathSoffice := filepath.Join(root, "path", "soffice.exe")
	for _, path := range []string{configured, preferred, pathSoffice} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fake executable"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	lookups := 0
	lookPath := func(name string) (string, error) {
		lookups++
		if name != "soffice" && name != "soffice.exe" {
			t.Fatalf("unexpected PATH lookup %q", name)
		}
		return pathSoffice, nil
	}

	if got, ok := resolveSoffice(configured, preferred, lookPath); !ok || got != configured {
		t.Fatalf("MYGO_SOFFICE winner = (%q, %t), want (%q, true)", got, ok, configured)
	}
	if lookups != 0 {
		t.Fatalf("PATH looked up %d times despite configured executable", lookups)
	}

	if got, ok := resolveSoffice(filepath.Join(root, "missing.exe"), preferred, lookPath); !ok || got != preferred {
		t.Fatalf("preferred executable winner = (%q, %t), want (%q, true)", got, ok, preferred)
	}
	if lookups != 0 {
		t.Fatalf("PATH looked up %d times despite preferred executable", lookups)
	}

	if got, ok := resolveSoffice(filepath.Join(root, "missing.exe"), filepath.Join(root, "also-missing.exe"), lookPath); !ok || got != pathSoffice {
		t.Fatalf("PATH executable winner = (%q, %t), want (%q, true)", got, ok, pathSoffice)
	}
	if lookups != 1 {
		t.Fatalf("PATH lookup count = %d, want 1", lookups)
	}
}

func TestDocumentOfficeSofficeResolutionMissing(t *testing.T) {
	got, ok := resolveSoffice(filepath.Join(t.TempDir(), "missing.exe"), filepath.Join(t.TempDir(), "missing-preferred.exe"), func(string) (string, error) {
		return "", errors.New("not on PATH")
	})
	if got != "" || ok {
		t.Fatalf("missing resolver result = (%q, %t), want empty and false", got, ok)
	}
}

func TestDocumentOfficeMissingSofficePreviewCopy(t *testing.T) {
	message, canOpen := documentPreviewFallbackFor("report.docx", errOfficeSofficeNotFound)
	if message != "未找到 LibreOffice，Office 预览不可用" || !canOpen {
		t.Fatalf("missing Office converter fallback = (%q, %t), want explicit message and system opener", message, canOpen)
	}
}

func TestDocumentOfficeProfileArgDerivedFromExecutable(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "LibreOffice", "program", "soffice.exe")
	wantPath := filepath.Join(filepath.Dir(filepath.Dir(executable)), "profile")
	got := documentOfficeProfileArg(executable)
	want := "-env:UserInstallation=file:///" + filepath.ToSlash(wantPath)
	if !strings.EqualFold(got, want) {
		t.Fatalf("profile argument = %q, want %q", got, want)
	}
	if strings.Contains(strings.ToLower(got), "e:/libreoffice/profile") {
		t.Fatalf("profile argument still hard-codes the old install location: %q", got)
	}
}
