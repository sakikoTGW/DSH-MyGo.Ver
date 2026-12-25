package app

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/host/dsh"
)

type draftHostStub struct {
	rows            []dsh.Session
	lists, prepares int
	prepareErr      error
	release         chan struct{}
	claims          [][3]string
}

func (h *draftHostStub) List(context.Context, string) ([]dsh.Session, error) {
	h.lists++
	return h.rows, nil
}

func (h *draftHostStub) PrepareDraftSession(ctx context.Context, cwd string) (dsh.Session, error) {
	h.prepares++
	if h.release != nil {
		select {
		case <-ctx.Done():
			return dsh.Session{}, ctx.Err()
		case <-h.release:
		}
	}
	return dsh.Session{ID: "prepared", CWD: cwd, Blank: true}, h.prepareErr
}

func (h *draftHostStub) CreateNamedWithPreset(_ context.Context, cwd, id, preset string) (dsh.Session, error) {
	h.claims = append(h.claims, [3]string{cwd, id, preset})
	return dsh.Session{ID: id, CWD: cwd, AgentPreset: preset}, nil
}

func TestDraftSessionSendDuringPreparation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := &draftHostStub{release: make(chan struct{})}
		p := &draftSessionPreparation{host: h, path: "work", ready: make(chan struct{})}
		go p.prepare(t.Context(), nil)
		synctest.Wait()
		if h.prepares != 1 || len(h.claims) != 0 {
			t.Errorf("typing should prepare one detached session, got %+v", h)
		}
		var session dsh.Session
		var err error
		go func() {
			session, err = claimDraftSession(t.Context(), h, p.path, "chosen", nil, p)
		}()
		synctest.Wait()
		if h.lists != 1 || len(h.claims) != 0 {
			t.Errorf("send raced ahead of preparation: %+v", h)
		}
		close(h.release)
		synctest.Wait()
		if err != nil || session.ID != "prepared" || h.lists != 1 || len(h.claims) != 1 ||
			h.claims[0] != [3]string{"work", "prepared", "chosen"} {
			t.Fatalf("send did not claim the prepared session with the latest preset: %+v, %v", h, err)
		}
	})
}

func TestDraftSessionOwnershipAndEmptyInput(t *testing.T) {
	a := &desktop{client: &dsh.Client{}, selectRevision: 7}
	a.project.Path = "work"
	for _, text := range []string{"", " \t\n", "  /help"} {
		a.draft = text
		a.prepareDraftSession()
		if a.draftSession != nil {
			t.Fatalf("prepared a session for %q", a.draft)
		}
	}
	p := &draftSessionPreparation{host: a.client, path: a.project.Path, revision: a.selectRevision}
	a.draft, a.draftSession = "hello", p
	a.prepareDraftSession()
	if a.draftSession != p || !p.matches(a.client, "work", 7) || p.matches(a.client, "other", 7) ||
		p.matches(a.client, "work", 8) || p.matches(&dsh.Client{}, "work", 7) {
		t.Fatal("only repeated edits in the same workspace, navigation and Host may share preparation")
	}
}

func TestDraftSessionSkipsOtherEditorsWithoutArchivingThem(t *testing.T) {
	a, current, other := workspaceSwitchFixture(t)
	for _, project := range []workspace.Project{current, other} {
		if err := a.store.SetComposerDraft(project.Path, project.Name, workspace.DraftSnapshot{Text: "keep"}); err != nil {
			t.Fatal(err)
		}
	}
	excluded := a.draftSessionExclusions(current.Path, true)
	if !excluded[current.Name] || excluded[other.Name] || a.archivedSessions[current.Name] {
		t.Fatalf("incorrect draft exclusions: %v", excluded)
	}
	if a.draftSessionExclusions(current.Path, false)[current.Name] {
		t.Fatal("an explicit navigation should still be able to resume a saved draft")
	}
}

func TestDraftSessionFallbackAndArchive(t *testing.T) {
	for _, reason := range []string{"failed", "archived", "existing"} {
		t.Run(reason, func(t *testing.T) {
			h := &draftHostStub{}
			p := &draftSessionPreparation{host: h, path: "work", ready: make(chan struct{})}
			if reason == "failed" {
				h.prepareErr = errors.New("offline")
			}
			if reason == "existing" {
				h.rows = []dsh.Session{{ID: "saved", CWD: p.path, Blank: true}}
			}
			p.prepare(t.Context(), nil)
			if (reason == "existing" && h.prepares != 0) || (reason == "archived" && p.id != "prepared") ||
				(reason == "failed" && (h.prepares != 1 || p.id != "")) {
				t.Fatalf("unexpected preparation: %+v, id=%q", h, p.id)
			}
			h.rows = []dsh.Session{
				{ID: "prepared", CWD: p.path, Blank: true},
				{ID: "busy", CWD: p.path},
				{ID: "child", CWD: p.path, Blank: true, Origin: "subagent"},
				{ID: "foreign", CWD: "other", Blank: true},
				{ID: "stale", CWD: p.path, Blank: true, AgentPreset: "other"},
				{ID: "saved", CWD: p.path, Blank: true, AgentPreset: "chosen"},
			}
			session, err := claimDraftSession(t.Context(), h, p.path, "chosen", map[string]bool{"prepared": true}, p)
			if err != nil || session.ID != "saved" || h.lists != 2 || len(h.claims) != 1 {
				t.Fatalf("failed to reuse an eligible blank session: %+v, %v", h, err)
			}
		})
	}
}

func TestDraftSessionCancelWhileWaiting(t *testing.T) {
	h := &draftHostStub{}
	p := &draftSessionPreparation{host: h, path: "work", ready: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := claimDraftSession(ctx, h, p.path, "", nil, p); !errors.Is(err, context.Canceled) || h.lists != 0 || len(h.claims) != 0 {
		t.Fatalf("canceled send reached the Host: %+v, %v", h, err)
	}
	p.prepare(ctx, nil)
	select {
	case <-p.ready:
		if p.id != "" || h.prepares != 0 {
			t.Fatal("canceled preparation created a session")
		}
	default:
		t.Fatal("canceled preparation left senders blocked")
	}
}
