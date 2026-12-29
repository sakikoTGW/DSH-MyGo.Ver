package app

import (
	"cmp"
	"slices"
	"strings"
)

// Keep only searchable metadata. Never retain an open session's messages or
// attachments in the search index. Positions refer to the current catalogue.
type searchDocument struct {
	id, title, path, workspace string
	updated                    int64
	position                   int
}

type searchMatch struct {
	index, score int
	snippet      string
}

type sessionSearchIndex struct {
	docs             []searchDocument
	known            map[string]int
	folded           []struct{ title, workspace, id string }
	local            []searchMatch
	query            string
	recent, bodyOnly bool
}

// Session lists can be replaced or edited in place, including renames from a
// different client. Validate the displayed metadata before reusing rankings.
func (idx *sessionSearchIndex) refresh(a *desktop) bool {
	n := 0
	for _, project := range a.projects {
		n += len(a.sidebarProjectSessions(project.Path))
	}
	idx.docs = slices.Grow(idx.docs, max(0, n-len(idx.docs)))
	changed := idx.known == nil
	n = 0
	for _, project := range a.projects {
		sessions := a.sidebarProjectSessions(project.Path)

		for i := range sessions {
			s := &sessions[i]
			archived := a.archivedSessions[s.ID]
			if s.ID == "" || s.Origin == subagentOrigin || archived && !a.showArchived || a.archiveOnly && !archived {
				continue
			}
			d := searchDocument{id: s.ID, title: a.sessionDisplayTitle(s.ID, s.Title), path: project.Path, workspace: project.Name, updated: s.UpdatedAt, position: i}
			if n == len(idx.docs) {
				idx.docs = append(idx.docs, d)
				changed = true
			} else if idx.docs[n] != d {
				idx.docs[n], changed = d, true
			}
			n++
		}
	}
	if !changed && n == len(idx.docs) {
		return false
	}
	clear(idx.docs[n:])
	idx.docs = idx.docs[:n]
	idx.folded = nil
	idx.known = make(map[string]int, n)
	// Multiple workspaces may report the same session. First owner wins.
	for i := n - 1; i >= 0; i-- {
		idx.known[idx.docs[i].id] = i
	}
	return true
}

func (idx *sessionSearchIndex) rank(query string, bodyOnly, recent bool) {
	idx.query, idx.bodyOnly, idx.recent = query, bodyOnly, recent
	idx.local = idx.local[:0]
	if bodyOnly {
		return
	}
	terms := strings.Fields(sidebarSearchFold(query))
	if query != "" && idx.folded == nil {
		idx.folded = make([]struct{ title, workspace, id string }, len(idx.docs))
		for i := range idx.docs {
			d, f := &idx.docs[i], &idx.folded[i]
			f.title, f.id = sidebarSearchFold(d.title), sidebarSearchFold(d.id)
			if i > 0 && idx.docs[i-1].workspace == d.workspace {
				f.workspace = idx.folded[i-1].workspace
			} else {
				f.workspace = sidebarSearchFold(d.workspace)
			}
		}
	}
	for i := range idx.docs {
		d := &idx.docs[i]
		if len(idx.known) != len(idx.docs) && idx.known[d.id] != i {
			continue
		}
		m := searchMatch{index: i}
		if query != "" {
			f := &idx.folded[i]
			m.score = foldedSearchScore(terms, f.title, f.workspace, f.id)
			if m.score == 0 {
				continue
			}
		}
		if recent {
			// The empty All tab has always shown the five most recent chats.
			// Maintain just that stable prefix instead of sorting the catalogue.
			at := len(idx.local)
			for at > 0 && idx.docs[idx.local[at-1].index].updated < d.updated {
				at--
			}
			if at < 5 {
				idx.local = slices.Insert(idx.local, at, m)
				idx.local = idx.local[:min(len(idx.local), 5)]
			}
		} else {
			idx.local = append(idx.local, m)
		}
	}
	if !recent {
		slices.SortFunc(idx.local, func(a, b searchMatch) int {
			if a.score != b.score {
				return cmp.Compare(b.score, a.score)
			}
			if x, y := idx.docs[a.index].updated, idx.docs[b.index].updated; x != y {
				return cmp.Compare(y, x)
			}
			return cmp.Compare(a.index, b.index)
		})
	}
}

// Host pages can arrive independently. Merge them in workspace order without
// rescoring local results or letting an older snippet leak into a new query.
func (idx *sessionSearchIndex) find(a *desktop, search *sidebarSearch, query string, bodyOnly, recent bool) ([]searchMatch, bool) {
	if idx.refresh(a) || idx.query != query || idx.recent != recent || idx.bodyOnly != bodyOnly {
		idx.rank(query, bodyOnly, recent)
	}
	if query == "" || search.query != query {
		return idx.local, false
	}
	hasMore := false
	var snippets map[int]string
	var extra []searchMatch
	for _, project := range a.projects {
		page := search.projects[project.Path]
		if page == nil {
			continue
		}
		hasMore = hasMore || page.hasMore
		for _, hit := range page.items {
			i, ok := idx.known[hit.SessionID]
			if !ok || idx.docs[i].path != project.Path {
				continue
			}
			if _, found := snippets[i]; found {
				continue
			}
			if snippets == nil {
				snippets = make(map[int]string)
			}
			snippets[i] = hit.Snippet
			extra = append(extra, searchMatch{index: i, snippet: hit.Snippet})
		}
	}
	if len(extra) == 0 {
		return idx.local, hasMore
	}
	out := make([]searchMatch, len(idx.local), len(idx.local)+len(extra))
	copy(out, idx.local)
	for i := range out {
		out[i].snippet = snippets[out[i].index]
		delete(snippets, out[i].index)
	}
	for _, m := range extra {
		if _, ok := snippets[m.index]; ok {
			out = append(out, m)
		}
	}
	return out, hasMore
}
