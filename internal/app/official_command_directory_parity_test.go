package app

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/nativeplugin"
	"dsh-mygo/internal/plugins/shared/slots"
	"github.com/egoist/mygo/ui"
)

// The pinned ui-commands/service.ts:226-251 ranks Host rows and available
// contributions together by name/label. Equal matches retain catalog then
// registration order; presentation.ts:74-85 applies usage order only to '/'.
type commandDirectoryContribution50 struct {
	name, label, description string
	unavailable              bool
}

func commandDirectoryRuntime50(t *testing.T, f commandCleanupFixture, contributions ...commandDirectoryContribution50) *nativeplugin.Runtime {
	t.Helper()
	var logic strings.Builder
	logic.WriteString("globalThis.__np={apply:function(ctx){")
	for _, contribution := range contributions {
		available := "true"
		if contribution.unavailable {
			available = "false"
		}
		fmt.Fprintf(&logic, "ctx.commandUi.register({name:%q,label:%q,description:%q,available:()=>%s,ui:{kind:'action',run:s=>ctx.log('directory-unified:'+s.sessionId+':'+%q)}});", contribution.name, contribution.label, contribution.description, available, contribution.name)
	}
	logic.WriteString("}}")
	return nativeCommandProductRuntime(t, f.a, logic.String())
}

func commandDirectoryInvocations50(runtime *nativeplugin.Runtime) []string {
	var messages []string
	for _, problem := range runtime.Problems() {
		if problem.Code == "plugin_log" && strings.HasPrefix(problem.Message, "directory-unified:") {
			messages = append(messages, problem.Message)
		}
	}
	return messages
}

func commandDirectoryEnter50(t *testing.T, f commandCleanupFixture, runtime *nativeplugin.Runtime, host, contribution string) {
	t.Helper()
	f.view.Key(0, ui.KeyEnter)
	f.view.Frame()
	commandCleanupWait(t, f.view, func() bool {
		return len(commandDirectoryInvocations50(runtime)) > 0 || commandCleanupExecuteCalls(t, f.bridge) > 0
	})
	calls, invocations := commandCleanupExecuteCalls(t, f.bridge), commandDirectoryInvocations50(runtime)
	commandCleanupImage(t, f.view, "unified-enter-"+strings.ReplaceAll(t.Name(), "/", "-"))
	if host != "" {
		if calls != 1 || len(invocations) != 0 {
			t.Fatalf("default Enter selected a different source: Host executes=%d native=%v; want Host /%s", calls, invocations, host)
		}
		args := f.submitted(t)
		var line string
		var attachments []dsh.AttachmentRef
		if len(args) != 3 || json.Unmarshal(args[1], &line) != nil || line != "/"+host || json.Unmarshal(args[2], &attachments) != nil || len(attachments) != 0 {
			t.Fatalf("default Enter used the wrong detached Host command: %s; want /%s", args, host)
		}
	} else {
		want := []string{"directory-unified:" + f.a.sessionID + ":" + contribution}
		if calls != 0 || !reflect.DeepEqual(invocations, want) {
			t.Fatalf("default Enter must invoke the ranked contribution once: native=%v Host executes=%d; want %v", invocations, calls, want)
		}
	}
	if f.a.draft != "" || f.a.notice != "" || f.a.sending[f.a.sessionID] {
		t.Fatalf("menu action did not consume only its slash token: draft=%q notice=%q ordinary-send=%v", f.a.draft, f.a.notice, f.a.sending[f.a.sessionID])
	}
}

func TestCommandDirectoryUnifiedQueryRanksBeforeHost(t *testing.T) {
	for _, tc := range []struct {
		name, query, host, contribution string
		excludedLabel                   string
		commands                        []dsh.CommandDescriptor
		native                          []commandDirectoryContribution50
	}{
		{
			name: "contribution-prefix", query: "p50needle", contribution: "p50needle",
			commands: []dsh.CommandDescriptor{{Name: "old-p50needle"}},
			native:   []commandDirectoryContribution50{{name: "p50needle", label: "Native prefix"}},
		},
		{
			name: "contribution-substring", query: "p50needle", contribution: "old-p50needle",
			commands: []dsh.CommandDescriptor{{Name: "p50n_e_e_d_l_e"}},
			native:   []commandDirectoryContribution50{{name: "old-p50needle", label: "Native substring"}},
		},
		{
			name: "host-prefix-control", query: "p50needle", host: "p50needle",
			commands: []dsh.CommandDescriptor{{Name: "p50needle"}},
			native:   []commandDirectoryContribution50{{name: "old-p50needle", label: "Native substring control"}},
		},
		{
			name: "equal-catalog-before-contribution", query: "p50needle", host: "old-p50needle",
			commands: []dsh.CommandDescriptor{{Name: "old-p50needle"}},
			native:   []commandDirectoryContribution50{{name: "other-p50needle", label: "Native tied substring"}},
		},
		{
			name: "equal-catalog-order", query: "p", host: "permission",
			commands: []dsh.CommandDescriptor{{Name: "permission"}, {Name: "plan"}},
			native:   []commandDirectoryContribution50{{name: "planet", label: "Native tied prefix"}},
		},
		{
			name: "equal-contribution-registration-order", query: "p50needle", contribution: "p50needle-second",
			commands: []dsh.CommandDescriptor{{Name: "unrelated-host"}},
			native: []commandDirectoryContribution50{
				{name: "p50needle-second", label: "Registered first"},
				{name: "p50needle-first", label: "Registered second"},
			},
		},
		{
			name: "unavailable-contribution-control", query: "p50needle", host: "old-p50needle",
			commands: []dsh.CommandDescriptor{{Name: "old-p50needle"}},
			native:   []commandDirectoryContribution50{{name: "p50needle", label: "Unavailable native prefix", unavailable: true}},
		},
		{
			name: "description-only-control", query: "p50description", contribution: "unrelated-label",
			excludedLabel: "Description-only row",
			commands:      []dsh.CommandDescriptor{{Name: "unrelated-host"}},
			native: []commandDirectoryContribution50{
				{name: "unrelated-description", label: "Description-only row", description: "p50description"},
				{name: "unrelated-label", label: "p50description label match"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := commandCatalogFixture49(t)
			f.commands(tc.commands...)
			runtime := commandDirectoryRuntime50(t, f, tc.native...)
			file := f.staged("keep-order.pdf", "receipt-unified-order")
			f.view.Frame()
			f.view.Type("/" + tc.query)
			f.view.Frame()
			commandCleanupImage(t, f.view, "unified-query-"+tc.name+"-menu")
			if tc.excludedLabel != "" && f.view.HasText(tc.excludedLabel) {
				t.Fatalf("description-only contribution reached the visible menu: %q", f.view.Texts())
			}
			for _, contribution := range tc.native {
				if contribution.unavailable && f.view.HasText(contribution.label) {
					t.Fatalf("unavailable contribution reached the menu: %q", f.view.Texts())
				}
			}
			commandDirectoryEnter50(t, f, runtime, tc.host, tc.contribution)
			commandCleanupImage(t, f.view, "unified-query-"+tc.name+"-selected")
			if !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{file}) || !f.view.HasText(file.Name) {
				t.Fatalf("ranked menu action changed the staged attachment: %+v", f.a.composerAttachmentList())
			}
		})
	}
}

func commandDirectoryRenderedOrder50(t *testing.T, view *ui.Tester, labels ...string) {
	t.Helper()
	var previous float32 = -1
	for _, label := range labels {
		box, found := view.Find(label)
		if !found || box.Y <= previous {
			t.Fatalf("visible rows must follow %v; %q at y=%v after y=%v (found=%v); texts=%q", labels, label, box.Y, previous, found, view.Texts())
		}
		previous = box.Y
	}
}

func TestCommandDirectoryUnifiedEmptyMenuUsesUsageOrder(t *testing.T) {
	f := commandCatalogFixture49(t)
	f.commands(dsh.CommandDescriptor{Name: "compact"}, dsh.CommandDescriptor{Name: "export"}, dsh.CommandDescriptor{Name: "goal"}, dsh.CommandDescriptor{Name: "p50-host-tail"})
	runtime := commandDirectoryRuntime50(t, f,
		commandDirectoryContribution50{name: "model", label: "Model choice"},
		commandDirectoryContribution50{name: "file", label: "Attach file"},
		commandDirectoryContribution50{name: "p50-native-tail", label: "Native tail"},
	)
	f.view.Type("/")
	f.view.Frame()
	commandCleanupImage(t, f.view, "unified-empty-usage-order-menu")
	commandDirectoryRenderedOrder50(t, f.view, "添加", "Attach file", "goal", "指令", "compact", "Model choice", "export", "p50-host-tail", "Native tail")
	commandDirectoryEnter50(t, f, runtime, "", "file")
	commandCleanupImage(t, f.view, "unified-empty-default-file-selected")
}

func TestCommandDirectoryUnifiedKeepsShortcutSourceAfterCommands(t *testing.T) {
	f := commandCatalogFixture49(t)
	f.commands(dsh.CommandDescriptor{Name: "old-p50needle"})
	runtime := commandDirectoryRuntime50(t, f, commandDirectoryContribution50{name: "other-p50needle", label: "Native tied substring"})
	shortcutRuns := 0
	remove := slots.RegisterShortcutCommands(slots.ShortcutCommandsContribution{
		ID: t.Name(), Owner: t.Name(), Order: -100,
		Provide: func(slots.CommandHost) []slots.Command {
			return []slots.Command{{ID: t.Name() + "/shortcut", Label: "p50needle shortcut", Run: func() { shortcutRuns++ }}}
		},
	})
	t.Cleanup(remove)
	f.view.Type("/p50needle")
	f.view.Frame()
	commandCleanupImage(t, f.view, "unified-shortcut-source-menu")
	commandDirectoryRenderedOrder50(t, f.view, "old-p50needle", "Native tied substring", "p50needle shortcut")
	commandDirectoryEnter50(t, f, runtime, "old-p50needle", "")
	if shortcutRuns != 0 {
		t.Fatalf("a shortcut prefix stole the command source's default Enter: %d", shortcutRuns)
	}
	// The completed Host pick left its token; the same query must work again.
	f.view.Type("/p50needle")
	f.view.Frame()
	if err := f.view.Click("p50needle shortcut"); err != nil {
		t.Fatalf("explicit shortcut control did not render: %v; texts=%q", err, f.view.Texts())
	}
	f.view.Frame()
	if shortcutRuns != 1 || len(commandDirectoryInvocations50(runtime)) != 0 || commandCleanupExecuteCalls(t, f.bridge) != 1 {
		t.Fatalf("explicit shortcut pick must remain operable: shortcut=%d native=%v Host executes=%d", shortcutRuns, commandDirectoryInvocations50(runtime), commandCleanupExecuteCalls(t, f.bridge))
	}
	commandCleanupImage(t, f.view, "unified-shortcut-source-selected")
}
