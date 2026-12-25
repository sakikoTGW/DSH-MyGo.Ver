package app

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

const nativeCommandRegistrationBridge52 = "native-command-registration-bridge52"

func init() {
	if len(os.Args) == 2 && filepath.Base(os.Args[1]) == nativeCommandRegistrationBridge52 {
		os.Exit(serveNativeCommandRegistration52(os.Args[1]))
	}
}

// Only the remote transport is substituted. A ready module-release handshake
// lets the real module reconciler reload plugins through its normal gate.
func serveNativeCommandRegistration52(path string) int {
	encoder := json.NewEncoder(os.Stdout)
	if encoder.Encode(map[string]any{"kind": "ready", "moduleRelease": map[string]any{"version": "registration52", "commit": "fixture"}}) != nil {
		return 1
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		journal, err := os.OpenFile(path+".jsonl", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return 1
		}
		_, writeErr := journal.Write(append(line, '\n'))
		closeErr := journal.Close()
		if writeErr != nil || closeErr != nil {
			return 1
		}
		var request struct {
			ID      string            `json:"requestId"`
			Op      string            `json:"op"`
			Service string            `json:"service"`
			Method  string            `json:"method"`
			Args    []json.RawMessage `json:"args"`
		}
		if json.Unmarshal(line, &request) != nil {
			return 1
		}
		response := map[string]any{"kind": "response", "id": request.ID, "ok": true}
		if request.Service == "commands" && request.Method == "list" {
			var sessionID string
			if len(request.Args) != 1 || json.Unmarshal(request.Args[0], &sessionID) != nil || sessionID != "one" {
				return 1
			}
			data, err := os.ReadFile(path + ".catalog.json")
			var commands []dsh.CommandDescriptor
			if err != nil || json.Unmarshal(data, &commands) != nil {
				return 1
			}
			response["value"] = commands
		}
		if request.Service == "commands" && request.Method == "execute" {
			response["value"] = dsh.CommandExecution{CommandID: "registration52", Result: dsh.CommandResult{Kind: "success", Text: "accepted"}}
		}
		if encoder.Encode(response) != nil {
			return 1
		}
		if request.Op == "close" {
			return 0
		}
	}
	return 0
}

func installNativeCommandRegistration52(t *testing.T, state, name, program string) string {
	t.Helper()
	dir := filepath.Join(nativePluginStateDir(state), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	document := fmt.Sprintf(`{"version":0,"plugin":{"name":%q,"entry":"logic.js","root":"root"},"components":{"root":{"render":"root","hooks":[]}},"nodes":{"root":{"kind":"text","value":"Command registration fixture"}}}`, name)
	if err := os.WriteFile(filepath.Join(dir, nativeplugin.IRFileName), []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, nativeplugin.LogicFileName), []byte(program), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func newNativeCommandRegistration52(t *testing.T, commands []dsh.CommandDescriptor, programs ...string) commandCleanupFixture {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	lib := filepath.Join(root, "node_modules", "@deepseek-ai", "dsh", "lib")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "profile-boot.js"), []byte("// test transport only\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bridge := filepath.Join(t.TempDir(), nativeCommandRegistrationBridge52)
	if err := os.WriteFile(bridge, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if commands == nil {
		commands = []dsh.CommandDescriptor{}
	}
	catalog, err := json.Marshal(commands)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bridge+".catalog.json", catalog, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	t.Cleanup(cancel)
	client, err := dsh.New(ctx, dsh.Config{NodePath: exe, RuntimeRoot: root, BridgePath: bridge, StateDir: t.TempDir(), WorkingDirectory: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	a, _ := composerPersistenceFixture(t)
	a.ctx, a.client, a.focusInput, a.stateDir = ctx, client, true, t.TempDir()
	a.settings.modelsClient, a.settings.modelsLoaded, a.settings.permissionsLoaded = client, true, true
	a.sending = make(map[string]bool)
	previous := captureHostCommandCache()
	t.Cleanup(func() { restoreHostCommandCache(previous) })
	invalidateHostCommands()
	for index, program := range programs {
		installNativeCommandRegistration52(t, a.stateDir, fmt.Sprintf("registration-%02d", index), program)
	}
	runtimes, failures, index, err := loadNativePluginsIn(a.stateDir, a.nativePluginHostServices(), a.sessionID)
	if err != nil || len(failures) != 0 || len(runtimes) != len(programs) || len(index.Dirs) != len(programs) {
		for _, runtime := range runtimes {
			_ = runtime.Close()
		}
		t.Fatalf("normal plugin startup failed: runtimes=%d dirs=%d failures=%v error=%v", len(runtimes), len(index.Dirs), failures, err)
	}
	a.adoptNativePlugins(runtimes, failures, index, nil, 0)
	t.Cleanup(a.closeNativePlugins)
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(24).Background(c.Theme().Background).Gap(12).Children(func() {
			if a.notice != "" {
				appText(c, a.notice)
			}
			ui.Spacer(c)
			a.composerCard(c)
		})
		a.nativePluginOverlays(c)
	}, 1000, 700)
	view.SetLocale("zh-CN")
	f := commandCleanupFixture{a, view, bridge}
	warmNativeCommandRegistration52(t, f)
	return f
}

func warmNativeCommandRegistration52(t *testing.T, f commandCleanupFixture) {
	t.Helper()
	invalidateHostCommands()
	f.a.hostCommandSnapshot()
	commandCleanupWait(t, f.view, func() bool {
		hostCommandsCache.Lock()
		defer hostCommandsCache.Unlock()
		return !hostCommandsCache.loading && (hostCommandsCache.loaded || hostCommandsCache.err != "")
	})
	if commandDirectoryListCalls(t, f.bridge) == 0 {
		t.Fatal("the real Host command directory was not requested")
	}
}

func nativeCommandRegistrationSource52(method, name, label, marker, option string, catch bool, extra string) string {
	spec := fmt.Sprintf(`{kind:'action',run:function(session){ctx.log(%q+':'+session.sessionId)}}`, marker)
	if option != "" {
		spec = fmt.Sprintf(`{kind:'popupSelect',options:async function(){return [{id:'choice',label:%q}]},onSelect:async function(option,session){ctx.log(%q+':'+session.sessionId)}}`, option, marker)
	}
	registration := fmt.Sprintf(`ctx.commandUi.%s({name:%q,label:function(){return %q},available:function(){return true},ui:%s})`, method, name, label, spec)
	body := registration + ";"
	if catch {
		body = fmt.Sprintf(`try{%s;ctx.log('registration-accepted:%s')}catch(error){ctx.log('registration-rejected:%s');ctx.log(String(error.message||error))};`, registration, method, method)
	}
	return "globalThis.__np={apply:function(ctx){" + body + extra + "}}"
}

func nativeCommandRegistrationRuntime52(t *testing.T, a *desktop, name string) *nativeplugin.Runtime {
	t.Helper()
	for _, runtime := range a.nativePlugins.Runtimes {
		if runtime.PluginName() == name {
			return runtime
		}
	}
	t.Fatalf("normal plugin roster has no %s", name)
	return nil
}

func nativeCommandRegistrationPalette52(a *desktop, shortcut string) []string {
	var labels []string
	for _, command := range a.nativeCommandPaletteItems() {
		if command.Shortcut == shortcut {
			labels = append(labels, command.Label)
		}
	}
	return labels
}

func nativeCommandRegistrationEvidence52(t *testing.T, f commandCleanupFixture, view *ui.Tester, stage string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_NATIVE_COMMAND_REGISTRATION_EVIDENCE")
	if directory == "" {
		directory = t.ArtifactDir()
	}
	base := filepath.Join(directory, strings.ReplaceAll(t.Name(), "/", "-")+"-"+stage)
	if err := os.MkdirAll(filepath.Dir(base), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(base + ".png")
	if err != nil {
		t.Fatal(err)
	}
	encodeErr := png.Encode(file, view.Image())
	closeErr := file.Close()
	if encodeErr != nil || closeErr != nil {
		t.Fatalf("save ui.Tester frame: encode=%v close=%v", encodeErr, closeErr)
	}
	wire, err := os.ReadFile(f.bridge + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(base+".wire.jsonl", wire, 0o600); err != nil {
		t.Fatal(err)
	}
	problems := make(map[string][]nativeplugin.Problem)
	for _, runtime := range f.a.nativePlugins.Runtimes {
		problems[runtime.PluginName()] = runtime.Problems()
	}
	diagnostics, err := json.MarshalIndent(struct {
		Draft    string                            `json:"draft"`
		Notice   string                            `json:"notice"`
		Texts    []string                          `json:"uiTesterTexts"`
		Problems map[string][]nativeplugin.Problem `json:"pluginProblems"`
	}{f.a.draft, f.a.notice, view.Texts(), problems}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(base+".diagnostics.json", append(diagnostics, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("real composer/plugin frame: %s.png; complete RPC journal: %s.wire.jsonl; plugin diagnostics: %s.diagnostics.json", base, base, base)
}

func TestNativeCommandRegistrationComposerUsesFirstContribution(t *testing.T) {
	for _, gesture := range []string{"keyboard", "pointer", "bare-enter"} {
		t.Run(gesture, func(t *testing.T) {
			first := nativeCommandRegistrationSource52("register", "shared-action", "First registration", "first", "", false, "")
			second := nativeCommandRegistrationSource52("register", "shared-action", "Second registration", "second", "", true, `ctx.commandUi.register({name:'independent-second',label:'Independent second',ui:{kind:'action',run:function(){ctx.log('independent')}}});`)
			f := newNativeCommandRegistration52(t, nil, first, second)
			rejected := nativeCommandRegistrationRuntime52(t, f.a, "registration-01")
			if nativeCommandRichPickLogCount(rejected, "registration-rejected:register") != 1 || nativeCommandRichPickLogCount(rejected, "registration-accepted:register") != 0 {
				t.Errorf("the second contribution was not rejected during normal startup: %+v", rejected.Problems())
			}
			if labels := nativeCommandRegistrationPalette52(f.a, "/shared-action"); !reflect.DeepEqual(labels, []string{"First registration"}) {
				t.Errorf("palette did not retain exactly the first owner: %v", labels)
			}
			file := f.staged("registration-keep.pdf", "registration-receipt")
			f.view.Frame()
			f.view.Type("/shared-action")
			f.view.Frame()
			nativeCommandRegistrationEvidence52(t, f, f.view, "menu")
			if !f.view.HasText("First registration") || f.view.HasText("Second registration") {
				t.Errorf("slash menu selected a later owner: %v", f.view.Texts())
			}
			switch gesture {
			case "pointer":
				if err := f.view.Click("First registration"); err != nil {
					t.Fatal(err)
				}
			case "bare-enter":
				f.view.Key(0, ui.KeyEscape)
				f.view.Frame()
				f.view.Key(0, ui.KeyEnter)
			default:
				f.view.Key(0, ui.KeyEnter)
			}
			f.view.Frame()
			nativeCommandRegistrationEvidence52(t, f, f.view, "after-invocation")
			firstRuntime := nativeCommandRegistrationRuntime52(t, f.a, "registration-00")
			if nativeCommandRichPickLogCount(firstRuntime, "first:one") != 1 || nativeCommandRichPickLogCount(rejected, "second:one") != 0 || f.a.draft != "" || f.a.notice != "" || commandCleanupExecuteCalls(t, f.bridge) != 0 {
				t.Fatalf("gesture did not invoke exactly the first registration: draft=%q notice=%q second=%+v", f.a.draft, f.a.notice, rejected.Problems())
			}
			if !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{file}) || !f.view.HasText(file.Name) {
				t.Fatal("client action changed the retained attachment rail")
			}
		})
	}
}

func TestNativeCommandRegistrationComposerUsesFirstDecoration(t *testing.T) {
	for _, gesture := range []string{"keyboard", "pointer", "bare-enter"} {
		t.Run(gesture, func(t *testing.T) {
			first := nativeCommandRegistrationSource52("decorate", "objective", "Unused client label", "first-popup", "First registered option", false, "")
			second := nativeCommandRegistrationSource52("decorate", "objective", "Unused replacement label", "second-popup", "Rejected option", true, "")
			f := newNativeCommandRegistration52(t, []dsh.CommandDescriptor{nativeCommandLiveGoal51()}, first, second)
			rejected := nativeCommandRegistrationRuntime52(t, f.a, "registration-01")
			if nativeCommandRichPickLogCount(rejected, "registration-rejected:decorate") != 1 || nativeCommandRichPickLogCount(rejected, "registration-accepted:decorate") != 0 {
				t.Errorf("the second decoration was not rejected at registration: %+v", rejected.Problems())
			}
			if labels := nativeCommandRegistrationPalette52(f.a, "/objective"); len(labels) != 1 {
				t.Errorf("palette contains multiple owners for the Host row: %v", labels)
			}
			token := "/obj"
			if gesture == "bare-enter" {
				token = "/objective"
			}
			f.view.Type(token)
			f.view.Frame()
			nativeCommandRegistrationEvidence52(t, f, f.view, "host-menu")
			if gesture == "pointer" {
				if err := f.view.Click("目标"); err != nil {
					t.Fatal(err)
				}
			} else {
				if gesture == "bare-enter" {
					f.view.Key(0, ui.KeyEscape)
					f.view.Frame()
				}
				f.view.Key(0, ui.KeyEnter)
			}
			f.view.Frame()
			f.view.Frame()
			nativeCommandRegistrationEvidence52(t, f, f.view, "popup")
			if !f.view.HasText("First registered option") || f.view.HasText("Rejected option") || f.a.draft != token {
				t.Fatalf("menu and bare Enter disagree on the decoration owner: draft=%q texts=%v", f.a.draft, f.view.Texts())
			}
			if err := f.view.Click("First registered option"); err != nil {
				t.Fatal(err)
			}
			f.view.Frame()
			nativeCommandRegistrationEvidence52(t, f, f.view, "selected")
			firstRuntime := nativeCommandRegistrationRuntime52(t, f.a, "registration-00")
			if nativeCommandRichPickLogCount(firstRuntime, "first-popup:one") != 1 || nativeCommandRichPickLogCount(rejected, "second-popup:one") != 0 || f.a.draft != "" || commandCleanupExecuteCalls(t, f.bridge) != 0 {
				t.Fatal("popup selection did not belong exclusively to the first registration")
			}
		})
	}
}

func TestNativeCommandRegistrationUncaughtDuplicateVisibleOnPluginCard(t *testing.T) {
	for _, method := range []string{"register", "decorate"} {
		t.Run(method, func(t *testing.T) {
			first := nativeCommandRegistrationSource52(method, "shared", "First registration", "first", "", false, "")
			second := nativeCommandRegistrationSource52(method, "shared", "Second registration", "second", "", false, "")
			f := newNativeCommandRegistration52(t, nil, first, second)
			rejected := nativeCommandRegistrationRuntime52(t, f.a, "registration-01")
			f.a.plugins.Status = "ready"
			view := nativePluginTestView(f.a, 1000, 700)
			view.SetLocale("zh-CN")
			view.Frame()
			if err := view.Click("查看 " + nativePluginDisplayTitle(rejected)); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			nativeCommandRegistrationEvidence52(t, f, view, "duplicate-diagnostic")
			texts := strings.Join(view.Texts(), "\n")
			if !strings.Contains(texts, "duplicate") || !strings.Contains(texts, "shared") || len(rejected.Problems()) == 0 {
				t.Fatalf("uncaught registration error was hidden from the real plugin card: texts=%q problems=%+v", texts, rejected.Problems())
			}
			if problems := nativeCommandRegistrationRuntime52(t, f.a, "registration-00").Problems(); len(problems) != 0 {
				t.Fatalf("the second plugin's refusal damaged the first: %+v", problems)
			}
		})
	}
}

func TestNativeCommandRegistrationReconcileSharesStartupOwner(t *testing.T) {
	first := nativeCommandRegistrationSource52("register", "shared-action", "First registration", "first", "", false, "")
	second := nativeCommandRegistrationSource52("register", "shared-action", "Second registration", "second", "", true, "")
	f := newNativeCommandRegistration52(t, nil, first)
	installNativeCommandRegistration52(t, f.a.stateDir, "registration-01", second)
	service := f.a.nativeModulesFace()
	if err := service.reconcile(); err != nil {
		t.Fatal(err)
	}
	rejected := nativeCommandRegistrationRuntime52(t, f.a, "registration-01")
	if nativeCommandRichPickLogCount(rejected, "registration-rejected:register") != 1 {
		t.Errorf("dynamic LoadDir did not share startup's registration owner: %+v", rejected.Problems())
	}
	f.view.Type("/shared-action")
	f.view.Frame()
	nativeCommandRegistrationEvidence52(t, f, f.view, "dynamic-duplicate")
	if labels := nativeCommandRegistrationPalette52(f.a, "/shared-action"); !reflect.DeepEqual(labels, []string{"First registration"}) {
		t.Errorf("a dynamically added plugin displaced the startup registration: %v", labels)
	}
	f.view.Key(0, ui.KeyEscape)
	f.view.Frame()
	f.view.Key(ui.Cmd, ui.KeyA)
	f.view.Key(0, ui.KeyBackspace)
	f.view.Frame()
	old := nativeCommandRegistrationRuntime52(t, f.a, "registration-00")
	dir := f.a.nativePlugins.Dirs[old]
	if dir != filepath.Join(nativePluginStateDir(f.a.stateDir), "registration-00") {
		t.Fatalf("unexpected temporary plugin removal target: %s", dir)
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	// This explicit graph reconciliation closes the removed owner, then retries
	// the plugin that previously reported a registration error.
	if err := service.reconcile(); err != nil {
		t.Fatal(err)
	}
	if len(f.a.nativePlugins.Runtimes) != 1 {
		t.Fatalf("removed plugin remained in the real roster: %d", len(f.a.nativePlugins.Runtimes))
	}
	replacement := nativeCommandRegistrationRuntime52(t, f.a, "registration-01")
	if nativeCommandRichPickLogCount(replacement, "registration-accepted:register") != 1 || nativeCommandRichPickLogCount(replacement, "registration-rejected:register") != 0 {
		t.Fatalf("reconciliation did not retry the freed registration: %+v", replacement.Problems())
	}
	f.view.Type("/shared-action")
	f.view.Frame()
	if err := f.view.Click("Second registration"); err != nil {
		t.Fatal(err)
	}
	f.view.Frame()
	nativeCommandRegistrationEvidence52(t, f, f.view, "dynamic-retry-selected")
	if nativeCommandRichPickLogCount(replacement, "second:one") != 1 || f.a.draft != "" || commandCleanupExecuteCalls(t, f.bridge) != 0 {
		t.Fatal("the retried dynamic owner did not run exactly once")
	}
}

func TestNativeCommandRegistrationDesktopOwnersAreIsolated(t *testing.T) {
	for _, method := range []string{"register", "decorate"} {
		t.Run(method, func(t *testing.T) {
			var commands []dsh.CommandDescriptor
			if method == "decorate" {
				commands = []dsh.CommandDescriptor{{Name: "shared-action"}}
			}
			first := newNativeCommandRegistration52(t, commands, nativeCommandRegistrationSource52(method, "shared-action", "First desktop", "desktop-first", "", false, ""))
			second := newNativeCommandRegistration52(t, commands, nativeCommandRegistrationSource52(method, "shared-action", "Second desktop", "desktop-second", "", false, ""))
			for index, f := range []commandCleanupFixture{first, second} {
				warmNativeCommandRegistration52(t, f)
				runtime := nativeCommandRegistrationRuntime52(t, f.a, "registration-00")
				if problems := runtime.Problems(); len(problems) != 0 {
					t.Fatalf("another desktop's registration leaked into this client: %+v", problems)
				}
				f.view.Type("/shared-action")
				f.view.Frame()
				f.view.Key(0, ui.KeyEscape)
				f.view.Frame()
				f.view.Key(0, ui.KeyEnter)
				f.view.Frame()
				nativeCommandRegistrationEvidence52(t, f, f.view, fmt.Sprintf("desktop-%d", index+1))
				marker := "desktop-first:one"
				if index == 1 {
					marker = "desktop-second:one"
				}
				if nativeCommandRichPickLogCount(runtime, marker) != 1 || f.a.draft != "" || commandCleanupExecuteCalls(t, f.bridge) != 0 {
					t.Fatalf("independent desktop could not invoke its own registration: marker=%s draft=%q problems=%+v", marker, f.a.draft, runtime.Problems())
				}
			}
		})
	}
}
