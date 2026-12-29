package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui"
)

type composerCodecResult64 struct {
	text string
	err  error
}

func compileInputTriggerFixture64(t *testing.T) string {
	t.Helper()
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	output := t.TempDir()
	fixture := filepath.Join(root, ".research", "evidence", "parity64", "triggers64", "source-fixture")
	compiler := filepath.Join(root, "tools", "native-plugin-compiler", "dist", "cli.js")
	command := exec.Command("node", compiler, "compile", fixture, "-o", output, "--apply-effects", "fail")
	if log, err := command.CombinedOutput(); err != nil {
		t.Fatalf("input trigger fixture compiler: %v: %s", err, log)
	}
	return output
}

func loadCompiledInputTriggerFixture64(t *testing.T, a *desktop) *nativeplugin.Runtime {
	t.Helper()
	runtime, err := nativeplugin.LoadDir(compileInputTriggerFixture64(t), nativeplugin.Options{
		Host: nativeplugin.HostServices{Services: map[string]any{"inputTriggers": a.nativeInputTriggersFace()}},
	})
	if err != nil {
		t.Fatalf("load compiled input trigger source: %v", err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	return runtime
}

func inputTriggerBool64(t *testing.T, service *nativeInputTriggersService, expression string) bool {
	t.Helper()
	service.mu.Lock()
	var source *nativeInputTriggerSource
	for _, candidate := range service.sources {
		if candidate.active {
			source = candidate
			break
		}
	}
	service.mu.Unlock()
	if source == nil {
		t.Fatal("no registered input trigger source owns a VM")
	}
	var value goja.Value
	var runErr error
	if err := source.binding.Call(func() { value, runErr = source.binding.VM().RunString(expression) }); err != nil {
		t.Fatal(err)
	}
	if runErr != nil {
		t.Fatal(runErr)
	}
	result, ok := value.Export().(bool)
	if !ok {
		t.Fatalf("expression did not return boolean: %T", value.Export())
	}
	return result
}

func waitInputTriggerBool64(t *testing.T, view *ui.Tester, service *nativeInputTriggersService, expression string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if inputTriggerBool64(t, service, expression) {
			return
		}
		view.Frame()
		goruntime.Gosched()
	}
	t.Fatalf("timed out waiting for native input trigger expression %q", expression)
}

func serializeComposerDraftAsync64(t *testing.T, view *ui.Tester, a *desktop, ctx context.Context, snapshot workspace.DraftSnapshot) (string, error) {
	t.Helper()
	done := make(chan composerCodecResult64, 1)
	go func() {
		text, err := a.serializeComposerDraft(ctx, snapshot)
		done <- composerCodecResult64{text: text, err: err}
	}()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case result := <-done:
			return result.text, result.err
		case <-deadline.C:
			t.Fatal("timed out waiting for native input trigger codec")
			return "", errors.New("timeout")
		default:
			view.Frame()
			goruntime.Gosched()
		}
	}
}

func TestInputTriggerCompiledStructuredReferencePickAndCodecParity64(t *testing.T) {
	a, view := inputTriggerComposer64(t)
	runtime := loadCompiledInputTriggerFixture64(t, a)
	view.Type("@compiled")
	view.Frame()
	if !view.HasText("Compiled reference") {
		t.Fatalf("compiled provider candidate absent: %q", view.Texts())
	}
	inputTriggerPNG64(t, view, "compiled-structured-candidate")
	if err := view.Click("Compiled reference"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	wantDraft := "@compiled-reference:source-item-42 "
	if got := a.composerDraftText(); got != wantDraft {
		t.Fatalf("compiled structured reference draft=%q want=%q", got, wantDraft)
	}
	snapshot := a.composerDraftSnapshot()
	if len(snapshot.References) != 1 {
		t.Fatalf("structured pick was not retained as a chip: %+v", snapshot)
	}
	wantReference := workspace.DraftReference{
		Kind: composerReferenceSession, ID: "source-item-42", Title: "Compiled reference",
		Offset: 0, Length: len([]rune("@compiled-reference:source-item-42")),
		Source: "Compiled source", ClipboardText: "@compiled-reference:source-item-42",
	}
	if snapshot.References[0] != wantReference {
		t.Fatalf("compiled reference = %+v, want %+v", snapshot.References[0], wantReference)
	}
	prompt, err := serializeComposerDraftAsync64(t, view, a, context.Background(), snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if want := "<compiled-reference>source-item-42</compiled-reference> "; prompt != want {
		t.Fatalf("compiled model prompt=%q want=%q", prompt, want)
	}
	mixed := workspace.DraftSnapshot{
		Text: "@work and @compiled-reference:source-item-42",
		References: []workspace.DraftReference{
			{Kind: composerReferenceSession, ID: "local-session", Title: "work", Offset: 0, Length: 5},
			{Kind: composerReferenceSession, ID: "source-item-42", Title: "Compiled reference", Offset: 10, Length: len([]rune("@compiled-reference:source-item-42")), Source: "Compiled source", ClipboardText: "@compiled-reference:source-item-42"},
		},
	}
	mixedPrompt, err := serializeComposerDraftAsync64(t, view, a, context.Background(), mixed)
	if err != nil {
		t.Fatal(err)
	}
	wantMixed := composerReferenceMention(composerReference{Kind: composerReferenceSession, ID: "local-session", Title: "work"}) + " and <compiled-reference>source-item-42</compiled-reference>"
	if mixedPrompt != wantMixed {
		t.Fatalf("mixed canonical model prompt=%q want=%q", mixedPrompt, wantMixed)
	}
	inputTriggerPNG64(t, view, "compiled-reference-chip")
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := serializeComposerDraft(context.Background(), snapshot, a.nativePlugins.InputTriggers); err == nil || !strings.Contains(err.Error(), "no serializer") {
		t.Fatalf("disposed source was still accepted for serialization: %v", err)
	}
}

func TestInputTriggerCodecRejectsFailsAndCancelsParity64(t *testing.T) {
	t.Run("reject", func(t *testing.T) {
		a, view := inputTriggerComposer64(t)
		inputTriggerRuntime64(t, a, `globalThis.__np={apply:function(ctx){ctx.inputTriggers.registerSource({trigger:'@',name:'Reject codec',candidates:function(){return []},onPick:function(){},codec:{clipboardText:function(ref){return '@'+ref},serialize:function(){return Promise.reject(Error('codec unavailable'))}}})}}`)
		snapshot := workspace.DraftSnapshot{Text: "@ref", References: []workspace.DraftReference{{Kind: "session", ID: "ref", Title: "ref", Offset: 0, Length: 4, Source: "Reject codec", ClipboardText: "@ref"}}}
		if _, err := serializeComposerDraftAsync64(t, view, a, context.Background(), snapshot); err == nil || !strings.Contains(err.Error(), "codec unavailable") {
			t.Fatalf("codec rejection was not surfaced: %v", err)
		}
	})

	t.Run("cancel", func(t *testing.T) {
		a, view := inputTriggerComposer64(t)
		service := a.nativeInputTriggersFace()
		runtime := inputTriggerRuntime64(t, a, `globalThis.__np={apply:function(ctx){ctx.inputTriggers.registerSource({trigger:'@',name:'Pending codec',candidates:function(){return []},onPick:function(){},codec:{clipboardText:function(ref){return '@'+ref},serialize:function(ref,signal){globalThis.codecStarted=true;signal.addEventListener('abort',function(){globalThis.codecAborted=true});return new Promise(function(resolve){globalThis.codecResolve=resolve})}}})}}`)
		ctx, cancel := context.WithCancel(context.Background())
		snapshot := workspace.DraftSnapshot{Text: "@ref", References: []workspace.DraftReference{{Kind: "session", ID: "ref", Title: "ref", Offset: 0, Length: 4, Source: "Pending codec", ClipboardText: "@ref"}}}
		finished := make(chan composerCodecResult64, 1)
		go func() {
			text, err := a.serializeComposerDraft(ctx, snapshot)
			finished <- composerCodecResult64{text: text, err: err}
		}()
		waitInputTriggerBool64(t, view, service, "globalThis.codecStarted === true")
		cancel()
		select {
		case result := <-finished:
			if !errors.Is(result.err, context.Canceled) {
				t.Fatalf("cancelled codec returned %q, %v", result.text, result.err)
			}
		case <-time.After(time.Second):
			t.Fatal("codec helper did not return after cancellation")
		}
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			runtime.PumpHostCalls()
			if inputTriggerBool64(t, service, "globalThis.codecAborted === true") {
				return
			}
			view.Frame()
			goruntime.Gosched()
		}
		t.Fatal("codec cancellation did not dispatch AbortSignal to its owner")
	})

	t.Run("dispose", func(t *testing.T) {
		a, view := inputTriggerComposer64(t)
		service := a.nativeInputTriggersFace()
		runtime := inputTriggerRuntime64(t, a, `globalThis.__np={apply:function(ctx){ctx.inputTriggers.registerSource({trigger:'@',name:'Disposing codec',candidates:function(){return []},onPick:function(){},codec:{clipboardText:function(ref){return '@'+ref},serialize:function(ref){globalThis.codecStarted=true;return new Promise(function(){})}}})}}`)
		snapshot := workspace.DraftSnapshot{Text: "@ref", References: []workspace.DraftReference{{Kind: "session", ID: "ref", Title: "ref", Offset: 0, Length: 4, Source: "Disposing codec", ClipboardText: "@ref"}}}
		finished := make(chan composerCodecResult64, 1)
		go func() {
			text, err := a.serializeComposerDraft(context.Background(), snapshot)
			finished <- composerCodecResult64{text: text, err: err}
		}()
		waitInputTriggerBool64(t, view, service, "globalThis.codecStarted === true")
		if err := runtime.Close(); err != nil {
			t.Fatal(err)
		}
		select {
		case result := <-finished:
			if result.err == nil || !strings.Contains(result.err.Error(), "disposed") {
				t.Fatalf("disposed codec returned %q, %v", result.text, result.err)
			}
		case <-time.After(time.Second):
			t.Fatal("codec helper did not return after source disposal")
		}
	})
}

func TestComposerSendUsesReferenceCodecBeforeHostAcceptanceParity64(t *testing.T) {
	for _, tc := range []struct {
		name      string
		serialize string
		wantError string
	}{
		{name: "accepted", serialize: "return '<serialized>'+ref"},
		{name: "codec failure preserves draft", serialize: "throw Error('codec unavailable')", wantError: "引用序列化失败："},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, view := inputTriggerComposer64(t)
			client, logPath := composerWireBridge(t)
			a.ctx = context.Background()
			a.client = client
			a.sessionID = "s1"
			a.sending = map[string]bool{}
			a.runtimes = map[string]*projectRuntime{a.project.Path: {client: client}}
			updates := make(chan func())
			a.runtimeUI = func(fn func()) { updates <- fn }
			inputTriggerRuntime64(t, a, "globalThis.__np={apply:function(ctx){ctx.inputTriggers.registerSource({trigger:'@',name:'Send codec',candidates:function(){return []},onPick:function(){},codec:{clipboardText:function(ref){return '@'+ref},serialize:function(ref){"+tc.serialize+"}}})}}")
			snapshot := workspace.DraftSnapshot{Text: "@ref", References: []workspace.DraftReference{{Kind: composerReferenceSession, ID: "ref", Title: "Reference", Offset: 0, Length: 4, Source: "Send codec", ClipboardText: "@ref"}}}
			a.restoreComposerDraft(snapshot)
			view.Frame()
			inputTriggerPNG64(t, view, "send-codec-before")
			a.sendWithGesture(true)
			if len(a.transcript.echoes) != 1 || a.transcript.echoes[0].text != a.composerPromptText() {
				t.Fatal("missing immediate local echo for a reference")
			}

			var wire <-chan []byte
			if tc.wantError == "" {
				got := make(chan []byte, 1)
				wire = got
				go func() { got <- composerWireRequest(t, logPath, "send") }()
			}
			var sent []byte
			guard := time.NewTimer(time.Minute)
			defer guard.Stop()
			settled := false
			for !settled || tc.wantError == "" && sent == nil {
				select {
				case fn := <-updates:
					fn()
					view.Frame()
					if !a.sending["s1"] {
						settled = true
					}
				case request := <-wire:
					sent = request
				case <-guard.C:
					t.Fatal("composer send did not settle")
				}
			}
			if tc.wantError != "" {
				if len(a.transcript.echoes) != 0 {
					t.Fatal("failed reference left a pending bubble")
				}
				if a.notice == "" || !strings.Contains(a.notice, tc.wantError) {
					t.Fatalf("codec failure notice=%q", a.notice)
				}
				if !composerSnapshotsEqual(a.composerDraftSnapshot(), snapshot) {
					t.Fatalf("codec failure changed draft: %+v", a.composerDraftSnapshot())
				}
				if data, err := os.ReadFile(logPath); err == nil && bytes.Contains(data, []byte(`"op":"send"`)) {
					t.Fatalf("codec failure still sent a Host request: %s", data)
				}
				return
			}
			var request struct {
				Prompt string `json:"prompt"`
				Mode   string `json:"mode"`
			}
			if err := json.Unmarshal(sent, &request); err != nil {
				t.Fatal(err)
			}
			if request.Prompt != "<serialized>ref" || request.Mode != "queue" {
				t.Fatalf("Host request prompt=%q mode=%q", request.Prompt, request.Mode)
			}
			if got := a.composerDraftSnapshot(); got.Text != "" || len(got.References) != 0 {
				t.Fatalf("accepted reference draft was not cleared: %+v", got)
			}
			inputTriggerPNG64(t, view, "send-codec-accepted")
		})
	}
}
