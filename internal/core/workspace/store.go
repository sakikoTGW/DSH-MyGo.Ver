// Package workspace remembers this client's selected projects, sessions, and drafts.
package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Project is a recently selected directory and its last client state.
// SessionID is the exact DSH session ID; Draft mirrors that session's text.
// CreatedAt is the first selection time in Unix milliseconds; zero marks an
// older record whose creation time is unknown.
type Project struct {
	Path      string                   `json:"path"`
	Name      string                   `json:"name"`
	CreatedAt int64                    `json:"createdAt,omitempty"`
	SessionID string                   `json:"sessionId"`
	Draft     string                   `json:"draft"`
	Drafts    map[string]DraftSnapshot `json:"drafts,omitempty"`
}

// State holds the native sidebar order and an independent selected directory.
// SelectedPath may name an offline project; an empty value means no selection.
type State struct {
	Projects     []Project `json:"projects"`
	SelectedPath string    `json:"selectedPath"`
}

// Store serializes calls within one process. Use one Store per state file;
// separate instances and processes are not coordinated.
type Store struct {
	mu    sync.Mutex
	path  string
	state State
}

// DefaultPath returns a location owned only by this client. It neither reads
// nor modifies DSH's installed stores or configuration.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("workspace config directory: %w", err)
	}
	return filepath.Join(dir, "DSH-MyGo", "workspace.json"), nil
}

// Open loads a state file, or an empty state when it does not exist. An empty
// path uses DefaultPath. Malformed state returns an error without changing the
// file; callers should surface that error instead of resetting the store.
func Open(path string) (*Store, error) {
	if path == "" {
		var err error
		path, err = DefaultPath()
		if err != nil {
			return nil, err
		}
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("workspace state path: %w", err)
	}
	store := &Store{path: path, state: State{Projects: []Project{}}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read workspace state %q: %w", path, err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var state *State
	if err := decoder.Decode(&state); err != nil {
		return nil, fmt.Errorf("decode workspace state %q: %w", path, err)
	}
	if state == nil {
		return nil, fmt.Errorf("decode workspace state %q: expected an object", path)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			err = errors.New("multiple JSON values")
		}
		return nil, fmt.Errorf("decode workspace state %q: %w", path, err)
	}
	for i, project := range state.Projects {
		if !filepath.IsAbs(project.Path) || project.Path != filepath.Clean(project.Path) || project.Name == "" {
			return nil, fmt.Errorf("decode workspace state %q: invalid project at index %d", path, i)
		}
		if err := validateProjectDrafts(project); err != nil {
			return nil, fmt.Errorf("decode workspace state %q: project at index %d: %w", path, i, err)
		}
		if project.Drafts != nil {
			state.Projects[i].Draft = project.Drafts[project.SessionID].Text
		}
		for _, earlier := range state.Projects[:i] {
			if samePath(earlier.Path, project.Path) {
				return nil, fmt.Errorf("decode workspace state %q: duplicate project %q", path, project.Path)
			}
		}
	}
	if state.Projects == nil {
		state.Projects = []Project{}
	}
	// Absence is the legacy MRU format; explicit empty means no selection.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	if _, present := fields["selectedPath"]; !present && len(state.Projects) > 0 {
		state.SelectedPath = state.Projects[0].Path
	}
	if state.SelectedPath != "" {
		found := false
		for _, project := range state.Projects {
			if samePath(project.Path, state.SelectedPath) {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("decode workspace state %q: selected project is not registered", path)
		}
	}
	store.state = *state
	return store, nil
}

// Snapshot returns a copy that callers may change without affecting the store.
func (s *Store) Snapshot() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneState(s.state)
}

// Select resolves an existing directory to an absolute path, follows symlinks,
// and saves it at the front of the recent projects without losing its state.
func (s *Store) Select(path string) (Project, error) {
	canonical, err := canonicalDirectory(path)
	if err != nil {
		return Project{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	name := filepath.Base(canonical)
	if name == string(filepath.Separator) || name == "." {
		name = canonical
	}
	project := Project{Path: canonical, Name: name, CreatedAt: time.Now().UnixMilli()}
	next := State{Projects: make([]Project, 1, len(s.state.Projects)+1), SelectedPath: canonical}
	for _, existing := range s.state.Projects {
		if samePath(existing.Path, canonical) {
			project = existing
		} else {
			next.Projects = append(next.Projects, existing)
		}
	}
	next.Projects[0] = project
	if err := s.save(next); err != nil {
		return Project{}, err
	}
	s.state = next
	return cloneProject(project), nil
}

// Rename saves a trimmed, nonempty name for a previously selected project.
// Names must be unique among the other projects. It preserves project order
// and state, including when the selected directory is currently offline.
func (s *Store) Rename(path, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("workspace project name is empty")
	}
	if path == "" {
		return errors.New("workspace project path is empty")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("workspace project path: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.index(absolute)
	if index < 0 {
		if canonical, err := filepath.EvalSymlinks(absolute); err == nil {
			index = s.index(canonical)
		}
	}
	if index < 0 {
		return fmt.Errorf("workspace project %q has not been selected", path)
	}
	for i, project := range s.state.Projects {
		if i != index && project.Name == name {
			return fmt.Errorf("workspace project name %q already exists", name)
		}
	}
	if s.state.Projects[index].Name == name {
		return nil
	}
	next := cloneState(s.state)
	next.Projects[index].Name = name
	if err := s.save(next); err != nil {
		return err
	}
	s.state = next
	return nil
}

// SetSession saves the exact session ID for a previously selected project.
// It does not change recent-project order. An empty ID clears the association.
func (s *Store) SetSession(path, id string) error {
	_, err := s.update(path, func(project *Project) bool {
		if project.Drafts != nil && project.SessionID == id && project.Draft == project.Drafts[id].Text {
			return false
		}
		project.migrateDraft()
		project.SessionID = id
		project.Draft = project.Drafts[id].Text
		return true
	})
	return err
}

// SetDraft saves plain text for the project's current session, removing that
// session's references. It does not change recent-project order.
func (s *Store) SetDraft(path, draft string) error {
	_, err := s.update(path, func(project *Project) bool {
		project.setComposerDraft(project.SessionID, DraftSnapshot{Text: draft})
		return true
	})
	return err
}

func (s *Store) update(path string, change func(*Project) bool) (bool, error) {
	if path == "" {
		return false, errors.New("workspace project path is empty")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return false, fmt.Errorf("workspace project path: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.index(absolute)
	if index < 0 {
		// Canonical selected paths remain usable even when a project is offline.
		// Resolve other spellings only if they do not already match a project.
		if canonical, err := filepath.EvalSymlinks(absolute); err == nil {
			index = s.index(canonical)
		}
	}
	if index < 0 {
		return false, fmt.Errorf("workspace project %q has not been selected", path)
	}
	next := cloneState(s.state)
	if !change(&next.Projects[index]) {
		return false, nil
	}
	if err := s.save(next); err != nil {
		return false, err
	}
	s.state = next
	return true, nil
}

func (s *Store) index(path string) int {
	for i, project := range s.state.Projects {
		if samePath(project.Path, path) {
			return i
		}
	}
	return -1
}

func canonicalDirectory(path string) (string, error) {
	if path == "" {
		return "", errors.New("workspace project path is empty")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("workspace project path: %w", err)
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", fmt.Errorf("resolve workspace project %q: %w", path, err)
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return "", fmt.Errorf("inspect workspace project %q: %w", path, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("workspace project %q is not a directory", path)
	}
	return canonical, nil
}

func samePath(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// save commits a complete, flushed file from the same directory. It never
// deletes the previous state to make room for a replacement.
func (s *Store) save(state State) error {
	for _, project := range state.Projects {
		if err := validateProjectDrafts(project); err != nil {
			return fmt.Errorf("encode workspace project %q: %w", project.Path, err)
		}
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode workspace state: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create workspace config directory: %w", err)
	}
	file, err := os.CreateTemp(dir, "."+filepath.Base(s.path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("create workspace state temporary file: %w", err)
	}
	temporary := file.Name()
	defer os.Remove(temporary)
	if _, err := file.Write(data); err != nil {
		file.Close()
		return fmt.Errorf("write workspace state temporary file: %w", err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync workspace state temporary file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close workspace state temporary file: %w", err)
	}
	if err := replaceFile(temporary, s.path); err != nil {
		return fmt.Errorf("replace workspace state %q: %w", s.path, err)
	}
	return nil
}
