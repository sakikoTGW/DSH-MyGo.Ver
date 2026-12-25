package nativeplugin

// approval_full_card_consumer_test.go proves the unchanged official ui-approval
// consumer end to end: the compiler's canonical ui-approval document and logic
// module (embedded byte for byte under testdata/full-approval-card) publish a
// real PendingApproval through the uiSession service from the module's own
// approval/request waterfall listener, the registered conversation.composer
// takeover elects it, and the shared approval card answers it through the
// original callbacks in the original handlers.
//
// Nothing here re-implements the card: the panel mapping, the card body, the
// answer guards and the decision strings all run from the compiled module. The
// test supplies only the host services the module declares (sessions, remote,
// uiSession, slots, locale) and the host render site of the composer seat,
// which is the parent slot node the conversation plugin owns.
//
// The hashes pin the exact artifact and the upstream sources it came from; the
// test never reads .cache or .research at run time.

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"dsh-mygo/internal/plugins/shared/slotsapi"
	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui"
)

//go:embed testdata/full-approval-card/plugin.ir.json
var fullApprovalCardIR []byte

//go:embed testdata/full-approval-card/logic.js
var fullApprovalCardLogic []byte

// fullApprovalCardArtifactSHA256 pins the compiled artifact the test loads:
// .cache/approval-compiler-closure/output/ui-approval, the canonical full
// ui-approval output of the keyed compiler.
var fullApprovalCardArtifactSHA256 = map[string]string{
	"plugin.ir.json": "91be5b51374ed047b8292f747dae1fbd1237111712d12edd9e547e594e2cdae6",
	"logic.js":       "228a40d9e32a2817e6a5ffeb6c931a1f34fd7379084311ef5524e512d03046a6",
}

// fullApprovalCardSourceSHA256 pins the unchanged upstream sources the artifact
// was compiled from (packages/client/ui-approval/src/client). They are not read
// at run time; the hashes state which revision this proof covers.
var fullApprovalCardSourceSHA256 = map[string]string{
	"index.ts":            "9bcb71f5f05438bfa49f4d3972cc0043ebd4328bb43517a18d142133c6221307",
	"ApprovalPanel.tsx":   "0802fbcd054a23fc756cc99f36ddc19865f9163c0dc407c6717404b7181b8a56",
	"ApprovalCard.tsx":    "8195c1da052bed082880cb08ae442b34fcc8c127f1423098f97d7e7b18b007eb",
	"ApprovalWarning.tsx": "f084b1b11b71d6b38fe8bba5e4fa7e0eb78ec596ecf388cb5049fdaa60e214a8",
	"contract/slots.ts":   "cd57f226b78b402145e6b448edad6d3b2c10ba84a2078d4fd9945d5b8bd707bc",
	"locales.ts":          "2418e63457cf23628b8601b0fe9622953a3de49bd98dd6d71cff96547bf4952e",
}

// fullApprovalCardApplyWrapper records the apply context of the compiled
// module. The embedded bytes stay the canonical artifact; this is the same
// behaviour-neutral observation hook the compiled-source tests in this package
// use (TestUiSessionContractCompiledHooksReadNativeSources).
const fullApprovalCardApplyWrapper = "\n;var __fullApprovalOriginalApply=globalThis.__np.apply;" +
	"globalThis.__np.apply=function(ctx){globalThis.__fullApprovalCtx=ctx;return __fullApprovalOriginalApply(ctx)};"

// fullApprovalCardVerifyArtifact checks the embedded bytes against the pinned
// artifact hashes before anything runs on them.
func fullApprovalCardVerifyArtifact(t *testing.T) {
	t.Helper()
	for name, want := range fullApprovalCardArtifactSHA256 {
		var got []byte
		switch name {
		case "plugin.ir.json":
			got = fullApprovalCardIR
		case "logic.js":
			got = fullApprovalCardLogic
		default:
			t.Fatalf("no embedded file named %q", name)
		}
		sum := sha256.Sum256(got)
		if hex.EncodeToString(sum[:]) != want {
			t.Fatalf("embedded %s is not the pinned canonical artifact (sha256 %s)", name, hex.EncodeToString(sum[:]))
		}
	}
}

// fullApprovalCardRemote is the original remote service port: the controlled
// provider of the one waterfall the module subscribes to. It is not a
// transport; any event name the module does not declare fails the test.
type fullApprovalCardRemote struct {
	mu       sync.Mutex
	listener goja.Callable
	raw      goja.Value
	events   []string
}

func (p *fullApprovalCardRemote) BindNativeService(binding *ServiceBinding) any {
	object := binding.vm.NewObject()
	_ = object.Set("$on", func(call goja.FunctionCall) goja.Value {
		name := call.Argument(0).String()
		listener, ok := goja.AssertFunction(call.Argument(1))
		if !ok {
			panic(binding.vm.NewTypeError("remote.$on(%s) needs a listener", name))
		}
		p.mu.Lock()
		p.events = append(p.events, name)
		if name == "approval/request" {
			p.listener = listener
			// Keep the raw JS value: a goja.Callable handed back to the VM
			// becomes a native function that drops this and the second argument.
			p.raw = call.Argument(1)
		}
		p.mu.Unlock()
		return binding.vm.ToValue(func() {})
	})
	return object
}

func (p *fullApprovalCardRemote) waterfall() (goja.Callable, []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.listener, append([]string(nil), p.events...)
}

func (p *fullApprovalCardRemote) listenerValue() goja.Value {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.raw
}

// fullApprovalCardShortcuts is the original nativeShortcuts service port. The
// module registers two fixed reference rows (approval.allow, approval.reject)
// through it; the rows are the shortcut catalog's copy, not a second decision
// path.
type fullApprovalCardShortcuts struct {
	mu    sync.Mutex
	fixed []map[string]any
}

func (p *fullApprovalCardShortcuts) GetShortcutSnapshot() map[string]any {
	return map[string]any{"catalog": []any{}, "fixedCatalog": p.rows(), "config": map[string]any{}}
}

func (p *fullApprovalCardShortcuts) SubscribeShortcuts(func()) func() { return func() {} }

func (p *fullApprovalCardShortcuts) EditShortcuts(context.Context, map[string]any, any) (map[string]any, error) {
	return nil, errors.New("full approval card proof: the shortcut catalog is read-only")
}

func (p *fullApprovalCardShortcuts) SetShortcutRecording(any, bool) error { return nil }

func (p *fullApprovalCardShortcuts) RegisterFixedShortcut(entry map[string]any) (func(), error) {
	kept := make(map[string]any, len(entry))
	for name, value := range entry {
		kept[name] = value
	}
	p.mu.Lock()
	p.fixed = append(p.fixed, kept)
	p.mu.Unlock()
	return func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		for index, row := range p.fixed {
			if &row == &kept || fmt.Sprint(row["id"]) == fmt.Sprint(kept["id"]) {
				p.fixed = append(p.fixed[:index], p.fixed[index+1:]...)
				return
			}
		}
	}, nil
}

func (p *fullApprovalCardShortcuts) ObserveFixedShortcut(func(map[string]any) bool) func() {
	return func() {}
}

func (p *fullApprovalCardShortcuts) DescribeShortcutBinding(any) (map[string]any, error) {
	return nil, errors.New("full approval card proof: no shortcut binding engine")
}

func (p *fullApprovalCardShortcuts) rows() []map[string]any {
	p.mu.Lock()
	defer p.mu.Unlock()
	rows := make([]map[string]any, 0, len(p.fixed))
	for _, row := range p.fixed {
		copied := make(map[string]any, len(row))
		for name, value := range row {
			copied[name] = value
		}
		rows = append(rows, copied)
	}
	return rows
}

// fullApprovalCardHarness is one loaded consumer with its host services.
type fullApprovalCardHarness struct {
	t         *testing.T
	runtime   *Runtime
	host      *gojaHost
	service   *UiSessionService
	remote    *fullApprovalCardRemote
	shortcuts *fullApprovalCardShortcuts
}

func newFullApprovalCardHarness(t *testing.T) *fullApprovalCardHarness {
	t.Helper()
	fullApprovalCardVerifyArtifact(t)
	source := make([]byte, 0, len(fullApprovalCardLogic)+len(fullApprovalCardApplyWrapper))
	source = append(source, fullApprovalCardLogic...)
	source = append(source, fullApprovalCardApplyWrapper...)
	service := NewUiSessionService(UiSessionOptions{})
	remote := &fullApprovalCardRemote{}
	shortcuts := &fullApprovalCardShortcuts{}
	runtime, err := LoadDocument(fullApprovalCardIR, source, Options{
		Session: testSession("s1"),
		Host:    HostServices{Sessions: &fakeSessionsCatalog{}},
		Services: map[string]any{
			"uiSession":       service,
			"remote":          remote,
			"nativeShortcuts": shortcuts,
		},
	})
	if err != nil {
		t.Fatalf("load the canonical ui-approval artifact: %v", err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	host, ok := runtime.logic.(*gojaHost)
	if !ok {
		t.Fatal("the canonical artifact did not load into the in-process engine")
	}
	h := &fullApprovalCardHarness{t: t, runtime: runtime, host: host, service: service, remote: remote, shortcuts: shortcuts}
	// The document declares sessions, remote, uiSession, slots and locale: a
	// host that serves fewer would run this proof against a partial service set.
	if missing := runtime.MissingServices(); len(missing) != 0 {
		t.Fatalf("declared services not served: %v", missing)
	}
	if notes := runtime.ServiceNotes(); len(notes) != 0 {
		t.Fatalf("service notes: %+v", notes)
	}
	if problems := nonLogProblems(runtime); len(problems) != 0 {
		t.Fatalf("apply problems: %+v", problems)
	}
	// apply registered the card as Component Factory conversation.approval.card;
	// the definition component id belongs to the compiler, so it is read back
	// rather than pinned here.
	if component, _, ok := runtime.Factory("conversation.approval.card"); !ok || component == "" {
		t.Fatalf("conversation.approval.card factory = %q, %v; want the seeded ApprovalCard definition", component, ok)
	}
	// apply subscribed to exactly the approval waterfall.
	if _, events := remote.waterfall(); len(events) != 1 || events[0] != "approval/request" {
		t.Fatalf("remote events = %v, want one approval/request", events)
	}
	return h
}

// composerEntry is the seated conversation.composer takeover.
func (h *fullApprovalCardHarness) composerEntry() SlotContribution {
	for _, contribution := range h.runtime.Slots() {
		if contribution.Name == "conversation.composer" {
			return contribution
		}
	}
	h.t.Fatal("the artifact seated no conversation.composer takeover")
	return SlotContribution{}
}

func (h *fullApprovalCardHarness) assertComposerEntry() {
	h.t.Helper()
	entry := h.composerEntry()
	if _, ok := h.runtime.IR().Components[entry.Component]; !ok {
		h.t.Fatalf("composer takeover component %q is not a component of the document", entry.Component)
	}
	if node, ok := fullApprovalCardFactorySeat(h.runtime.IR(), entry.Component); !ok {
		h.t.Fatalf("composer takeover %q does not render the conversation.approval.card factory (seat node %q)", entry.Component, node)
	}
	if entry.Scope != slotsapi.ScopeSession {
		h.t.Fatalf("composer takeover scope = %q, want session", entry.Scope)
	}
	if entry.Select == nil {
		h.t.Fatal("composer takeover has no chain selector")
	}
	if entry.Locale != "approval" {
		h.t.Fatalf("composer takeover locale = %q, want approval", entry.Locale)
	}
}

// request fires the module's own approval/request waterfall listener from a
// bound session scope and returns the PendingApproval it published through the
// real uiSession service.
func (h *fullApprovalCardHarness) request(request string) goja.Value {
	h.t.Helper()
	listener, _ := h.remote.waterfall()
	if listener == nil {
		h.t.Fatal("the artifact did not subscribe to approval/request")
	}
	h.host.mu.Lock()
	_ = h.host.vm.Set("__fullApprovalListener", h.remote.listenerValue())
	h.host.mu.Unlock()
	uiSessionJS(h.t, h.host, "globalThis.__fullApprovalOutcomes=[];globalThis.__fullApprovalDelegations=0;"+
		"globalThis.__fullApprovalRef=__fullApprovalCtx.sessions.retain('s1',{source:'full-approval-card'});"+
		"globalThis.__fullApprovalScope=String(__fullApprovalCtx.sessions.scopeOf(__fullApprovalRef.binding.ctx));"+
		"__fullApprovalListener.call(__fullApprovalRef.binding.ctx,"+request+",function(){"+
		"globalThis.__fullApprovalDelegations++;return Promise.resolve('fallthrough')}).then("+
		"function(value){globalThis.__fullApprovalOutcomes.push(value)},"+
		"function(error){globalThis.__fullApprovalOutcomes.push('error:'+String(error)+'|'+(error&&error.stack?String(error.stack):''))});"+
		"globalThis.__fullApprovalPending=__fullApprovalCtx.uiSession.pendingInteractions.getSnapshot().get('s1');")
	// The listener's promise settles its synchronous half on the next pump; a
	// registration failure rejects it instead of publishing a pending.
	deadline := time.Now().Add(3 * time.Second)
	for {
		h.host.PumpHostCalls()
		if uiSessionJS(h.t, h.host, "__fullApprovalPending!==undefined||__fullApprovalOutcomes.length>0").ToBoolean() {
			break
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	return h.pending()
}

// pending is the exact object the module published into the uiSession service.
func (h *fullApprovalCardHarness) pending() goja.Value {
	h.t.Helper()
	h.host.mu.Lock()
	defer h.host.mu.Unlock()
	value := h.host.vm.Get("__fullApprovalPending")
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		outcomes := h.host.vm.Get("__fullApprovalOutcomes")
		h.service.mu.Lock()
		domains, active, entries, vms := len(h.service.domains), 0, 0, len(h.service.vms)
		keys := make([]string, 0, domains)
		for _, domain := range h.service.domains {
			if domain.active {
				active++
			}
			entries += len(domain.entries)
			for _, entry := range domain.entries {
				keys = append(keys, entry.key+"/"+entry.id)
			}
		}
		h.service.mu.Unlock()
		h.t.Fatalf("no PendingApproval was published into the uiSession service; outcomes=%v domains=%d active=%d entries=%d vms=%d keys=%v", outcomes, domains, active, entries, vms, keys)
	}
	return value
}

// renderComposer renders the composer seat the way its parent slot node does:
// chain election over the owner props, then the elected body with its seats
// (the locale t, the injected resolveReason) and the selector result as
// matched. It reports whether the chain elected an entry.
func (h *fullApprovalCardHarness) renderComposer(props map[string]any) (*ui.Tester, bool) {
	h.t.Helper()
	rendered := false
	view := ui.NewTesterWith(func(c *ui.Context) {
		rendered = renderFullApprovalComposerSeat(c, h.runtime, props)
	}, 900, 600, ui.TesterOptions{Dark: true})
	if problems := nonLogProblems(h.runtime); len(problems) != 0 {
		h.t.Fatalf("render problems: %+v", problems)
	}
	return view, rendered
}

// renderFullApprovalComposerSeat is the host render site of the composer seat:
// exactly the dispatch a slot node performs for a chain name (slot_dispatch.go,
// materialize.go slotNode).
func renderFullApprovalComposerSeat(c *ui.Context, runtime *Runtime, props map[string]any) bool {
	dispatch := runtime.resolveSlot("conversation.composer", props, SlotRenderOptions{})
	if dispatch.Empty || len(dispatch.Entries) == 0 {
		return false
	}
	for index, contribution := range dispatch.Entries {
		entryProps := runtime.slotSeatProps(contribution, dispatch.entryProps(index, props))
		if contribution.renderAt != nil {
			contribution.renderAt(c, entryProps, "")
			continue
		}
		contribution.Render(c, entryProps)
	}
	return true
}

// fullApprovalCardButtons lists the card's physical buttons in document order
// (Reject, then Allow once).
func fullApprovalCardButtons(t *testing.T, view *ui.Tester) []ui.AccessInfo {
	t.Helper()
	buttons := make([]ui.AccessInfo, 0, 2)
	for _, info := range view.AccessAll() {
		if info.Role == ui.RoleButton && info.Bounds.W > 0 && info.Bounds.H > 0 {
			buttons = append(buttons, info)
		}
	}
	if len(buttons) != 2 {
		t.Fatalf("card buttons = %d %v, want Reject and Allow once only; texts=%q", len(buttons), fullApprovalCardNames(buttons), view.Texts())
	}
	return buttons
}

func fullApprovalCardNames(buttons []ui.AccessInfo) []string {
	names := make([]string, 0, len(buttons))
	for _, button := range buttons {
		names = append(names, button.Name)
	}
	return names
}

func fullApprovalCardClick(t *testing.T, view *ui.Tester, button ui.AccessInfo) {
	t.Helper()
	if err := view.Click(button.Name); err != nil {
		t.Fatalf("physical approval button %q: %v", button.Name, err)
	}
	view.Frame()
}

// fullApprovalCardOutcomes reports the waterfall settlement values the module's
// promise chain recorded.
func fullApprovalCardOutcomes(t *testing.T, host *gojaHost) []string {
	t.Helper()
	value := uiSessionJS(t, host, "JSON.stringify(__fullApprovalOutcomes)")
	var outcomes []string
	if err := json.Unmarshal([]byte(value.String()), &outcomes); err != nil {
		t.Fatalf("outcomes %q: %v", value.String(), err)
	}
	return outcomes
}

// fullApprovalCardFactorySeat reports the node id a component renders when
// that node is the Component Factory seat of conversation.approval.card.
func fullApprovalCardFactorySeat(ir *IR, component string) (string, bool) {
	definition, ok := ir.Components[component]
	if !ok {
		return "", false
	}
	node, ok := ir.Nodes[definition.Render]
	if !ok || node.Kind != KindSlot {
		return "", false
	}
	if factory, _ := node.Props["factory"].(string); factory != "conversation.approval.card" {
		return "", false
	}
	return definition.Render, true
}

// fullApprovalCardSlotSeat reports the node id the artifact renders one named
// slot seat at.
func fullApprovalCardSlotSeat(ir *IR, name string) (string, bool) {
	for id, node := range ir.Nodes {
		if node.Kind == KindSlot && node.Name == name {
			return id, true
		}
	}
	return "", false
}

// fullApprovalCardEvidence stores one frame when the caller asked for it, the
// same opt-in the Warning sibling uses.
func fullApprovalCardEvidence(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("DSH_APPROVAL_CARD_EVIDENCE")
	if dir == "" {
		return
	}
	image := view.Image()
	if image == nil {
		t.Fatal("tester produced no image")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, name)
	file, err := os.Create(output)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, image); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("evidence: %s", output)
}

// TestFullApprovalCardAnswersThroughOriginalCallbacks is the consumer proof:
// the unchanged card renders for a real PendingApproval and the physical
// buttons settle the module's own waterfalls with the module's own decisions.
func TestFullApprovalCardAnswersThroughOriginalCallbacks(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		button   int
		decision string
	}{
		{"reject", 0, "rejected"},
		{"allow once", 1, "allowed-once"},
	} {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			harness := newFullApprovalCardHarness(t)
			harness.assertComposerEntry()
			pending := harness.request("{toolName:'shell'}")
			view, rendered := harness.renderComposer(map[string]any{"pendingInteraction": pending, "sessionId": "s1"})
			if !rendered {
				t.Fatalf("the composer chain did not elect the approval takeover; texts=%q", view.Texts())
			}
			// The panel maps the pending request through its own copy seat.
			if !view.HasText("Tool shell requests privileged execution") {
				t.Fatalf("card title lost the escalation copy: %q", view.Texts())
			}
			buttons := fullApprovalCardButtons(t, view)
			if buttons[0].Disabled || buttons[1].Disabled {
				t.Fatalf("card buttons are disabled before an answer: %v", fullApprovalCardNames(buttons))
			}
			fullApprovalCardEvidence(t, view, "full-approval-card-"+strings.ReplaceAll(testCase.name, " ", "-")+".png")

			fullApprovalCardClick(t, view, buttons[testCase.button])
			if problems := nonLogProblems(harness.runtime); len(problems) != 0 {
				t.Fatalf("decision click problems: %+v; texts=%q", problems, view.Texts())
			}
			pumpSessionsUntil(t, harness.host, "__fullApprovalOutcomes.length===1")

			outcomes := fullApprovalCardOutcomes(t, harness.host)
			if len(outcomes) != 1 || outcomes[0] != testCase.decision {
				t.Fatalf("waterfall outcomes = %v, want [%s]", outcomes, testCase.decision)
			}
			if delegations := uiSessionJS(t, harness.host, "__fullApprovalDelegations"); delegations.ToInteger() != 0 {
				t.Fatalf("an answered approval delegated %d times", delegations.ToInteger())
			}
			// The module removed its pending interaction from the real service.
			if kept := uiSessionJS(t, harness.host, "__fullApprovalCtx.uiSession.pendingInteractions.getSnapshot().has('s1')"); kept.ToBoolean() {
				t.Fatal("the answered PendingApproval is still published in the uiSession service")
			}
			// The original answer() guard disabled both decisions.
			view.Frame()
			after := fullApprovalCardButtons(t, view)
			if !after[0].Disabled || !after[1].Disabled {
				t.Fatalf("answered card buttons are still enabled: %v", fullApprovalCardNames(after))
			}
			// A second physical press must not settle a second decision.
			fullApprovalCardClick(t, view, after[(testCase.button+1)%2])
			if got := fullApprovalCardOutcomes(t, harness.host); len(got) != 1 || got[0] != testCase.decision {
				t.Fatalf("a second press settled another decision: %v", got)
			}
			if problems := nonLogProblems(harness.runtime); len(problems) != 0 {
				t.Fatalf("problems after answering: %+v", problems)
			}
			t.Logf("decisions=%v buttons=%v texts=%q", outcomes, fullApprovalCardNames(after), view.Texts())
		})
	}
}

// TestFullApprovalCardIgnoresASettledPending pins the caller-owned canAnswer
// guard: a presentation whose request was already settled elsewhere renders
// but sends nothing.
func TestFullApprovalCardIgnoresASettledPending(t *testing.T) {
	harness := newFullApprovalCardHarness(t)
	pending := harness.request("{toolName:'shell'}")
	uiSessionJS(t, harness.host, "__fullApprovalPending.answer('rejected')")
	pumpSessionsUntil(t, harness.host, "__fullApprovalOutcomes.length===1")
	view, rendered := harness.renderComposer(map[string]any{"pendingInteraction": pending, "sessionId": "s1"})
	if !rendered {
		t.Fatalf("the chain did not elect the takeover for a settled pending; texts=%q", view.Texts())
	}
	buttons := fullApprovalCardButtons(t, view)
	fullApprovalCardClick(t, view, buttons[1])
	if got := fullApprovalCardOutcomes(t, harness.host); len(got) != 1 || got[0] != "rejected" {
		t.Fatalf("a settled request accepted a second decision: %v", got)
	}
	if problems := nonLogProblems(harness.runtime); len(problems) != 0 {
		t.Fatalf("problems: %+v", problems)
	}
	t.Logf("settled request ignored the card; texts=%q", view.Texts())
}

// TestFullApprovalCardElectsOnlyItsOwnPending pins the module's selector: a
// foreign pending carrier is not taken over.
func TestFullApprovalCardElectsOnlyItsOwnPending(t *testing.T) {
	harness := newFullApprovalCardHarness(t)
	foreign := uiSessionJS(t, harness.host, "globalThis.__foreign={key:'foreign',kind:'approval',sessionId:'s1'}")
	dispatch := harness.runtime.resolveSlot("conversation.composer", map[string]any{"pendingInteraction": foreign, "sessionId": "s1"}, SlotRenderOptions{})
	if !dispatch.Fallback || len(dispatch.Entries) != 0 {
		t.Fatalf("a foreign carrier was elected: fallback=%v entries=%d", dispatch.Fallback, len(dispatch.Entries))
	}
	view, rendered := harness.renderComposer(map[string]any{"pendingInteraction": foreign, "sessionId": "s1"})
	if rendered || view.HasText("Tool shell requests privileged execution") {
		t.Fatalf("the approval card rendered for a foreign carrier: %q", view.Texts())
	}
	// The module's own PendingApproval is elected by the same dispatch.
	pending := harness.request("{toolName:'shell'}")
	dispatch = harness.runtime.resolveSlot("conversation.composer", map[string]any{"pendingInteraction": pending, "sessionId": "s1"}, SlotRenderOptions{})
	if dispatch.Fallback || len(dispatch.Entries) != 1 || dispatch.Entries[0].Component != harness.composerEntry().Component {
		t.Fatalf("the module's own pending was not elected: fallback=%v entries=%v", dispatch.Fallback, dispatch.Entries)
	}
}

// TestFullApprovalCardCorrelatedDetailSeat maps the child seat the card renders
// for a correlated tool call: the artifact renders conversation.approval.detail
// when the request carries a callId, and a host contribution receives that id.
func TestFullApprovalCardCorrelatedDetailSeat(t *testing.T) {
	harness := newFullApprovalCardHarness(t)
	const detail = "conversation.approval.detail"
	seat, ok := fullApprovalCardSlotSeat(harness.runtime.IR(), detail)
	if !ok {
		t.Fatalf("the artifact does not declare the %s child seat", detail)
	}
	pending := harness.request("{toolName:'shell',callId:'tool-1'}")
	view, rendered := harness.renderComposer(map[string]any{"pendingInteraction": pending, "sessionId": "s1"})
	if !rendered {
		t.Fatalf("the chain did not elect the takeover for a correlated request; texts=%q", view.Texts())
	}
	if !view.HasText("Tool shell requests privileged execution") {
		t.Fatalf("card title missing: %q", view.Texts())
	}
	// The detail seat is the single/session child the official card renders
	// through props.renderSlot; the official renderer answers null when no
	// contribution is registered, and the card then draws no detail block.
	if view.HasText(detail) {
		t.Fatalf("the empty detail seat rendered its name: %q", view.Texts())
	}
	problems := nonLogProblems(harness.runtime)
	if len(problems) != 0 {
		t.Fatalf("empty optional child seat at nodes.%s reported errors: %+v", seat, problems)
	}
	t.Logf("empty %s seat problems=%+v texts=%q", detail, problems, view.Texts())
	fullApprovalCardEvidence(t, view, "full-approval-card-callid.png")
	// A real host contribution receives the correlated call id through the
	// original card body, then disappears with its normal registration owner.
	var callID any
	harness.runtime.options.SlotContent = func(name string) (SlotContribution, bool) {
		if name != detail {
			return SlotContribution{}, false
		}
		return SlotContribution{Name: detail, Kind: slotsapi.KindSingle, Scope: slotsapi.ScopeSession, Render: func(c *ui.Context, props map[string]any) {
			callID = props["callId"]
			ui.Text(c, "Correlated detail "+fmt.Sprint(callID))
		}}, true
	}
	view.Frame()
	if callID != "tool-1" || !view.HasText("Correlated detail tool-1") {
		t.Fatalf("original detail owner props: callId=%v texts=%q", callID, view.Texts())
	}
	harness.runtime.options.SlotContent = nil
	view.Frame()
	if view.HasText("Correlated detail tool-1") {
		t.Fatal("the disposed detail contribution is still visible")
	}
	// The decision path is unchanged with a correlated call.
	buttons := fullApprovalCardButtons(t, view)
	fullApprovalCardClick(t, view, buttons[0])
	pumpSessionsUntil(t, harness.host, "__fullApprovalOutcomes.length===1")
	if got := fullApprovalCardOutcomes(t, harness.host); len(got) != 1 || got[0] != "rejected" {
		t.Fatalf("correlated request outcomes = %v", got)
	}
}

// TestFullApprovalCardUsesTheApprovalDictionary maps which copy the card
// resolves today: the composer seat's own escalation title comes from the
// document's approval dictionaries, and the card factory receives its own
// namespace through the declared locale seat.
func TestFullApprovalCardUsesTheApprovalDictionary(t *testing.T) {
	harness := newFullApprovalCardHarness(t)
	pending := harness.request("{toolName:'shell'}")
	view, rendered := harness.renderComposer(map[string]any{"pendingInteraction": pending, "sessionId": "s1"})
	if !rendered {
		t.Fatal("the chain did not elect the approval takeover")
	}
	for _, tc := range []struct {
		language, waiting, reject, allow string
	}{
		{"en", "Waiting for approval", "Reject", "Allow once"},
		{"zh", "等待审批", "拒绝", "允许一次"},
	} {
		harness.runtime.locale.SetLanguage(tc.language)
		view.Frame()
		buttons := fullApprovalCardButtons(t, view)
		if !view.HasText(tc.waiting) || buttons[0].Name != tc.reject || buttons[1].Name != tc.allow {
			t.Fatalf("%s factory copy: buttons=%v texts=%q", tc.language, fullApprovalCardNames(buttons), view.Texts())
		}
		if view.HasText("Always allow") || view.HasText("allowAlways") {
			t.Fatal("the caller supplied no persistent choice")
		}
	}
}

// TestFullApprovalCardRegistersFixedShortcutReferences checks the module's own
// apply registration of the fixed approval shortcut rows.
func TestFullApprovalCardRegistersFixedShortcutReferences(t *testing.T) {
	harness := newFullApprovalCardHarness(t)
	rows := harness.shortcuts.rows()
	if len(rows) != 2 {
		t.Fatalf("fixed shortcut rows = %+v, want approval.allow and approval.reject", rows)
	}
	for index, expected := range []struct {
		id, label, key string
	}{
		{"approval.allow", "Allow", "Enter"},
		{"approval.reject", "Reject", "Esc"},
	} {
		row := rows[index]
		if row["id"] != expected.id {
			t.Fatalf("fixed row %d id = %v, want %s", index, row["id"], expected.id)
		}
		if row["label"] != expected.label {
			t.Fatalf("%s label = %v, want %s", expected.id, row["label"], expected.label)
		}
		keys, ok := row["keys"].([]any)
		if !ok || len(keys) != 1 || keys[0] != expected.key {
			t.Fatalf("%s keys = %v, want [%s]", expected.id, row["keys"], expected.key)
		}
		if row["group"] != "approval" {
			t.Fatalf("%s group = %v, want approval", expected.id, row["group"])
		}
	}
	t.Logf("fixed shortcut rows=%+v", rows)
}

// TestFullApprovalCardSelectorContract pins the chain selector contract the
// compiled module implements: the selector receives the render-site props bag,
// and the elected object keeps its identity into matched.
func TestFullApprovalCardSelectorContract(t *testing.T) {
	harness := newFullApprovalCardHarness(t)
	pending := harness.request("{toolName:'shell'}")
	// The module itself elects its own PendingApproval when handed the bag.
	if elected := uiSessionJS(t, harness.host, "__np.s0({pendingInteraction:__fullApprovalPending})===__fullApprovalPending"); !elected.ToBoolean() {
		t.Fatal("the compiled selector does not take the render-site props bag")
	}
	dispatch := harness.runtime.resolveSlot("conversation.composer", map[string]any{"pendingInteraction": pending, "sessionId": "s1"}, SlotRenderOptions{})
	if dispatch.Fallback {
		t.Fatalf("the runtime did not elect the module's own PendingApproval; the compiled selector takes the props bag (logic.js s0, ir.go Select), so chainSelect must pass the bag instead of the logic ctx: %s", dispatch.Note)
	}
	if len(dispatch.Matched) != 1 || dispatch.Matched[0] == nil {
		t.Fatalf("elected without a matched value: %+v", dispatch.Matched)
	}
	if _, exported := dispatch.Matched[0].(map[string]any); exported {
		t.Fatalf("the elected value is a plain exported map: chainSelect went through LogicHost.Call/exportValue, so the panel's matched.answer(...) would be undefined")
	}
}
