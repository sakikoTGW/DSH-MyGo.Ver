package nativeplugin

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/plugins/shared/slotsapi"
	"github.com/egoist/mygo/ui"
)

func factoryStoreRuntime(t *testing.T, scope, declaration string) *Runtime {
	t.Helper()
	document := `{
 "version":0,"plugin":{"name":"fixture/factory-store","entry":"logic.js","root":"root"},
 "components":{"counter":{"render":"button","hooks":[]}},
 "styles":{"page":{"display":"flex","flexDirection":"column","width":600,"height":300,"gap":8},"button":{"width":240,"height":32}},
 "nodes":{
  "root":{"kind":"element","tag":"div","style":"page","children":["left","right"]},
  "left":{"kind":"slot","name":"workspace.picker","props":{"factory":"workspace.picker","label":"left"}},
  "right":{"kind":"slot","name":"workspace.picker","props":{"factory":"workspace.picker","label":"right"}},
  "button":{"kind":"element","tag":"button","style":"button","events":{"onClick":"click"},"children":["text"]},
  "text":{"kind":"text","expr":"text"}
 }}`
	source := `(function(){ var factoryCalls=0;
 globalThis.__np={
 apply:function(ctx){
  var create=function(){factoryCalls++; return ctx.defineStore({name:'view',init:{count:0},actions:{increment:'increment'}})};
  var shared=create();
  ctx.slots.registerFactory({name:'workspace.picker',scope:'` + scope + `',store:` + declaration + `},'counter');
 },
 increment:function(ctx){ctx.props.draft.count++;return ctx.props.draft},
 count:function(ctx){return ctx.props.state.count},
 text:function(ctx){return ctx.props.label+': '+ctx.props.useStore('count')},
 click:function(ctx){ctx.props.actions.increment()},
 factoryCalls:function(){return factoryCalls}
 };})();`
	return newHandRuntime(t, document, source, Options{})
}

func TestFactoryExclusiveStoreSeparatesSiblingIRPositionsAndRemounts(t *testing.T) {
	runtime := factoryStoreRuntime(t, "root", "create")
	view := ui.NewTester(runtime.View, 600, 300)
	saveStoreFactoryEvidence(t, view, "factory-initial.png")
	if !view.HasText("left: 0") || !view.HasText("right: 0") {
		t.Fatalf("initial counters: %v; problems %v", view.Texts(), nonLogProblems(runtime))
	}
	clickStoreCounter(t, view, "left: 0")
	view.Frame()
	if !view.HasText("left: 1") || !view.HasText("right: 0") {
		t.Fatalf("exclusive sibling state leaked: %v", view.Texts())
	}
	clickStoreCounter(t, view, "right: 0")
	view.Frame()
	if !view.HasText("left: 1") || !view.HasText("right: 1") {
		t.Fatalf("second counter did not update independently: %v", view.Texts())
	}
	saveStoreFactoryEvidence(t, view, "factory-independent-counters.png")
	calls, err := runtime.logic.Call("factoryCalls", Call{})
	if err != nil || numberOf(t, calls) != 3 {
		t.Fatalf("factory calls after re-renders=%v, err=%v; want one template + two occurrences", calls, err)
	}
	runtime.ir.Nodes["root"].Children = []string{"right"}
	view.Frame()
	if !view.HasText("right: 1") || view.HasText("left: 1") {
		t.Fatalf("unmount changed surviving Factory state: %v", view.Texts())
	}
	runtime.ir.Nodes["root"].Children = []string{"left", "right"}
	view.Frame()
	if !view.HasText("left: 0") || !view.HasText("right: 1") {
		t.Fatalf("remount did not reset only removed occurrence: %v", view.Texts())
	}
	saveStoreFactoryEvidence(t, view, "factory-remounted.png")
	if got := nonLogProblems(runtime); len(got) > 0 {
		t.Fatalf("problems: %v", got)
	}
}

func TestFactorySharedStoreKeepsSharedHandleIdentity(t *testing.T) {
	runtime := factoryStoreRuntime(t, "root", "shared")
	view := ui.NewTester(runtime.View, 600, 300)
	clickStoreCounter(t, view, "left: 0")
	view.Frame()
	if !view.HasText("left: 1") || !view.HasText("right: 1") {
		t.Fatalf("shared handle lost sharing: %v", view.Texts())
	}
}

func TestFactoryExclusiveSessionStoreRetainsSeparateSessionInstances(t *testing.T) {
	runtime := factoryStoreRuntime(t, "session", "create")
	runtime.SetSession("one")
	view := ui.NewTester(runtime.View, 600, 300)
	clickStoreCounter(t, view, "left: 0")
	view.Frame()
	runtime.SetSession("two")
	view.Frame()
	if !view.HasText("left: 0") || !view.HasText("right: 0") {
		t.Fatalf("second Session inherited state: %v", view.Texts())
	}
	runtime.SetSession("one")
	view.Frame()
	if !view.HasText("left: 1") || !view.HasText("right: 0") {
		t.Fatalf("first Session state not retained: %v", view.Texts())
	}
	runtime.ReleaseSessionStores("one")
	view.Frame()
	if !view.HasText("left: 0") {
		t.Fatalf("destroyed Session store survived: %v", view.Texts())
	}
}

func TestScopedStoreCannotFallBackToRootInstance(t *testing.T) {
	runtime := factoryStoreRuntime(t, "root", "shared")
	props := runtime.storeSeatProps(SlotContribution{Name: "scoped", Scope: slotsapi.ScopeSession, Store: "view"}, map[string]any{})
	if props["useStore"] != nil || props["actions"] != nil {
		t.Fatalf("unbound scoped store received root actions: %v", props)
	}
	found := false
	for _, problem := range nonLogProblems(runtime) {
		found = found || problem.Code == CodeSlotScopeMissing
	}
	if !found {
		t.Fatal("unbound scoped store was silently ignored")
	}
}

func saveStoreFactoryEvidence(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	dir := filepath.Join("..", "..", "..", ".cache", "parity-store-layout")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, view.Image()); err != nil {
		t.Fatal(err)
	}
}

func clickStoreCounter(t *testing.T, view *ui.Tester, label string) {
	t.Helper()
	rect, ok := view.Find(label)
	if !ok {
		t.Fatalf("counter %q missing: %v", label, view.Texts())
	}
	view.ClickAt(rect.X+rect.W/2, rect.Y+rect.H/2)
}

func entryStoreRuntime(t *testing.T, scope, declaration string) *Runtime {
	t.Helper()
	slot := "settings.general.item"
	if scope == "session" {
		slot = "conversation.session.panel.section"
	}
	document := `{
 "version":0,"plugin":{"name":"fixture/entry-store","entry":"logic.js","root":"root"},
 "components":{"left":{"render":"leftButton","hooks":[]},"right":{"render":"rightButton","hooks":[]}},
 "styles":{"button":{"width":240,"height":32}},
 "nodes":{
 "root":{"kind":"text","text":"unused"},
 "leftButton":{"kind":"element","tag":"button","style":"button","events":{"onClick":"click"},"children":["leftText"]},
 "rightButton":{"kind":"element","tag":"button","style":"button","events":{"onClick":"click"},"children":["rightText"]},
 "leftText":{"kind":"text","expr":"leftText"},"rightText":{"kind":"text","expr":"rightText"}
 }}`
	source := `(function(){var calls=0;globalThis.__np={
 apply:function(ctx){
 var create=function(){calls++;return ctx.defineStore({name:'view',init:{count:0},actions:{increment:'increment'}})};
 ` + declaration + `
 },
 increment:function(ctx){ctx.props.draft.count++;return ctx.props.draft},
 count:function(ctx){return ctx.props.state.count},
 leftText:function(ctx){return 'left: '+ctx.props.useStore('count')},
 rightText:function(ctx){return 'right: '+ctx.props.useStore('count')},
 click:function(ctx){ctx.props.actions.increment()},
 factoryCalls:function(){return calls}
 };})();`
	source = strings.ReplaceAll(source, "SLOT", slot)
	return newHandRuntime(t, document, source, Options{})
}

func TestEntryExclusiveStoreFactoryCreatesOncePerRegistrationAndSeparatesSessions(t *testing.T) {
	runtime := entryStoreRuntime(t, "session", `
 ctx.slots.register({name:'SLOT',store:create},'left');
 ctx.slots.register({name:'SLOT',store:create},'right');`)
	runtime.SetSession("one")
	view := ui.NewTester(func(c *ui.Context) { runtime.RenderSlot(c, "conversation.session.panel.section", nil) }, 600, 240)
	if !view.HasText("left: 0") || !view.HasText("right: 0") {
		t.Fatalf("entry factory did not render: %v; problems=%v", view.Texts(), nonLogProblems(runtime))
	}
	clickStoreCounter(t, view, "left: 0")
	view.Frame()
	if !view.HasText("left: 1") || !view.HasText("right: 0") {
		t.Fatalf("exclusive entry handles leaked: %v", view.Texts())
	}
	runtime.SetSession("two")
	view.Frame()
	if !view.HasText("left: 0") || !view.HasText("right: 0") {
		t.Fatalf("entry state leaked into Session two: %v", view.Texts())
	}
	clickStoreCounter(t, view, "right: 0")
	view.Frame()
	runtime.SetSession("one")
	view.Frame()
	if !view.HasText("left: 1") || !view.HasText("right: 0") {
		t.Fatalf("entry did not retain Session one state: %v", view.Texts())
	}
	calls, err := runtime.logic.Call("factoryCalls", Call{})
	if err != nil || numberOf(t, calls) != 2 {
		t.Fatalf("entry factory reran after registration: calls=%v err=%v", calls, err)
	}
	saveStoreFactoryEvidence(t, view, "entry-exclusive-session-one.png")
	runtime.ReleaseSessionStores("one")
	view.Frame()
	if !view.HasText("left: 0") {
		t.Fatalf("entry Session did not release: %v", view.Texts())
	}
	runtime.SetSession("two")
	view.Frame()
	if !view.HasText("right: 1") {
		t.Fatalf("releasing Session one reset Session two: %v", view.Texts())
	}
	if problems := nonLogProblems(runtime); len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
}

func TestEntrySharedStoreHandleSharesWithinSessionAndSeparatesSessions(t *testing.T) {
	runtime := entryStoreRuntime(t, "session", `
 var shared=create();
 ctx.slots.register({name:'SLOT',store:shared},'left');
 ctx.slots.register({name:'SLOT',store:shared},'right');`)
	runtime.SetSession("one")
	view := ui.NewTester(func(c *ui.Context) { runtime.RenderSlot(c, "conversation.session.panel.section", nil) }, 600, 240)
	clickStoreCounter(t, view, "left: 0")
	view.Frame()
	if !view.HasText("left: 1") || !view.HasText("right: 1") {
		t.Fatalf("shared entry lost handle identity: %v", view.Texts())
	}
	runtime.SetSession("two")
	view.Frame()
	if !view.HasText("left: 0") || !view.HasText("right: 0") {
		t.Fatalf("shared entry leaked between Sessions: %v", view.Texts())
	}
	runtime.SetSession("one")
	view.Frame()
	if !view.HasText("left: 1") || !view.HasText("right: 1") {
		t.Fatalf("shared entry Session memory lost: %v", view.Texts())
	}
}

func TestSessionStoreContextGenerationRejectsStaleRelease(t *testing.T) {
	for _, kind := range []string{"entry", "factory"} {
		t.Run(kind, func(t *testing.T) {
			var runtime *Runtime
			var render func(*ui.Context)
			if kind == "entry" {
				runtime = entryStoreRuntime(t, "session", `ctx.slots.register({name:'SLOT',store:create},'left');ctx.slots.register({name:'SLOT',store:create},'right');`)
				render = func(c *ui.Context) { runtime.RenderSlot(c, "conversation.session.panel.section", nil) }
			} else {
				runtime = factoryStoreRuntime(t, "session", "create")
				render = runtime.View
			}
			releaseOld := runtime.BindSessionStoreScope("one", 1)
			releaseOther := runtime.BindSessionStoreScope("two", 2)
			defer releaseOther()
			runtime.SetSession("one")
			view := ui.NewTester(render, 600, 300)
			clickStoreCounter(t, view, "left: 0")
			view.Frame()
			runtime.BindSessionStoreScope("one", 1)
			view.Frame()
			if !view.HasText("left: 1") {
				t.Fatalf("same Context generation reset state: %v", view.Texts())
			}
			runtime.SetSession("two")
			view.Frame()
			clickStoreCounter(t, view, "right: 0")
			view.Frame()
			runtime.SetSession("one")
			view.Frame()
			releaseNew := runtime.BindSessionStoreScope("one", 3)
			view.Frame()
			if !view.HasText("left: 0") || !view.HasText("right: 0") {
				t.Fatalf("replacement Context retained old instances: %v", view.Texts())
			}
			clickStoreCounter(t, view, "left: 0")
			view.Frame()
			releaseOld()
			view.Frame()
			if !view.HasText("left: 1") {
				t.Fatalf("stale Context release cleared newest state: %v", view.Texts())
			}
			releaseNew()
			view.Frame()
			if !view.HasText("left: 0") {
				t.Fatalf("latest Context release did not clear state: %v", view.Texts())
			}
			runtime.SetSession("two")
			view.Frame()
			if !view.HasText("right: 1") {
				t.Fatalf("Context release cleared unrelated Session: %v", view.Texts())
			}
		})
	}
}

func TestEntryStoreFactoryRetainsReturnedSharedHandleIdentity(t *testing.T) {
	runtime := entryStoreRuntime(t, "session", `
 var shared=create();var existing=function(){return shared};
 ctx.slots.register({name:'SLOT',store:existing},'left');
 ctx.slots.register({name:'SLOT',store:shared},'right');`)
	runtime.SetSession("one")
	view := ui.NewTester(func(c *ui.Context) { runtime.RenderSlot(c, "conversation.session.panel.section", nil) }, 600, 240)
	clickStoreCounter(t, view, "left: 0")
	view.Frame()
	if !view.HasText("left: 1") || !view.HasText("right: 1") {
		t.Fatalf("factory returning existing handle lost sharing: %v", view.Texts())
	}
}

func TestEntryStorePrivateAliasDisposesWithoutGrowthOrRevivingOldActions(t *testing.T) {
	runtime := entryStoreRuntime(t, "session", `globalThis.installEntry=function(){globalThis.entryDispose=ctx.slots.register({name:'SLOT',store:create},'left')};`)
	runtime.SetSession("one")
	host := runtime.logic.(*gojaHost)
	run := func(script string) {
		t.Helper()
		if err := host.flight(func() error { _, err := host.vm.RunString(script); return err }); err != nil {
			t.Fatal(err)
		}
	}
	run(`__np.leftText=function(ctx){globalThis.savedAction=ctx.props.actions.increment;return 'left: '+ctx.props.useStore('count')};`)
	run("installEntry()")
	view := ui.NewTester(func(c *ui.Context) {
		// RenderSlot draws an installed contribution; the host skips an empty seat.
		if len(ownSlotContributions(runtime.Slots(), "conversation.session.panel.section")) != 0 {
			runtime.RenderSlot(c, "conversation.session.panel.section", nil)
		}
	}, 600, 240)
	for cycle := 0; cycle < 16; cycle++ {
		if cycle != 0 {
			run("installEntry()")
		}
		view.Frame()
		runtime.stores.mu.Lock()
		if len(runtime.stores.seats) != 1 {
			runtime.stores.mu.Unlock()
			t.Fatalf("cycle %d retained multiple private aliases", cycle)
		}
		var seat *storeSeat
		for _, value := range runtime.stores.seats {
			seat = value
		}
		runtime.stores.mu.Unlock()
		oldInstance := seat.instanceFor("session:one")
		clickStoreCounter(t, view, "left: 0")
		view.Frame()
		run("globalThis.retiredAction=savedAction;entryDispose();entryDispose()")
		view.Frame()
		if view.HasText("left: 1") {
			t.Fatalf("cycle %d left a disposed entry visible", cycle)
		}
		runtime.stores.mu.Lock()
		count := len(runtime.stores.seats)
		runtime.stores.mu.Unlock()
		if count != 0 {
			t.Fatalf("cycle %d leaked %d private aliases", cycle, count)
		}
		run("retiredAction()")
		state := oldInstance.GetSnapshot().(map[string]any)
		if numberOf(t, state["count"]) != 1 {
			t.Fatalf("cycle %d stale action mutated retired store: %v", cycle, state)
		}
	}
	if problems := nonLogProblems(runtime); len(problems) != 0 {
		t.Fatalf("problems: %v", problems)
	}
}
