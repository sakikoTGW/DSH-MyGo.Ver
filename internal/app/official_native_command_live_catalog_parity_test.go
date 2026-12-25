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

const nativeCommandLiveCatalogBridgeMarker = "native-command-live-catalog-bridge"

func init() {
	if len(os.Args) == 2 && filepath.Base(os.Args[1]) == nativeCommandLiveCatalogBridgeMarker {
		os.Exit(serveNativeCommandLiveCatalogBridge51(os.Args[1]))
	}
}

type nativeCommandCatalogRemote51 struct {
	Status   string                             `json:"status"`
	Sessions map[string][]dsh.CommandDescriptor `json:"sessions"`
}

// Only the remote boundary is substituted. commands/list returns the configured
// Session catalog to the production cache; plugin loading and dispatch are real.
func serveNativeCommandLiveCatalogBridge51(path string) int {
	encoder := json.NewEncoder(os.Stdout)
	_ = encoder.Encode(map[string]any{"kind": "ready"})
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		line := append([]byte(nil), scanner.Bytes()...)
		journal, err := os.OpenFile(path+".jsonl", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return 1
		}
		_, _ = journal.Write(append(line, '\n'))
		_ = journal.Close()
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
		if request.Op == "close" {
			_ = encoder.Encode(response)
			return 0
		}
		if request.Service == "commands" && request.Method == "list" {
			var sessionID string
			if len(request.Args) != 1 || json.Unmarshal(request.Args[0], &sessionID) != nil {
				return 1
			}
			deadline := time.Now().Add(15 * time.Second)
			for {
				data, readErr := os.ReadFile(path + ".catalog.json")
				var remote nativeCommandCatalogRemote51
				if readErr == nil && json.Unmarshal(data, &remote) == nil && remote.Status != "pending" {
					if remote.Status == "failed" {
						response["ok"] = false
						response["error"] = map[string]any{"code": "test/catalog", "message": "live command catalog unavailable"}
					} else {
						rows := remote.Sessions[sessionID]
						if rows == nil {
							rows = []dsh.CommandDescriptor{}
						}
						response["value"] = rows
					}
					break
				}
				if time.Now().After(deadline) {
					return 1
				}
				time.Sleep(time.Millisecond)
			}
		}
		if request.Service == "commands" && request.Method == "execute" {
			response["value"] = dsh.CommandExecution{CommandID: "live-command", Result: dsh.CommandResult{Kind: "success", Text: "accepted"}}
		}
		if encoder.Encode(response) != nil {
			return 1
		}
	}
	return 0
}

type nativeCommandLiveFixture51 struct {
	commandCleanupFixture
	runtimeRoot string
}

func newNativeCommandLiveFixture51(t *testing.T, catalogs map[string][]dsh.CommandDescriptor, programs ...string) nativeCommandLiveFixture51 {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root, bridge := t.TempDir(), filepath.Join(t.TempDir(), nativeCommandLiveCatalogBridgeMarker)
	lib := filepath.Join(root, "node_modules", "@deepseek-ai", "dsh", "lib")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "profile-boot.js"), []byte("// remote transport fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bridge, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	remote := nativeCommandCatalogRemote51{Status: "ready", Sessions: catalogs}
	data, err := json.Marshal(remote)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bridge+".catalog.json", data, 0o600); err != nil {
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
	a.sending = make(map[string]bool)
	a.settings.modelsClient, a.settings.modelsLoaded, a.settings.permissionsLoaded = client, true, true
	previous := captureHostCommandCache()
	t.Cleanup(func() { restoreHostCommandCache(previous) })
	invalidateHostCommands()
	for index, program := range programs {
		dir := filepath.Join(nativePluginStateDir(a.stateDir), fmt.Sprintf("command-%02d", index))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, nativeplugin.IRFileName), []byte(nativeFileContextDocument), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, nativeplugin.LogicFileName), []byte(program), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// The same loading function as startup, with no Options.Commands override.
	runtimes, failures, index, err := loadNativePluginsIn(a.stateDir, a.nativePluginHostServices(), a.sessionID)
	if err != nil || len(failures) != 0 || len(runtimes) != len(programs) || len(index.Dirs) != len(programs) {
		t.Fatalf("normal LoadAll/LoadDir failed: runtimes=%d dirs=%d failures=%v error=%v", len(runtimes), len(index.Dirs), failures, err)
	}
	a.nativePlugins.Runtimes, a.nativePlugins.Dirs = runtimes, index.Dirs
	for _, runtime := range runtimes {
		t.Cleanup(func() { _ = runtime.Close() })
		if problems := runtime.Problems(); len(problems) != 0 {
			t.Fatalf("loaded plugin problems=%v", problems)
		}
	}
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
	f := nativeCommandLiveFixture51{commandCleanupFixture{a, view, bridge}, root}
	f.warmCatalog(t)
	t.Cleanup(func() {
		f.remote(t, nativeCommandCatalogRemote51{Status: "ready"})
		commandCleanupWait(t, f.view, func() bool {
			hostCommandsCache.Lock()
			defer hostCommandsCache.Unlock()
			return !hostCommandsCache.loading
		})
	})
	return f
}

func (f nativeCommandLiveFixture51) remote(t *testing.T, remote nativeCommandCatalogRemote51) {
	t.Helper()
	data, err := json.Marshal(remote)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.bridge+".catalog.json", data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func (f nativeCommandLiveFixture51) warmCatalog(t *testing.T) {
	t.Helper()
	f.a.hostCommandSnapshot()
	commandCleanupWait(t, f.view, func() bool {
		hostCommandsCache.Lock()
		defer hostCommandsCache.Unlock()
		return !hostCommandsCache.loading && (hostCommandsCache.loaded || hostCommandsCache.err != "")
	})
	if commandDirectoryListCalls(t, f.bridge) == 0 {
		t.Fatal("the production cache never requested commands/list")
	}
}

func nativeCommandLiveProgram51(name, spec string) string {
	return "globalThis.__np={apply:function(ctx){ctx.commandUi.decorate({name:" + fmt.Sprintf("%q", name) + ",ui:" + spec + "})}}"
}

func nativeCommandLiveLog51(f nativeCommandLiveFixture51, text string) int {
	count := 0
	for _, runtime := range f.a.nativePlugins.Runtimes {
		count += nativeCommandRichPickLogCount(runtime, text)
	}
	return count
}

func nativeCommandLiveImage51(t *testing.T, f nativeCommandLiveFixture51, stage string) {
	t.Helper()
	directory := os.Getenv("DSH_MYGO_NATIVE_COMMAND_LIVE_CATALOG_EVIDENCE")
	if directory == "" {
		directory = t.ArtifactDir()
	}
	path := filepath.Join(directory, strings.ReplaceAll(t.Name(), "/", "-")+"-"+stage+".png")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, f.view.Image()); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	wire, err := os.ReadFile(f.bridge + ".jsonl")
	if err != nil {
		t.Fatal(err)
	}
	wirePath := strings.TrimSuffix(path, ".png") + ".wire.jsonl"
	if err := os.WriteFile(wirePath, wire, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("normal plugin loader + production composer frame: %s; real transport journal: %s", path, wirePath)
}

func nativeCommandLiveGoal51() dsh.CommandDescriptor {
	return dsh.CommandDescriptor{Name: "objective", DefinitionID: "@deepseek-ai/dsh-command-goal", Input: &dsh.CommandInput{Attachments: true}}
}

// ui-commands/service.ts:254-277 resolves the ready Host row before its
// decoration. Its presentation remains owned by the descriptor, not the plugin.
func TestNativeCommandLiveCatalogMenuAndPopup(t *testing.T) {
	for _, gesture := range []string{"keyboard", "pointer"} {
		t.Run(gesture, func(t *testing.T) {
			f := newNativeCommandLiveFixture51(t, map[string][]dsh.CommandDescriptor{"one": {nativeCommandLiveGoal51()}}, nativeCommandLiveProgram51("objective", "{kind:'popupSelect',options:async()=>[{id:'one',label:'Live Host option'}],onSelect:async(option,session)=>ctx.log('live-popup:'+session.sessionId)}"))
			f.view.Type("/obj")
			f.view.Frame()
			nativeCommandLiveImage51(t, f, "menu")
			if !f.view.HasText("目标") {
				t.Fatalf("the Host's localized face was lost: %v", f.view.Texts())
			}
			if gesture == "keyboard" {
				f.view.Key(0, ui.KeyEnter)
			} else if err := f.view.Click("目标"); err != nil {
				t.Fatal(err)
			}
			f.view.Frame()
			f.view.Frame()
			nativeCommandLiveImage51(t, f, "popup")
			if !f.view.HasText("Live Host option") || f.a.draft != "/obj" || commandCleanupExecuteCalls(t, f.bridge) != 0 {
				t.Fatalf("normal-loaded decoration did not open its popup: draft=%q texts=%v Host executes=%d", f.a.draft, f.view.Texts(), commandCleanupExecuteCalls(t, f.bridge))
			}
			if err := f.view.Click("Live Host option"); err != nil {
				t.Fatal(err)
			}
			f.view.Frame()
			nativeCommandLiveImage51(t, f, "selected")
			if f.a.draft != "" || nativeCommandLiveLog51(f, "live-popup:one") != 1 || commandCleanupExecuteCalls(t, f.bridge) != 0 {
				t.Fatalf("popup selection did not consume only its token: draft=%q logs=%d", f.a.draft, nativeCommandLiveLog51(f, "live-popup:one"))
			}
		})
	}
}

// matchEnter resolves exact names before first-party aliases, then uses the
// canonical descriptor name to find the bare-only decoration (service.ts:344-356).
func TestNativeCommandLiveCatalogBareAliasesAndAttachment(t *testing.T) {
	for _, token := range []string{"目标", "goal", "objective"} {
		t.Run(token, func(t *testing.T) {
			f := newNativeCommandLiveFixture51(t, map[string][]dsh.CommandDescriptor{"one": {nativeCommandLiveGoal51()}}, nativeCommandLiveProgram51("objective", "{kind:'action',run:session=>ctx.log('live-action:'+session.sessionId)}"))
			file := f.staged("keep-live.pdf", "live-receipt")
			f.view.Frame()
			f.view.Type("/" + token)
			f.view.Frame()
			f.view.Key(0, ui.KeyEscape)
			f.view.Frame()
			f.view.Key(0, ui.KeyEnter)
			f.view.Frame()
			nativeCommandLiveImage51(t, f, "after-enter")
			if nativeCommandLiveLog51(f, "live-action:one") != 1 || commandCleanupExecuteCalls(t, f.bridge) != 0 || f.a.draft != "" || f.a.notice != "" || !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{file}) || !f.view.HasText(file.Name) {
				t.Fatalf("bare alias did not use its real Host decoration without consuming attachments: draft=%q logs=%d Host=%d notice=%q files=%+v", f.a.draft, nativeCommandLiveLog51(f, "live-action:one"), commandCleanupExecuteCalls(t, f.bridge), f.a.notice, f.a.composerAttachmentList())
			}
		})
	}
}

func TestNativeCommandLiveCatalogArguedUsesCanonicalHost(t *testing.T) {
	for _, token := range []string{"目标", "goal", "objective"} {
		t.Run(token, func(t *testing.T) {
			f := newNativeCommandLiveFixture51(t, map[string][]dsh.CommandDescriptor{"one": {nativeCommandLiveGoal51()}}, nativeCommandLiveProgram51("objective", "{kind:'action',run:session=>ctx.log('must-not-run:'+session.sessionId)}"))
			f.staged("host-live.pdf", "host-live-receipt")
			f.view.Frame()
			f.view.Type("/" + token + " details")
			f.view.Frame()
			f.view.Key(0, ui.KeyEnter)
			args := f.submitted(t)
			var line string
			var attachments []dsh.AttachmentRef
			if len(args) != 3 || json.Unmarshal(args[1], &line) != nil || line != "/objective details" || json.Unmarshal(args[2], &attachments) != nil || len(attachments) != 1 || attachments[0].ReceiptID != "host-live-receipt" || nativeCommandLiveLog51(f, "must-not-run:one") != 0 {
				t.Fatalf("argued command did not retain its Host descriptor/envelope: %s", args)
			}
			commandCleanupWait(t, f.view, func() bool { return f.a.draft == "" })
			nativeCommandLiveImage51(t, f, "host-settled")
		})
	}
}

func TestNativeCommandLiveCatalogExactNamePrecedesAlias(t *testing.T) {
	for _, token := range []string{"目标", "goal"} {
		t.Run(token, func(t *testing.T) {
			commands := []dsh.CommandDescriptor{{Name: token, DefinitionID: "third-party/exact", Input: &dsh.CommandInput{Attachments: true}}, nativeCommandLiveGoal51()}
			f := newNativeCommandLiveFixture51(t, map[string][]dsh.CommandDescriptor{"one": commands}, nativeCommandLiveProgram51("objective", "{kind:'action',run:session=>ctx.log('wrong-alias:'+session.sessionId)}"))
			f.staged("exact-live.pdf", "exact-live-receipt")
			f.view.Frame()
			f.view.Type("/" + token)
			f.view.Frame()
			f.view.Key(0, ui.KeyEscape)
			f.view.Frame()
			f.view.Key(0, ui.KeyEnter)
			args := f.submitted(t)
			var line string
			if len(args) != 3 || json.Unmarshal(args[1], &line) != nil || strings.TrimSpace(line) != "/"+token || nativeCommandLiveLog51(f, "wrong-alias:one") != 0 {
				t.Fatalf("a first-party alias decoration overrode the exact Host name: %s", args)
			}
			commandCleanupWait(t, f.view, func() bool { return f.a.draft == "" })
			nativeCommandLiveImage51(t, f, "exact-host-settled")
		})
	}
}

func TestNativeCommandLiveCatalogWithdrawalKeepsContribution(t *testing.T) {
	for _, state := range []string{"empty", "failed", "pending"} {
		t.Run(state, func(t *testing.T) {
			program := "globalThis.__np={apply:function(ctx){ctx.commandUi.decorate({name:'objective',ui:{kind:'action',run:session=>ctx.log('obsolete:'+session.sessionId)}});ctx.commandUi.register({name:'local-live',label:'Local live action',ui:{kind:'action',run:session=>ctx.log('local:'+session.sessionId)}})}}"
			f := newNativeCommandLiveFixture51(t, map[string][]dsh.CommandDescriptor{"one": {nativeCommandLiveGoal51()}}, program)
			initial := f.a.nativeCommandPaletteItems()
			foundHost := false
			for _, item := range initial {
				foundHost = foundHost || item.Shortcut == "/objective"
			}
			if !foundHost {
				t.Error("the real initial Host catalog did not reach the normally loaded decoration")
			}
			status := state
			if state == "empty" {
				status = "ready"
			}
			f.remote(t, nativeCommandCatalogRemote51{Status: status})
			invalidateHostCommands()
			f.a.hostCommandSnapshot()
			if state != "pending" {
				f.warmCatalog(t)
			}
			for _, item := range f.a.nativeCommandPaletteItems() {
				if item.Shortcut == "/objective" {
					t.Error("obsolete Host decoration survived directory withdrawal")
				}
			}
			f.view.Type("/local-live")
			f.view.Frame()
			nativeCommandLiveImage51(t, f, "local-menu")
			if !f.view.HasText("Local live action") {
				t.Fatalf("Host %s state removed an independent contribution: %v", state, f.view.Texts())
			}
			f.view.Key(0, ui.KeyEnter)
			f.view.Frame()
			nativeCommandLiveImage51(t, f, "local-selected")
			if nativeCommandLiveLog51(f, "local:one") != 1 || nativeCommandLiveLog51(f, "obsolete:one") != 0 || commandCleanupExecuteCalls(t, f.bridge) != 0 || f.a.draft != "" {
				t.Fatalf("local contribution did not remain independently operable in %s: draft=%q notice=%q", state, f.a.draft, f.a.notice)
			}
		})
	}
}

func TestNativeCommandLiveCatalogStaleOwnerCannotActivate(t *testing.T) {
	for _, change := range []string{"session", "client", "withdrawal"} {
		t.Run(change, func(t *testing.T) {
			catalogs := map[string][]dsh.CommandDescriptor{"one": {nativeCommandLiveGoal51()}, "two": {nativeCommandLiveGoal51()}}
			f := newNativeCommandLiveFixture51(t, catalogs, nativeCommandLiveProgram51("objective", "{kind:'action',run:session=>ctx.log('owned:'+session.sessionId)}"))
			items := f.a.nativeCommandPaletteItems()
			if len(items) != 1 || items[0].Shortcut != "/objective" {
				t.Fatalf("normal-loaded decorated action missing before owner change: %+v", items)
			}
			runtime := f.a.nativePlugins.Runtimes[0]
			if change == "session" {
				if !f.a.activateComposerSession("two", false) {
					t.Fatal(f.a.notice)
				}
				f.a.sessionID = "two"
				f.a.focusInput = true
				f.warmCatalog(t)
			} else if change == "client" {
				exe, err := os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				client, err := dsh.New(f.a.ctx, dsh.Config{NodePath: exe, RuntimeRoot: f.runtimeRoot, BridgePath: f.bridge, StateDir: t.TempDir(), WorkingDirectory: f.a.project.Path})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = client.Close() })
				f.a.client, f.a.settings.modelsClient = client, client
				f.warmCatalog(t)
			} else {
				f.remote(t, nativeCommandCatalogRemote51{Status: "ready"})
				invalidateHostCommands()
				f.warmCatalog(t)
			}
			f.a.setComposerDraftText("keep current draft")
			file := f.staged("owned-live.pdf", "owned-receipt")
			f.view.Frame()
			items[0].Run()
			// Runtime.ActivateCommand carries a Session, not a connection id.
			// Only the captured palette closure can identify an obsolete client.
			if change != "client" {
				if err := runtime.ActivateCommand("objective", "one", map[string]any{"via": "palette"}); err == nil {
					t.Error("a stale direct activation was not refused")
				}
			}
			f.view.Frame()
			nativeCommandLiveImage51(t, f, "stale-action-refused")
			if nativeCommandLiveLog51(f, "owned:one") != 0 || nativeCommandLiveLog51(f, "owned:two") != 0 || f.a.draft != "keep current draft" || !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{file}) || commandCleanupExecuteCalls(t, f.bridge) != 0 {
				t.Fatalf("old %s action reached a new owner or changed its envelope: draft=%q", change, f.a.draft)
			}
			if change == "withdrawal" {
				f.remote(t, nativeCommandCatalogRemote51{Status: "ready", Sessions: catalogs})
				invalidateHostCommands()
				f.warmCatalog(t)
			}
			fresh := f.a.nativeCommandPaletteItems()
			if len(fresh) != 1 || fresh[0].Shortcut != "/objective" {
				t.Fatalf("the current owner could not obtain a fresh decorated action: %+v", fresh)
			}
			fresh[0].Run()
			f.view.Frame()
			nativeCommandLiveImage51(t, f, "fresh-action-succeeded")
			if nativeCommandLiveLog51(f, "owned:"+f.a.sessionID) != 1 || f.a.sessionID == "two" && nativeCommandLiveLog51(f, "owned:one") != 0 || f.a.draft != "keep current draft" || !reflect.DeepEqual(f.a.composerAttachmentList(), []*composerAttachment{file}) || commandCleanupExecuteCalls(t, f.bridge) != 0 {
				t.Fatalf("a fresh %s action failed or changed the draft/attachments: session=%q draft=%q", change, f.a.sessionID, f.a.draft)
			}
		})
	}
}

func TestNativeCommandLiveCatalogUnavailableCollisionKeepsHostDecoration(t *testing.T) {
	f := newNativeCommandLiveFixture51(t, map[string][]dsh.CommandDescriptor{"one": {nativeCommandLiveGoal51()}},
		nativeCommandLiveProgram51("objective", "{kind:'action',run:session=>ctx.log('host-decoration:'+session.sessionId)}"),
		"globalThis.__np={apply:function(ctx){ctx.commandUi.register({name:'objective',label:'Unavailable conflicting action',available:()=>false,ui:{kind:'action',run:session=>ctx.log('unavailable:'+session.sessionId)}})}}")
	f.view.Type("/objective")
	f.view.Frame()
	nativeCommandLiveImage51(t, f, "host-menu")
	if !f.view.HasText("目标") || f.view.HasText("Unavailable conflicting action") {
		t.Fatalf("unavailable contribution changed the Host row: %v", f.view.Texts())
	}
	f.view.Key(0, ui.KeyEnter)
	f.view.Frame()
	nativeCommandLiveImage51(t, f, "host-action")
	if nativeCommandLiveLog51(f, "host-decoration:one") != 1 || nativeCommandLiveLog51(f, "unavailable:one") != 0 || commandCleanupExecuteCalls(t, f.bridge) != 0 || f.a.draft != "" {
		t.Fatalf("unavailable collision prevented the available Host decoration: draft=%q notice=%q", f.a.draft, f.a.notice)
	}
}

func TestNativeCommandLiveCatalogAvailableCollisionIsExplicit(t *testing.T) {
	f := newNativeCommandLiveFixture51(t, map[string][]dsh.CommandDescriptor{"one": {nativeCommandLiveGoal51()}},
		"globalThis.__np={apply:function(ctx){ctx.commandUi.register({name:'objective',label:'Conflicting action',ui:{kind:'action',run:session=>ctx.log('contribution-first:'+session.sessionId)}})}}")
	f.view.Type("/objective")
	f.view.Frame()
	nativeCommandLiveImage51(t, f, "collision-menu")
	palette := f.a.nativeCommandPaletteItems()
	if f.a.notice != "" || !f.view.HasText("命令不可用") {
		t.Errorf("catalog enumeration changed the composer notice or lost the visible error menu: notice=%q texts=%v", f.a.notice, f.view.Texts())
	}
	if len(palette) != 1 || !strings.HasPrefix(palette[0].ID, nativeCommandPrefix) || !strings.Contains(palette[0].Label, "collid") || palette[0].Run == nil {
		t.Fatalf("the palette did not explicitly present its catalog error: %+v", palette)
	}
	items := f.a.slashMenuItems("objective", true)
	status := false
	for _, item := range items {
		if !item.disabled {
			t.Errorf("a colliding menu silently offered an executable row: %+v", item)
		}
		status = status || item.disabled && strings.Contains(item.description+item.name, "collid")
	}
	if !status {
		t.Errorf("Host collision did not surface an explicit menu failure: %+v", items)
	}
	// A bare Enter still follows the official contribution-first adjudication,
	// and must never downgrade into a detached Host execute.
	f.view.Key(0, ui.KeyEscape)
	f.view.Frame()
	f.view.Key(0, ui.KeyEnter)
	f.view.Frame()
	nativeCommandLiveImage51(t, f, "bare-contribution")
	if nativeCommandLiveLog51(f, "contribution-first:one") != 1 || commandCleanupExecuteCalls(t, f.bridge) != 0 || f.a.draft != "" {
		t.Fatalf("bare contribution precedence was lost after the menu failure: draft=%q notice=%q", f.a.draft, f.a.notice)
	}
	palette[0].Run()
	f.view.Frame()
	nativeCommandLiveImage51(t, f, "palette-error-selected")
	if !strings.Contains(f.a.notice, "collid") || nativeCommandLiveLog51(f, "contribution-first:one") != 1 || commandCleanupExecuteCalls(t, f.bridge) != 0 {
		t.Fatalf("explicitly selecting catalog error details executed another command or hid the failure: notice=%q", f.a.notice)
	}
}
