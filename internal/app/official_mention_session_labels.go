package app

import "sort"

// sessionCandidateDisplayLabels reads already-served local-child creation labels
// from their parents' catalogs (subagent/src/catalog.ts:149-162). Label discovery
// is separate from the direct-child map used to group the bounded candidate list.
func (a *desktop) sessionCandidateDisplayLabels(children map[string]string) map[string]string {
	labels := make(map[string]string, len(a.sessions))
	parents := make(map[string]string, len(a.sessions))
	for _, session := range a.sessions {
		if session.ID == "" || session.ID == a.sessionID {
			continue
		}
		labels[session.ID] = children[session.ID]
		parent := a.team.parents[session.ID]
		if meta := a.sessionMetas[session.ID]; meta != nil && meta.ParentSession != "" {
			parent = meta.ParentSession
		}
		if _, direct := children[session.ID]; direct && parent == "" {
			parent = a.sessionID
		}
		parents[session.ID] = parent
	}
	parentIDs := make([]string, 0, len(a.sessionMetas))
	for id := range a.sessionMetas {
		parentIDs = append(parentIDs, id)
	}
	sort.Strings(parentIDs)
	for _, parent := range parentIDs {
		meta := a.sessionMetas[parent]
		if meta == nil {
			continue
		}
		for _, entry := range meta.Subagents {
			owner, candidate := parents[entry.ID]
			if !candidate || entry.Label == "" || entry.Mode == "external" || labels[entry.ID] != "" || owner != "" && owner != parent {
				continue
			}
			labels[entry.ID] = entry.Label
		}
	}
	return labels
}
