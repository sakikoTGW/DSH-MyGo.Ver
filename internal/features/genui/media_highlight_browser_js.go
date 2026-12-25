//go:build js && wasm

package genui

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall/js"

	"github.com/egoist/mygo/ui/editor"
)

var genuiBrowserShiki struct {
	once          sync.Once
	mu            sync.Mutex
	worker        js.Value
	onMessage     js.Func
	onError       js.Func
	pending       map[int]chan js.Value
	grammars      map[string]bool
	nextRequest   int
	nextTokenizer int
	err           error
}

type genuiBrowserGrammarStates struct{ tokenizer int }

// Only message routing runs on the browser main thread. The complete official
// bundle, grammar parsing/compilation and stateful tokenization run in a Worker.
const genuiBrowserWorkerPrelude = `
globalThis.__genuiUseModernRegex=true;
const __genuiWorkerGrammars=new Map();
globalThis.__genuiLoadGrammar=language=>{
 const grammar=__genuiWorkerGrammars.get(language);
 if(grammar===undefined)throw Error('Missing official grammar '+language);
 return grammar;
};
`

const genuiBrowserWorkerHandler = `
const __genuiWorkerStates=new Map();
globalThis.onmessage=event=>{
 const message=event.data;
 if(message.release){__genuiWorkerStates.delete(message.tokenizer);return}
 try{
  if(message.grammar!==undefined)__genuiWorkerGrammars.set(message.language,message.grammar);
  let session=__genuiWorkerStates.get(message.tokenizer);
  if(!session){session={states:[undefined],keys:new Map()};__genuiWorkerStates.set(message.tokenizer,session)}
  const result=globalThis.__genuiHighlightLine(message.language,message.line,session.states[message.state]);
  let state=session.keys.get(result.key);
  if(state===undefined){state=session.states.length;session.states.push(result.state);session.keys.set(result.key,state)}
  const metrics={...globalThis.__genuiHighlightMetrics,execution:'worker',sessions:__genuiWorkerStates.size};
  const offset=performance.timeOrigin-message.origin;
  metrics.initializedAt+=offset;metrics.lastFinishedAt+=offset;
  globalThis.postMessage({id:message.id,tokens:result.tokens,state,metrics});
 }catch(error){globalThis.postMessage({id:message.id,error:String(error.stack||error)})}
};
`

func init() {
	genuiBrowserTokenize = genuiBrowserHighlightLine
	status := js.ValueOf(map[string]any{"stage": "registered", "language": "", "calls": 0, "error": ""})
	js.Global().Set("__genuiHighlightAdapter", status)
	genuiHighlightTrace = func(stage, language string) {
		status.Set("stage", stage)
		status.Set("language", language)
		status.Set("calls", status.Get("calls").Int()+1)
	}
}

func genuiInitBrowserHighlight() {
	genuiHighlightTrace("initializing-worker", "")
	defer func() {
		if failure := recover(); failure != nil {
			genuiBrowserShiki.err = fmt.Errorf("official browser Shiki Worker: %v", failure)
			js.Global().Get("__genuiHighlightAdapter").Set("error", genuiBrowserShiki.err.Error())
		}
	}()
	bundle, err := genuiHighlightFiles.ReadFile("vendor/highlight/shiki.bundle.js")
	if err != nil {
		genuiBrowserShiki.err = err
		return
	}
	genuiBrowserShiki.pending = make(map[int]chan js.Value)
	genuiBrowserShiki.grammars = make(map[string]bool)
	genuiBrowserShiki.onMessage = js.FuncOf(func(_ js.Value, args []js.Value) any {
		value := args[0].Get("data")
		if metrics := value.Get("metrics"); metrics.Type() == js.TypeObject {
			js.Global().Set("__genuiHighlightMetrics", metrics)
		}
		genuiBrowserShiki.mu.Lock()
		channel := genuiBrowserShiki.pending[value.Get("id").Int()]
		delete(genuiBrowserShiki.pending, value.Get("id").Int())
		genuiBrowserShiki.mu.Unlock()
		if channel != nil {
			channel <- value
		}
		return nil
	})
	genuiBrowserShiki.onError = js.FuncOf(func(_ js.Value, args []js.Value) any {
		message := "official browser Shiki Worker failed: " + args[0].Get("message").String()
		js.Global().Get("__genuiHighlightAdapter").Set("error", message)
		genuiBrowserShiki.mu.Lock()
		genuiBrowserShiki.err = fmt.Errorf("%s", message)
		pending := genuiBrowserShiki.pending
		genuiBrowserShiki.pending = make(map[int]chan js.Value)
		genuiBrowserShiki.mu.Unlock()
		for _, channel := range pending {
			channel <- js.ValueOf(map[string]any{"error": message})
		}
		return nil
	})
	blob := js.Global().Get("Blob").New([]any{genuiBrowserWorkerPrelude, string(bundle), genuiBrowserWorkerHandler}, map[string]any{"type": "text/javascript"})
	url := js.Global().Get("URL").Call("createObjectURL", blob)
	genuiBrowserShiki.worker = js.Global().Get("Worker").New(url, map[string]any{"name": "genui-official-shiki"})
	genuiBrowserShiki.worker.Set("onmessage", genuiBrowserShiki.onMessage)
	genuiBrowserShiki.worker.Set("onerror", genuiBrowserShiki.onError)
	js.Global().Get("URL").Call("revokeObjectURL", url)
}

func genuiBrowserDisposeTokenizer(t *genuiHighlightTokenizer) {
	if states, ok := t.platform.(*genuiBrowserGrammarStates); ok {
		genuiBrowserShiki.worker.Call("postMessage", map[string]any{"release": true, "tokenizer": states.tokenizer})
	}
}

func genuiBrowserHighlightLine(t *genuiHighlightTokenizer, line string, state uint64, tokens []editor.Token) (result []editor.Token, next uint64) {
	genuiHighlightTrace("tokenizing-worker", t.language)
	defer func() {
		if failure := recover(); failure != nil {
			js.Global().Get("__genuiHighlightAdapter").Set("error", fmt.Sprint(failure))
			result, next = t.failed(line, state, tokens, fmt.Errorf("official browser Shiki Worker: %v", failure))
		}
	}()
	genuiBrowserShiki.once.Do(genuiInitBrowserHighlight)
	genuiBrowserShiki.mu.Lock()
	err := genuiBrowserShiki.err
	genuiBrowserShiki.mu.Unlock()
	if err != nil {
		return t.failed(line, state, tokens, err)
	}
	states, ok := t.platform.(*genuiBrowserGrammarStates)
	if !ok {
		genuiBrowserShiki.nextTokenizer++
		states = &genuiBrowserGrammarStates{tokenizer: genuiBrowserShiki.nextTokenizer}
		t.platform = states
		runtime.SetFinalizer(t, genuiBrowserDisposeTokenizer)
	}
	genuiBrowserShiki.nextRequest++
	id := genuiBrowserShiki.nextRequest
	message := map[string]any{"id": id, "tokenizer": states.tokenizer, "language": t.language, "line": line, "state": float64(state), "origin": js.Global().Get("performance").Get("timeOrigin").Float()}
	if !genuiBrowserShiki.grammars[t.language] {
		names := genuiHighlightRegistryData().Languages[t.language]
		parts := make([]string, 0, len(names))
		for _, name := range names {
			data, err := genuiHighlightFiles.ReadFile("vendor/highlight/grammars/" + name + ".json")
			if err != nil {
				return t.failed(line, state, tokens, err)
			}
			parts = append(parts, string(data))
		}
		message["grammar"] = "[" + strings.Join(parts, ",") + "]"
		genuiBrowserShiki.grammars[t.language] = true
	}
	channel := make(chan js.Value, 1)
	genuiBrowserShiki.mu.Lock()
	genuiBrowserShiki.pending[id] = channel
	genuiBrowserShiki.mu.Unlock()
	genuiBrowserShiki.worker.Call("postMessage", message)
	// Waiting here suspends only this Go worker goroutine. Browser animation,
	// native pointer handlers and paint continue while Shiki does its work.
	value := <-channel
	if problem := value.Get("error"); problem.Type() == js.TypeString {
		js.Global().Get("__genuiHighlightAdapter").Set("error", problem.String())
		return t.failed(line, state, tokens, fmt.Errorf("%s", problem.String()))
	}
	raw := value.Get("tokens")
	end := 0
	for i := 0; i < raw.Length(); i++ {
		end += len(raw.Index(i).Get("content").String())
	}
	if end != len(line) {
		return t.failed(line, state, tokens, fmt.Errorf("browser Shiki %s token coverage %d != %d", t.language, end, len(line)))
	}
	end = 0
	for i := 0; i < raw.Length(); i++ {
		token := raw.Index(i)
		content := token.Get("content").String()
		end += len(content)
		style := 0
		if v := token.Get("fontStyle"); v.Type() == js.TypeNumber {
			style = v.Int()
		}
		if len(content) > 0 {
			tokens = append(tokens, editor.Token{End: end, Kind: genuiShikiTokenKind(token.Get("color").String(), style)})
		}
	}
	runtime.KeepAlive(t)
	return tokens, uint64(value.Get("state").Int())
}
