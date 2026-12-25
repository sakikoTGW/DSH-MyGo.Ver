package app

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

const actionCardDynamicFixtureSource = `export const inject = ['actionCards', 'locale']
function Body({ proposal, summary, fallback, Folded, t, act }: any) {
  if (!proposal.details.valid) return fallback
  return <>
    <strong>{t('bodyLabel')}</strong>
    {summary}
    <Folded text={proposal.brief} expandLabel="Expand body brief" collapseLabel="Collapse body brief" />
    <button onClick={() => act('create', { slot: 'sidebar-right' })}>Create compiled card</button>
    <button onClick={() => globalThis.__releaseActionCard()}>Unregister compiled card</button>
  </>
}
export function apply(ctx: any) {
  ctx.effect(() => ctx.locale.register('actionCards', { en: { bodyLabel: 'Localized native body' } }), 'fixture card locale')
  ctx.inject(['actionCards'], (scope: any) => {
    scope.effect(() => {
      const release = scope.actionCards.register({ action: 'parity64_dynamic_card', locale: 'actionCards', Body })
      globalThis.__releaseActionCard = release
      return () => { release(); delete globalThis.__releaseActionCard }
    }, 'fixture action card')
  })
%s
}
`

func compileDynamicActionCardFixture(t *testing.T, duplicate bool) string {
	t.Helper()
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := os.MkdirTemp("", "mygo-action-card-source-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(fixture) })
	entry := filepath.Join(fixture, "src", "client")
	if err := os.MkdirAll(entry, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"name":"@mygo-fixture/action-card-parity64","version":"0.0.0","type":"module","dsh":{"client":{"platform":"web","inject":[]}}}`
	if err := os.WriteFile(filepath.Join(fixture, "package.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	second := ""
	if duplicate {
		second = "  ctx.inject(['actionCards'], (scope: any) => scope.effect(() => scope.actionCards.register({ action: 'parity64_dynamic_card', locale: 'actionCards', Body }), 'duplicate action card'))\n"
	}
	source := strings.Replace(actionCardDynamicFixtureSource, "%s", second, 1)
	if err := os.WriteFile(filepath.Join(entry, "index.tsx"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	output, err := os.MkdirTemp("", "mygo-action-card-ir-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(output) })
	compiler := filepath.Join(root, "tools", "native-plugin-compiler", "dist", "cli.js")
	command := exec.Command("node", compiler, "compile", fixture, "-o", output, "--apply-effects", "fail")
	command.Env = append(os.Environ(), "NODE_PATH="+filepath.Join(root, "tools", "native-plugin-compiler", "node_modules")+string(os.PathListSeparator)+filepath.Join(root, ".research", "upstream", "dsh-full", "node_modules"))
	if log, err := command.CombinedOutput(); err != nil {
		t.Fatalf("action card fixture compiler: %v: %s", err, log)
	}
	return output
}

func newDynamicActionCardTurn(t *testing.T, validDetails bool) (*desktop, transcriptMessage, actionCard) {
	t.Helper()
	previous := actionCardDrafts
	actionCardDrafts = map[string]*actionCardDraft{}
	t.Cleanup(func() { actionCardDrafts = previous })
	details := `{"valid":true}`
	if !validDetails {
		details = `{"valid":false}`
	}
	brief := strings.Repeat("Native compiled card folding must preserve the complete brief. ", 8)
	fields, err := json.Marshal(actionCardFields{Action: "parity64_dynamic_card", Title: "Dynamic card title", Brief: brief, Details: json.RawMessage(details)})
	if err != nil {
		t.Fatal(err)
	}
	a := actionCardTurn(t, "Completed answer.\n\n```action-card\n"+string(fields)+"\n```")
	a.sessionID = "parity64-dynamic-card-session"
	a.transcript.rows[1].MessageID = "parity64-dynamic-card-id"
	message := a.transcript.rows[1]
	card, ok := a.actionCardOf(message, 1)
	if !ok {
		t.Fatal("compiled action card fixture did not produce a card")
	}
	return a, message, card
}

func dynamicActionCardView(a *desktop, message transcriptMessage) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		ui.Column(c).Fill().Padding(20).Children(func() { a.actionCardView(c, message, 1) })
	}, 900, 760)
}

func loadDynamicActionCardRuntime(t *testing.T, a *desktop, output string) (*nativeplugin.Runtime, *nativeActionCardsService) {
	t.Helper()
	service := a.nativeActionCardsFace()
	runtime, err := nativeplugin.LoadDir(output, nativeplugin.Options{Services: map[string]any{"actionCards": service}})
	if err != nil {
		t.Fatalf("load compiled action card: %v", err)
	}
	t.Cleanup(func() { _ = runtime.Close() })
	return runtime, service
}

func TestActionCardDynamicCompiledBodyRendersActsAndDisposesToFallbackParity64(t *testing.T) {
	output := compileDynamicActionCardFixture(t, false)
	a, message, card := newDynamicActionCardTurn(t, true)
	var actArgs []any
	var actCount int
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if service != "actionCards" {
			t.Fatalf("unexpected service %q/%s", service, method)
		}
		switch method {
		case "view":
			done(actionCardHostResponse(t, a, nil), nil)
		case "act":
			actCount++
			actArgs = append([]any(nil), args...)
			done(json.RawMessage(`{"status":"accepted"}`), nil)
		default:
			t.Fatalf("unexpected actionCards method %q", method)
		}
	}
	runtime, service := loadDynamicActionCardRuntime(t, a, output)
	if problems := runtime.Problems(); len(problems) != 0 {
		t.Fatalf("compiled native apply reported problems: %+v", problems)
	}
	if len(service.bodies) != 1 {
		t.Fatalf("registered action bodies = %d, want 1", len(service.bodies))
	}
	view := dynamicActionCardView(a, message)
	view.SetLocale("en")
	view.Frame()
	for _, text := range []string{"Localized native body", "Dynamic card title", "Expand body brief", "Create compiled card", "Unregister compiled card"} {
		if !view.HasText(text) {
			t.Fatalf("compiled body is missing %q: %v; runtime problems: %+v", text, view.Texts(), runtime.Problems())
		}
	}
	if view.HasText(card.Brief) {
		t.Fatal("body brief should start folded")
	}
	actionCardParityEvidence(t, view, "dynamic-body-folded")
	if err := view.Click("Expand body brief"); err != nil {
		t.Fatalf("expand body Folded: %v", err)
	}
	view.Frame()
	if !view.HasText(card.Brief) {
		t.Fatalf("body Folded did not reveal the full brief: %v", view.Texts())
	}
	actionCardParityEvidence(t, view, "dynamic-body-expanded")
	if err := view.Click("Collapse body brief"); err != nil {
		t.Fatalf("collapse body Folded: %v", err)
	}
	view.Frame()
	if view.HasText(card.Brief) {
		t.Fatalf("body Folded did not collapse: %v", view.Texts())
	}
	if err := view.Click("Create compiled card"); err != nil {
		t.Fatalf("invoke body act callback: %v", err)
	}
	view.Frame()
	payload, ok := mapAt(actArgs, 3)
	if actCount != 1 || len(actArgs) != 4 || actArgs[0] != a.sessionID || actArgs[1] != card.ID || actArgs[2] != "create" || !ok || payload["slot"] != "sidebar-right" {
		t.Fatalf("compiled body act did not reach the Host with the card receipt address: count=%d args=%#v", actCount, actArgs)
	}
	if !view.HasText("Localized native body") {
		t.Fatalf("accepted act removed the registered body: %v", view.Texts())
	}
	beforeDispose := service.revision
	if err := view.Click("Unregister compiled card"); err != nil {
		t.Fatalf("invoke returned registry disposer: %v", err)
	}
	view.Frame()
	if len(service.bodies) != 0 || service.revision != beforeDispose+1 {
		t.Fatalf("manual disposer did not publish exactly one removal: bodies=%d revision=%d before=%d", len(service.bodies), service.revision, beforeDispose)
	}
	if view.HasText("Localized native body") || !view.HasText("Dynamic card title") {
		t.Fatalf("unregister did not replace the plugin body with native fallback: %v", view.Texts())
	}
	actionCardParityEvidence(t, view, "dynamic-fallback-disposer")
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	if service.revision != beforeDispose+1 {
		t.Fatalf("VM close repeated an already-used returned disposer: revision=%d before=%d", service.revision, beforeDispose)
	}
}

func TestActionCardDynamicCompiledBodyUsesFallbackPropParity64(t *testing.T) {
	output := compileDynamicActionCardFixture(t, false)
	a, message, _ := newDynamicActionCardTurn(t, false)
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if service != "actionCards" || method != "view" {
			t.Fatalf("unexpected Host call %s/%s", service, method)
		}
		done(actionCardHostResponse(t, a, nil), nil)
	}
	runtime, service := loadDynamicActionCardRuntime(t, a, output)
	view := dynamicActionCardView(a, message)
	view.SetLocale("en")
	view.Frame()
	if len(service.bodies) != 1 || view.HasText("Localized native body") || !view.HasText("Dynamic card title") || !view.HasText("Not now") {
		t.Fatalf("compiled Body did not render its supplied fallback content: bodies=%d texts=%v problems=%+v", len(service.bodies), view.Texts(), runtime.Problems())
	}
	actionCardParityEvidence(t, view, "dynamic-body-fallback-content")
}

func TestActionCardDynamicVMCloseRemovesCompiledBodyToFallbackParity64(t *testing.T) {
	output := compileDynamicActionCardFixture(t, false)
	a, message, _ := newDynamicActionCardTurn(t, true)
	a.plugins.call = func(service, method string, args []any, done func(json.RawMessage, error)) {
		if service != "actionCards" || method != "view" {
			t.Fatalf("unexpected Host call %s/%s", service, method)
		}
		done(actionCardHostResponse(t, a, nil), nil)
	}
	runtime, service := loadDynamicActionCardRuntime(t, a, output)
	view := dynamicActionCardView(a, message)
	view.SetLocale("en")
	view.Frame()
	if !view.HasText("Localized native body") {
		t.Fatalf("compiled body did not render before VM close: %v, problems=%+v", view.Texts(), runtime.Problems())
	}
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if len(service.bodies) != 0 || view.HasText("Localized native body") || !view.HasText("Dynamic card title") {
		t.Fatalf("VM close did not unregister the body and render fallback: bodies=%d texts=%v", len(service.bodies), view.Texts())
	}
	actionCardParityEvidence(t, view, "dynamic-fallback-vm-close")
}

func TestActionCardDynamicCompiledDuplicateRegistrationIsRejectedParity64(t *testing.T) {
	output := compileDynamicActionCardFixture(t, true)
	a := &desktop{}
	runtime, service := loadDynamicActionCardRuntime(t, a, output)
	if len(service.bodies) != 0 {
		t.Fatalf("failed plugin load retained %d partial action-card registrations", len(service.bodies))
	}
	matched := false
	for _, problem := range runtime.Problems() {
		if strings.Contains(problem.Message, `a body for "parity64_dynamic_card" is already registered`) {
			matched = true
			break
		}
	}
	if !matched {
		t.Fatalf("duplicate compiled registration was not rejected with the registry error: %+v", runtime.Problems())
	}
	if err := runtime.Close(); err != nil {
		t.Fatal(err)
	}
	if len(service.bodies) != 0 {
		t.Fatalf("runtime close retained the first registration after duplicate rejection: %d", len(service.bodies))
	}
}

func mapAt(values []any, index int) (map[string]any, bool) {
	if index < 0 || index >= len(values) {
		return nil, false
	}
	value, ok := values[index].(map[string]any)
	return value, ok
}
