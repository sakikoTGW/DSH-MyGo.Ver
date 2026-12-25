//go:build js && wasm

package genui

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"syscall/js"
	"time"

	"github.com/egoist/mygo/ui"
)

//go:embed assets/echarts/browser-worker.js
var dataEchartsBrowserWorker string

type dataEchartsBrowserReply struct {
	raw   string
	err   error
	fatal bool
}

type dataEchartsRuntime struct {
	worker    js.Value
	onMessage js.Func
	onError   js.Func
	next      uint32
	waiting   chan dataEchartsBrowserReply
	parsed    map[[32]byte]*ui.SVG
	order     [][32]byte
}

func newDataEchartsRuntime() (*dataEchartsRuntime, error) {
	e := &dataEchartsRuntime{parsed: map[[32]byte]*ui.SVG{}}
	return e, e.start()
}

func (e *dataEchartsRuntime) start() (err error) {
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("ECharts browser worker: %v", value)
		}
	}()
	global := js.Global()
	if global.Get("Worker").Type() != js.TypeFunction || global.Get("OffscreenCanvas").Type() != js.TypeFunction {
		return fmt.Errorf("ECharts requires Web Worker and OffscreenCanvas support")
	}
	// Blob compilation and all engine/layout work happen on the real browser
	// worker thread. A Go goroutine alone cannot release a WASM event loop.
	source := strings.Replace(dataEchartsBrowserWorker, "/*__GENUI_CORE__*/", dataEchartsHost+"\n"+dataEchartsOfficial+"\n"+dataEchartsPresets, 1)
	source = strings.Replace(source, "/*__GENUI_WORDCLOUD__*/", dataEchartsWordcloud, 1)
	blob := global.Get("Blob").New([]any{source}, map[string]any{"type": "text/javascript"})
	url := global.Get("URL").Call("createObjectURL", blob).String()
	defer global.Get("URL").Call("revokeObjectURL", url)
	e.worker = global.Get("Worker").New(url, map[string]any{"name": "dsh-genui-echarts"})
	e.onMessage = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 || e.waiting == nil {
			return nil
		}
		data := args[0].Get("data")
		if data.Type() != js.TypeObject || data.Get("id").Type() != js.TypeNumber || uint32(data.Get("id").Int()) != e.next {
			return nil
		}
		reply := dataEchartsBrowserReply{}
		if message := data.Get("error"); message.Type() == js.TypeString {
			reply.err = fmt.Errorf("ECharts: %s", message.String())
		} else if raw := data.Get("result"); raw.Type() == js.TypeString {
			reply.raw = raw.String()
		} else {
			reply.err = fmt.Errorf("ECharts worker returned an invalid result")
		}
		select {
		case e.waiting <- reply:
		default:
		}
		return nil
	})
	e.onError = js.FuncOf(func(_ js.Value, args []js.Value) any {
		message := "ECharts worker could not start"
		if len(args) > 0 && args[0].Get("message").Type() == js.TypeString {
			message = args[0].Get("message").String()
		}
		if e.waiting != nil {
			select {
			case e.waiting <- dataEchartsBrowserReply{err: fmt.Errorf("%s", message), fatal: true}:
			default:
			}
		}
		return nil
	})
	e.worker.Set("onmessage", e.onMessage)
	e.worker.Set("onerror", e.onError)
	return nil
}

func (e *dataEchartsRuntime) stop() {
	if e.worker.Type() != js.TypeObject {
		return
	}
	e.worker.Set("onmessage", js.Null())
	e.worker.Set("onerror", js.Null())
	e.worker.Call("terminate")
	e.worker = js.Undefined()
	e.onMessage.Release()
	e.onError.Release()
}

func (e *dataEchartsRuntime) execute(request dataEchartsRequest) (frame dataEchartsFrame) {
	defer func() {
		if value := recover(); value != nil {
			frame.Err = fmt.Errorf("ECharts browser worker: %v", value)
		}
	}()
	raw, err := json.Marshal(request)
	if err != nil {
		frame.Err = err
		return
	}
	if e.worker.Type() != js.TypeObject {
		if frame.Err = e.start(); frame.Err != nil {
			return
		}
	}
	e.next++
	e.waiting = make(chan dataEchartsBrowserReply, 1)
	defer func() { e.waiting = nil }()
	e.worker.Call("postMessage", map[string]any{"id": e.next, "raw": string(raw)})
	budget := time.NewTimer(8 * time.Second)
	defer budget.Stop()
	select {
	case reply := <-e.waiting:
		if reply.err != nil {
			if reply.fatal {
				e.stop()
			}
			frame.Err = reply.err
			return
		}
		if request.Close {
			return
		}
		if frame.Err = json.Unmarshal([]byte(reply.raw), &frame); frame.Err != nil {
			return
		}
	case <-budget.C:
		e.stop()
		frame.Err = fmt.Errorf("ECharts render budget exceeded")
		return
	}
	sum := sha256.Sum256([]byte(frame.SVG))
	frame.Image = e.parsed[sum]
	if frame.Image == nil {
		frame.Image, frame.Err = ui.ParseSVG([]byte(frame.SVG))
		if frame.Err != nil {
			return
		}
		if len(e.order) >= 64 {
			delete(e.parsed, e.order[0])
			e.order = e.order[1:]
		}
		e.parsed[sum] = frame.Image
		e.order = append(e.order, sum)
	}
	frame.Warnings = append(frame.Warnings, frame.Image.Unsupported()...)
	return
}
