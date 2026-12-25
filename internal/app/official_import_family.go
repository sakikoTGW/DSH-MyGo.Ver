package app

import (
	"context"
	"path/filepath"
	"strings"

	"dsh-mygo/internal/importer"
)

// connectedImportItems runs once per destination. Publish ancestors first so
// even an interrupted copy cannot leave a new child with no reachable root.
// A partial re-import can use a parent that is already in the destination.
func connectedImportItems(ctx context.Context, items []importer.Item, target, cwd string) []importer.Item {
	type source struct{ home, id string }
	selected := make(map[source]int, len(items))
	for i, item := range items {
		selected[source{item.Home, item.ID}] = i
	}

	// Both loops and missing dependencies fail closed. The IDs in this map
	// are scoped to one destination, never borrowed from another workspace.
	existing := map[string]bool{}
	var stored func(string) bool
	stored = func(id string) bool {
		if valid, seen := existing[id]; seen {
			return valid
		}
		existing[id] = false
		path := importer.SessionLogInWorkspace(target, importer.Item{CWD: cwd, Session: importer.Session{ID: id}})
		if path == "" || ctx.Err() != nil {
			return false
		}
		h, err := (importer.LogHeaders{}).ReadHeader(ctx, path)
		if err != nil || h.ID != id || !strings.EqualFold(filepath.Clean(h.CWD), filepath.Clean(cwd)) {
			return false
		}
		existing[id] = !h.IsSubagent() || h.Parent != "" && stored(h.Parent)
		return existing[id]
	}

	ordered := make([]importer.Item, 0, len(items))
	visited := make(map[int]bool, len(items))
	var visit func(int) bool
	visit = func(i int) bool {
		if valid, seen := visited[i]; seen {
			return valid
		}
		visited[i] = false
		item := items[i]
		if item.ParentSession != "" {
			if parent, ok := selected[source{item.Home, item.ParentSession}]; ok {
				if !visit(parent) {
					return false
				}
			} else if !stored(item.ParentSession) {
				return false
			}
		}
		visited[i] = true
		ordered = append(ordered, item)
		return true
	}
	for i := range items {
		visit(i)
	}
	return ordered
}
