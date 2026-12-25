package commandui

import (
	"errors"
	"testing"
)

// ui-commands/service.ts:238-243 excludes an unavailable contribution before
// checking the ready Host catalog for a name collision.
func TestLiveCatalogUnavailableContributionDoesNotShadowHost(t *testing.T) {
	registry := New()
	if _, err := registry.Decorate(CommandDecoration{Name: "objective", UI: action()}); err != nil {
		t.Fatal(err)
	}
	allowed := false
	dispose, err := registry.Register(CommandContribution{
		Name:      "objective",
		Available: func(Session) bool { return allowed },
		UI:        action(),
	})
	if err != nil {
		t.Fatal(err)
	}
	hosts := []HostCommand{{Name: "objective", Label: "目标"}}
	rows, err := registry.Candidates(hosts, testSession{id: "session"})
	if err != nil || len(rows) != 1 || !rows[0].Host || rows[0].Label != "目标" || rows[0].Decoration.Action == nil {
		t.Errorf("an unavailable contribution prevented the real decorated Host row: rows=%+v error=%v", rows, err)
	}
	allowed = true
	if _, err := registry.Candidates(hosts, testSession{id: "session"}); !errors.Is(err, ErrHostCollision) {
		t.Errorf("an available collision did not fail explicitly: %v", err)
	}
	dispose()
	rows, err = registry.Candidates(hosts, testSession{id: "session"})
	if err != nil || len(rows) != 1 || !rows[0].Host || rows[0].Decoration.Action == nil {
		t.Fatalf("removing the conflicting contribution lost the Host decoration: rows=%+v error=%v", rows, err)
	}
}
