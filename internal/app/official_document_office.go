package app

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// documentOfficeSuffixes lists Office and OpenDocument formats LibreOffice can
// convert into the PDF renderer used by the document preview.
var documentOfficeSuffixes = map[string]bool{
	".doc": true, ".docx": true, ".xls": true, ".xlsx": true,
	".ppt": true, ".pptx": true, ".odt": true, ".ods": true, ".odp": true,
}

const (
	documentOfficePreferredSoffice = `E:\LibreOffice\program\soffice.exe`
	documentOfficeTimeout          = 90 * time.Second
)

var errOfficeSofficeNotFound = errors.New("LibreOffice soffice was not found")

var (
	documentOfficeSofficeOnce sync.Once
	documentOfficeSofficePath string
	documentOfficeSofficeOK   bool
	documentOfficeConvertGate = make(chan struct{}, 1)

	// officeSofficeLookup is kept injectable so missing-installation fallback can
	// be tested without modifying PATH or requiring a LibreOffice install.
	officeSofficeLookup = findSoffice
)

// findSoffice follows the configured-to-default lookup chain. The result is
// cached because executable discovery does not change during the process.
func findSoffice() (string, bool) {
	documentOfficeSofficeOnce.Do(func() {
		documentOfficeSofficePath, documentOfficeSofficeOK = resolveSoffice(
			os.Getenv("MYGO_SOFFICE"), documentOfficePreferredSoffice, exec.LookPath,
		)
	})
	return documentOfficeSofficePath, documentOfficeSofficeOK
}

// resolveSoffice is split from findSoffice to keep path precedence testable.
// MYGO_SOFFICE is a complete executable path, not a command name.
func resolveSoffice(configured, preferred string, lookPath func(string) (string, error)) (string, bool) {
	for _, candidate := range []string{configured, preferred} {
		if candidate == "" || !filepath.IsAbs(candidate) {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, true
		}
	}
	for _, name := range []string{"soffice", "soffice.exe"} {
		if path, err := lookPath(name); err == nil && path != "" {
			return path, true
		}
	}
	return "", false
}

// documentOfficeProfileArg keeps LibreOffice's per-install profile beside the
// installation root, inferred from <root>/program/soffice.exe.
func documentOfficeProfileArg(soffice string) string {
	absolute, err := filepath.Abs(soffice)
	if err == nil {
		soffice = absolute
	}
	root := filepath.Dir(filepath.Dir(soffice))
	profile := filepath.Join(root, "profile")
	profileURLPath := filepath.ToSlash(profile)
	if filepath.VolumeName(profile) != "" {
		profileURLPath = "/" + profileURLPath
	}
	profileURL := (&url.URL{Scheme: "file", Path: profileURLPath}).String()
	return "-env:UserInstallation=" + profileURL
}

// documentOfficePDFPath chooses a stable temporary cache directory based on the
// source path and modification time, and replaces only the source extension.
func documentOfficePDFPath(source string) (string, error) {
	info, err := os.Stat(source)
	if err != nil {
		return "", fmt.Errorf("stat Office source: %w", err)
	}
	key := source + "\x00" + info.ModTime().UTC().Format(time.RFC3339Nano)
	digest := sha1.Sum([]byte(key))
	cacheDir := filepath.Join(os.TempDir(), "mygo-office-"+hex.EncodeToString(digest[:]))
	name := strings.TrimSuffix(filepath.Base(source), filepath.Ext(source)) + ".pdf"
	return filepath.Join(cacheDir, name), nil
}

// officeConvertPDF converts an Office document with LibreOffice. The per-user
// profile argument is required on this machine to avoid a headless startup hang.
func officeConvertPDF(source string, timeout time.Duration) (string, error) {
	soffice, ok := officeSofficeLookup()
	if !ok || soffice == "" {
		return "", errOfficeSofficeNotFound
	}
	output, err := documentOfficePDFPath(source)
	if err != nil {
		return "", err
	}
	if info, statErr := os.Stat(output); statErr == nil && info.Size() > 0 {
		return output, nil
	}
	if timeout <= 0 {
		timeout = documentOfficeTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := os.MkdirAll(filepath.Dir(output), 0o700); err != nil {
		return "", fmt.Errorf("create Office PDF cache: %w", err)
	}
	select {
	case documentOfficeConvertGate <- struct{}{}:
		defer func() { <-documentOfficeConvertGate }()
	case <-ctx.Done():
		return "", fmt.Errorf("LibreOffice conversion timed out or was cancelled: %w", ctx.Err())
	}
	// Another queued conversion may already have produced this same source.
	if info, statErr := os.Stat(output); statErr == nil && info.Size() > 0 {
		return output, nil
	}

	command := exec.CommandContext(ctx, soffice,
		documentOfficeProfileArg(soffice),
		"--headless", "--norestore", "--convert-to", "pdf",
		"--outdir", filepath.Dir(output), source,
	)
	combined, err := command.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("LibreOffice conversion timed out or was cancelled: %w", ctx.Err())
		}
		return "", fmt.Errorf("LibreOffice conversion failed: %w: %s", err, strings.TrimSpace(string(combined)))
	}
	info, err := os.Stat(output)
	if err != nil {
		return "", fmt.Errorf("LibreOffice did not create the expected PDF: %w", err)
	}
	if info.Size() == 0 {
		return "", errors.New("LibreOffice created an empty PDF")
	}
	return output, nil
}

// documentPreviewOffice starts one conversion per selected Office file and sends
// its result back to the UI thread. A ready conversion reuses the native PDF
// WebView; failures retain the normal unsupported-format fallback and OS opener.
func documentPreviewOffice(a *desktop, c *ui.Context, path string) {
	if a.window == nil {
		documentPreviewUnsupported(a, c)
		return
	}
	state := a.rightbarDocument()
	if state.officeSource != path {
		state.officeSource = path
		state.officePDF = ""
		state.officeErr = nil
		state.officeConverting = true
		state.revision++
		revision := state.revision
		go func() {
			pdf, err := officeConvertPDF(path, documentOfficeTimeout)
			a.updateRightbarUI(func() {
				if state.file != path || state.officeSource != path || state.revision != revision {
					return
				}
				state.officeConverting = false
				if err != nil {
					state.officePDF = ""
					state.officeErr = err
					return
				}
				state.officePDF = pdf
				state.officeErr = nil
			})
		}()
	}

	switch {
	case state.officeConverting:
		a.rightbarNote(c, localizedText(c, "正在转换…", "Converting…"))
	case state.officePDF != "":
		documentPreviewPDF(a, c, state.officePDF)
	default:
		// The conversion error is retained for state/debugging, while the visible
		// copy follows the existing official unsupported-format fallback.
		documentPreviewUnsupported(a, c)
	}
}
