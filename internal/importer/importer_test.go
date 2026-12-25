package importer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

const (
	sessionA = "11111111-1111-1111-1111-111111111111"
	sessionB = "22222222-2222-2222-2222-222222222222"
	sessionC = "33333333-3333-3333-3333-333333333333"
	sessionD = "44444444-4444-4444-4444-444444444444"
)

func writeFile(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeZstd(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer, err := zstd.NewWriter(file)
	if err != nil {
		file.Close()
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(content)); err != nil {
		writer.Close()
		file.Close()
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestScanHomeReadsWorkspacesAndSessions(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "sessions", "--E-Anonbot--", sessionA, "session.v4.jsonl.zstd"), 12)
	writeFile(t, filepath.Join(root, "sessions", "--E-Anonbot--", sessionB, "session.v2.jsonl.zstd"), 5)
	writeFile(t, filepath.Join(root, "sessions", "--E-Anonbot--", sessionB, "session.v3.jsonl"), 7)
	writeFile(t, filepath.Join(root, "sessions", "--E-~6982~7387~7684~8BBA--", sessionC, "session.v1.jsonl.zstd"), 3)
	writeFile(t, filepath.Join(root, "sessions", "_no-cwd", sessionD, "session.jsonl"), 1)
	// Noise: a loose file, and a project directory whose session has no log.
	writeFile(t, filepath.Join(root, "sessions", "README.txt"), 1)
	if err := os.MkdirAll(filepath.Join(root, "sessions", "--E-Broken--", sessionA), 0o755); err != nil {
		t.Fatal(err)
	}

	home, err := ScanHome(root)
	if err != nil {
		t.Fatalf("ScanHome: %v", err)
	}
	if home.Sessions != 4 {
		t.Fatalf("sessions = %d, want 4", home.Sessions)
	}
	if len(home.Workspaces) != 3 {
		t.Fatalf("workspaces = %d, want 3 (%v)", len(home.Workspaces), keys(home.Workspaces))
	}
	want := []string{"--E-Anonbot--", "--E-~6982~7387~7684~8BBA--", "_no-cwd"}
	for i, key := range want {
		if home.Workspaces[i].Key != key {
			t.Fatalf("workspace %d = %q, want %q", i, home.Workspaces[i].Key, key)
		}
	}
	if got, want := home.Workspaces[1].Label, "E-概率的论"; got != want {
		t.Fatalf("decoded label = %q, want %q", got, want)
	}

	anonbot := home.Workspaces[0]
	if len(anonbot.Sessions) != 2 {
		t.Fatalf("anonbot sessions = %d, want 2", len(anonbot.Sessions))
	}
	newest := anonbot.Sessions[1]
	if got, want := filepath.Base(newest.Log), "session.v3.jsonl"; got != want {
		t.Fatalf("newest log = %q, want %q", got, want)
	}
	if newest.Bytes != 7 {
		t.Fatalf("newest bytes = %d, want 7", newest.Bytes)
	}
}

func keys(workspaces []Workspace) []string {
	out := make([]string, 0, len(workspaces))
	for _, workspace := range workspaces {
		out = append(out, workspace.Key)
	}
	return out
}

func TestScanHomeWithoutSessionsIsEmptyNotAnError(t *testing.T) {
	home, err := ScanHome(t.TempDir())
	if err != nil {
		t.Fatalf("ScanHome: %v", err)
	}
	if home.Sessions != 0 || len(home.Workspaces) != 0 {
		t.Fatalf("empty home = %+v, want no assets", home)
	}
}

func TestHomeSourceSkipsMissingRoots(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "sessions", "--E-Anonbot--", sessionA, "session.v4.jsonl.zstd"), 4)
	source := HomeSource{
		IDName:    "dsh-home",
		LabelName: "DSH home",
		Roots:     []string{filepath.Join(root, "missing"), root},
	}
	homes, err := source.Discover()
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(homes) != 1 || homes[0].Sessions != 1 {
		t.Fatalf("homes = %+v, want one home with one session", homes)
	}
}

func TestProjectKeyMatchesUpstream(t *testing.T) {
	cases := map[string]string{
		`E:\Anonbot`:      "--E-Anonbot--",
		`E:\概率的论`:         "--E-~6982~7387~7684~8BBA--",
		`C:\Users\Sample`: "--C-Users-Sample--",
		`/home/me/x-y`:    "--home-me-x-y--",
	}
	for cwd, want := range cases {
		if got := ProjectKey(cwd); got != want {
			t.Fatalf("ProjectKey(%q) = %q, want %q", cwd, got, want)
		}
	}
	if got := ProjectKey(""); got != "_no-cwd" {
		t.Fatalf("ProjectKey(empty) = %q, want _no-cwd", got)
	}
}

func TestProjectKeyTruncatesLikeTheHost(t *testing.T) {
	// 250 safe characters then one escaped character: the 251-character cut the
	// upstream makes lands inside "~6982", and the key must follow it exactly.
	cwd := "/" + strings.Repeat("a", 250) + "概"
	want := "--" + strings.Repeat("a", 250) + "~--"
	if got := ProjectKey(cwd); got != want {
		t.Fatalf("ProjectKey(long) = %q, want %q", got, want)
	}
}

func TestProjectKeyEscapesATilde(t *testing.T) {
	if got, want := ProjectKey(`E:\a~b`), "--E-a~007Eb--"; got != want {
		t.Fatalf("ProjectKey = %q, want %q", got, want)
	}
	if got, want := EncodeSegment("a~b"), "a~007Eb"; got != want {
		t.Fatalf("EncodeSegment = %q, want %q", got, want)
	}
}

func TestEncodeSegmentHandlesNonBMPCharacters(t *testing.T) {
	raw := "id-😀"
	encoded := EncodeSegment(raw)
	if want := "id-~D83D~DE00"; encoded != want {
		t.Fatalf("EncodeSegment = %q, want %q", encoded, want)
	}
	if got := DecodeSegment(encoded); got != raw {
		t.Fatalf("round trip = %q, want %q", got, raw)
	}
}

func TestDecodeSegment(t *testing.T) {
	cases := map[string]string{
		"session-abc":  "session-abc",
		"~002E":        ".",
		"~002E~002E":   "..",
		"~6982~7387":   "概率",
		"plain~nothex": "plain~nothex",
	}
	for encoded, want := range cases {
		if got := DecodeSegment(encoded); got != want {
			t.Fatalf("DecodeSegment(%q) = %q, want %q", encoded, got, want)
		}
	}
}

// mapReader answers from a fixed table: the header of a log the table does not
// name is unavailable, which is how Plan treats an unreadable workspace.
type mapReader struct {
	headers map[string]Header
}

func (m mapReader) ReadHeader(_ context.Context, logPath string) (Header, error) {
	header, ok := m.headers[logPath]
	if !ok {
		return Header{}, errors.New("no header")
	}
	return header, nil
}

type countingBatchReader struct {
	mapReader
	calls int
}

func (c *countingBatchReader) ReadHeaders(_ context.Context, logs []string) (map[string]Header, error) {
	c.calls++
	found := make(map[string]Header, len(logs))
	for _, logPath := range logs {
		if header, ok := c.headers[logPath]; ok {
			found[logPath] = header
		}
	}
	return found, nil
}

func scanTwoHomes(t *testing.T) (Home, Home) {
	t.Helper()
	first := t.TempDir()
	second := t.TempDir()
	writeFile(t, filepath.Join(first, "sessions", "--E-Anonbot--", sessionA, "session.v4.jsonl.zstd"), 4)
	writeFile(t, filepath.Join(second, "sessions", "--E-Anonbot--", sessionB, "session.v4.jsonl.zstd"), 4)
	homeOne, err := ScanHome(first)
	if err != nil {
		t.Fatal(err)
	}
	homeTwo, err := ScanHome(second)
	if err != nil {
		t.Fatal(err)
	}
	return homeOne, homeTwo
}

func TestPlanMergesTheSameCwdAcrossHomes(t *testing.T) {
	homeOne, homeTwo := scanTwoHomes(t)
	reader := mapReader{headers: map[string]Header{
		homeOne.Workspaces[0].Sessions[0].Log: {CWD: `E:\Anonbot`},
		homeTwo.Workspaces[0].Sessions[0].Log: {CWD: `e:\anonbot`},
	}}
	projects := Plan(context.Background(), []Home{homeOne, homeTwo}, reader)
	if len(projects) != 1 {
		t.Fatalf("projects = %d, want one merged project", len(projects))
	}
	if projects[0].Key != `E:\Anonbot` {
		t.Fatalf("key = %q", projects[0].Key)
	}
	if len(projects[0].Sessions) != 2 {
		t.Fatalf("sessions = %d, want 2", len(projects[0].Sessions))
	}
}

func TestPlanKeepsUnresolvedWorkspacesApart(t *testing.T) {
	homeOne, homeTwo := scanTwoHomes(t)
	projects := Plan(context.Background(), []Home{homeOne, homeTwo}, mapReader{})
	if len(projects) != 2 {
		t.Fatalf("projects = %d, want 2", len(projects))
	}
	for _, project := range projects {
		if project.CWD != "" {
			t.Fatalf("unresolved project claims a cwd: %+v", project)
		}
	}
}

func TestPlanReadsEveryHeaderInOneBatch(t *testing.T) {
	homeOne, homeTwo := scanTwoHomes(t)
	reader := &countingBatchReader{mapReader: mapReader{headers: map[string]Header{
		homeOne.Workspaces[0].Sessions[0].Log: {CWD: `E:\Anonbot`},
		homeTwo.Workspaces[0].Sessions[0].Log: {CWD: `E:\Anonbot`},
	}}}
	projects := Plan(context.Background(), []Home{homeOne, homeTwo}, reader)
	if reader.calls != 1 {
		t.Fatalf("batch calls = %d, want 1", reader.calls)
	}
	if len(projects) != 1 || len(projects[0].Sessions) != 2 {
		t.Fatalf("projects = %+v, want one merged project with two sessions", projects)
	}
}

func TestLogHeadersReadsZstdAndPlainLogs(t *testing.T) {
	root := t.TempDir()
	headerLine := `{"type":"session","version":4,"id":"s-1","createdAt":1793995574878,"cwd":"E:\\Anonbot"}`
	zstdPath := filepath.Join(root, "session.v4.jsonl.zstd")
	writeZstd(t, zstdPath, headerLine+"\n"+`{"type":"user/message"}`+"\n")
	plainPath := filepath.Join(root, "session.v9.jsonl")
	if err := os.WriteFile(plainPath, []byte(headerLine+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	reader := LogHeaders{}
	for _, logPath := range []string{zstdPath, plainPath} {
		header, err := reader.ReadHeader(context.Background(), logPath)
		if err != nil {
			t.Fatalf("ReadHeader(%s): %v", filepath.Base(logPath), err)
		}
		if header.CWD != `E:\Anonbot` || header.ID != "s-1" || header.Version != 4 {
			t.Fatalf("header = %+v", header)
		}
		if header.CreatedAt.IsZero() {
			t.Fatal("createdAt was not decoded")
		}
	}

	headers, err := reader.ReadHeaders(context.Background(), []string{zstdPath, plainPath, filepath.Join(root, "missing.jsonl")})
	if err != nil {
		t.Fatalf("ReadHeaders: %v", err)
	}
	if len(headers) != 2 {
		t.Fatalf("headers = %d, want 2 (the missing log is skipped)", len(headers))
	}
}

func TestLogHeadersRejectsANonSessionLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.v1.jsonl")
	if err := os.WriteFile(path, []byte(`{"type":"tool/result"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (LogHeaders{}).ReadHeader(context.Background(), path); err == nil {
		t.Fatal("a non-session first line must not decode as a header")
	}
}

func TestLogHeadersReadsTheTitleEvent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.v4.jsonl.zstd")
	header := `{"type":"session","version":4,"id":"s-1","cwd":"E:\\Anonbot"}`
	writeZstd(t, path, header+"\n"+
		`{"type":"user/message","data":{"text":"hi"}}`+"\n"+
		`{"type":"session/title","data":{"title":"修导入窗","source":{"kind":"fallback"}}}`+"\n")

	info, err := (LogHeaders{}).ReadSessionInfo(context.Background(), path)
	if err != nil {
		t.Fatalf("ReadSessionInfo: %v", err)
	}
	if info.Title != "修导入窗" {
		t.Fatalf("title = %q", info.Title)
	}
	if info.Header.CWD != `E:\Anonbot` {
		t.Fatalf("header cwd = %q", info.Header.CWD)
	}
}

func TestCopyImportsSessionsAndTheirAttachments(t *testing.T) {
	source := t.TempDir()
	target := t.TempDir()
	hash := strings.Repeat("ab", 32)
	header := `{"type":"session","version":4,"id":"` + sessionA + `","createdAt":1793995574878,"cwd":"E:\\Anonbot"}`
	writeZstd(t, filepath.Join(source, "sessions", "--E-Anonbot--", sessionA, "session.v4.jsonl.zstd"),
		header+"\n"+`{"type":"user/message","data":{"attachments":["sha256:`+hash+`"]}}`+"\n")
	writeFile(t, filepath.Join(source, "attachments", "v1", "objects", hash[:2], hash), 8)

	home, err := ScanHome(source)
	if err != nil {
		t.Fatal(err)
	}
	session := home.Workspaces[0].Sessions[0]
	item := Item{Home: source, CWD: `E:\Anonbot`, Session: session}

	result, err := Copy(context.Background(), []Item{item}, target)
	if err != nil {
		t.Fatalf("Copy: %v", err)
	}
	if result.Copied != 1 || result.Skipped != 0 || result.Attachments != 1 || result.MissingAttachments != 0 {
		t.Fatalf("result = %+v", result)
	}
	imported := filepath.Join(target, "sessions", ProjectKey(`E:\Anonbot`), EncodeSegment(sessionA), "session.v4.jsonl.zstd")
	if _, err := os.Stat(imported); err != nil {
		t.Fatalf("imported log: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "attachments", "v1", "objects", hash[:2], hash)); err != nil {
		t.Fatalf("imported attachment: %v", err)
	}

	again, err := Copy(context.Background(), []Item{item}, target)
	if err != nil {
		t.Fatalf("Copy again: %v", err)
	}
	if again.Copied != 0 || again.Skipped != 1 {
		t.Fatalf("second copy = %+v, want the session skipped", again)
	}
}

func TestCopyDoesNotTreatNonRegularAttachmentObjectAsAvailable(t *testing.T) {
	source := t.TempDir()
	target := t.TempDir()
	hash := strings.Repeat("d2", 32)
	header := `{"type":"session","version":4,"id":"` + sessionB + `","cwd":"E:\\Anonbot"}`
	writeZstd(t, filepath.Join(source, "sessions", "--E-Anonbot--", sessionB, "session.v4.jsonl.zstd"),
		header+"\n"+`{"type":"user/message","data":{"attachments":["sha256:`+hash+`"]}}`+"\n")
	writeFile(t, filepath.Join(source, "attachments", "v1", "objects", hash[:2], hash), 12)
	object := filepath.Join(target, "attachments", "v1", "objects", hash[:2], hash)
	if err := os.MkdirAll(object, 0o755); err != nil {
		t.Fatal(err)
	}

	home, err := ScanHome(source)
	if err != nil {
		t.Fatal(err)
	}
	item := Item{Home: source, CWD: `E:\Anonbot`, Session: home.Workspaces[0].Sessions[0]}
	if _, err := Copy(context.Background(), []Item{item}, target); err == nil {
		t.Fatal("a directory at an attachment-object path must fail instead of claiming the object is available")
	}
	if _, err := os.Stat(sessionDir(item, target)); !os.IsNotExist(err) {
		t.Fatalf("session was published with an unusable attachment object: %v", err)
	}
}

func TestCopyReportsMissingAttachments(t *testing.T) {
	source := t.TempDir()
	target := t.TempDir()
	hash := strings.Repeat("cd", 32)
	header := `{"type":"session","version":4,"id":"` + sessionB + `","cwd":"E:\\Anonbot"}`
	writeZstd(t, filepath.Join(source, "sessions", "--E-Anonbot--", sessionB, "session.v4.jsonl.zstd"),
		header+"\n"+`{"type":"user/message","data":{"attachments":["sha256:`+hash+`"]}}`+"\n")

	home, err := ScanHome(source)
	if err != nil {
		t.Fatal(err)
	}
	result, err := Copy(context.Background(), []Item{{Home: source, CWD: `E:\Anonbot`, Session: home.Workspaces[0].Sessions[0]}}, target)
	if err == nil {
		t.Fatal("missing attachments must block a new session import")
	}
	if result.Copied != 0 || result.MissingAttachments != 1 {
		t.Fatalf("result = %+v, want no published session and the object reported missing", result)
	}
	if _, err := os.Stat(filepath.Join(target, "sessions", ProjectKey(`E:\Anonbot`), sessionB)); !os.IsNotExist(err) {
		t.Fatalf("incomplete session was published: %v", err)
	}
}

func TestCopyReportsEmptyAttachmentAliasAsMissing(t *testing.T) {
	source := t.TempDir()
	target := t.TempDir()
	hash := strings.Repeat("d1", 32)
	header := `{"type":"session","version":4,"id":"` + sessionB + `","cwd":"E:\\Anonbot"}`
	writeZstd(t, filepath.Join(source, "sessions", "--E-Anonbot--", sessionB, "session.v4.jsonl.zstd"),
		header+"\n"+`{"type":"user/message","data":{"attachments":["sha256:`+hash+`"]}}`+"\n")
	if err := os.MkdirAll(filepath.Join(source, "attachments", "v1", "files", hash[:2], hash), 0o755); err != nil {
		t.Fatal(err)
	}

	home, err := ScanHome(source)
	if err != nil {
		t.Fatal(err)
	}
	result, err := Copy(context.Background(), []Item{{Home: source, CWD: `E:\Anonbot`, Session: home.Workspaces[0].Sessions[0]}}, target)
	if err == nil {
		t.Fatal("an unavailable attachment must block a new session import")
	}
	if result.MissingAttachments != 1 || result.Attachments != 0 {
		t.Fatalf("result = %+v, want the empty alias reported missing", result)
	}
}

func TestCopyCarriesFileAttachmentsAndTheirNames(t *testing.T) {
	source := t.TempDir()
	target := t.TempDir()
	hash := strings.Repeat("1f", 32)
	header := `{"type":"session","version":4,"id":"` + sessionD + `","cwd":"E:\\Anonbot"}`
	writeZstd(t, filepath.Join(source, "sessions", "--E-Anonbot--", sessionD, "session.v4.jsonl.zstd"),
		header+"\n"+`{"type":"user/message","data":{"attachments":["sha256:`+hash+`"]}}`+"\n")
	writeFile(t, filepath.Join(source, "attachments", "v1", "file-objects", hash[:2], hash), 12)
	writeFile(t, filepath.Join(source, "attachments", "v1", "files", hash[:2], hash, "report.pdf"), 12)

	home, err := ScanHome(source)
	if err != nil {
		t.Fatal(err)
	}
	result, err := Copy(context.Background(), []Item{{Home: source, CWD: `E:\Anonbot`, Session: home.Workspaces[0].Sessions[0]}}, target)
	if err != nil {
		t.Fatalf("Copy: %v", err)
	}
	if result.MissingAttachments != 0 || result.Attachments == 0 {
		t.Fatalf("result = %+v, want the file attachment copied", result)
	}
	for _, rel := range []string{
		filepath.Join("attachments", "v1", "file-objects", hash[:2], hash),
		filepath.Join("attachments", "v1", "files", hash[:2], hash, "report.pdf"),
	} {
		if _, err := os.Stat(filepath.Join(target, rel)); err != nil {
			t.Fatalf("%s: %v", rel, err)
		}
	}
}

func TestCopyDoesNotFollowSymlinkedAttachmentObjects(t *testing.T) {
	source := t.TempDir()
	target := t.TempDir()
	outside := filepath.Join(t.TempDir(), "private.txt")
	if err := os.WriteFile(outside, []byte("private data"), 0o644); err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("a1", 32)
	header := `{"type":"session","version":4,"id":"` + sessionA + `","cwd":"E:\\Anonbot"}`
	writeZstd(t, filepath.Join(source, "sessions", "--E-Anonbot--", sessionA, "session.v4.jsonl.zstd"),
		header+"\n"+`{"type":"user/message","data":{"attachments":["sha256:`+hash+`"]}}`+"\n")
	object := filepath.Join(source, "attachments", "v1", "objects", hash[:2], hash)
	if err := os.MkdirAll(filepath.Dir(object), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, object); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}

	home, err := ScanHome(source)
	if err != nil {
		t.Fatal(err)
	}
	result, err := Copy(context.Background(), []Item{{Home: source, CWD: `E:\Anonbot`, Session: home.Workspaces[0].Sessions[0]}}, target)
	if err == nil {
		t.Fatal("an unavailable attachment must block a new session import")
	}
	if result.MissingAttachments != 1 || result.Attachments != 0 {
		t.Fatalf("result = %+v, want the symlinked object reported missing and not copied", result)
	}
	copied := filepath.Join(target, "attachments", "v1", "objects", hash[:2], hash)
	if _, err := os.Lstat(copied); !os.IsNotExist(err) {
		t.Fatalf("symlink target data was imported: %v", err)
	}
}

func TestCopyDoesNotFollowSymlinkedAttachmentAliases(t *testing.T) {
	source := t.TempDir()
	target := t.TempDir()
	outside := filepath.Join(t.TempDir(), "private.txt")
	if err := os.WriteFile(outside, []byte("private data"), 0o644); err != nil {
		t.Fatal(err)
	}
	hash := strings.Repeat("a2", 32)
	header := `{"type":"session","version":4,"id":"` + sessionB + `","cwd":"E:\\Anonbot"}`
	writeZstd(t, filepath.Join(source, "sessions", "--E-Anonbot--", sessionB, "session.v4.jsonl.zstd"),
		header+"\n"+`{"type":"user/message","data":{"attachments":["sha256:`+hash+`"]}}`+"\n")
	aliasDir := filepath.Join(source, "attachments", "v1", "files", hash[:2], hash)
	if err := os.MkdirAll(aliasDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(aliasDir, "private.txt")); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}

	home, err := ScanHome(source)
	if err != nil {
		t.Fatal(err)
	}
	result, err := Copy(context.Background(), []Item{{Home: source, CWD: `E:\Anonbot`, Session: home.Workspaces[0].Sessions[0]}}, target)
	if err == nil {
		t.Fatal("an unavailable attachment must block a new session import")
	}
	if result.MissingAttachments != 1 || result.Attachments != 0 {
		t.Fatalf("result = %+v, want the symlinked alias reported missing and not copied", result)
	}
	copied := filepath.Join(target, "attachments", "v1", "files", hash[:2], hash, "private.txt")
	if _, err := os.Lstat(copied); !os.IsNotExist(err) {
		t.Fatalf("symlink target data was imported: %v", err)
	}
}

func TestCopyDoesNotReportASharedAttachmentMissing(t *testing.T) {
	source := t.TempDir()
	target := t.TempDir()
	hash := strings.Repeat("2c", 32)
	writeFile(t, filepath.Join(source, "attachments", "v1", "objects", hash[:2], hash), 6)
	for _, id := range []string{sessionA, sessionB} {
		header := `{"type":"session","version":4,"id":"` + id + `","cwd":"E:\\Anonbot"}`
		writeZstd(t, filepath.Join(source, "sessions", "--E-Anonbot--", id, "session.v4.jsonl.zstd"),
			header+"\n"+`{"type":"user/message","data":{"attachments":["sha256:`+hash+`"]}}`+"\n")
	}
	home, err := ScanHome(source)
	if err != nil {
		t.Fatal(err)
	}

	items := make([]Item, 0, 2)
	for _, session := range home.Workspaces[0].Sessions {
		items = append(items, Item{Home: source, CWD: `E:\Anonbot`, Session: session})
	}
	result, err := Copy(context.Background(), items, target)
	if err != nil {
		t.Fatalf("Copy: %v", err)
	}
	if result.Copied != 2 || result.MissingAttachments != 0 {
		t.Fatalf("result = %+v, want both sessions imported with no missing attachment", result)
	}
	if result.Attachments != 1 {
		t.Fatalf("attachments copied = %d, want 1 (the second session reuses it)", result.Attachments)
	}
}

func TestCopyRollsBackTheSessionWhenAttachmentsFail(t *testing.T) {
	source := t.TempDir()
	target := t.TempDir()
	hash := strings.Repeat("ef", 32)
	header := `{"type":"session","version":4,"id":"` + sessionC + `","cwd":"E:\\Anonbot"}`
	writeZstd(t, filepath.Join(source, "sessions", "--E-Anonbot--", sessionC, "session.v4.jsonl.zstd"),
		header+"\n"+`{"type":"user/message","data":{"attachments":["sha256:`+hash+`"]}}`+"\n")
	writeFile(t, filepath.Join(source, "attachments", "v1", "objects", hash[:2], hash), 8)
	// A file where the target needs a directory makes the attachment copy fail.
	if err := os.WriteFile(filepath.Join(target, "attachments"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	home, err := ScanHome(source)
	if err != nil {
		t.Fatal(err)
	}
	item := Item{Home: source, CWD: `E:\Anonbot`, Session: home.Workspaces[0].Sessions[0]}
	if _, err := Copy(context.Background(), []Item{item}, target); err == nil {
		t.Fatal("an attachment failure must be reported")
	}
	if _, err := os.Stat(sessionDir(item, target)); !os.IsNotExist(err) {
		t.Fatalf("session was published despite the attachment failure: %v", err)
	}
}

// TestCopyDoesNotClobberASessionNamedLikeStaging covers the collision the first
// implementation had: a session id may contain dots, so "foo.partial" is a
// legitimate session directory and must survive importing "foo".
// TestCopyHealsAMissingAttachmentOnReimport covers the crash window: a session
// published without its attachments must not stay broken forever because every
// later run skips it.
func TestCopyHealsAMissingAttachmentOnReimport(t *testing.T) {
	source := t.TempDir()
	target := t.TempDir()
	hash := strings.Repeat("3d", 32)
	header := `{"type":"session","version":4,"id":"` + sessionB + `","cwd":"E:\\Anonbot"}`
	writeZstd(t, filepath.Join(source, "sessions", "--E-Anonbot--", sessionB, "session.v4.jsonl.zstd"),
		header+"\n"+`{"type":"user/message","data":{"attachments":["sha256:`+hash+`"]}}`+"\n")
	writeFile(t, filepath.Join(source, "attachments", "v1", "objects", hash[:2], hash), 7)

	home, err := ScanHome(source)
	if err != nil {
		t.Fatal(err)
	}
	item := Item{Home: source, CWD: `E:\Anonbot`, Session: home.Workspaces[0].Sessions[0]}
	if _, err := Copy(context.Background(), []Item{item}, target); err != nil {
		t.Fatalf("first Copy: %v", err)
	}
	object := filepath.Join(target, "attachments", "v1", "objects", hash[:2], hash)
	if err := os.Remove(object); err != nil {
		t.Fatal(err)
	}

	again, err := Copy(context.Background(), []Item{item}, target)
	if err != nil {
		t.Fatalf("second Copy: %v", err)
	}
	if again.Skipped != 1 || again.Attachments != 1 {
		t.Fatalf("second copy = %+v, want the session skipped and its attachment restored", again)
	}
	if _, err := os.Stat(object); err != nil {
		t.Fatalf("attachment not restored: %v", err)
	}
}

func TestCopyDoesNotClobberASessionNamedLikeStaging(t *testing.T) {
	source := t.TempDir()
	target := t.TempDir()
	writeZstd(t, filepath.Join(source, "sessions", "--E-Anonbot--", sessionD, "session.v4.jsonl.zstd"),
		`{"type":"session","version":4,"id":"`+sessionD+`","cwd":"E:\\Anonbot"}`+"\n")
	victim := filepath.Join(target, "sessions", ProjectKey(`E:\Anonbot`), sessionD+".partial")
	writeFile(t, filepath.Join(victim, "session.v4.jsonl.zstd"), 9)

	home, err := ScanHome(source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Copy(context.Background(), []Item{{Home: source, CWD: `E:\Anonbot`, Session: home.Workspaces[0].Sessions[0]}}, target); err != nil {
		t.Fatalf("Copy: %v", err)
	}
	if info, err := os.Stat(filepath.Join(victim, "session.v4.jsonl.zstd")); err != nil || info.Size() != 9 {
		t.Fatalf("the neighbouring session was touched: %v", err)
	}
}

func TestCopyLeavesNoStagingBehind(t *testing.T) {
	source := t.TempDir()
	target := t.TempDir()
	writeZstd(t, filepath.Join(source, "sessions", "--E-Anonbot--", sessionA, "session.v4.jsonl.zstd"),
		`{"type":"session","version":4,"id":"`+sessionA+`","cwd":"E:\\Anonbot"}`+"\n")
	home, err := ScanHome(source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Copy(context.Background(), []Item{{Home: source, CWD: `E:\Anonbot`, Session: home.Workspaces[0].Sessions[0]}}, target); err != nil {
		t.Fatalf("Copy: %v", err)
	}
	err = filepath.WalkDir(target, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if strings.HasPrefix(entry.Name(), ".import-") {
			t.Fatalf("staging left behind: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk: %v", err)
	}
}

func TestProbeVersionsFindsHeaderAndCatalog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.v4.jsonl.zstd")
	header := `{"type":"session","version":4,"id":"s-1","cwd":"E:\\Anonbot"}`
	catalog := `{"type":"subagent/catalog","seq":96,"data":{"version":3,"childId":"c1","mode":"continuable"}}`
	writeZstd(t, path, header+"\n"+`{"type":"user/message","data":{}}`+"\n"+catalog+"\n")

	versions, err := ProbeVersions(context.Background(), path)
	if err != nil {
		t.Fatalf("ProbeVersions: %v", err)
	}
	if versions.Header != 4 || versions.Catalog != 3 || !versions.Complete {
		t.Fatalf("versions = %+v, want header 4 catalog 3 complete", versions)
	}
}

func TestAssessFlagsOnlyANewerFormat(t *testing.T) {
	// Catalog 3 is a historical format the stable runtime still migrates; only a
	// catalog the runtime is older than is a risk.
	if _, bad := Assess(Versions{Header: 4, Catalog: 3}, "log", 0, 4); bad {
		t.Fatal("an older catalog must not be flagged")
	}
	if _, bad := Assess(Versions{Header: 4, Catalog: 4}, "log", 0, 4); bad {
		t.Fatal("a matching catalog must not be flagged")
	}
	if risk, bad := Assess(Versions{Header: 4, Catalog: 5}, "log", 0, 4); !bad || risk.Reason == "" {
		t.Fatal("a newer catalog must be flagged")
	}
	if _, bad := Assess(Versions{Header: 4}, "log", 0, 4); bad {
		t.Fatal("a log without a catalog has nothing to compare")
	}
	if _, bad := Assess(Versions{Header: 5}, "log", 4, 4); !bad {
		t.Fatal("a newer header must be flagged")
	}
}

func TestEncodeSegmentRoundTrips(t *testing.T) {
	cases := []string{"session-abc", sessionA, "..", "a b"}
	for _, raw := range cases {
		if got := DecodeSegment(EncodeSegment(raw)); got != raw {
			t.Fatalf("round trip %q = %q", raw, got)
		}
	}
}
