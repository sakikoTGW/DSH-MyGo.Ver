// Package importer reads DSH homes other than the running one and turns them
// into an import plan. The three steps are deliberately separate:
//
//   - ScanHome lists a home: workspaces, sessions, sizes, times. It reads no
//     session content, so listing every home is cheap.
//   - HeaderReader decodes one session header: the only read that can tell two
//     workspaces apart, because the directory name is lossy.
//   - Plan resolves one header per workspace and merges the workspaces that ran
//     in the same directory. Reading never merges; only an import decides where
//     a session lands.
//
// Copying into the running home is the caller's job. Plugin authors extend the
// first step by registering another Source, and may supply their own
// HeaderReader for a different log format.
package importer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

// Session is one session directory inside a home.
type Session struct {
	// ID is the session id, decoded from the directory name.
	ID string
	// Dir is the absolute session directory.
	Dir string
	// Log is the absolute path of the newest generation log in Dir.
	Log string
	// Bytes is the size of Log.
	Bytes int64
	// Modified is the log's modification time: the cheap stand-in for "last
	// active", available without decoding the log.
	Modified time.Time
}

// Workspace is one project directory: the sessions that share a cwd.
type Workspace struct {
	// Key is the sessions/--<project>-- directory name.
	Key string
	// Label is Key with its ~XXXX escapes decoded. The key is lossy, so the
	// label is for display only; the real cwd lives in the session header.
	Label string
	// Sessions are the sessions in this workspace, sorted by id.
	Sessions []Session
}

// Home is one DSH home that can be scanned for assets.
type Home struct {
	// Path is the home root: the directory that contains sessions/.
	Path string
	// Workspaces are the project directories, sorted by key.
	Workspaces []Workspace
	// Sessions is the total number of sessions across Workspaces.
	Sessions int
}

// Source is one kind of asset location. The DSH home layout is the only kind
// shipped; Register lets a plugin add another client's layout.
type Source interface {
	// ID identifies the source in settings.
	ID() string
	// Label is the name shown to the user.
	Label() string
	// Discover returns the homes this source can see right now.
	Discover() ([]Home, error)
}

var sources []Source

// Register adds one source and returns its disposer.
func Register(s Source) func() {
	sources = append(sources, s)
	return func() {
		for i, registered := range sources {
			if registered == s {
				sources = append(sources[:i], sources[i+1:]...)
				return
			}
		}
	}
}

// Sources returns the registered sources in registration order.
func Sources() []Source {
	return append([]Source(nil), sources...)
}

// Discover runs every registered source and concatenates the homes it finds.
// A failing source is skipped: one unreadable client must not hide the others.
func Discover() []Home {
	var homes []Home
	for _, source := range Sources() {
		found, err := source.Discover()
		if err != nil {
			continue
		}
		homes = append(homes, found...)
	}
	return homes
}

// HomeSource scans the shipped JSONL layout under a fixed set of roots:
//
//	<root>/sessions/--<project>--/<encoded-id>/session.vN.jsonl[.zstd]
//
// Roots that do not exist are skipped: a client that was never installed is not
// a failure.
type HomeSource struct {
	// IDName is the source id, e.g. "dsh-home".
	IDName string
	// LabelName is the name shown in the picker.
	LabelName string
	// Roots are candidate home directories; only those that exist are scanned.
	Roots []string
}

// ID implements Source.
func (s HomeSource) ID() string { return s.IDName }

// Label implements Source.
func (s HomeSource) Label() string { return s.LabelName }

// Discover implements Source by scanning every existing root.
func (s HomeSource) Discover() ([]Home, error) {
	var homes []Home
	var failures []string
	for _, root := range s.Roots {
		if root == "" {
			continue
		}
		home, err := ScanHome(root)
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", root, err))
			continue
		}
		if home.Sessions == 0 {
			// A client with no assets is not worth a row in the picker.
			continue
		}
		homes = append(homes, home)
	}
	if len(homes) == 0 && len(failures) > 0 {
		return nil, fmt.Errorf("no readable home (%s)", strings.Join(failures, "; "))
	}
	return homes, nil
}

// ScanHome lists one home. A root without a sessions/ directory is a home with
// no assets rather than an error.
func ScanHome(root string) (Home, error) {
	home := Home{Path: root}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return home, fmt.Errorf("home path %q: %w", root, err)
	}
	home.Path = absolute

	entries, err := os.ReadDir(filepath.Join(absolute, "sessions"))
	if err != nil {
		if os.IsNotExist(err) {
			return home, nil
		}
		return home, fmt.Errorf("read sessions: %w", err)
	}

	var keys []string
	for _, entry := range entries {
		if !entry.IsDir() || !(strings.HasPrefix(entry.Name(), "--") || entry.Name() == "_no-cwd") {
			continue
		}
		keys = append(keys, entry.Name())
	}
	// Project directories are independent, so they are read in parallel: a
	// home with dozens of workspaces is one disk round trip wide, not dozens.
	workspaces := make([]Workspace, len(keys))
	valid := make([]bool, len(keys))
	var wait sync.WaitGroup
	slots := make(chan struct{}, 8)
	for i, key := range keys {
		wait.Add(1)
		go func(i int, key string) {
			defer wait.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			workspace, err := readWorkspace(filepath.Join(absolute, "sessions"), key)
			if err != nil || len(workspace.Sessions) == 0 {
				return
			}
			workspaces[i] = workspace
			valid[i] = true
		}(i, key)
	}
	wait.Wait()
	for i := range workspaces {
		if !valid[i] {
			continue
		}
		home.Workspaces = append(home.Workspaces, workspaces[i])
		home.Sessions += len(workspaces[i].Sessions)
	}
	sort.Slice(home.Workspaces, func(i, j int) bool {
		return home.Workspaces[i].Key < home.Workspaces[j].Key
	})
	return home, nil
}

// ScanWorkspace enumerates just one project's directory. The desktop can
// request several previews concurrently, all sharing the same home.
func ScanWorkspace(home, cwd string) (Workspace, error) {
	return readWorkspace(filepath.Join(home, "sessions"), ProjectKey(cwd))
}

func readWorkspace(sessions, key string) (Workspace, error) {
	workspace := Workspace{Key: key, Label: DecodeLabel(key)}
	entries, err := os.ReadDir(filepath.Join(sessions, key))
	if err != nil {
		return workspace, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(sessions, key, entry.Name())
		logPath, bytes, modified, err := newestLog(dir)
		if err != nil {
			continue
		}
		workspace.Sessions = append(workspace.Sessions, Session{
			ID:       DecodeSegment(entry.Name()),
			Dir:      dir,
			Log:      logPath,
			Bytes:    bytes,
			Modified: modified,
		})
	}
	sort.Slice(workspace.Sessions, func(i, j int) bool {
		return workspace.Sessions[i].ID < workspace.Sessions[j].ID
	})
	return workspace, nil
}

// newestLog returns the highest-generation log in a session directory. A
// directory without a log is not a session.
func newestLog(dir string) (string, int64, time.Time, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", 0, time.Time{}, err
	}
	bestIndex, bestVersion := -1, -1
	for i, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		version, ok := logVersion(entry.Name())
		if !ok || version < bestVersion {
			continue
		}
		bestIndex, bestVersion = i, version
	}
	if bestIndex < 0 {
		return "", 0, time.Time{}, os.ErrNotExist
	}
	// Info comes from the directory enumeration on Windows, so this is not a
	// second stat per session: listing 1321 sessions stays one pass.
	info, err := entries[bestIndex].Info()
	if err != nil {
		return "", 0, time.Time{}, err
	}
	return filepath.Join(dir, entries[bestIndex].Name()), info.Size(), info.ModTime(), nil
}

// logVersion reports the generation of a session log file name, matching
// session.jsonl, session.vN.jsonl, and either name with a .zstd suffix.
func logVersion(name string) (int, bool) {
	if !strings.HasSuffix(name, ".jsonl") && !strings.HasSuffix(name, ".jsonl.zstd") {
		return 0, false
	}
	base := strings.TrimSuffix(strings.TrimSuffix(name, ".zstd"), ".jsonl")
	if base == "session" {
		return 0, true
	}
	if !strings.HasPrefix(base, "session.v") {
		return 0, false
	}
	version, err := strconv.Atoi(strings.TrimPrefix(base, "session.v"))
	if err != nil || version < 0 {
		return 0, false
	}
	return version, true
}

// Header is what a session log says about itself before any event is read.
type Header struct {
	// ID is the session id recorded in the log.
	ID string
	// CWD is the project directory the session ran in.
	CWD string
	// CreatedAt is the session's creation time.
	CreatedAt time.Time
	// Version is the log format version.
	Version int
	// Origin is "subagent" for a child session; empty for a session the user
	// sees in the list.
	Origin string
	// Parent is the session that delegated to this one, when it is a child.
	Parent string
}

// IsSubagent reports whether the session is a child of another session. A child
// session is only reachable through its parent, so importing one alone puts a
// session in the home that the list never shows.
func (h Header) IsSubagent() bool {
	return h.Origin == "subagent" || h.Parent != ""
}

// HeaderReader decodes one session header. The shipped reader goes through the
// DSH runtime's Node (zstd); a plugin may supply a reader for another format.
type HeaderReader interface {
	ReadHeader(ctx context.Context, log string) (Header, error)
}

// BatchHeaderReader reads many headers in one round trip. Plan uses it when the
// reader implements it: one Node process instead of one per workspace is the
// difference between a picker that opens instantly and one that does not.
type BatchHeaderReader interface {
	ReadHeaders(ctx context.Context, logs []string) (map[string]Header, error)
}

// Project is one import target: a real project directory and the sessions that
// would land in it. Reading homes never merges; only an import has to decide
// where a session lands, so the merge lives here and nowhere else.
type Project struct {
	// CWD is the project directory the sessions ran in. Empty when no header
	// could be read for that workspace.
	CWD string
	// Key is the display name: the cwd when known, else the workspace label.
	Key string
	// Sessions are the sessions of every home that ran in CWD, newest first.
	Sessions []ProjectSession
}

// ProjectSession is one session inside a Project, with the home it came from.
type ProjectSession struct {
	// Home is the home root the session was read from.
	Home string
	Session
}

// Plan resolves one header per workspace — the cheapest read that can tell two
// workspaces apart — and merges the workspaces that ran in the same directory.
// Workspaces whose header cannot be read stay separate, keyed by home and
// directory name, so an unresolved workspace never swallows another one.
//
// A reader failure for one workspace is not a plan failure: it only leaves that
// workspace unresolved.
func Plan(ctx context.Context, homes []Home, reader HeaderReader) []Project {
	type candidate struct {
		home      Home
		workspace Workspace
		log       string
	}
	var candidates []candidate
	logs := make([]string, 0, len(homes))
	for _, home := range homes {
		for _, workspace := range home.Workspaces {
			if len(workspace.Sessions) == 0 {
				continue
			}
			newest := workspace.Sessions[0]
			for _, session := range workspace.Sessions[1:] {
				if session.Modified.After(newest.Modified) {
					newest = session
				}
			}
			candidates = append(candidates, candidate{home: home, workspace: workspace, log: newest.Log})
			logs = append(logs, newest.Log)
		}
	}

	headers := readHeaders(ctx, reader, logs)
	byKey := make(map[string]*Project)
	order := make([]string, 0, len(candidates))
	for _, entry := range candidates {
		cwd := ""
		if header, ok := headers[entry.log]; ok {
			cwd = strings.TrimSpace(header.CWD)
		}
		key := ""
		if cwd != "" {
			cwd = filepath.Clean(cwd)
			key = "cwd:" + strings.ToLower(cwd)
		} else {
			key = "workspace:" + entry.home.Path + "\x00" + entry.workspace.Key
		}
		project := byKey[key]
		if project == nil {
			name := cwd
			if name == "" {
				name = entry.workspace.Label
			}
			project = &Project{CWD: cwd, Key: name}
			byKey[key] = project
			order = append(order, key)
		}
		for _, session := range entry.workspace.Sessions {
			project.Sessions = append(project.Sessions, ProjectSession{Home: entry.home.Path, Session: session})
		}
	}

	projects := make([]Project, 0, len(order))
	for _, key := range order {
		project := byKey[key]
		sort.Slice(project.Sessions, func(i, j int) bool {
			return project.Sessions[i].Modified.After(project.Sessions[j].Modified)
		})
		projects = append(projects, *project)
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].Key < projects[j].Key })
	return projects
}

// readHeaders reads the requested logs, preferring a reader that can do them in
// one round trip. A reader error leaves every log unresolved rather than
// failing the plan: the picker still works, it just cannot merge by cwd.
func readHeaders(ctx context.Context, reader HeaderReader, logs []string) map[string]Header {
	if reader == nil || len(logs) == 0 {
		return nil
	}
	if batch, ok := reader.(BatchHeaderReader); ok {
		if headers, err := batch.ReadHeaders(ctx, logs); err == nil {
			return headers
		}
		return nil
	}
	headers := make(map[string]Header, len(logs))
	var mu sync.Mutex
	var wait sync.WaitGroup
	slots := make(chan struct{}, 8)
	for _, logPath := range logs {
		wait.Add(1)
		go func(logPath string) {
			defer wait.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			header, err := reader.ReadHeader(ctx, logPath)
			if err != nil {
				return
			}
			mu.Lock()
			headers[logPath] = header
			mu.Unlock()
		}(logPath)
	}
	wait.Wait()
	return headers
}

// DecodeSegment reverses the segment escaping: ~XXXX is one UTF-16 code unit,
// and two units that form a surrogate pair decode to one character.
func DecodeSegment(raw string) string {
	if !strings.Contains(raw, "~") {
		return raw
	}
	units := make([]uint16, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] == '~' && i+4 < len(raw) {
			if code, err := strconv.ParseUint(raw[i+1:i+5], 16, 16); err == nil {
				units = append(units, uint16(code))
				i += 4
				continue
			}
		}
		units = append(units, uint16(raw[i]))
	}
	return string(utf16.Decode(units))
}

// DecodeLabel turns a project directory key into something readable. It strips
// the --<...>-- wrapper and decodes ~XXXX escapes; separators stay collapsed,
// because the key cannot tell them apart from dashes.
func DecodeLabel(key string) string {
	label := strings.TrimSuffix(strings.TrimPrefix(key, "--"), "--")
	label = DecodeSegment(label)
	if label == "" {
		return key
	}
	return label
}

// ProjectKey reports the directory name a cwd uses, so a caller can find the
// workspace an imported session belongs to without listing the whole home.
func ProjectKey(cwd string) string {
	return projectKey(cwd)
}

func projectKey(cwd string) string {
	if cwd == "" {
		return "_no-cwd"
	}
	// The upstream key is built from UTF-16 code units: separators collapse to
	// one dash, ~ is escaped, and a non-BMP character is two escaped units.
	var parts []string
	separatorRun := false
	for _, unit := range utf16.Encode([]rune(cwd)) {
		switch {
		case unit == '/' || unit == '\\' || unit == ':':
			if !separatorRun {
				parts = append(parts, "-")
			}
			separatorRun = true
		case safeUnit(unit):
			parts = append(parts, string(rune(unit)))
			separatorRun = false
		default:
			parts = append(parts, fmt.Sprintf("~%04X", unit))
			separatorRun = false
		}
	}
	slug := strings.TrimLeft(strings.Join(parts, ""), "-")
	if slug == "" {
		slug = "root"
	}
	// The upstream key truncates the escaped string at 251 characters even when
	// that cuts an escape in half. The escaped form is ASCII, so a byte cut is
	// the same cut the Host makes; keeping the escape whole would produce a
	// different directory name and hide the sessions.
	if len(slug) > 251 {
		slug = slug[:251]
	}
	return "--" + slug + "--"
}
