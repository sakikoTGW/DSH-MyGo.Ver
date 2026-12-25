package workspace

import (
	"fmt"
	"slices"
)

// DraftReference identifies an explicit text span. Offset and Length count
// runes in DraftSnapshot.Text, not bytes or UTF-16 code units. Kind, ID, and
// Title are caller-owned metadata; Source and ClipboardText retain a structured
// reference's codec owner and exact clipboard projection when present.
type DraftReference struct {
	Kind          string `json:"kind"`
	ID            string `json:"id"`
	Title         string `json:"title"`
	Offset        int    `json:"offset"`
	Length        int    `json:"length"`
	Source        string `json:"source,omitempty"`
	ClipboardText string `json:"clipboardText,omitempty"`
}

// DraftSnapshot is editor-independent content owned by one project session.
type DraftSnapshot struct {
	Text       string           `json:"text"`
	References []DraftReference `json:"references"`
}

// ComposerDraft returns an owned copy of the session's saved draft. Before
// migration, the legacy Draft belongs only to this project's current SessionID.
func (p Project) ComposerDraft(sessionID string) DraftSnapshot {
	if p.Drafts != nil {
		return cloneDraft(p.Drafts[sessionID])
	}
	if sessionID == p.SessionID {
		return DraftSnapshot{Text: p.Draft}
	}
	return DraftSnapshot{}
}

// SetComposerDraft atomically saves an owned draft for a selected project's
// session. References must have ordered, non-overlapping, positive-length rune
// spans within Text. A failed save leaves memory and the previous file intact.
func (s *Store) SetComposerDraft(path, sessionID string, draft DraftSnapshot) error {
	if err := validateDraft(draft); err != nil {
		return err
	}
	_, err := s.update(path, func(project *Project) bool {
		project.setComposerDraft(sessionID, draft)
		return true
	})
	return err
}

// ClaimComposerDraft selects a new session and transfers the unassigned
// draft in one durable write. Never overwrite an independently edited draft.
func (s *Store) ClaimComposerDraft(path, id string, expected DraftSnapshot) (bool, error) {
	if id == "" || expected.Text == "" {
		return false, nil
	}
	if err := validateDraft(expected); err != nil {
		return false, err
	}
	matches := func(draft DraftSnapshot) bool {
		return draft.Text == expected.Text && slices.Equal(draft.References, expected.References)
	}
	return s.update(path, func(project *Project) bool {
		if !matches(project.ComposerDraft("")) {
			return false
		}
		if target := project.ComposerDraft(id); target.Text != "" && !matches(target) {
			return false
		}
		project.setComposerDraft("", DraftSnapshot{})
		project.SessionID = id
		project.setComposerDraft(id, expected)
		return true
	})
}

// ClearComposerDraft atomically clears a session only if its full snapshot
// still matches expected. Nil and empty reference slices both mean no
// references. A mismatch or failed save returns false without committing.
func (s *Store) ClearComposerDraft(path, sessionID string, expected DraftSnapshot) (bool, error) {
	return s.update(path, func(project *Project) bool {
		current := project.ComposerDraft(sessionID)
		if current.Text != expected.Text || !slices.Equal(current.References, expected.References) {
			return false
		}
		project.setComposerDraft(sessionID, DraftSnapshot{})
		return true
	})
}

func (p *Project) migrateDraft() {
	if p.Drafts == nil {
		p.Drafts = map[string]DraftSnapshot{p.SessionID: {Text: p.Draft}}
	}
}

func (p *Project) setComposerDraft(sessionID string, draft DraftSnapshot) {
	p.migrateDraft()
	p.Drafts[sessionID] = cloneDraft(draft)
	if sessionID == p.SessionID {
		p.Draft = draft.Text
	}
}

func cloneDraft(draft DraftSnapshot) DraftSnapshot {
	draft.References = slices.Clone(draft.References)
	return draft
}

func cloneProject(project Project) Project {
	if project.Drafts != nil {
		drafts := make(map[string]DraftSnapshot, len(project.Drafts))
		for sessionID, draft := range project.Drafts {
			drafts[sessionID] = cloneDraft(draft)
		}
		project.Drafts = drafts
	}
	return project
}

func cloneState(state State) State {
	projects := make([]Project, len(state.Projects))
	for i, project := range state.Projects {
		projects[i] = cloneProject(project)
	}
	return State{Projects: projects, SelectedPath: state.SelectedPath}
}

func validateDraft(draft DraftSnapshot) error {
	runes := []rune(draft.Text)
	textLength := len(runes)
	end := 0
	for i, reference := range draft.References {
		// Subtraction avoids overflow when a persisted span uses a very large int.
		if reference.Offset < end || reference.Offset > textLength || reference.Length <= 0 || reference.Length > textLength-reference.Offset {
			return fmt.Errorf("workspace draft reference at index %d must be ordered, non-overlapping, positive-length, and within the text in runes", i)
		}
		end = reference.Offset + reference.Length
		if reference.Source != "" && (reference.ID == "" || reference.ClipboardText != string(runes[reference.Offset:end])) {
			return fmt.Errorf("workspace draft reference at index %d must retain its source-owned identity and clipboard text", i)
		}
	}
	return nil
}

func validateProjectDrafts(project Project) error {
	for sessionID, draft := range project.Drafts {
		if err := validateDraft(draft); err != nil {
			return fmt.Errorf("session %q: %w", sessionID, err)
		}
	}
	return nil
}
