package markdown

import (
	"image"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/internal/wait"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

// LanguageNamed must change the tokens actually rendered, while leaving
// the default resolver and a deliberate plain-text override distinct.
func TestCodeLanguageNamedTokenizer(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts *Options
		want editor.TokenKind
	}{
		{name: "default", want: editor.TokenKeyword},
		{name: "nil callback", opts: &Options{}, want: editor.TokenKeyword},
		{name: "plain override", opts: &Options{LanguageNamed: func(string) *editor.Language { return nil }}, want: editor.TokenText},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var st *viewState
			ui.NewTester(func(c *ui.Context) {
				st = *ui.Local(View(c, "```go\nfunc main() {}\n```", tc.opts), stateKey{}, newState)
			}, 500, 200)
			cs := onlyCodeState(t, st)
			if tc.want == editor.TokenText {
				if len(cs.toks[0]) != 0 {
					t.Fatalf("plain override retained built-in tokens: %+v", cs.toks[0])
				}
			} else if len(cs.toks[0]) == 0 || cs.toks[0][0] != (editor.Token{End: 4, Kind: tc.want}) {
				t.Fatalf("first tokens %+v", cs.toks[0])
			}
			if got := cs.chunks[0].spans[0].Color; got != st.th.CodeColors.TokenColor(tc.want) {
				t.Fatalf("rendered first span color %+v, want token kind %v", got, tc.want)
			}
		})
	}

	var resolved []string
	var states []uint64
	lang := &editor.Language{Tokenizer: editor.TokenizerFunc(func(line string, state uint64, dst []editor.Token) ([]editor.Token, uint64) {
		states = append(states, state)
		return append(dst, editor.Token{End: len(line), Kind: editor.TokenString}), state + 1
	})}
	opts := &Options{LanguageNamed: func(name string) *editor.Language {
		resolved = append(resolved, name)
		return lang
	}}
	var st *viewState
	ui.NewTester(func(c *ui.Context) {
		st = *ui.Local(View(c, "```app extra-info\nfirst\nsecond\n```", opts), stateKey{}, newState)
	}, 500, 200)
	if len(resolved) == 0 {
		t.Fatal("resolver was not called")
	}
	for _, name := range resolved {
		if name != "app" {
			t.Fatalf("resolved %q, want the fence language", name)
		}
	}
	if len(states) != 2 || states[0] != 0 || states[1] != 1 {
		t.Fatalf("custom tokenizer line states %v", states)
	}
	cs := onlyCodeState(t, st)
	if cs.chunks[0].spans[0].Text != "first" || cs.chunks[0].spans[0].Color != st.th.CodeColors.TokenColor(editor.TokenString) {
		t.Fatalf("custom tokenizer did not reach rendered spans: %+v", cs.chunks[0].spans)
	}
}

// A background completion must invalidate both the window and the cached
// Markdown spans, even though not one source byte changed.
func TestCodeLanguageNamedAsyncHighlighter(t *testing.T) {
	ct := codeLanguageTestTheme()
	var made []*codeLanguageHighlighter
	fallbackCalls := 0
	lang := &editor.Language{
		Tokenizer: editor.TokenizerFunc(func(line string, state uint64, dst []editor.Token) ([]editor.Token, uint64) {
			fallbackCalls++
			return dst, state
		}),
		Highlighter: func(text editor.Snapshot, invalidate func()) editor.Highlighter {
			h := &codeLanguageHighlighter{text: text, invalidate: invalidate}
			made = append(made, h)
			return h
		},
	}
	selected := lang
	opts := &Options{Theme: &Theme{CodeColors: ct}, Reveal: &Reveal{Unit: AtOnce}, LanguageNamed: func(string) *editor.Language { return selected }}
	src := "```app\nfirst\n"
	var st *viewState
	tt := ui.NewTester(func(c *ui.Context) {
		st = *ui.Local(Stream(c, src, opts), stateKey{}, newState)
	}, 500, 200)
	cs := onlyCodeState(t, st)
	if len(made) != 1 || made[0].text.String() != "first\n" || fallbackCalls != 0 {
		t.Fatalf("factories %d, fallback calls %d", len(made), fallbackCalls)
	}
	if tt.FramePending() {
		t.Fatal("an idle highlighter kept asking for frames")
	}
	before := codeLanguageRedPixels(tt.Image())
	h := made[0]
	done := make(chan struct{})
	go func() {
		h.kind.Store(uint32(editor.TokenKeyword))
		h.invalidate()
		close(done)
	}()
	wait.For(t, "background syntax completion", done)
	if !tt.FramePending() {
		t.Fatal("highlighter completion did not invalidate the native view")
	}
	// Run only frames that the callback requested; Frame would hide a
	// missing invalidation by forcing an unrelated rebuild.
	tt.Advance(time.Second / 30)
	if onlyCodeState(t, st) != cs || len(made) != 1 || len(h.edits) != 0 {
		t.Fatal("unchanged source recreated the highlighter instead of refreshing it")
	}
	if got := cs.chunks[0].spans[0]; got.Text != "first" || got.Color != ct.TokenColor(editor.TokenKeyword) {
		t.Fatalf("background syntax did not refresh cached spans: %+v", got)
	}
	if after := codeLanguageRedPixels(tt.Image()); after <= before {
		t.Fatalf("background syntax did not change drawn pixels: red %d -> %d", before, after)
	}

	src += "second\nthird\n```"
	tt.Frame()
	if len(made) != 1 || len(h.edits) != 1 || len(h.behind) != 0 {
		t.Fatalf("factories %d, edits %d, stale snapshot lines %q", len(made), len(h.edits), h.behind)
	}
	e := h.edits[0]
	if e.old.String() != "first\n" || e.next.String() != "first\nsecond\nthird\n" || e.next.Version() == e.old.Version() {
		t.Fatalf("edit snapshots %q -> %q", e.old.String(), e.next.String())
	}
	var rebuilt strings.Builder
	at := 0
	for _, change := range e.changes {
		rebuilt.WriteString(e.old.Slice(at, change.OldStart))
		rebuilt.WriteString(e.next.Slice(change.NewStart, change.NewEnd))
		at = change.OldEnd
	}
	rebuilt.WriteString(e.old.Slice(at, e.old.Len()))
	if rebuilt.String() != e.next.String() || !tt.HasText("third") {
		t.Fatalf("edit notification does not describe rendered source: %q", rebuilt.String())
	}

	selected = &editor.Language{Tokenizer: editor.TokenizerFunc(func(line string, state uint64, dst []editor.Token) ([]editor.Token, uint64) {
		return append(dst, editor.Token{End: len(line), Kind: editor.TokenString}), state
	})}
	tt.Frame()
	if next := onlyCodeState(t, st); next == cs || next.chunks[0].spans[0].Color != ct.TokenColor(editor.TokenString) {
		t.Fatal("changing the resolved language retained old highlighted spans")
	}
}

func TestCodeLanguageNamedHighlighterPending(t *testing.T) {
	h := &codeLanguageHighlighter{pending: 2}
	h.kind.Store(uint32(editor.TokenKeyword))
	lang := &editor.Language{Highlighter: func(text editor.Snapshot, invalidate func()) editor.Highlighter {
		h.text, h.invalidate = text, invalidate
		return h
	}}
	var st *viewState
	tt := ui.NewTester(func(c *ui.Context) {
		st = *ui.Local(View(c, "```app\nwork\n```", &Options{LanguageNamed: func(string) *editor.Language { return lang }}), stateKey{}, newState)
	}, 500, 200)
	if h.pending != 0 || h.highlights < 3 || tt.FramePending() {
		t.Fatalf("highlighter stopped before ready: pending %d, calls %d, frame pending %v", h.pending, h.highlights, tt.FramePending())
	}
	if got := onlyCodeState(t, st).chunks[0].spans[0].Color; got != st.th.CodeColors.TokenColor(editor.TokenKeyword) {
		t.Fatalf("completed highlighter did not color the rendered code: %+v", got)
	}
}

// The same Language is usable by a native code editor: its asynchronous
// callback repaints real code, and a typed edit reaches the highlighter.
func TestCodeLanguageSharedWithEditor(t *testing.T) {
	var h *codeLanguageHighlighter
	lang := &editor.Language{Highlighter: func(text editor.Snapshot, invalidate func()) editor.Highlighter {
		h = &codeLanguageHighlighter{text: text, invalidate: invalidate, provisional: true}
		return h
	}}
	st := &editor.State{Buffer: editor.NewBuffer("first"), Theme: codeLanguageTestTheme(), NoActiveLine: true}
	st.Buffer.SetLanguage(lang)
	tt := ui.NewTester(func(c *ui.Context) { editor.View(c, st).Fill().AutoFocus() }, 500, 200)
	if h == nil {
		t.Fatal("editor did not create the supplied language's highlighter")
	}
	before := codeLanguageRedPixels(tt.Image())
	done := make(chan struct{})
	go func() {
		h.kind.Store(uint32(editor.TokenKeyword))
		h.invalidate()
		close(done)
	}()
	wait.For(t, "editor background syntax completion", done)
	if !tt.FramePending() {
		t.Fatal("editor highlighter did not invalidate the native view")
	}
	tt.Advance(time.Second / 30)
	if after := codeLanguageRedPixels(tt.Image()); after <= before {
		t.Fatalf("editor completion did not recolor code pixels: red %d -> %d", before, after)
	}
	st.Select(0, st.Buffer.Len())
	tt.Type("changed")
	if st.Buffer.String() != "changed" || len(h.edits) == 0 || h.text.String() != "changed" || len(h.behind) > 0 {
		t.Fatalf("editor edit not followed: text %q, edits %d, snapshot %q, stale %q", st.Buffer.String(), len(h.edits), h.text.String(), h.behind)
	}
}

func onlyCodeState(t testing.TB, st *viewState) *codeState {
	t.Helper()
	if st == nil || len(st.codes) != 1 {
		t.Fatal("expected one rendered code block")
	}
	for _, cs := range st.codes {
		return cs
	}
	panic("unreachable")
}

type codeLanguageEdit struct {
	old, next editor.Snapshot
	changes   []editor.Change
}

type codeLanguageHighlighter struct {
	text        editor.Snapshot
	invalidate  func()
	kind        atomic.Uint32
	pending     int
	provisional bool
	highlights  int
	edits       []codeLanguageEdit
	behind      []string
}

func (h *codeLanguageHighlighter) Edit(old, next editor.Snapshot, changes []editor.Change) {
	h.edits = append(h.edits, codeLanguageEdit{old, next, append([]editor.Change(nil), changes...)})
	h.text = next
}

func (h *codeLanguageHighlighter) Highlight(int, time.Duration) bool {
	h.highlights++
	if h.pending > 0 {
		h.pending--
		return false
	}
	return true
}

func (h *codeLanguageHighlighter) Tokens(i int, text string, dst []editor.Token) ([]editor.Token, bool) {
	if i >= h.text.LineCount() || h.text.Slice(h.text.LineStart(i), h.text.LineEnd(i)) != text {
		h.behind = append(h.behind, text)
	}
	kind := editor.TokenKind(h.kind.Load())
	return append(dst, editor.Token{End: len(text), Kind: kind}), h.pending == 0 && (!h.provisional || kind != editor.TokenText)
}

func codeLanguageTestTheme() *editor.Theme {
	ct := editor.DefaultTheme(ui.LightTheme())
	ct.Tokens[editor.TokenKeyword].Color = ui.RGB(255, 0, 0)
	ct.Tokens[editor.TokenString].Color = ui.RGB(0, 180, 0)
	return ct
}

func codeLanguageRedPixels(img *image.RGBA) int {
	n := 0
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			r, g, b, _ := img.At(x, y).RGBA()
			if r>>8 > 180 && g>>8 < 80 && b>>8 < 80 {
				n++
			}
		}
	}
	return n
}
