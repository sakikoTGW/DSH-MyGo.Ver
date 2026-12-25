package importer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"dsh-mygo/internal/sessionlog"
)

// A Session written by a newer DSH release can carry `subagent/catalog` facts
// whose version the installed kernel refuses, which makes the whole imported
// Session unreadable even though every row is intact. Import owns the fix: the
// copy that lands in the target home is converted to the oldest legal form the
// installed reader accepts. The source home is never touched, and the copy
// keeps its original beside it.

// SessionLogIn reports one Session's stored log inside a DSH home.
func SessionLogIn(home, id string) string {
	if home == "" || id == "" {
		return ""
	}
	encodedID := EncodeSegment(id)
	matches, err := filepath.Glob(filepath.Join(home, "sessions", "*", encodedID))
	if err != nil {
		return ""
	}
	var unique string
	for _, dir := range matches {
		if info, statErr := os.Lstat(dir); statErr != nil || !info.IsDir() {
			continue
		}
		if logPath, _, _, logErr := newestLog(dir); logErr == nil {
			if unique != "" {
				return ""
			} // Ambiguous without a workspace.
			unique = logPath
		}
	}
	return unique
}

// LowerCatalogFacts makes one already-copied Session readable by the installed
// kernel. logPath must live inside home: the home a Session was imported from
// is read-only to this shell, and a path outside it is refused rather than
// rewritten.
func LowerCatalogFacts(home, logPath string) (bool, error) {
	if home == "" || logPath == "" {
		return false, errors.New("importer: a home and a session log are required")
	}
	cleanHome := filepath.Clean(home)
	clean := filepath.Clean(logPath)
	if !strings.HasPrefix(strings.ToLower(clean), strings.ToLower(cleanHome)+string(os.PathSeparator)) {
		return false, fmt.Errorf("importer: session log %s is outside %s", clean, cleanHome)
	}
	if _, err := sessionlog.MigrateCatalogFacts(clean); err != nil {
		return false, err
	}
	return true, nil
}

// SessionLogInWorkspace resolves one imported Session using the same target cwd
// that Copy uses. It is exact even when separate homes reused a session ID.
func SessionLogInWorkspace(home string, item Item) string {
	if home == "" || item.ID == "" {
		return ""
	}
	dir := sessionDir(item, home)
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return ""
	}
	path, _, _, err := newestLog(dir)
	if err != nil {
		return ""
	}
	return path
}

// MakeReadable converts every imported Session it can, returning how many logs
// changed. A Session whose log needs no change, or whose facts cannot be
// expressed to the installed reader, is left as it is: the kernel's own
// diagnostic then remains the outcome for that Session.
func MakeReadable(home string, ids []string) int {
	changed := 0
	for _, id := range ids {
		logPath := SessionLogIn(home, id)
		if logPath == "" {
			continue
		}
		if lowered, err := LowerCatalogFacts(home, logPath); err == nil && lowered {
			changed++
		}
	}
	return changed
}
