//go:build js && wasm

// genui-browser runs actual MyGo controls in browser canvases. A single Go
// runtime owns the visible surfaces and retains their form state on unmount.
package main

import (
	"encoding/json"
	"fmt"
	"math"
	"syscall/js"

	"dsh-mygo/internal/features/genui"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

type surface struct {
	id             string
	spec           genui.Spec
	markdown       bool
	markdownSource string
	state          *genui.State
	window         *mygo.Window
	ready          bool
	last           genui.Action
}

var surfaces = map[string]*surface{}
var callbacks []js.Func

func main() {
	mygo.App.SetName("genui-browser")
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.WhenReady(func() {
		api := js.Global().Get("Object").New()
		bind := func(name string, fn func(js.Value, []js.Value) any) {
			f := js.FuncOf(fn)
			callbacks = append(callbacks, f)
			api.Set(name, f)
		}
		bind("mount", func(_ js.Value, args []js.Value) any {
			if len(args) < 2 {
				return "missing host or spec"
			}
			var spec genui.Spec
			if err := json.Unmarshal([]byte(args[1].String()), &spec); err != nil {
				return err.Error()
			}
			return mountSurface(args[0].String(), spec, "", false)
		})
		bind("mountMarkdown", func(_ js.Value, args []js.Value) any {
			if len(args) < 2 {
				return "missing host or Markdown source"
			}
			return mountSurface(args[0].String(), genui.Spec{}, args[1].String(), true)
		})
		bind("unmount", func(_ js.Value, args []js.Value) any {
			if len(args) > 0 {
				if s := surfaces[args[0].String()]; s != nil && s.window != nil {
					s.window.Close()
					s.window = nil
					s.ready = false
				}
			}
			return nil
		})
		bind("inspect", func(_ js.Value, args []js.Value) any {
			out := map[string]any{}
			for key, s := range surfaces {
				out[key] = map[string]any{"mounted": s.window != nil, "ready": s.ready, "markdown": s.markdown, "lastAction": s.last}
			}
			b, _ := json.Marshal(out)
			return string(b)
		})
		js.Global().Set("genuiNative", api)
		js.Global().Call("dispatchEvent", js.Global().Get("Event").New("genui-native-ready"))
	})
	if err := mygo.App.Run(); err != nil {
		panic(err)
	}
}

func mountSurface(id string, spec genui.Spec, source string, isMarkdown bool) string {
	host := js.Global().Get("document").Call("getElementById", id)
	if host.IsNull() {
		return "host not found"
	}
	entry := surfaces[id]
	if entry == nil {
		entry = &surface{id: id, state: genui.NewState()}
		surfaces[id] = entry
	}
	apply := func() {
		entry.spec, entry.markdownSource, entry.markdown = spec, source, isMarkdown
		entry.ready = false
		host.Get("dataset").Set("ready", "false")
	}
	if entry.window != nil {
		entry.window.Update(apply)
		return "mounted"
	}
	apply()
	host.Set("id", "mygo")
	entry.window = mygo.NewWindow(mygo.WindowOptions{Title: "", Content: ui.View(entry.view)})
	host.Set("id", id)
	return "mounted"
}

func (s *surface) view(c *ui.Context) {
	theme := *ui.LightTheme()
	theme.Background = ui.Hex("#f8fafc")
	c.SetTheme(&theme)
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).FillWidth().Padding(14).Gap(8).Children(func() {
			if s.markdown {
				markdown.View(c, s.markdownSource, &markdown.Options{LanguageNamed: genui.HighlightLanguage})
				return
			}
			genui.Render(c, s.spec, genui.Options{State: s.state, HTML: s.html, MediaURL: func(source string) string {
				return js.Global().Get("URL").New(source, js.Global().Get("document").Get("baseURI")).Get("href").String()
			}, OnAction: func(a genui.Action) {
				s.last = a
				b, _ := json.Marshal(map[string]any{"host": s.id, "action": a})
				js.Global().Call("dispatchEvent", js.Global().Get("CustomEvent").New("genui-native-action", map[string]any{"detail": string(b)}))
			}})
		})
	}).DrawOver(func(_ *ui.Painter, r ui.Rect) {
		if !s.ready && r.W > 0 && r.H > 0 {
			s.ready = true
			host := js.Global().Get("document").Call("getElementById", s.id)
			if !host.IsNull() {
				host.Get("dataset").Set("ready", "true")
			}
		}
	})
}

type browserVisual struct {
	frame    js.Value
	listener js.Func
	listens  bool
	document string
	height   float32
	err      string
}

func (v *browserVisual) Close() error {
	if v.listens {
		js.Global().Call("removeEventListener", "message", v.listener)
		v.listener.Release()
		v.listens = false
	}
	if !v.frame.IsUndefined() && !v.frame.IsNull() {
		v.frame.Call("remove")
	}
	v.frame = js.Undefined()
	return nil
}

func (s *surface) html(c *ui.Context, node genui.Node) ui.Element {
	root := ui.Column(c).FillWidth().Gap(6)
	state := ui.Local(root, "visual-browser", func() browserVisual { return browserVisual{height: 150} })
	document := genui.VisualDocument(node.String("html"), node.String("title"), c.Theme())
	if state.document != document {
		_ = state.Close()
		state.document, state.height, state.err = document, 150, ""
	}
	root.Children(func() {
		ui.Box(c).FillWidth().Height(state.height).Clip().Draw(func(_ *ui.Painter, r ui.Rect) {
			host := js.Global().Get("document").Call("getElementById", s.id)
			if host.IsNull() {
				return
			}
			if state.frame.IsUndefined() || state.frame.IsNull() {
				state.frame = js.Global().Get("document").Call("createElement", "iframe")
				state.frame.Set("title", node.String("title"))
				state.frame.Call("setAttribute", "sandbox", "allow-scripts")
				state.frame.Call("setAttribute", "referrerpolicy", "no-referrer")
				state.listener = js.FuncOf(func(_ js.Value, args []js.Value) any {
					if len(args) == 0 || state.frame.IsUndefined() || state.frame.IsNull() {
						return nil
					}
					event := args[0]
					if !event.Get("source").Equal(state.frame.Get("contentWindow")) || event.Get("origin").String() != "null" {
						return nil
					}
					data := event.Get("data")
					if data.Type() != js.TypeObject || data.IsNull() || data.Get("bridge").Type() != js.TypeString || data.Get("bridge").String() != "dsh-genui:visual" || data.Get("type").String() != "state" {
						return nil
					}
					value := data.Get("value")
					if value.Type() != js.TypeObject || value.IsNull() || value.Get("height").Type() != js.TypeNumber || value.Get("error").Type() != js.TypeString {
						return nil
					}
					height := value.Get("height").Float()
					if math.IsNaN(height) || math.IsInf(height, 0) || height < 0 || s.window == nil {
						return nil
					}
					err := value.Get("error").String()
					if value.Get("ready").Type() == js.TypeBoolean {
						state.frame.Get("dataset").Set("ready", fmt.Sprint(value.Get("ready").Bool()))
					}
					state.frame.Get("dataset").Set("error", err)
					if state.height != float32(height) || state.err != err {
						s.window.Update(func() { state.height, state.err = float32(height), err })
					}
					return nil
				})
				js.Global().Call("addEventListener", "message", state.listener)
				state.listens = true
				state.frame.Set("srcdoc", document)
				host.Call("appendChild", state.frame)
			}
			style := state.frame.Get("style")
			style.Set("position", "absolute")
			style.Set("border", "0")
			style.Set("zIndex", "2")
			style.Set("left", fmt.Sprintf("%gpx", r.X))
			style.Set("top", fmt.Sprintf("%gpx", r.Y))
			style.Set("width", fmt.Sprintf("%gpx", r.W))
			style.Set("height", fmt.Sprintf("%gpx", r.H))
		})
		if state.err != "" {
			ui.Text(c, "HTML 沙箱错误："+state.err).Wrap().TextColor(c.Theme().Danger)
		}
	})
	return root
}
