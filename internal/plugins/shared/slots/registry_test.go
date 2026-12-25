package slots_test

import (
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"dsh-mygo/internal/plugins/shared/slots"
	"github.com/egoist/mygo/ui"
)

func prefix(t *testing.T) string { return t.Name() + "/" }

func assertStrings(t *testing.T, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func ownSections(t *testing.T) []slots.SettingsSection {
	t.Helper()
	var result []slots.SettingsSection
	for _, section := range slots.SettingsSections() {
		if strings.HasPrefix(section.ID, prefix(t)) {
			result = append(result, section)
		}
	}
	return result
}

func ownFooters(t *testing.T) []slots.ModelsFooterContribution {
	t.Helper()
	var result []slots.ModelsFooterContribution
	for _, footer := range slots.ModelsFooter() {
		if strings.HasPrefix(footer.ID, prefix(t)) {
			result = append(result, footer)
		}
	}
	return result
}

func ownCommands(t *testing.T, host slots.CommandHost) []slots.Command {
	t.Helper()
	var result []slots.Command
	for _, command := range slots.ShortcutCommands(host) {
		if strings.HasPrefix(command.ID, prefix(t)) {
			result = append(result, command)
		}
	}
	return result
}

func commandIDs(commands []slots.Command) []string {
	ids := make([]string, len(commands))
	for i, command := range commands {
		ids[i] = command.ID
	}
	return ids
}

func TestSettingsSectionsStableOrderAndSnapshot(t *testing.T) {
	p := prefix(t)
	for _, section := range []slots.SettingsSection{
		{ID: p + "late", Title: "late", Order: 30},
		{ID: p + "first", Title: "first", Order: 10},
		{ID: p + "second", Title: "second", Order: 10},
	} {
		section.Render = func(*ui.Context, slots.SettingsSectionHost) {}
		t.Cleanup(slots.RegisterSettingsSection(section))
	}
	got := ownSections(t)
	assertStrings(t, []string{got[0].ID, got[1].ID, got[2].ID}, []string{p + "first", p + "second", p + "late"})
	got[0].Title = "mutated snapshot"
	got[0].ID = "mutated snapshot"
	if fresh := ownSections(t); fresh[0].ID != p+"first" || fresh[0].Title != "first" {
		t.Fatalf("returned section slice aliases registry: %+v", fresh)
	}
}

func TestModelsFooterStableOrderAndSnapshot(t *testing.T) {
	p := prefix(t)
	for _, footer := range []slots.ModelsFooterContribution{
		{ID: p + "late", Owner: "late", Order: 30},
		{ID: p + "first", Owner: "first", Order: 10},
		{ID: p + "second", Owner: "second", Order: 10},
	} {
		footer.Render = func(*ui.Context, slots.ModelsFooterHost) {}
		t.Cleanup(slots.RegisterModelsFooter(footer))
	}
	got := ownFooters(t)
	assertStrings(t, []string{got[0].ID, got[1].ID, got[2].ID}, []string{p + "first", p + "second", p + "late"})
	got[0].Owner = "mutated snapshot"
	if fresh := ownFooters(t); fresh[0].Owner != "first" {
		t.Fatalf("returned footer slice aliases registry: %+v", fresh)
	}
}

func TestSettingsSectionPriorityCleanupAndRestore(t *testing.T) {
	id := prefix(t) + "page"
	var rendered string
	register := func(owner string, priority int) func() {
		cleanup := slots.RegisterSettingsSection(slots.SettingsSection{
			ID: id, Owner: owner, Title: owner, Priority: priority,
			Render: func(*ui.Context, slots.SettingsSectionHost) { rendered = owner },
		})
		t.Cleanup(cleanup)
		return cleanup
	}
	assertWinner := func(owner string) {
		t.Helper()
		got := ownSections(t)
		if len(got) != 1 || got[0].Owner != owner {
			t.Fatalf("wanted one page owned by %q, got %+v", owner, got)
		}
		got[0].Render(nil, nil)
		if rendered != owner {
			t.Fatalf("rendered %q instead of %q", rendered, owner)
		}
	}
	removeDefault := register("default", 0)
	removeLow := register("lower", -1)
	removeOld := register("old override", 10)
	removeNew := register("new override", 10)
	assertWinner("new override")
	removeOld()
	removeOld()
	assertWinner("new override")
	removeNew()
	removeNew()
	assertWinner("default")
	removeDefault()
	assertWinner("lower")
	removeLow()
	if got := ownSections(t); len(got) != 0 {
		t.Fatalf("cleanup left pages: %+v", got)
	}
}

func TestModelsFooterPriorityCleanupAndRestore(t *testing.T) {
	id := prefix(t) + "footer"
	var rendered string
	register := func(owner string, priority int) func() {
		cleanup := slots.RegisterModelsFooter(slots.ModelsFooterContribution{
			ID: id, Owner: owner, Priority: priority,
			Render: func(*ui.Context, slots.ModelsFooterHost) { rendered = owner },
		})
		t.Cleanup(cleanup)
		return cleanup
	}
	assertWinner := func(owner string) {
		t.Helper()
		got := ownFooters(t)
		if len(got) != 1 || got[0].Owner != owner {
			t.Fatalf("wanted one footer owned by %q, got %+v", owner, got)
		}
		got[0].Render(nil, nil)
		if rendered != owner {
			t.Fatalf("rendered %q instead of %q", rendered, owner)
		}
	}
	register("default", 0)
	removeOld := register("old override", 5)
	removeNew := register("new override", 5)
	removeLow := register("late lower", -5)
	assertWinner("new override")
	removeNew()
	assertWinner("old override")
	removeNew()
	assertWinner("old override")
	removeOld()
	assertWinner("default")
	removeLow()
	assertWinner("default")
}

func TestShortcutCommandsDefaultProviderOrderAndContributionRestore(t *testing.T) {
	p := prefix(t)
	register := func(id string, order, priority int, label string) func() {
		cleanup := slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{
			ID: p + id, Owner: label, Order: order, Priority: priority,
			Provide: func(slots.CommandHost) []slots.Command {
				return []slots.Command{{ID: p + id + "-action", Label: label, Run: func() {}}}
			},
		})
		t.Cleanup(cleanup)
		return cleanup
	}
	register("session", 30, 0, "session")
	register("static", 10, 0, "static")
	register("project", 20, 0, "project")
	want := []string{p + "static-action", p + "project-action", p + "session-action"}
	assertStrings(t, commandIDs(ownCommands(t, nil)), want)
	removeOld := register("project", 20, 5, "old override")
	removeNew := register("project", 20, 5, "new override")
	register("project", 20, -1, "late lower")
	got := ownCommands(t, nil)
	assertStrings(t, commandIDs(got), want)
	if got[1].Label != "new override" {
		t.Fatalf("wrong provider selected: %+v", got)
	}
	removeOld()
	removeOld()
	if got := ownCommands(t, nil); got[1].Label != "new override" {
		t.Fatalf("old cleanup removed newer provider: %+v", got)
	}
	removeNew()
	removeNew()
	got = ownCommands(t, nil)
	assertStrings(t, commandIDs(got), want)
	if got[1].Label != "project" {
		t.Fatalf("default provider was not restored: %+v", got)
	}
}

func TestShortcutCommandsActionOverridesKeepOriginalPosition(t *testing.T) {
	p := prefix(t)
	var ran string
	register := func(id string, order, priority int, label string, extra bool) func() {
		cleanup := slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{
			ID: p + id, Order: order, Priority: priority,
			Provide: func(slots.CommandHost) []slots.Command {
				result := []slots.Command{{ID: p + "shared", Label: label, Run: func() { ran = label }}}
				if extra {
					result = append(result, slots.Command{ID: p + id + "-tail", Label: id + " tail", Run: func() {}})
				}
				return result
			},
		})
		t.Cleanup(cleanup)
		return cleanup
	}
	register("base", 10, 0, "base", true)
	removeHigh := register("high", 20, 10, "high", true)
	// This equally-prioritized newer provider runs first because of Order. Its
	// action must still beat the older provider encountered later in the scan.
	removeNew := register("new", 5, 10, "new", false)
	removeLow := register("low", 30, -1, "low", false)
	want := []string{p + "shared", p + "base-tail", p + "high-tail"}
	assertWinner := func(label string, ids []string) {
		t.Helper()
		got := ownCommands(t, nil)
		assertStrings(t, commandIDs(got), ids)
		if got[0].Label != label {
			t.Fatalf("wanted %q shared command, got %+v", label, got)
		}
		got[0].Run()
		if ran != label {
			t.Fatalf("ran %q instead of %q", ran, label)
		}
	}
	assertWinner("new", want)
	removeNew()
	assertWinner("high", want)
	removeNew()
	assertWinner("high", want)
	removeHigh()
	assertWinner("base", []string{p + "shared", p + "base-tail"})
	removeLow()
	assertWinner("base", []string{p + "shared", p + "base-tail"})
}

func TestShortcutCommandsKeywordsAndActionSliceAreIndependentSnapshots(t *testing.T) {
	p := prefix(t)
	provided := []slots.Command{{ID: p + "action", Label: "original", Keywords: []string{"original keyword"}, Run: func() {}}}
	t.Cleanup(slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{
		ID: p + "provider", Provide: func(slots.CommandHost) []slots.Command { return provided },
	}))
	first := ownCommands(t, nil)
	first[0].Label = "caller mutation"
	first[0].Keywords[0] = "caller keyword"
	if provided[0].Label != "original" || provided[0].Keywords[0] != "original keyword" {
		t.Fatalf("snapshot aliases provider output: %+v", provided)
	}
	provided[0].Keywords[0] = "provider update"
	provided[0].Label = "updated"
	if first[0].Keywords[0] != "caller keyword" {
		t.Fatalf("provider mutation changed an old snapshot: %+v", first)
	}
	fresh := ownCommands(t, nil)
	if fresh[0].Label != "updated" || fresh[0].Keywords[0] != "provider update" {
		t.Fatalf("fresh snapshot did not refresh provider output: %+v", fresh)
	}
}

type commandHost struct {
	context slots.CommandContext
	runs    []slots.CommandTarget
}

func (h *commandHost) HostCommandContext() slots.CommandContext { return h.context }
func (h *commandHost) HostRunCommand(id, target string) {
	h.runs = append(h.runs, slots.CommandTarget{ID: id, Title: target})
}

func TestShortcutCommandsDynamicProviderRefreshesHostState(t *testing.T) {
	p := prefix(t)
	host := &commandHost{context: slots.CommandContext{Connecting: true}}
	t.Cleanup(slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{
		ID: p + "dynamic", Provide: func(host slots.CommandHost) []slots.Command {
			context := host.HostCommandContext()
			if !context.Connected || context.Connecting {
				return nil
			}
			var result []slots.Command
			for _, target := range context.Sessions {
				result = append(result, slots.Command{
					ID: p + target.ID, Label: target.Title,
					Run: func() { host.HostRunCommand("session-action", target.ID) },
				})
			}
			return result
		},
	}))
	if got := ownCommands(t, host); len(got) != 0 {
		t.Fatalf("connecting host should have no actions: %+v", got)
	}
	host.context = slots.CommandContext{Connected: true, Sessions: []slots.CommandTarget{{ID: "one", Title: "One"}}}
	first := ownCommands(t, host)
	assertStrings(t, commandIDs(first), []string{p + "one"})
	first[0].Run()
	host.context.Sessions = []slots.CommandTarget{{ID: "two", Title: "Two"}, {ID: "three", Title: "Three"}}
	fresh := ownCommands(t, host)
	assertStrings(t, commandIDs(fresh), []string{p + "two", p + "three"})
	fresh[1].Run()
	if !reflect.DeepEqual(host.runs, []slots.CommandTarget{{ID: "session-action", Title: "one"}, {ID: "session-action", Title: "three"}}) {
		t.Fatalf("actions did not target the selected snapshot: %+v", host.runs)
	}
	host.context.Connected = false
	if got := ownCommands(t, host); len(got) != 0 {
		t.Fatalf("disconnected host retained stale actions: %+v", got)
	}
}

func TestInvalidRegistrationsAndCommandsAreIgnored(t *testing.T) {
	p := prefix(t)
	beforeSections, beforeFooters, beforeCommands := len(slots.SettingsSections()), len(slots.ModelsFooter()), len(slots.ShortcutCommands(nil))
	cleanups := []func(){
		slots.RegisterSettingsSection(slots.SettingsSection{Render: func(*ui.Context, slots.SettingsSectionHost) { t.Error("invalid page rendered") }}),
		slots.RegisterSettingsSection(slots.SettingsSection{ID: p + "nil-render"}),
		slots.RegisterModelsFooter(slots.ModelsFooterContribution{Render: func(*ui.Context, slots.ModelsFooterHost) { t.Error("invalid footer rendered") }}),
		slots.RegisterModelsFooter(slots.ModelsFooterContribution{ID: p + "nil-footer"}),
		slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{Provide: func(slots.CommandHost) []slots.Command { t.Error("invalid provider called"); return nil }}),
		slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{ID: p + "nil-provider"}),
	}
	for _, cleanup := range cleanups {
		if cleanup == nil {
			t.Fatal("invalid registration returned nil instead of no-op")
		}
		cleanup()
		cleanup()
	}
	if len(slots.SettingsSections()) != beforeSections || len(slots.ModelsFooter()) != beforeFooters || len(slots.ShortcutCommands(nil)) != beforeCommands {
		t.Fatal("invalid registrations changed the visible registries")
	}
	t.Cleanup(slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{
		ID: p + "actions", Provide: func(slots.CommandHost) []slots.Command {
			return []slots.Command{
				{Label: "missing id", Run: func() {}},
				{ID: p + "missing-label", Run: func() {}},
				{ID: p + "missing-run", Label: "missing run"},
				{ID: p + "valid", Label: "valid", Run: func() {}},
			}
		},
	}))
	assertStrings(t, commandIDs(ownCommands(t, nil)), []string{p + "valid"})
}

func TestCallbacksCanRegisterAndCleanupWithoutRegistryLocks(t *testing.T) {
	p := prefix(t)
	var removeSection, removeFooter, removeProvider func()
	removeSection = slots.RegisterSettingsSection(slots.SettingsSection{
		ID: p + "page", Render: func(*ui.Context, slots.SettingsSectionHost) {
			removeSection()
			cleanup := slots.RegisterSettingsSection(slots.SettingsSection{ID: p + "temporary-page", Render: func(*ui.Context, slots.SettingsSectionHost) {}})
			cleanup()
		},
	})
	removeFooter = slots.RegisterModelsFooter(slots.ModelsFooterContribution{
		ID: p + "footer", Render: func(*ui.Context, slots.ModelsFooterHost) {
			removeFooter()
			cleanup := slots.RegisterModelsFooter(slots.ModelsFooterContribution{ID: p + "temporary-footer", Render: func(*ui.Context, slots.ModelsFooterHost) {}})
			cleanup()
		},
	})
	removeProvider = slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{
		ID: p + "provider", Provide: func(slots.CommandHost) []slots.Command {
			removeProvider()
			cleanup := slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{ID: p + "temporary-provider", Provide: func(slots.CommandHost) []slots.Command { return nil }})
			cleanup()
			return []slots.Command{{ID: p + "once", Label: "once", Run: func() {}}}
		},
	})
	t.Cleanup(removeSection)
	t.Cleanup(removeFooter)
	t.Cleanup(removeProvider)
	sections, footers := ownSections(t), ownFooters(t)
	done := make(chan []slots.Command, 1)
	go func() {
		sections[0].Render(nil, nil)
		footers[0].Render(nil, nil)
		done <- slots.ShortcutCommands(nil)
	}()
	select {
	case got := <-done:
		assertStrings(t, commandIDs(got), []string{p + "once"})
	case <-time.After(5 * time.Second):
		t.Fatal("callback deadlocked while mutating its registry")
	}
	if len(ownSections(t)) != 0 || len(ownFooters(t)) != 0 || len(ownCommands(t, nil)) != 0 {
		t.Fatal("self-cleanup did not remove the contributions after snapshot rendering")
	}
}

func TestRegistriesConcurrentRegistrationSnapshotsAndCleanup(t *testing.T) {
	p := prefix(t)
	sectionID, footerID, commandID := p+"page", p+"footer", p+"action"
	t.Cleanup(slots.RegisterSettingsSection(slots.SettingsSection{ID: sectionID, Owner: "default", Render: func(*ui.Context, slots.SettingsSectionHost) {}}))
	t.Cleanup(slots.RegisterModelsFooter(slots.ModelsFooterContribution{ID: footerID, Owner: "default", Render: func(*ui.Context, slots.ModelsFooterHost) {}}))
	t.Cleanup(slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{ID: p + "provider", Provide: func(slots.CommandHost) []slots.Command {
		return []slots.Command{{ID: commandID, Label: "default", Run: func() {}}}
	}}))
	var workers sync.WaitGroup
	errors := make(chan error, 8)
	for worker := 0; worker < 8; worker++ {
		workers.Add(1)
		go func(worker int) {
			defer workers.Done()
			for iteration := 0; iteration < 100; iteration++ {
				owner := fmt.Sprintf("worker-%d-%d", worker, iteration)
				removeSection := slots.RegisterSettingsSection(slots.SettingsSection{ID: sectionID, Owner: owner, Priority: 10, Render: func(*ui.Context, slots.SettingsSectionHost) {}})
				removeFooter := slots.RegisterModelsFooter(slots.ModelsFooterContribution{ID: footerID, Owner: owner, Priority: 10, Render: func(*ui.Context, slots.ModelsFooterHost) {}})
				removeCommands := slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{ID: p + "provider", Priority: 10, Provide: func(slots.CommandHost) []slots.Command {
					return []slots.Command{{ID: commandID, Label: owner, Run: func() {}}}
				}})
				sections, footers, commands := slots.SettingsSections(), slots.ModelsFooter(), slots.ShortcutCommands(nil)
				sectionCount, footerCount, commandCount := 0, 0, 0
				for _, section := range sections {
					if section.ID == sectionID {
						sectionCount++
						section.Render(nil, nil)
					}
				}
				for _, footer := range footers {
					if footer.ID == footerID {
						footerCount++
						footer.Render(nil, nil)
					}
				}
				for _, command := range commands {
					if command.ID == commandID {
						commandCount++
						command.Run()
					}
				}
				removeSection()
				removeSection()
				removeFooter()
				removeFooter()
				removeCommands()
				removeCommands()
				if sectionCount != 1 || footerCount != 1 || commandCount != 1 {
					errors <- fmt.Errorf("visible duplicates or missing default: sections=%d footers=%d commands=%d", sectionCount, footerCount, commandCount)
					return
				}
			}
		}(worker)
	}
	workers.Wait()
	close(errors)
	for err := range errors {
		t.Error(err)
	}
	sections, footers, commands := ownSections(t), ownFooters(t), ownCommands(t, nil)
	if len(sections) != 1 || sections[0].Owner != "default" || len(footers) != 1 || footers[0].Owner != "default" || len(commands) != 1 || commands[0].Label != "default" {
		t.Fatalf("concurrent cleanup failed to restore defaults: sections=%+v footers=%+v commands=%+v", sections, footers, commands)
	}
}
