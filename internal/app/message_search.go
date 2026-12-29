package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/host/sessionsearch"
)

// The shared Host can see more sessions than this window can display. Use
// only sidebar rows belonging to that Host, even during a workspace switch.
func (a *desktop) eachMessageSource(client *dsh.Client, visit func(sessionsearch.Source) bool) bool {
	for _, p := range a.projects {
		if a.sidebarClient(p.Path) != client {
			continue
		}

		for _, s := range a.sidebarProjectSessions(p.Path) {
			if s.ID == "" || s.Origin == subagentOrigin || s.Origin == "side" || a.archivedSessions[s.ID] {
				continue
			}
			if !visit(sessionsearch.Source{ID: s.ID, CWD: p.Path}) {
				return false
			}
		}
	}
	return true
}
func (a *desktop) messageSources(client *dsh.Client) []sessionsearch.Source {
	var sources []sessionsearch.Source
	a.eachMessageSource(client, func(src sessionsearch.Source) bool { sources = append(sources, src); return true })
	return sources
}

// A new, removed or archived conversation must change the current result
// even when the query stays the same. This check uses in-memory rows only.
func (a *desktop) messageCatalogChanged(s *sidebarSearch) bool {
	var prev *sidebarSearchPage
	for _, p := range a.projects {
		page := s.projects[p.Path]
		if page == nil || page == prev || page.client == nil {
			continue
		}
		prev = page
		idx := page.client.MessageIndex()
		if idx == nil {
			continue
		}
		if !page.loading && idx.Revision() != page.revision {
			return true
		}
		i := 0
		ok := a.eachMessageSource(page.client, func(src sessionsearch.Source) bool {
			if i >= len(page.sources) || page.sources[i] != src {
				return false
			}
			i++
			return true
		})
		if !ok || i != len(page.sources) {
			return true
		}
	}
	return false
}

func (a *desktop) requestMessageHits(parent context.Context, page *sidebarSearchPage, query string, ready <-chan struct{}, apply func([]sidebarSearchHit, bool, error)) {
	win, client, sources := a.window, page.client, page.sources
	index := client.MessageIndex()
	if index != nil {
		if hits, more, ok := index.TrySearch(parent, sources, query); ok {
			apply(hits, more, nil)
			return
		}
	}
	search := func(ctx context.Context) ([]sidebarSearchHit, bool, error) {
		if index != nil {
			hits, more, err := index.Search(ctx, sources, query)
			if !errors.Is(err, sessionsearch.ErrUnsupported) {
				return hits, more, err
			}
		} else {
			select {
			case <-ctx.Done():
				return nil, false, ctx.Err()
			case <-ready:
			}
		}
		// A legacy or remote transport may have no local DSH logs. Restrict
		// the network timeout to its RPC, never to the shared index build.
		remote, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		raw, err := client.Call(remote, "session", "search", map[string]string{"query": query})
		if err != nil {
			return nil, false, err
		}
		var value struct {
			Items   []sidebarSearchHit `json:"items"`
			HasMore bool               `json:"hasMore"`
		}
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, false, err
		}
		if value.Items == nil {
			return nil, false, errors.New("session search response has no items")
		}
		return value.Items, value.HasMore, nil
	}
	if win == nil {
		apply(search(parent))
		return
	}
	go func() {
		items, more, err := search(parent)
		if parent.Err() == nil {
			win.Update(func() { apply(items, more, err) })
		}
	}()
}
