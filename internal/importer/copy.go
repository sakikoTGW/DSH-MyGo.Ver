package importer

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf16"

	"dsh-mygo/internal/sessionlog"
	"github.com/klauspost/compress/zstd"
)

// Item is one session chosen for import, with the project directory it belongs
// to and the home it came from. Plan supplies the cwd; the picker decides which
// sessions are ticked.
type Item struct {
	// Home is the source home root the session was read from.
	Home string
	// CWD is the project directory the session ran in.
	CWD string
	// TargetCWD is the directory the user chose when the source workspace no
	// longer exists. Empty keeps the original project path.
	TargetCWD string
	// ParentSession identifies a dependent log in an interactive import.
	ParentSession string
	Session
}

// Result reports what an import did.
type Result struct {
	// Copied is the number of session directories written.
	Copied int
	// Skipped is the number of sessions the target already had and this call
	// successfully repaired or confirmed.
	Skipped int
	// Children are included in the directory totals above, but are not
	// separate conversations in the desktop's import summary.
	CopiedChildren, SkippedChildren int
	// Attachments is the number of attachment objects copied.
	Attachments int
	// MissingAttachments counts unavailable references. Such a session is not
	// published as a new import; reimport leaves its existing history intact.
	MissingAttachments int
}

// Copy writes the chosen sessions into target. A new session is staged until
// its referenced attachments are available. Reimport repairs the target's own
// history without replacing it, including messages continued after import.
func Copy(ctx context.Context, items []Item, target string) (Result, error) {
	var result Result
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		copied, attachments, missing, err := copySession(item, target)
		result.Attachments += attachments
		result.MissingAttachments += missing
		if err != nil {
			return result, fmt.Errorf("导入会话 %s：%w", item.ID, err)
		}
		if copied {
			result.Copied++
			if item.ParentSession != "" {
				result.CopiedChildren++
			}
		} else {
			result.Skipped++
			if item.ParentSession != "" {
				result.SkippedChildren++
			}
		}
	}
	return result, nil
}

// sessionDir is where one session's directory lands in the target home.
func sessionDir(item Item, target string) string {
	cwd := item.CWD
	if item.TargetCWD != "" {
		cwd = item.TargetCWD
	}
	return filepath.Join(target, "sessions", projectKey(cwd), EncodeSegment(item.ID))
}

func copySession(item Item, target string) (bool, int, int, error) {
	dest := sessionDir(item, target)
	staging := ""
	if info, err := os.Lstat(dest); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return false, 0, 0, fmt.Errorf("target session is not a safe directory: %s", dest)
		}
		if source, statErr := os.Stat(item.Dir); statErr == nil && os.SameFile(source, info) {
			return false, 0, 0, fmt.Errorf("源会话与目标相同，请选择其他数据目录")
		}
		// Repair what the user actually owns now, not an older source snapshot.
		// A previous import may have left plaintext logs that make the kernel's
		// root-wide zstd encoding guard hide every session on every workspace.
		if err := normalizeSessionCompression(dest); err != nil {
			return false, 0, 0, fmt.Errorf("repair target session encoding: %w", err)
		}
		item.Dir = dest
	} else if !os.IsNotExist(err) {
		return false, 0, 0, err
	} else {
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return false, 0, 0, err
		}
		var err error
		staging, err = os.MkdirTemp(target, ".import-*")
		if err != nil {
			return false, 0, 0, err
		}
		defer os.RemoveAll(staging)
		if err := copyDir(item.Dir, staging); err != nil {
			return false, 0, 0, err
		}
		if item.TargetCWD != "" {
			if err := rewriteSessionCWD(staging, item.TargetCWD); err != nil {
				return false, 0, 0, fmt.Errorf("重定向会话工作区：%w", err)
			}
		}
		if err := normalizeSessionCompression(staging); err != nil {
			return false, 0, 0, err
		}
		// Finish compatibility checks before the Host can discover the new
		// log. Never rewrite a continued session merely because it was picked
		// again. Unconvertible facts retain the Host's own diagnostic.
		if path, _, _, err := newestLog(staging); err == nil {
			_, _ = sessionlog.MigrateCatalogFacts(path)
		}
		item.Dir = staging
	}
	attachments, missing, err := copyAttachments(item, target)
	if err == nil && missing > 0 {
		err = fmt.Errorf("%d 个附件缺失，请选择包含原附件的 home 后重试；会话未被覆盖", missing)
	}
	if err != nil {
		return false, attachments, missing, err
	}
	if staging == "" {
		return false, attachments, 0, nil
	}
	if err := os.Rename(staging, dest); err != nil {
		return false, attachments, 0, err
	}
	return true, attachments, 0, nil
}

func rewriteSessionCWD(dir, cwd string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	found := false
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if _, ok := logVersion(entry.Name()); !ok {
			continue
		}
		found = true
		if _, err := sessionlog.RewriteCWD(filepath.Join(dir, entry.Name()), cwd); err != nil {
			return fmt.Errorf("%s: %w", entry.Name(), err)
		}
	}
	if !found {
		return fmt.Errorf("session has no log generation")
	}
	return nil
}

// normalizeSessionCompression leaves a Session with one consistent physical
// encoding. The deployed kernel defaults to zstd and checks the entire sessions
// root for opposite-encoding generations before listing even unrelated Sessions.
func normalizeSessionCompression(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	type generation struct {
		version    int
		name       string
		compressed bool
	}
	var generations []generation
	encodingByVersion := make(map[int]bool)
	seenVersion := make(map[int]bool)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		version, ok := logVersion(entry.Name())
		if !ok {
			continue
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("session generation is not a regular file: %s", entry.Name())
		}
		compressed := strings.HasSuffix(entry.Name(), ".zstd")
		if seenVersion[version] && encodingByVersion[version] != compressed {
			return fmt.Errorf("session has conflicting encodings for generation %d", version)
		}
		seenVersion[version] = true
		encodingByVersion[version] = compressed
		generations = append(generations, generation{version: version, name: entry.Name(), compressed: compressed})
	}
	if len(generations) == 0 {
		return fmt.Errorf("imported session has no log generation")
	}
	// The official bundled kernel uses DEFAULT_COMPRESSION="zstd". It rejects
	// plaintext anywhere under the sessions root, even in an older generation.
	for _, gen := range generations {
		if gen.compressed {
			continue
		}
		if _, err := sessionlog.ReencodeZstd(filepath.Join(dir, gen.name)); err != nil {
			return fmt.Errorf("compress session log generation %d: %w", gen.version, err)
		}
	}
	return nil
}

// copyDir copies the files of one session directory. Generations coexist by
// design upstream, so every file is kept rather than only the newest.
func copyDir(from, to string) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		source := filepath.Join(from, entry.Name())
		destination := filepath.Join(to, entry.Name())
		if err := copyFile(source, destination); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(from, to string) error {
	info, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("source is not a regular file")
	}
	source, err := os.Open(from)
	if err != nil {
		return err
	}
	defer source.Close()
	// Reserve a unique file beside the target. A fixed ".partial" suffix can
	// itself be a legitimate attachment name, including a link to another file.
	destination, err := os.CreateTemp(filepath.Dir(to), ".import-*.partial")
	if err != nil {
		return err
	}
	staging := destination.Name()
	defer os.Remove(staging)
	_, copyErr := io.Copy(destination, source)
	closeErr := destination.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return err
	}
	return os.Rename(staging, to)
}

var attachmentID = regexp.MustCompile(`sha256:([0-9a-f]{64})`)

// copyAttachments copies the attachment objects the session's logs reference.
// Images live in objects/, ordinary files in file-objects/ with a named alias
// under files/<prefix>/<sha>/<name>; all three have to travel or the session
// opens with missing media.
func copyAttachments(item Item, target string) (int, int, error) {
	refs, err := attachmentRefs(item.Dir)
	if err != nil {
		return 0, 0, err
	}
	copied, missing := 0, 0
	for _, hash := range refs {
		prefix := hash[:2]
		available := false
		for _, rel := range []string{
			filepath.Join("attachments", "v1", "objects", prefix, hash),
			filepath.Join("attachments", "v1", "file-objects", prefix, hash),
		} {
			found, newly, err := copyPathIfExists(item.Home, target, rel)
			if err != nil {
				return copied, missing, err
			}
			if found {
				// Available counts the target having the object, whether this
				// run copied it or another session already did.
				available = true
			}
			if newly {
				copied++
			}
		}
		found, newly, err := copyTreeIfExists(item.Home, target, filepath.Join("attachments", "v1", "files", prefix, hash))
		if err != nil {
			return copied, missing, err
		}
		if found {
			available = true
		}
		if newly {
			copied++
		}
		if !available {
			missing++
		}
	}
	return copied, missing, nil
}

// copyPathIfExists reports whether the object is available in the target after
// the call and whether this call copied it.
func copyPathIfExists(sourceHome, target, rel string) (available, copied bool, err error) {
	dest := filepath.Join(target, rel)
	if info, statErr := os.Lstat(dest); statErr == nil {
		if !info.Mode().IsRegular() {
			return false, false, fmt.Errorf("target attachment object is not a regular file: %s", dest)
		}
		return true, false, nil
	} else if !os.IsNotExist(statErr) {
		return false, false, statErr
	}
	source := filepath.Join(sourceHome, rel)
	info, statErr := os.Lstat(source)
	if os.IsNotExist(statErr) {
		return false, false, nil
	}
	if statErr != nil {
		return false, false, statErr
	}
	if !info.Mode().IsRegular() {
		return false, false, nil
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return false, false, err
	}
	if err := copyFile(source, dest); err != nil {
		return false, false, err
	}
	return true, true, nil
}

// copyTreeIfExists copies a name-alias directory, keeping every name that points
// at the object, and reports availability the same way.
func copyTreeIfExists(sourceHome, target, rel string) (available, copied bool, err error) {
	source := filepath.Join(sourceHome, rel)
	info, statErr := os.Lstat(source)
	if os.IsNotExist(statErr) {
		return false, false, nil
	}
	if statErr != nil {
		return false, false, statErr
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return false, false, fmt.Errorf("source attachment tree is not a regular directory: %s", source)
	}
	dest := filepath.Join(target, rel)
	err = filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, relErr := filepath.Rel(source, path)
		if relErr != nil {
			return relErr
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return infoErr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		if info.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		to := filepath.Join(dest, relative)
		if existing, statErr := os.Lstat(to); statErr == nil {
			if !existing.Mode().IsRegular() {
				return fmt.Errorf("target attachment is not a regular file: %s", to)
			}
			available = true
			return nil
		} else if !os.IsNotExist(statErr) {
			return statErr
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := copyFile(path, to); err != nil {
			return err
		}
		copied = true
		available = true
		return nil
	})
	return available, copied, err
}

// attachmentRefs collects the distinct attachment ids in every log of a session
// directory.
func attachmentRefs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	var refs []string
	for _, entry := range entries {
		if _, ok := logVersion(entry.Name()); !ok || entry.IsDir() {
			continue
		}
		found, err := refsInLog(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		for _, hash := range found {
			if _, ok := seen[hash]; ok {
				continue
			}
			seen[hash] = struct{}{}
			refs = append(refs, hash)
		}
	}
	return refs, nil
}

// refsInLog collects the attachment ids in one log. Lines are read in chunks
// with a cap: a single enormous event must not be buffered whole, and an error
// from the decoder is reported rather than silently ending the scan early.
func refsInLog(logPath string) ([]string, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var reader io.Reader = file
	if strings.HasSuffix(logPath, ".zstd") {
		decoder, err := zstd.NewReader(reader)
		if err != nil {
			return nil, err
		}
		defer decoder.Close()
		reader = decoder
	}

	const lineCap = sessionlog.MaxRowBytes
	found := make([]string, 0, 4)
	lines := 0
	buffered := bufio.NewReaderSize(reader, 256<<10)
	var line []byte
	oversized := false
	for {
		chunk, readErr := buffered.ReadSlice('\n')
		if !oversized {
			if len(line)+len(chunk) > lineCap {
				oversized = true
				line = nil
			} else {
				line = append(line, chunk...)
			}
		}
		if errors.Is(readErr, bufio.ErrBufferFull) {
			continue
		}
		if !oversized && len(line) > 0 {
			lines++
			var value any
			if json.Unmarshal(line, &value) == nil {
				found = append(found, referencesInValue(value, false)...)
			}
		}
		if oversized {
			return found, fmt.Errorf("session log contains a line larger than %d bytes; attachment verification is incomplete", lineCap)
		}
		line = line[:0]
		oversized = false
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			// A damaged tail is what a crashed session looks like; the Host
			// tolerates it, so refs found before the damage are kept. Damage
			// before a single line means the log itself is unreadable.
			if lines == 0 {
				return found, readErr
			}
			break
		}
	}
	return found, nil
}

func referencesInValue(value any, legacy bool) []string {
	var refs []string
	switch value := value.(type) {
	case map[string]any:
		for key, child := range value {
			if key == "attachmentId" {
				if id, ok := child.(string); ok && len(id) == 71 && attachmentID.MatchString(id) {
					refs = append(refs, id[7:])
				}
				continue
			}
			refs = append(refs, referencesInValue(child, key == "attachments")...)
		}
	case []any:
		for _, child := range value {
			refs = append(refs, referencesInValue(child, legacy)...)
		}
	case string:
		if legacy && len(value) == 71 && attachmentID.MatchString(value) {
			refs = append(refs, value[7:])
		}
	}
	return refs
}

// EncodeSegment escapes a session id into one safe path segment, mirroring the
// upstream store: [A-Za-z0-9._-] stays literal and every other UTF-16 code unit
// becomes ~XXXX. Working in code units matters: a non-BMP character is two
// units and therefore two escapes, exactly like the TypeScript encoder.
func EncodeSegment(raw string) string {
	if raw == "" {
		return ""
	}
	if raw == "." {
		return "~002E"
	}
	if raw == ".." {
		return "~002E~002E"
	}
	var out strings.Builder
	for _, unit := range utf16.Encode([]rune(raw)) {
		if safeUnit(unit) {
			out.WriteByte(byte(unit))
			continue
		}
		fmt.Fprintf(&out, "~%04X", unit)
	}
	return out.String()
}

// safeUnit reports a code unit the upstream encoder leaves literal. ~ is
// escaped too, so a literal tilde can never be confused with an escape.
func safeUnit(unit uint16) bool {
	return unit != '~' && (unit == '.' || unit == '_' || unit == '-' ||
		(unit >= '0' && unit <= '9') || (unit >= 'A' && unit <= 'Z') || (unit >= 'a' && unit <= 'z'))
}
