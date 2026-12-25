package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

type themeContractProbe struct {
	face    any
	binding *nativeplugin.ServiceBinding
}

func (p *themeContractProbe) BindNativeService(b *nativeplugin.ServiceBinding) any {
	p.binding = b
	if service, ok := p.face.(nativeplugin.NativeServiceFace); ok {
		return service.BindNativeService(b)
	}
	return p.face
}

const themeContractDocument = `{"version":0,"plugin":{"name":"@test/theme-method-consumer","entry":"logic.js","root":"r0"},"nodes":{"r0":{"kind":"text","value":"theme consumer"}}}`

func TestNativeThemeSystemChangePublishesOnlyWhenFollowingSystem(t *testing.T) {
	dark := false
	events := nativeplugin.NewEventPublisher()
	defer events.Close()
	changes := make(chan []any, 2)
	events.Subscribe("theme/change", func(_ context.Context, args []any) error {
		changes <- args
		return nil
	})
	service := newNativeThemeService(func() bool { return dark })
	service.preference = "system"
	service.events = events
	initial := service.snapshot()
	if initial["preference"] != "system" || initial["active"].(map[string]any)["colorScheme"] != "light" {
		t.Fatalf("initial system snapshot = %#v", initial)
	}

	dark = true
	service.systemChanged()
	select {
	case args := <-changes:
		if len(args) != 1 {
			t.Fatalf("theme/change arguments = %#v", args)
		}
		snapshot, ok := args[0].(map[string]any)
		if !ok {
			t.Fatalf("theme/change snapshot = %T", args[0])
		}
		if snapshot["preference"] != "system" || snapshot["active"].(map[string]any)["colorScheme"] != "dark" {
			t.Fatalf("published system snapshot = %#v", snapshot)
		}
		if snapshot["revision"] != initial["revision"].(int)+1 {
			t.Fatalf("published revision = %v, initial = %v", snapshot["revision"], initial["revision"])
		}
	case <-time.After(time.Minute):
		t.Fatal("theme/change was not published after system palette changed")
	}

	changedRevision := service.snapshot()["revision"]
	service.systemChanged()
	if got := service.snapshot()["revision"]; got != changedRevision {
		t.Fatalf("duplicate system notification changed revision: %v -> %v", changedRevision, got)
	}
	service.mu.Lock()
	service.preference = "light"
	service.mu.Unlock()
	dark = false
	service.systemChanged()
	if got := service.snapshot()["revision"]; got != changedRevision {
		t.Fatalf("explicit light preference followed OS change: revision %v -> %v", changedRevision, got)
	}
	select {
	case args := <-changes:
		t.Fatalf("explicit preference emitted theme/change: %#v", args)
	default:
	}
}

func TestNativeThemeCustomPreferenceReachesShellAndDisposes(t *testing.T) {
	a := &desktop{}
	a.settings.drafts = map[string]map[string]any{"ui-theme": {"preference": "light"}}
	logic := `globalThis.__np={apply:function(ctx){ctx.theme.register({id:"public-shell-night",colorScheme:"dark",tokens:{}});ctx.theme.setTheme("public-shell-night");globalThis.readTheme=function(){return ctx.theme.getTheme().active.colorScheme};}}`
	runtime, probe := themeContractLoad(t, a.nativeThemeFace(), themeContractDocument, logic)
	if got := a.clientTheme(); got != "dark" {
		t.Fatalf("public custom theme did not reach actual shell preference: %q", got)
	}
	if got := themeContractEval(t, probe, "readTheme()"); got != "dark" {
		t.Fatalf("plugin consumer theme=%v", got)
	}
	if a.settings.drafts["ui-theme"]["preference"] != "light" {
		t.Fatal("custom registration wrote a fake Host preference")
	}
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	if got := a.clientTheme(); got != nativeSystemTheme() {
		t.Fatalf("active registration disposal did not restore default system theme: %s", got)
	}
}

func TestNativeThemePublicTypeValidation(t *testing.T) {
	a := &desktop{}
	logic := `globalThis.__np={apply:function(ctx){
 function rejects(fn){var rejected=false;try{fn()}catch(e){rejected=true}if(!rejected)throw Error("public theme accepted a coerced argument")}
 rejects(function(){ctx.theme.setFontSize("text","14")});
 rejects(function(){ctx.theme.setFontSize("text",true)});
 rejects(function(){ctx.theme.setFontFamily("text",14)});
 rejects(function(){ctx.theme.setTheme(new String("light"))});
 }};`
	themeContractLoad(t, a.nativeThemeFace(), themeContractDocument, logic)
}

func TestNativeThemePublicConsumerContract(t *testing.T) {
	for name, consume := range map[string]string{
		"setTheme":      `ctx.theme.setTheme("light");`,
		"setFontSize":   `ctx.theme.setFontSize("code", 15);`,
		"setFontFamily": `ctx.theme.setFontFamily("text", "Arial, sans-serif");`,
		"register":      `var remove=ctx.theme.register({id:"contract",colorScheme:"dark",tokens:{}});ctx.effect(function(){return remove});`,
	} {
		t.Run(name, func(t *testing.T) {
			a := &desktop{}
			probe := &themeContractProbe{face: a.nativeThemeFace()}
			logic := `globalThis.__np={apply:function(ctx){` + consume + `globalThis.themeConsumerCompleted=true;}}`
			runtime, err := nativeplugin.LoadDocument([]byte(themeContractDocument), []byte(logic), nativeplugin.Options{Services: map[string]any{"theme": probe}})
			if err != nil {
				t.Fatal(err)
			}
			defer runtime.Close()
			if problems := runtime.Problems(); len(problems) != 0 {
				t.Fatalf("public ctx.theme.%s consumer failed: %+v", name, problems)
			}
			var complete bool
			if err := probe.binding.Call(func() { complete = probe.binding.VM().Get("themeConsumerCompleted").ToBoolean() }); err != nil {
				t.Fatal(err)
			}
			if !complete {
				t.Fatalf("public ctx.theme.%s consumer never completed", name)
			}
		})
	}
}

func themeContractLoad(t *testing.T, face any, document, logic string) (*nativeplugin.Runtime, *themeContractProbe) {
	t.Helper()
	probe := &themeContractProbe{face: face}
	runtime, err := nativeplugin.LoadDocument([]byte(document), []byte(logic), nativeplugin.Options{Services: map[string]any{"theme": probe}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	if problems := runtime.Problems(); len(problems) != 0 {
		t.Fatalf("public theme consumer: %+v", problems)
	}
	return runtime, probe
}
func themeContractEval(t *testing.T, probe *themeContractProbe, script string) any {
	t.Helper()
	var result any
	var scriptErr error
	if err := probe.binding.Call(func() {
		value, err := probe.binding.VM().RunString(script)
		scriptErr = err
		if err == nil {
			result = value.Export()
		}
	}); err != nil {
		t.Fatal(err)
	}
	if scriptErr != nil {
		t.Fatal(scriptErr)
	}
	return result
}
func themeContractWait(t *testing.T, service *nativeThemeService) {
	t.Helper()
	service.mu.Lock()
	form := service.form
	service.mu.Unlock()
	form.service.mu.Lock()
	done := form.tail
	form.service.mu.Unlock()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("public theme Host writes did not settle")
	}
}

func TestNativeThemeRegistryConsumerValidationAndUnload(t *testing.T) {
	service := newNativeThemeService(func() bool { return false })
	var changes atomic.Int64
	service.changed = func() { changes.Add(1) }
	logic := `globalThis.__np={apply:function(ctx){globalThis.theme=ctx.theme;},e0:function(){return theme.getTheme().active.id}}`
	document := strings.Replace(themeContractDocument, `"value":"theme consumer"`, `"expr":"e0"`, 1)
	runtime, probe := themeContractLoad(t, service, document, logic)
	tester := ui.NewTester(runtime.View, 300, 100)
	tester.Frame()
	if !tester.HasText("light") {
		t.Fatalf("initial rendered theme: %v", tester.Texts())
	}
	script := `(function(){
 function check(ok,message){if(!ok)throw Error(message)}
 function rejects(fn){var threw=false;try{fn()}catch(e){threw=true}check(threw,"invalid theme value accepted")}
 [function(){theme.setTheme("missing")},function(){theme.setFontSize("title",16)},function(){theme.setFontFamily("title","Arial")},function(){theme.setFontSize("code",17)},function(){theme.setFontSize("terminal",21)},function(){theme.setFontSize("text",23)},function(){theme.setFontSize("text",9)},function(){theme.setFontSize("text",14.5)},function(){theme.setFontSize("text",NaN)},function(){theme.setFontSize("text",Infinity)}].forEach(rejects);
 rejects(function(){theme.register({id:"system",colorScheme:"light",tokens:{}})});
 rejects(function(){theme.register({id:"light",colorScheme:"light",tokens:{}})});
 rejects(function(){theme.register({id:"bad-token",colorScheme:"dark",tokens:{x:3}})});
 rejects(function(){theme.register({id:"bad-icon",colorScheme:"dark",tokens:{},icons:{unknown:"<svg/>"}})});
 var symbol="dsw-icon-chevron-down-outline-regular";
 [3,"<svg/>",'<svg xmlns="http://www.w3.org/2000/svg"/>','<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><script/></svg>','<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path id="foreign"/></svg>'].forEach(function(value){rejects(function(){var icons={};icons[symbol]=value;theme.register({id:"invalid-svg",colorScheme:"dark",tokens:{},icons:icons})})});
 var svg='<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path d="M1 1L5 5"/></svg>',icons={};icons[symbol]=svg;
 var definition={id:"consumer-night",colorScheme:"dark",tokens:{"--dsw-alias-bg-base":"rgb(1, 2, 3)"},icons:icons};
 globalThis.removeTheme=theme.register(definition);definition.tokens["--dsw-alias-bg-base"]="corrupted";icons[symbol]="corrupted";
 rejects(function(){theme.register(definition)});theme.setTheme("consumer-night");
 var snapshot=theme.getTheme();check(snapshot.preference==="consumer-night"&&snapshot.active.colorScheme==="dark","registered preference not active");
 check(snapshot.active.tokens["--dsw-alias-bg-base"]==="rgb(1, 2, 3)","theme tokens were not copied");check(snapshot.active.icons[symbol]===svg,"theme icons were not copied");check(Object.keys(snapshot.active.tokens).length===450,"complete tokens were lost");
 return "registered";
 })()`
	if got := themeContractEval(t, probe, script); got != "registered" {
		t.Fatal(got)
	}
	if !tester.FramePending() {
		t.Fatal("theme change did not invalidate the native consumer")
	}
	tester.Frame()
	if !tester.HasText("consumer-night") {
		t.Fatalf("registered theme did not reach native consumer: %v", tester.Texts())
	}
	themeContractEval(t, probe, `removeTheme();var revision=theme.getTheme().revision;removeTheme();if(theme.getTheme().revision!==revision||theme.getTheme().preference!=="system")throw Error("disposer must be idempotent and reset active preference");theme.register({id:"unload-owned",colorScheme:"dark",tokens:{}});theme.setTheme("unload-owned")`)
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	snapshot := service.snapshot()
	if snapshot["preference"] != "system" || len(snapshot["themes"].([]map[string]any)) != 2 {
		t.Fatalf("VM unload retained registered theme: %v", snapshot["themes"])
	}
	if changes.Load() < 4 {
		t.Fatal("registry changes were not delivered to the native owner")
	}
}

func TestNativeThemePublicMethodsInstalledSDKPersistenceAndRecovery(t *testing.T) {
	root := os.Getenv("DSH_MYGO_RUNTIME_ROOT")
	if root == "" {
		t.Skip("DSH_MYGO_RUNTIME_ROOT not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	state := t.TempDir()
	client, err := dsh.New(ctx, dsh.Config{RuntimeRoot: root, StateDir: state, ManagementStateDir: state, WorkingDirectory: t.TempDir(), Administration: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer closeCancel()
		if err := client.Close(); err != nil {
			t.Error(err)
		}
		if err := client.WaitClosed(closeCtx); err != nil {
			t.Error(err)
		}
	})
	forms := newNativeConfigFormsService(func(ctx context.Context, method string, args ...any) (json.RawMessage, error) {
		return client.Call(ctx, "settings", method, args...)
	})
	if err := forms.load(ctx, false); err != nil {
		t.Fatal(err)
	}
	a := &desktop{nativeConfigForms: forms}
	service := a.nativeThemeFace()
	var changes atomic.Int64
	service.mu.Lock()
	service.changed = func() { changes.Add(1) }
	service.mu.Unlock()
	logic := `globalThis.__np={apply:function(ctx){globalThis.theme=ctx.theme;theme.setTheme("light");theme.setFontSize("text",22);theme.setFontSize("code",16);theme.setFontSize("terminal",20);theme.setFontFamily("text","  Arial , sans-serif ");theme.setFontFamily("code","'JetBrains Mono', monospace");theme.setFontFamily("terminal","<>\\\"\u0001");}}`
	_, probe := themeContractLoad(t, service, themeContractDocument, logic)
	themeContractWait(t, service)
	readHost := func() settingsNamespaceView {
		t.Helper()
		raw, err := client.Call(ctx, "settings", "describe")
		if err != nil {
			t.Fatal(err)
		}
		var view settingsDescribeView
		if err := json.Unmarshal(raw, &view); err != nil {
			t.Fatal(err)
		}
		for _, row := range view.Namespaces {
			if row.NS == "ui-theme" {
				return row
			}
		}
		t.Fatal("Host ui-theme not served")
		return settingsNamespaceView{}
	}
	row := readHost()
	var value map[string]any
	_ = json.Unmarshal(row.Value, &value)
	for field, want := range map[string]any{"preference": "light", "fontSize": float64(22), "codeFontSize": float64(16), "terminalFontSize": float64(20), "textFontFamily": "\"Arial\", sans-serif", "codeFontFamily": "\"JetBrains Mono\", monospace", "terminalFontFamily": ""} {
		if value[field] != want {
			t.Fatalf("Host %s=%v, want %v", field, value[field], want)
		}
	}
	if got := themeContractEval(t, probe, `JSON.stringify(theme.getTheme())`); got == nil {
		t.Fatal("theme snapshot unavailable")
	}
	snapshot := service.snapshot()
	if snapshot["preference"] != "light" || snapshot["fontSizes"].(map[string]any)["code"] != float64(16) || snapshot["fontFamilies"].(map[string]any)["code"] != "\"JetBrains Mono\", monospace" {
		t.Fatalf("accepted Host settings not adopted: %v", snapshot["fontSizes"])
	}
	data, err := os.ReadFile(filepath.Join(state, "profiles", "native-desktop", "cordis.patch.yml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"ui-theme", "codeFontSize: 16", "terminalFontSize: 20", "JetBrains Mono"} {
		if !strings.Contains(string(data), field) {
			t.Fatalf("real Host document did not persist %q", field)
		}
	}
	themeContractEval(t, probe, `var disposeCustom=theme.register({id:"same-host-return",colorScheme:"dark",tokens:{}});theme.setTheme("same-host-return");theme.setTheme("light");if(theme.getTheme().preference!=="light")throw Error("return to already accepted Host preference failed");disposeCustom()`)
	// A competing Host commit makes this consumer stale. Its refusal must adopt
	// the accepted Host value, then allow a later public method to recover.
	if _, err := client.Call(ctx, "settings", "mutate", "ui-theme", []settingsPathOp{{Op: "set", Path: []string{"fontSize"}, Value: 18}}, row.Revision); err != nil {
		t.Fatal(err)
	}
	themeContractEval(t, probe, `theme.setFontSize("text",16)`)
	themeContractWait(t, service)
	var after map[string]any
	_ = json.Unmarshal(readHost().Value, &after)
	if after["fontSize"] != float64(18) || service.snapshot()["fontSizes"].(map[string]any)["text"] != float64(18) {
		t.Fatal("stale theme write published a draft instead of the accepted Host value")
	}
	themeContractEval(t, probe, `theme.setFontSize("text",19)`)
	themeContractWait(t, service)
	_ = json.Unmarshal(readHost().Value, &after)
	if after["fontSize"] != float64(19) {
		t.Fatal("public theme write did not recover after refusal")
	}
	themeContractEval(t, probe, `theme.setFontSize("text",10);theme.setFontSize("code",10);theme.setFontSize("terminal",10)`)
	themeContractWait(t, service)
	_ = json.Unmarshal(readHost().Value, &after)
	for _, field := range []string{"fontSize", "codeFontSize", "terminalFontSize"} {
		if after[field] != float64(10) {
			t.Fatalf("public role minimum %s not persisted: %v", field, after[field])
		}
	}
	if changes.Load() == 0 {
		t.Fatal("Host commits never notified the native theme owner")
	}
}
