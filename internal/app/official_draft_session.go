package app

import (
	"context"
	"maps"
	"path/filepath"
	"strings"
	"time"

	"dsh-mygo/internal/host/dsh"
)

type draftSessionHost interface {
	List(context.Context, string) ([]dsh.Session, error)
	PrepareDraftSession(context.Context, string) (dsh.Session, error)
	CreateNamedWithPreset(context.Context, string, string, string) (dsh.Session, error)
}

// The editor remains unassigned while typing. Only the foreground navigation
// may move a draft, select a session, attach a follower or submit a prompt.
type draftSessionPreparation struct {
	host     draftSessionHost
	path     string
	revision uint64
	ready    chan struct{}
	id       string // immutable after ready closes
}

func (p *draftSessionPreparation) matches(host draftSessionHost, path string, revision uint64) bool {
	return p != nil && p.host == host && p.path == path && p.revision == revision
}

func (a *desktop) prepareDraftSession() {
	if a.client == nil || a.client.CarrierDone() == nil || a.sessionID != "" || a.project.Path == "" || a.opening || a.readOnlySession ||
		a.hostsAreClosing() || a.draftSession.matches(a.client, a.project.Path, a.selectRevision) {
		return
	}
	if text := strings.TrimSpace(a.draft); text == "" || strings.HasPrefix(text, "/") {
		return
	}
	p := &draftSessionPreparation{host: a.client, path: a.project.Path, revision: a.selectRevision, ready: make(chan struct{})}
	a.draftSession = p
	go p.prepare(a.appContext(), a.draftSessionExclusions(p.path, true))
}

func (a *desktop) draftSessionExclusions(path string, sending bool) map[string]bool {
	a.loadSessionState()
	excluded := make(map[string]bool, len(a.archivedSessions))
	maps.Copy(excluded, a.archivedSessions)
	// A session with no turns in DSH may still own a desktop draft.
	if sending && a.store != nil {
		for _, project := range a.store.Snapshot().Projects {
			if project.Path == path {
				for id, draft := range project.Drafts {
					if id != "" && draft.Text != "" {
						excluded[id] = true
					}
				}
				break
			}
		}
	}
	return excluded
}

func blankSessionID(rows []dsh.Session, path, preset string, archived map[string]bool) string {
	for _, row := range rows {
		if row.Blank && !archived[row.ID] && row.Origin != "subagent" && filepath.Clean(row.CWD) == filepath.Clean(path) &&
			(preset == "" || row.AgentPreset == "" || row.AgentPreset == preset) {
			return row.ID
		}
	}
	return ""
}

func (p *draftSessionPreparation) prepare(parent context.Context, archived map[string]bool) {
	defer close(p.ready)
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	rows, err := p.host.List(ctx, p.path)
	if err != nil || ctx.Err() != nil {
		return
	}
	// Do not change the preset or resume a previously saved draft on a keystroke.
	if blankSessionID(rows, p.path, "", archived) != "" {
		return
	}
	session, err := p.host.PrepareDraftSession(ctx, p.path)
	if err == nil && session.ID != "" && filepath.Clean(session.CWD) == filepath.Clean(p.path) {
		p.id = session.ID
	}
}

func claimDraftSession(ctx context.Context, host draftSessionHost, path, preset string, archived map[string]bool, p *draftSessionPreparation) (dsh.Session, error) {
	var reusable string
	if p != nil {
		select {
		case <-ctx.Done():
			return dsh.Session{}, ctx.Err()
		case <-p.ready:
			if !archived[p.id] {
				reusable = p.id
			}
		}
	}
	if reusable == "" {
		if rows, err := host.List(ctx, path); err == nil {
			reusable = blankSessionID(rows, path, preset, archived)
		}
	}
	if err := ctx.Err(); err != nil {
		return dsh.Session{}, err
	}
	// DSH atomically rechecks the directory, ownership, archive and blankness.
	// A session that has already started cannot consume this new prompt.
	return host.CreateNamedWithPreset(ctx, path, reusable, preset)
}
