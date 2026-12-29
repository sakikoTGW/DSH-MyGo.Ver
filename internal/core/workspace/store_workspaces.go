package workspace

import (
	"fmt"
	"path/filepath"
	"slices"
	"time"
)

// Add registers an existing directory without changing the desktop selection.
func (s *Store) Add(path string) (Project, error) {
	if !filepath.IsAbs(path) {
		return Project{}, fmt.Errorf("workspace path must be absolute: %q", path)
	}
	canonical, err := canonicalDirectory(path)
	if err != nil {
		return Project{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if index := s.index(canonical); index >= 0 {
		return cloneProject(s.state.Projects[index]), nil
	}
	name := filepath.Base(canonical)
	if name == string(filepath.Separator) || name == "." {
		name = canonical
	}
	project := Project{Path: canonical, Name: name, CreatedAt: time.Now().UnixMilli()}
	next := cloneState(s.state)
	next.Projects = append(next.Projects, project)
	if err := s.save(next); err != nil {
		return Project{}, err
	}
	s.state = next
	return cloneProject(project), nil
}

// Activate selects or registers a directory without changing registration order.
// Select retains its legacy MRU behavior for existing API callers.
func (s *Store) Activate(path string) (Project, error) {
	canonical, err := canonicalDirectory(path)
	if err != nil {
		return Project{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.index(canonical)
	// Startup reactivates the saved directory. Validate it above, but avoid
	// cloning and flushing every project's drafts when nothing changed.
	if index >= 0 && s.state.SelectedPath == canonical {
		return cloneProject(s.state.Projects[index]), nil
	}
	next := cloneState(s.state)
	var project Project
	if index >= 0 {
		project = next.Projects[index]
	} else {
		name := filepath.Base(canonical)
		if name == string(filepath.Separator) || name == "." {
			name = canonical
		}
		project = Project{Path: canonical, Name: name, CreatedAt: time.Now().UnixMilli()}
		next.Projects = append(next.Projects, project)
	}
	next.SelectedPath = canonical
	if err := s.save(next); err != nil {
		return Project{}, err
	}
	s.state = next
	return cloneProject(project), nil
}

// Delete removes a registration only, retaining all directories and Sessions.
func (s *Store) Delete(path string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.index(path)
	if index < 0 {
		return fmt.Errorf("workspace project %q is not registered", path)
	}
	next := cloneState(s.state)
	next.Projects = slices.Delete(next.Projects, index, index+1)
	if next.SelectedPath == path {
		next.SelectedPath = ""
	}
	if err := s.save(next); err != nil {
		return err
	}
	s.state = next
	return nil
}

// InsertBefore changes durable registration order without changing selection.
func (s *Store) InsertBefore(path, before string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.index(path)
	if index < 0 {
		return fmt.Errorf("workspace project %q is not registered", path)
	}
	if before != "" && s.index(before) < 0 {
		return fmt.Errorf("workspace project anchor %q is not registered", before)
	}
	if path == before {
		return nil
	}
	next := cloneState(s.state)
	project := next.Projects[index]
	next.Projects = slices.Delete(next.Projects, index, index+1)
	anchor := len(next.Projects)
	for i, candidate := range next.Projects {
		if samePath(candidate.Path, before) {
			anchor = i
			break
		}
	}
	next.Projects = slices.Insert(next.Projects, anchor, project)
	if err := s.save(next); err != nil {
		return err
	}
	s.state = next
	return nil
}
