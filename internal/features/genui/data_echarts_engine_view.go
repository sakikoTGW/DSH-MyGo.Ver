package genui

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

type dataEchartsViewState struct {
	session                 *dataEchartsSession
	pressed, moved, hovered bool
	px, py                  float32
	width, height           int
}

func dataEchartsNative(c *ui.Context, node Node, opts Options) ui.Element {
	root := dataRoot(c, node).Gap(8)
	local := ui.Local(root, "official-echarts", func() dataEchartsViewState { return dataEchartsViewState{session: newDataEchartsSession()} })
	session := local.session
	root.OnUnmount(func() { _ = session.Close() })
	raw, encodeErr := json.Marshal(node)
	theme := dataEchartsTheme(c, opts.scale())
	key := dataEchartsKey(raw, theme)
	h := float32(min(900, max(150, dataN(node.Any("height"), 300)))) * opts.scale()
	frame, events, _ := session.snapshot()
	for _, event := range events {
		// Charts have no implicit conversation action in the original protocol.
		// An explicitly authored action may receive the genuine ECharts event.
		if action := node.String("action"); action != "" && opts.OnAction != nil && !opts.Disabled {
			opts.OnAction(Action{Kind: "chart", ID: action, Value: event})
		}
	}
	if opts.State != nil && frame.State != nil {
		id := node.String("id")
		if id == "" {
			id = fmt.Sprint(session.id)
		}
		opts.State.set(controlsPrivate+"echart:"+id, frame.State)
	}
	root.Children(func() {
		dataTitle(c, node, opts)
		area := ui.Box(c).FillWidth().Height(h).Label("ECharts 原生图表").Description("Apache ECharts 实时矢量图表；拖动范围条缩放，点击图例切换系列，移动指针查看数据。")
		if encodeErr == nil {
			area.Draw(func(p *ui.Painter, r ui.Rect) {
				w, height := max(1, int(r.W+.5)), max(1, int(r.H+.5))
				local.width, local.height = w, height
				session.configure(c, raw, theme, key, w, height)
				current, _, _ := session.peek()
				if current.Image != nil {
					p.Clip(r, 0, func() { p.Image(current.Image, r, ui.FillBox) })
				} else if current.Err == nil {
					p.Text(r.X+12, r.Y+12, "图表正在加载", 12*opts.scale(), p.Theme().TextMuted)
				}
			})
		}
		if !opts.Disabled {
			area.HandleInput(func(ev ui.InputEvent) bool {
				send := func(kind string) {
					session.command(dataEchartsCommand{Type: kind, X: ev.X, Y: ev.Y, Button: ev.Button, Which: ev.Button + 1})
				}
				switch ev.Kind {
				case ui.InputPointerDown:
					if ev.Button != 0 {
						return false
					}
					local.pressed, local.moved, local.px, local.py = true, false, ev.X, ev.Y
					send("mousemove")
					send("mousedown")
					return true
				case ui.InputPointerMove:
					if local.pressed && abs32(ev.X-local.px)+abs32(ev.Y-local.py) > 3 {
						local.moved = true
					}
					send("mousemove")
					return local.pressed
				case ui.InputPointerUp:
					if !local.pressed {
						return false
					}
					local.pressed = false
					send("mousemove")
					send("mouseup")
					if !local.moved && !ev.Canceled {
						send("click")
					}
					return true
				case ui.InputScroll:
					session.command(dataEchartsCommand{Type: "mousewheel", X: ev.X, Y: ev.Y, Delta: -ev.DY / 120, Button: -1})
					return true
				case ui.InputZoom:
					if ev.Scale > 0 {
						session.command(dataEchartsCommand{Type: "mousewheel", X: ev.X, Y: ev.Y, Delta: (ev.Scale - 1) * 4, Button: -1})
					}
					return true
				}
				return false
			})
			hovered := area.Hovered()
			if local.hovered && !hovered && !local.pressed {
				session.command(dataEchartsCommand{Type: "mouseout", X: -1, Y: -1, Button: -1})
			}
			local.hovered = hovered
		}
		if encodeErr != nil {
			dataText(c, "图表数据无效: "+encodeErr.Error(), opts).TextColor(c.Theme().Danger)
		}
		if frame.Err != nil {
			dataText(c, "ECharts 加载失败: "+frame.Err.Error(), opts).TextColor(c.Theme().Danger)
		}
		for _, warning := range frame.Warnings {
			dataText(c, "图表提示: "+warning, opts).TextColor(c.Theme().Warning)
		}
		if tip := dataEchartsTip(frame.Tip); tip != "" {
			dataText(c, tip, opts).Bold()
		}
	})
	return root
}
func (s *dataEchartsSession) peek() (dataEchartsFrame, uint64, <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.frame, s.revision, s.changed
}
func dataEchartsTip(event map[string]any) string {
	if event == nil {
		return ""
	}
	parts := []string{}
	for _, key := range []string{"seriesName", "name"} {
		if value := dataString(event[key]); value != "" {
			parts = append(parts, value)
		}
	}
	if event["value"] != nil {
		if value := dataArray(event["value"]); value != nil {
			raw, _ := json.Marshal(value)
			parts = append(parts, string(raw))
		} else {
			parts = append(parts, dataString(event["value"]))
		}
	}
	return strings.Join(parts, " · ")
}
