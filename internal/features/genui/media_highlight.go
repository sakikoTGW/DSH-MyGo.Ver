package genui

import (
	"embed"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/dlclark/regexp2/v2"
	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui/editor"
)

// Shiki's official JavaScript regex engine and TextMate registrations execute
// inside Goja. Only capture indices, unsupported by Goja, cross into Go. No
// browser, subprocess, HTML or raster image participates in code rendering.
//
//go:embed vendor/highlight/shiki.bundle.js vendor/highlight/registry.json vendor/highlight/grammars/*.json vendor/highlight/compiled/*.json
var genuiHighlightFiles embed.FS

type genuiHighlightRegistry struct {
	Languages  map[string][]string `json:"languages"`
	Aliases    map[string]string   `json:"aliases"`
	Extensions map[string]string   `json:"extensions"`
}

var genuiHighlightCatalog struct {
	sync.Once
	registry  genuiHighlightRegistry
	languages map[string]*editor.Language
}

func genuiHighlightRegistryData() *genuiHighlightRegistry {
	genuiHighlightCatalog.Do(func() {
		data, err := genuiHighlightFiles.ReadFile("vendor/highlight/registry.json")
		if err != nil {
			panic(err)
		}
		if err := json.Unmarshal(data, &genuiHighlightCatalog.registry); err != nil {
			panic(err)
		}
		genuiHighlightCatalog.languages = make(map[string]*editor.Language)
		for name := range genuiHighlightCatalog.registry.Languages {
			language := &editor.Language{Name: name}
			if existing := editor.LanguageNamed(name); existing != nil {
				*language = *existing
			}
			language.Name = name
			language.Tokenizer = nil
			language.Highlighter = func(text editor.Snapshot, invalidate func()) editor.Highlighter {
				return newGenuiAsyncHighlighter(name, text, invalidate)
			}
			genuiHighlightCatalog.languages[name] = language
		}
	})
	return &genuiHighlightCatalog.registry
}

// Language hints deliberately use the official alias table, including JS/JSX
// resolving to TypeScript. An unknown hint remains unhighlighted.
func genuiHighlightLanguage(lang string) *editor.Language {
	registry := genuiHighlightRegistryData()
	return genuiHighlightCatalog.languages[registry.Aliases[strings.ToLower(lang)]]
}

// HighlightLanguage returns the official GenUI language resolver for host code fences.
func HighlightLanguage(name string) *editor.Language { return genuiHighlightLanguage(name) }

// HighlightLanguageFor applies the official extension resolver to host code fences.
func HighlightLanguageFor(path string) *editor.Language { return genuiHighlightLanguageFor(path) }

func genuiHighlightLanguageFor(path string) *editor.Language {
	registry := genuiHighlightRegistryData()
	base := path[strings.LastIndexAny(path, "/\\")+1:]
	dot := strings.LastIndexByte(base, '.')
	if dot < 0 {
		return nil
	}
	return genuiHighlightCatalog.languages[registry.Extensions[strings.ToLower(base[dot+1:])]]
}

type genuiHighlightRuntime struct {
	vm          *goja.Runtime
	line        goja.Callable
	regex       map[string]*regexp2.Regexp
	regexErrors []string
}

var genuiHighlightEngine struct {
	sync.Mutex
	once    sync.Once
	runtime *genuiHighlightRuntime
	err     error
}

func newGenuiHighlightRuntime() (*genuiHighlightRuntime, error) {
	e := &genuiHighlightRuntime{vm: goja.New(), regex: make(map[string]*regexp2.Regexp)}
	e.vm.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	if err := e.installIndices(); err != nil {
		return nil, err
	}
	if err := e.vm.Set("__genuiLoadGrammar", func(name string) string {
		names, ok := genuiHighlightRegistryData().Languages[name]
		if !ok {
			panic(e.vm.NewGoError(fmt.Errorf("unknown official grammar %q", name)))
		}
		parts := make([]string, len(names))
		for i, registration := range names {
			data, err := genuiHighlightFiles.ReadFile("vendor/highlight/grammars/" + registration + ".json")
			if err != nil {
				panic(e.vm.NewGoError(err))
			}
			parts[i] = string(data)
		}
		return "[" + strings.Join(parts, ",") + "]"
	}); err != nil {
		return nil, err
	}
	bundle, err := genuiHighlightFiles.ReadFile("vendor/highlight/shiki.bundle.js")
	if err != nil {
		return nil, err
	}
	if err := e.vm.Set("__genuiLoadCompiled", func(name string) string {
		names := genuiHighlightRegistryData().Languages[name]
		parts := make([]string, 0, len(names))
		seen := make(map[string]bool)
		for _, registration := range names {
			if seen[registration] {
				continue
			}
			seen[registration] = true
			data, err := genuiHighlightFiles.ReadFile("vendor/highlight/compiled/" + registration + ".json")
			if err != nil {
				panic(e.vm.NewGoError(err))
			}
			parts = append(parts, string(data))
		}
		return "[" + strings.Join(parts, ",") + "]"
	}); err != nil {
		return nil, err
	}
	if _, err := e.vm.RunScript("official-shiki.js", string(bundle)); err != nil {
		return nil, fmt.Errorf("official Shiki: %w", err)
	}
	e.line, _ = goja.AssertFunction(e.vm.Get("__genuiHighlightLine"))
	if e.line == nil {
		return nil, fmt.Errorf("official Shiki line entry is missing")
	}
	return e, nil
}

// Browser builds run the exact official engine directly in their JS runtime;
// desktop builds use Goja with capture-index support supplied by Go.
var genuiBrowserTokenize func(*genuiHighlightTokenizer, string, uint64, []editor.Token) ([]editor.Token, uint64)
var genuiHighlightTrace func(stage, language string)

type genuiHighlightTokenizer struct {
	platform any
	language string
	states   []goja.Value
	keys     map[string]uint64
	err      error
}

func newGenuiHighlightTokenizer(language string) *genuiHighlightTokenizer {
	return &genuiHighlightTokenizer{language: language, states: []goja.Value{goja.Undefined()}, keys: make(map[string]uint64)}
}

type genuiShikiToken struct {
	Content   string `json:"content"`
	Color     string `json:"color"`
	FontStyle int    `json:"fontStyle"`
}

func (t *genuiHighlightTokenizer) Tokenize(line string, state uint64, tokens []editor.Token) ([]editor.Token, uint64) {
	if genuiBrowserTokenize != nil {
		return genuiBrowserTokenize(t, line, state, tokens)
	}
	genuiHighlightEngine.Lock()
	defer genuiHighlightEngine.Unlock()
	genuiHighlightEngine.once.Do(func() { genuiHighlightEngine.runtime, genuiHighlightEngine.err = newGenuiHighlightRuntime() })
	e := genuiHighlightEngine.runtime
	if genuiHighlightEngine.err != nil {
		return t.failed(line, state, tokens, genuiHighlightEngine.err)
	}
	previous := goja.Undefined()
	if state < uint64(len(t.states)) {
		previous = t.states[state]
	}
	result, err := e.line(goja.Undefined(), e.vm.ToValue(t.language), e.vm.ToValue(line), previous)
	if err != nil {
		return t.failed(line, state, tokens, err)
	}
	object := result.ToObject(e.vm)
	var raw []genuiShikiToken
	if err := e.vm.ExportTo(object.Get("tokens"), &raw); err != nil {
		return t.failed(line, state, tokens, err)
	}
	end := 0
	for _, token := range raw {
		end += len(token.Content)
	}
	if end != len(line) {
		return t.failed(line, state, tokens, fmt.Errorf("Shiki %s token coverage %d != %d", t.language, end, len(line)))
	}
	end = 0
	for _, token := range raw {
		end += len(token.Content)
		if len(token.Content) > 0 {
			tokens = append(tokens, editor.Token{End: end, Kind: genuiShikiTokenKind(token.Color, token.FontStyle)})
		}
	}
	key := object.Get("key").String()
	next, ok := t.keys[key]
	if !ok {
		next = uint64(len(t.states))
		t.states = append(t.states, object.Get("state"))
		t.keys[key] = next
	}
	return tokens, next
}

func (t *genuiHighlightTokenizer) failed(line string, state uint64, tokens []editor.Token, err error) ([]editor.Token, uint64) {
	if t.err == nil {
		t.err = err
		slog.Error("GenUI official syntax highlighting failed", "language", t.language, "error", err)
	}
	return append(tokens, editor.Token{End: len(line), Kind: editor.TokenText}), state
}

func genuiShikiTokenKind(color string, style int) editor.TokenKind {
	switch color {
	case "var(--shiki-token-link)":
		return editor.TokenLink
	case "var(--shiki-token-string)":
		return editor.TokenString
	case "var(--shiki-token-comment)":
		return editor.TokenComment
	case "var(--shiki-token-constant)":
		return editor.TokenConstant
	case "var(--shiki-token-keyword)":
		return editor.TokenKeyword
	case "var(--shiki-token-parameter)":
		return editor.TokenVariable
	case "var(--shiki-token-function)":
		return editor.TokenFunction
	case "var(--shiki-token-string-expression)":
		return editor.TokenEscape
	case "var(--shiki-token-punctuation)":
		return editor.TokenPunctuation
	case "var(--shiki-token-inserted)":
		return editor.TokenInserted
	case "var(--shiki-token-deleted)":
		return editor.TokenDeleted
	case "var(--shiki-token-changed)":
		return editor.TokenMeta
	}
	if style&2 != 0 {
		return editor.TokenStrong
	}
	if style&1 != 0 {
		return editor.TokenEmphasis
	}
	return editor.TokenText
}
