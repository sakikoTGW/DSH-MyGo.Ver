//go:build js && wasm

package genui

import (
	"strings"
	"syscall/js"
	"testing"
)

func TestBasicsMathBrowserRuntimeIsolatesHostAndRecoversAfterInvalidMath(t *testing.T) {
	basicsMathCache.Lock()
	defer basicsMathCache.Unlock()
	previousRuntime := basicsMathRuntime
	defer func() { basicsMathRuntime = previousRuntime }()
	basicsMathRuntime.initialized = false
	basicsMathRuntime.render = js.Undefined()
	basicsMathRuntime.initErr = nil

	global := js.Global()
	names := []string{"katex", "module", "exports", "define", "self"}
	original := make(map[string]js.Value, len(names))
	sentinels := make(map[string]js.Value, len(names))
	for _, name := range names {
		original[name] = global.Get(name)
		sentinels[name] = global.Get("Object").New()
		global.Set(name, sentinels[name])
	}
	defer func() {
		for _, name := range names {
			if original[name].IsUndefined() {
				global.Delete(name)
			} else {
				global.Set(name, original[name])
			}
		}
	}()

	markup, err := basicsMathMarkup(`\begin{aligned}\color{#ee00aa}{x}&=\frac{1}{2}\\y&=\frac{a+b}{c+d}\end{aligned}`, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, token := range []string{"<math", "<mtable", "<mfrac>", `mathcolor="#ee00aa"`, `display="block"`} {
		if !strings.Contains(markup, token) {
			t.Fatalf("embedded browser KaTeX output lacks %q: %s", token, markup)
		}
	}
	if strings.Contains(markup, `class="katex-html"`) {
		t.Fatal("browser compiler returned HTML instead of MathML for native rendering")
	}
	if _, err := basicsMathDecode(markup); err != nil {
		t.Fatalf("browser MathML is not consumable by native decoder: %v", err)
	}
	if _, err := basicsMathMarkup(`\notARealKaTeXCommand{x}`, false); err == nil || !strings.Contains(err.Error(), "Undefined control") {
		t.Fatalf("invalid TeX error = %v", err)
	}
	if markup, err = basicsMathMarkup(`\frac{3}{4}`, false); err != nil || !strings.Contains(markup, "<mfrac>") {
		t.Fatalf("valid TeX failed after rejected input: %v / %s", err, markup)
	}
	for _, name := range names {
		if !global.Get(name).Equal(sentinels[name]) {
			t.Fatalf("browser compiler replaced host global %s", name)
		}
	}
}
