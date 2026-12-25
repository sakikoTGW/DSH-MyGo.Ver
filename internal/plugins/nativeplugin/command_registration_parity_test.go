package nativeplugin

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/ui/commandui"
)

// The commandUi service owns separate contribution and decoration namespaces
// across business plugins (official ui-commands/service.ts:71-86,141-168).
func commandRegistrationDisk52(t *testing.T, state, name, program string) string {
	t.Helper()
	dir := filepath.Join(state, PluginsDirName, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	document := fmt.Sprintf(`{"version":0,"plugin":{"name":%q,"entry":"logic.js","root":"root"},"components":{"root":{"render":"root","hooks":[]}},"nodes":{"root":{"kind":"text","value":"Command registration fixture"}}}`, name)
	if err := os.WriteFile(filepath.Join(dir, IRFileName), []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, LogicFileName), []byte(program), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func commandRegistrationProgram52(method, name, owner string, available bool) string {
	return fmt.Sprintf(`globalThis.__np={apply:function(ctx){
		globalThis.ctx=ctx;globalThis.copy=%q;globalThis.ran=[];
		globalThis.remove=ctx.commandUi.%s({name:%q,label:function(){return copy},description:function(){return copy+' description'},available:function(){return %t},ui:{kind:'action',run:function(session){ran.push(%q+':'+session.sessionId)}}});
	}}`, owner, method, name, available, owner)
}

func commandRegistrationAttempt52(method, name, owner string) string {
	return fmt.Sprintf(`globalThis.rejected=false;globalThis.failure='';try{
		globalThis.remove=ctx.commandUi.%s({name:%q,label:function(){return %q},description:function(){return 'replacement description'},available:function(){return true},ui:{kind:'action',run:function(session){ran.push(%q+':'+session.sessionId)}}});
	}catch(error){rejected=true;failure=String(error.message||error)}`, method, name, owner, owner)
}

func commandRegistrationLoad52(t *testing.T, options Options, programs ...string) (string, []*Runtime) {
	t.Helper()
	state := t.TempDir()
	for index, program := range programs {
		commandRegistrationDisk52(t, state, fmt.Sprintf("registration-%02d", index), program)
	}
	runtimes, failures := LoadAll(state, options)
	for _, runtime := range runtimes {
		t.Cleanup(func() { _ = runtime.Close() })
	}
	if len(failures) != 0 || len(runtimes) != len(programs) {
		t.Fatalf("normal LoadAll/LoadDir failed: runtimes=%d failures=%v", len(runtimes), failures)
	}
	return state, runtimes
}

func commandRegistrationOptions52(method string) Options {
	options := Options{Session: BoundCommandSession("one")}
	if method == "decorate" {
		options.Commands = []commandui.HostCommand{{Name: "shared", Label: "Host shared"}}
	}
	return options
}

func commandRegistrationCandidate52(t *testing.T, runtime *Runtime, method string) commandui.Candidate {
	t.Helper()
	var rows []commandui.Candidate
	var err error
	if method == "register" {
		rows, err = runtime.CommandContributions()
	} else {
		rows, err = runtime.Commands()
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Name == "shared" {
			return row
		}
	}
	t.Fatalf("registered %s owner has no shared candidate: %+v", method, rows)
	return commandui.Candidate{}
}

func commandRegistrationRun52(t *testing.T, runtime *Runtime) {
	t.Helper()
	if err := runtime.ActivateCommand("shared", "one", map[string]any{"via": "enter", "token": "/shared"}); err != nil {
		t.Fatal(err)
	}
}

func TestNativeCommandRegistrationRejectsCrossRuntimeDuplicate(t *testing.T) {
	for _, method := range []string{"register", "decorate"} {
		for _, available := range []bool{true, false} {
			for _, hostPresent := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/available-%t/host-%t", method, available, hostPresent), func(t *testing.T) {
					options := commandRegistrationOptions52(method)
					if hostPresent {
						options.Commands = []commandui.HostCommand{{Name: "shared", Label: "Host shared"}}
					} else {
						options.Commands = nil
					}
					second := `globalThis.__np={apply:function(ctx){globalThis.ctx=ctx;globalThis.ran=[];` + commandRegistrationAttempt52(method, "shared", "Second") + `;ctx.commandUi.register({name:'independent-second',label:'Independent second',ui:{kind:'action',run:function(){ran.push('independent')}}})}}`
					_, runtimes := commandRegistrationLoad52(t, options, commandRegistrationProgram52(method, "shared", "First", available), second)
					first, rejected := runtimes[0], runtimes[1]
					host := rejected.logic.(*gojaHost)
					if !commandMenuJS(t, host, `rejected&&failure.includes('duplicate')&&failure.includes('shared')`).ToBoolean() {
						t.Fatalf("second %s was accepted before any candidate query: %s", method, commandMenuJS(t, host, `JSON.stringify({rejected:rejected,failure:failure})`).String())
					}
					if problems := nonLogProblems(rejected); len(problems) != 0 {
						t.Fatalf("a caught registration refusal escaped the plugin: %+v", problems)
					}
					if rejected.commandRegistered("shared", method == "decorate") || !rejected.commandRegistered("independent-second", false) {
						t.Fatal("the refused registration retained ownership or blocked an unrelated command")
					}
					if available && (method == "register" || hostPresent) {
						commandRegistrationRun52(t, first)
						if !commandMenuJS(t, first.logic.(*gojaHost), `ran.join(',')==='First:one'`).ToBoolean() {
							t.Fatal("the rejected plugin replaced the registered owner's callback")
						}
					}
				})
			}
		}
	}
}

func TestNativeCommandRegistrationRejectedAttemptPreservesOtherKindCallbacks(t *testing.T) {
	for _, method := range []string{"register", "decorate"} {
		t.Run(method, func(t *testing.T) {
			other := "decorate"
			if method == "decorate" {
				other = "register"
			}
			options := commandRegistrationOptions52("decorate")
			_, runtimes := commandRegistrationLoad52(t, options, commandRegistrationProgram52(method, "shared", "First", true), commandRegistrationProgram52(other, "shared", "Second", true))
			first, second := runtimes[0], runtimes[1]
			if problems := nonLogProblems(second); len(problems) != 0 {
				t.Fatalf("separate registration namespaces were conflated: %+v", problems)
			}
			host := second.logic.(*gojaHost)
			commandMenuJS(t, host, commandRegistrationAttempt52(method, "shared", "Poisoned"))
			if !commandMenuJS(t, host, `rejected&&failure.includes('duplicate')`).ToBoolean() {
				t.Fatalf("cross-runtime duplicate %s did not throw", method)
			}
			// The rejected attempt uses the same VM/name as a valid registration
			// of the other kind. A late duplicate check would poison its binders.
			commandMenuJS(t, host, `copy='Second refreshed'`)
			if other == "register" {
				row := commandRegistrationCandidate52(t, second, other)
				if row.Label != "Second refreshed" || row.Description != "Second refreshed description" {
					t.Fatalf("the refusal overwrote live copy: %+v", row)
				}
			}
			commandMenuJS(t, first.logic.(*gojaHost), `remove()`)
			commandRegistrationRun52(t, second)
			if !commandMenuJS(t, host, `ran.join(',')==='Second:one'`).ToBoolean() {
				t.Fatalf("the refusal changed the other kind's action: %s", commandMenuJS(t, host, `JSON.stringify(ran)`).String())
			}
		})
	}
}

func TestNativeCommandRegistrationDisposerAllowsSafeRetry(t *testing.T) {
	for _, method := range []string{"register", "decorate"} {
		t.Run(method, func(t *testing.T) {
			state, runtimes := commandRegistrationLoad52(t, commandRegistrationOptions52(method), commandRegistrationProgram52(method, "shared", "First", true), `globalThis.__np={apply:function(ctx){globalThis.ctx=ctx;globalThis.ran=[]}}`)
			first, second := runtimes[0], runtimes[1]
			old := commandRegistrationCandidate52(t, first, method)
			commandMenuJS(t, first.logic.(*gojaHost), `remove();remove()`)
			host := second.logic.(*gojaHost)
			commandMenuJS(t, host, commandRegistrationAttempt52(method, "shared", "Second"))
			if commandMenuJS(t, host, `rejected`).ToBoolean() {
				t.Fatalf("the explicit disposer did not free the shared name: %s", commandMenuJS(t, host, `failure`).String())
			}
			commandMenuJS(t, first.logic.(*gojaHost), `remove()`)
			if method == "register" {
				old.UI.Action.Run(BoundCommandSession("one"))
			} else {
				old.Decoration.Action.Run(BoundCommandSession("one"))
			}
			commandRegistrationRun52(t, second)
			if !commandMenuJS(t, host, `ran.join(',')==='Second:one'`).ToBoolean() || !commandMenuJS(t, first.logic.(*gojaHost), `ran.length===0`).ToBoolean() {
				t.Fatal("an old disposer/candidate removed the replacement or invoked the old owner")
			}
			commandMenuJS(t, host, `remove();remove()`)
			thirdDir := commandRegistrationDisk52(t, state, "registration-02", commandRegistrationProgram52(method, "shared", "Third", true))
			// Reuse the loaded runtime's existing options, as a later LoadDir does;
			// this test does not depend on a new registration-owner API.
			third, err := LoadDir(thirdDir, first.options)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = third.Close() })
			if problems := nonLogProblems(third); len(problems) != 0 {
				t.Fatalf("retry after repeated disposal failed: %+v", problems)
			}
			commandRegistrationRun52(t, third)
			if !commandMenuJS(t, third.logic.(*gojaHost), `ran.join(',')==='Third:one'`).ToBoolean() {
				t.Fatal("later LoadDir did not acquire the released name")
			}
		})
	}
}

func TestNativeCommandRegistrationReloadAndCloseReleaseNames(t *testing.T) {
	for _, method := range []string{"register", "decorate"} {
		for _, retirement := range []string{"reload", "close"} {
			t.Run(method+"/"+retirement, func(t *testing.T) {
				state, runtimes := commandRegistrationLoad52(t, commandRegistrationOptions52(method), commandRegistrationProgram52(method, "shared", "First", true), `globalThis.__np={apply:function(ctx){globalThis.ctx=ctx;globalThis.ran=[]}}`)
				first, second := runtimes[0], runtimes[1]
				if retirement == "reload" {
					dir := commandRegistrationDisk52(t, state, "registration-00", `globalThis.__np={apply:function(ctx){globalThis.ctx=ctx}}`)
					if err := first.Reload(dir); err != nil {
						t.Fatal(err)
					}
				} else if err := first.Close(); err != nil {
					t.Fatal(err)
				}
				if first.commandRegistered("shared", method == "decorate") {
					t.Errorf("%s retained the retired registration", retirement)
				}
				host := second.logic.(*gojaHost)
				commandMenuJS(t, host, commandRegistrationAttempt52(method, "shared", "Second"))
				if commandMenuJS(t, host, `rejected`).ToBoolean() {
					t.Fatalf("%s did not release its cross-runtime name: %s", retirement, commandMenuJS(t, host, `failure`).String())
				}
				commandRegistrationRun52(t, second)
				if !commandMenuJS(t, host, `ran.join(',')==='Second:one'`).ToBoolean() {
					t.Fatal("a surviving runtime could not use the released name")
				}
			})
		}
	}
}

func TestNativeCommandRegistrationApplyFailureReleasesNames(t *testing.T) {
	for _, method := range []string{"register", "decorate"} {
		t.Run(method, func(t *testing.T) {
			first := fmt.Sprintf(`globalThis.__np={apply:function(ctx){ctx.commandUi.%s({name:'shared',ui:{kind:'action',run:function(){}}});ctx.commandUi.register({name:'before-failure',ui:{kind:'action',run:function(){}}});throw Error('registration apply rollback marker')}}`, method)
			_, runtimes := commandRegistrationLoad52(t, commandRegistrationOptions52(method), first, commandRegistrationProgram52(method, "shared", "Second", true))
			failed, second := runtimes[0], runtimes[1]
			problems := nonLogProblems(failed)
			if len(problems) == 0 || !strings.Contains(failed.ProblemsText(), "registration apply rollback marker") {
				t.Fatalf("the intended apply failure did not run: %+v", problems)
			}
			if failed.commandRegistered("shared", method == "decorate") || failed.commandRegistered("before-failure", false) {
				t.Error("a failed apply left registered commands in its runtime")
			}
			if problems := nonLogProblems(second); len(problems) != 0 {
				t.Fatalf("a failed apply held the name against the next plugin: %+v", problems)
			}
			commandMenuJS(t, second.logic.(*gojaHost), `ctx.commandUi.register({name:'before-failure',ui:{kind:'action',run:function(){}}})`)
			commandRegistrationRun52(t, second)
			if !commandMenuJS(t, second.logic.(*gojaHost), `ran.join(',')==='Second:one'`).ToBoolean() {
				t.Fatal("the next plugin did not acquire the rolled-back name")
			}
		})
	}
}

func TestNativeCommandRegistrationContributionAndDecorationHaveSeparateNamespaces(t *testing.T) {
	for _, firstKind := range []string{"register", "decorate"} {
		t.Run(firstKind, func(t *testing.T) {
			secondKind := "decorate"
			if firstKind == "decorate" {
				secondKind = "register"
			}
			_, runtimes := commandRegistrationLoad52(t, commandRegistrationOptions52("decorate"), commandRegistrationProgram52(firstKind, "shared", "First", true), commandRegistrationProgram52(secondKind, "shared", "Second", true))
			for _, runtime := range runtimes {
				if problems := nonLogProblems(runtime); len(problems) != 0 {
					t.Fatalf("contribution and decoration wrongly share one namespace: %+v", problems)
				}
			}
			if !runtimes[0].commandRegistered("shared", firstKind == "decorate") || !runtimes[1].commandRegistered("shared", secondKind == "decorate") {
				t.Fatal("one allowed registration was silently dropped")
			}
			commandMenuJS(t, runtimes[0].logic.(*gojaHost), `remove()`)
			commandRegistrationRun52(t, runtimes[1])
			if !commandMenuJS(t, runtimes[1].logic.(*gojaHost), `ran.join(',')==='Second:one'`).ToBoolean() {
				t.Fatal("the other namespace was removed with the first registration")
			}
		})
	}
}

func TestNativeCommandRegistrationLaterLoadDirSharesLoadedOptions(t *testing.T) {
	for _, method := range []string{"register", "decorate"} {
		t.Run(method, func(t *testing.T) {
			state, runtimes := commandRegistrationLoad52(t, commandRegistrationOptions52(method), commandRegistrationProgram52(method, "shared", "First", true))
			program := `globalThis.__np={apply:function(ctx){globalThis.ctx=ctx;globalThis.ran=[];` + commandRegistrationAttempt52(method, "shared", "Later") + `}}`
			dir := commandRegistrationDisk52(t, state, "registration-01", program)
			later, err := LoadDir(dir, runtimes[0].options)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = later.Close() })
			if !commandMenuJS(t, later.logic.(*gojaHost), `rejected&&failure.includes('duplicate')`).ToBoolean() || later.commandRegistered("shared", method == "decorate") {
				t.Fatalf("later LoadDir registered a name still owned by the startup batch: %+v", later.Problems())
			}
			commandRegistrationRun52(t, runtimes[0])
			if !commandMenuJS(t, runtimes[0].logic.(*gojaHost), `ran.join(',')==='First:one'`).ToBoolean() {
				t.Fatal("the refused LoadDir changed the startup owner's callback")
			}
		})
	}
}

func TestNativeCommandRegistrationIndependentLoadsOwnSeparateNamespaces(t *testing.T) {
	for _, method := range []string{"register", "decorate"} {
		t.Run(method, func(t *testing.T) {
			_, first := commandRegistrationLoad52(t, commandRegistrationOptions52(method), commandRegistrationProgram52(method, "shared", "First desktop", true))
			_, second := commandRegistrationLoad52(t, commandRegistrationOptions52(method), commandRegistrationProgram52(method, "shared", "Second desktop", true))
			for _, runtime := range []*Runtime{first[0], second[0]} {
				if problems := nonLogProblems(runtime); len(problems) != 0 {
					t.Fatalf("an unrelated LoadAll inherited another client's namespace: %+v", problems)
				}
				commandRegistrationRun52(t, runtime)
			}
			if !commandMenuJS(t, first[0].logic.(*gojaHost), `ran.join(',')==='First desktop:one'`).ToBoolean() || !commandMenuJS(t, second[0].logic.(*gojaHost), `ran.join(',')==='Second desktop:one'`).ToBoolean() {
				t.Fatal("independent client owners shared command callbacks")
			}
		})
	}
}
