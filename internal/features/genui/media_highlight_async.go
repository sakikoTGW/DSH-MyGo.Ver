package genui

import (
	"sync"
	"time"

	"github.com/egoist/mygo/ui/editor"
)

// Goja compiles complex official grammars more slowly than a JIT. Keep all
// parsing off the UI thread and publish immutable native-token slices. The
// editor's snapshot supplies real hunk restarts; no grammar state crosses them.
// A worker exits as soon as the requested lines are ready, retaining no idle
// goroutine for a discarded code block.
type genuiAsyncHighlighter struct {
	mu         sync.Mutex
	language   string
	text       editor.Snapshot
	revision   uint64
	requested  int
	running    bool
	lines      [][]editor.Token
	tokenizer  *genuiHighlightTokenizer
	state      uint64
	invalidate func()
}

func newGenuiAsyncHighlighter(language string, text editor.Snapshot, invalidate func()) *genuiAsyncHighlighter {
	if genuiHighlightTrace != nil {
		genuiHighlightTrace("created", language)
	}
	return &genuiAsyncHighlighter{language: language, text: text, requested: -1, invalidate: invalidate}
}

func (h *genuiAsyncHighlighter) Edit(_, text editor.Snapshot, _ []editor.Change) {
	h.mu.Lock()
	h.text = text
	h.revision++
	h.lines = nil
	h.tokenizer = nil
	h.state = 0
	h.requested = min(h.requested, text.LineCount()-1)
	h.mu.Unlock()
}

func (h *genuiAsyncHighlighter) request(last int) bool {
	if genuiHighlightTrace != nil {
		genuiHighlightTrace("requested", h.language)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	last = min(last, h.text.LineCount()-1)
	if last < len(h.lines) {
		return true
	}
	h.requested = max(h.requested, last)
	if !h.running {
		h.running = true
		go h.work()
	}
	return false
}

func (h *genuiAsyncHighlighter) Highlight(last int, _ time.Duration) bool { return h.request(last) }

func (h *genuiAsyncHighlighter) Tokens(i int, text string, dst []editor.Token) ([]editor.Token, bool) {
	h.mu.Lock()
	if i >= 0 && i < len(h.lines) && i < h.text.LineCount() && h.text.Line(i) == text {
		result := append(dst, h.lines[i]...)
		h.mu.Unlock()
		return result, true
	}
	h.mu.Unlock()
	h.request(i)
	if len(text) > 0 {
		dst = append(dst, editor.Token{End: len(text), Kind: editor.TokenText})
	}
	return dst, false
}

func (h *genuiAsyncHighlighter) work() {
	for {
		h.mu.Lock()
		index := len(h.lines)
		if index > h.requested || index >= h.text.LineCount() {
			h.running = false
			h.mu.Unlock()
			return
		}
		text, revision := h.text, h.revision
		if h.tokenizer == nil {
			h.tokenizer = newGenuiHighlightTokenizer(h.language)
		}
		tokenizer, state := h.tokenizer, h.state
		h.mu.Unlock()

		for _, restart := range text.Restarts() {
			if restart == index {
				state = 0
				break
			}
			if restart > index {
				break
			}
		}
		tokens, next := tokenizer.Tokenize(text.Line(index), state, nil)

		h.mu.Lock()
		if revision != h.revision {
			h.mu.Unlock()
			continue
		}
		h.lines = append(h.lines, tokens)
		h.state = next
		invalidate := h.invalidate
		h.mu.Unlock()
		if invalidate != nil {
			invalidate()
		}
	}
}
