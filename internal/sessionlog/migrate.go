package sessionlog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// The native v4 reader accepts named continuable and external children.
var catalogName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// MigrateResult describes one compatibility rewrite.
type MigrateResult struct {
	// Backup is the untouched log the rewrite preserved.
	Backup string
	// Rewritten counts the catalog facts lowered to a readable version.
	Rewritten int
}

// MigrateCatalogFacts adjusts incompatible facts in the imported copy. Native
// v4 and historical logs accept different catalog versions. Keep the first
// backup and leave already readable rows untouched.
func MigrateCatalogFacts(path string) (MigrateResult, error) {
	log, err := Read(path)
	if err != nil {
		return MigrateResult{}, err
	}
	var header struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(log.Header, &header); err != nil {
		return MigrateResult{}, err
	}
	changed := 0
	rows := make([][]byte, 0, len(log.Rows)+1)
	rows = append(rows, log.Header)
	for _, row := range log.Rows {
		patched, did, err := lowerCatalogFact(row, header.Version == 4)
		if err != nil {
			return MigrateResult{}, err
		}
		if did {
			changed += 1
		}
		rows = append(rows, patched)
	}
	if changed == 0 {
		return MigrateResult{}, fmt.Errorf("session log %s carries no newer catalog fact", filepath.Base(path))
	}
	backup := path + ".before-mygo"
	if _, statErr := os.Stat(backup); statErr == nil {
		// Keep the first backup: a second migration must not overwrite the only
		// copy of what the newer release wrote.
	} else if err := copyFile(path, backup); err != nil {
		return MigrateResult{}, fmt.Errorf("back up session log: %w", err)
	}
	if err := writeRows(path, rows); err != nil {
		return MigrateResult{}, err
	}
	return MigrateResult{Backup: backup, Rewritten: changed}, nil
}

// RewriteCWD changes only the Session header's cwd. It is used when a user
// explicitly imports a conversation into a different, existing workspace. The
// untouched log is kept beside the copy so the original context remains
// recoverable.
func RewriteCWD(path, cwd string) (bool, error) {
	if strings.TrimSpace(path) == "" || strings.TrimSpace(cwd) == "" {
		return false, fmt.Errorf("session log path and workspace are required")
	}
	log, err := Read(path)
	if err != nil {
		return false, err
	}
	var header map[string]json.RawMessage
	if err := json.Unmarshal(log.Header, &header); err != nil {
		return false, fmt.Errorf("decode session header: %w", err)
	}
	var current string
	_ = json.Unmarshal(header["cwd"], &current)
	if current == cwd {
		return false, nil
	}
	headerCWD, err := json.Marshal(cwd)
	if err != nil {
		return false, err
	}
	header["cwd"] = headerCWD
	encodedHeader, err := json.Marshal(header)
	if err != nil {
		return false, err
	}
	rows := make([][]byte, 0, len(log.Rows)+1)
	rows = append(rows, encodedHeader)
	for _, row := range log.Rows {
		rows = append(rows, row)
	}

	backup := path + ".before-mygo-relocation"
	if _, statErr := os.Stat(backup); statErr == nil {
		// Keep the first original, including across repeated imports.
	} else if !os.IsNotExist(statErr) {
		return false, fmt.Errorf("inspect original session backup: %w", statErr)
	} else if err := copyFile(path, backup); err != nil {
		return false, fmt.Errorf("back up original session log: %w", err)
	}
	if err := writeRows(path, rows); err != nil {
		return false, err
	}
	return true, nil
}

// ReencodeZstd moves one plain log to the default DSH encoding. The output
// header is its own frame, as required by the installed reader. The original is
// removed only after the complete compressed sibling is published. This is
// intended for an isolated import staging directory; the source home is untouched.
func ReencodeZstd(path string) (string, error) {
	if strings.HasSuffix(path, ".zstd") {
		return path, nil
	}
	if !strings.HasSuffix(path, ".jsonl") {
		return "", fmt.Errorf("unsupported session log encoding: %s", filepath.Base(path))
	}
	log, err := Read(path)
	if err != nil {
		return "", err
	}
	destination := path + ".zstd"
	if _, err := os.Lstat(destination); err == nil {
		return "", fmt.Errorf("both plain and zstd generations exist: %s", filepath.Base(path))
	} else if !os.IsNotExist(err) {
		return "", err
	}
	rows := make([][]byte, 0, len(log.Rows)+1)
	rows = append(rows, log.Header)
	for _, row := range log.Rows {
		rows = append(rows, row)
	}
	if err := writeRows(destination, rows); err != nil {
		return "", err
	}
	if err := os.Remove(path); err != nil {
		_ = os.Remove(destination)
		return "", err
	}
	return destination, nil
}

// Keep supported rows byte-for-byte, even in a log with other, newer facts.
func lowerCatalogFact(row json.RawMessage, nativeV4 bool) (json.RawMessage, bool, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(row, &fields); err != nil {
		return row, false, nil
	}
	var eventType string
	if raw, ok := fields["type"]; ok {
		if err := json.Unmarshal(raw, &eventType); err != nil || eventType != "subagent/catalog" {
			return row, false, nil
		}
	} else {
		return row, false, nil
	}
	var data map[string]json.RawMessage
	if raw := fields["data"]; len(raw) == 0 || json.Unmarshal(raw, &data) != nil {
		return row, false, fmt.Errorf("decode subagent/catalog data")
	}
	var version int
	if raw, ok := data["version"]; !ok || json.Unmarshal(raw, &version) != nil {
		return row, false, fmt.Errorf("decode subagent/catalog version")
	}
	readable, ok := readableCatalogVersion(data, version, nativeV4)
	if !ok {
		return row, false, nil
	}
	changed := version != readable
	if changed {
		data["version"] = json.RawMessage(strconv.Itoa(readable))
	}
	// Earlier MyGo versions lowered the version but left newer fields in place.
	// The installed projection rejects those fields even on a v1 or v2 fact.
	for key := range data {
		if !containsCatalogKey(key, readable) {
			delete(data, key)
			changed = true
		}
	}
	if !changed {
		return row, false, nil
	}
	encodedData, err := json.Marshal(data)
	if err != nil {
		return row, false, err
	}
	fields["data"] = encodedData
	encoded, err := json.Marshal(fields)
	return encoded, true, err
}

// The rc.5 projection is strict. Preserve valid v0/v1 and v2 facts, and
// retain named v3 facts only for the native v4 format (not the v3 converter).
func readableCatalogVersion(data map[string]json.RawMessage, version int, nativeV4 bool) (int, bool) {
	var fact struct {
		Mode string
		Name string
	}
	var child *string
	var created *int64
	if version < 0 || string(data["version"]) == "null" || json.Unmarshal(data["childId"], &child) != nil || child == nil ||
		json.Unmarshal(data["childCreatedAt"], &created) != nil || created == nil || *created < 0 || json.Unmarshal(data["mode"], &fact.Mode) != nil {
		return 0, false
	}
	if raw, has := data["label"]; has || fact.Mode == "continuable" {
		var label *string
		if json.Unmarshal(raw, &label) != nil || label == nil {
			return 0, false
		}
	}
	if nativeV4 && version >= 3 && (fact.Mode == "continuable" || fact.Mode == "external") &&
		json.Unmarshal(data["name"], &fact.Name) == nil && fact.Name != "lead" && catalogName.MatchString(fact.Name) {
		return 3, true
	}
	switch fact.Mode {
	case "external":
		return 2, true
	case "continuable", "one-shot":
		return min(version, 1), true
	case "unknown":
		return 1, true
	default:
		return 0, false
	}
}

func containsCatalogKey(key string, version int) bool {
	switch key {
	case "childId", "childCreatedAt", "mode", "label", "version":
		return true
	case "name":
		return version == 3
	default:
		return false
	}
}

// writeRows replaces the log atomically: a crash leaves either the old file or
// the complete new one, never a half-written history. The header row keeps its
// own frame because the installed reader requires the first frame to hold
// exactly one header line.
func writeRows(path string, rows [][]byte) error {
	var buffer bytes.Buffer
	if strings.HasSuffix(path, ".zstd") {
		// The installed reader accepts concatenated zstd frames. Keep the header
		// in its own frame and bound each appended frame as before.
		if err := appendFrame(&buffer, rows[0]); err != nil {
			return err
		}
		for start := 1; start < len(rows); start += 256 {
			end := start + 256
			if end > len(rows) {
				end = len(rows)
			}
			if err := appendFrame(&buffer, bytes.Join(rows[start:end], []byte("\n"))); err != nil {
				return err
			}
		}
	} else {
		for _, row := range rows {
			buffer.Write(row)
			buffer.WriteByte('\n')
		}
	}
	// Temp file lives beside the destination so rename is atomic on this volume.
	temp, err := os.CreateTemp(filepath.Dir(path), ".migrate-*")
	if err != nil {
		return err
	}
	name := temp.Name()
	if _, err := temp.Write(buffer.Bytes()); err != nil {
		temp.Close()
		os.Remove(name)
		return err
	}
	if err := temp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

func appendFrame(target *bytes.Buffer, body []byte) error {
	writer, err := zstd.NewWriter(target)
	if err != nil {
		return err
	}
	if _, err := writer.Write(body); err != nil {
		writer.Close()
		return err
	}
	if _, err := writer.Write([]byte("\n")); err != nil {
		writer.Close()
		return err
	}
	return writer.Close()
}

func copyFile(source, target string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	return os.WriteFile(target, data, 0o600)
}
