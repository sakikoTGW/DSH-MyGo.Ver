package genui

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// The hidden engine produces geometry once per request. The visible element is
// always a native SVG image, with native scrolling, buttons and link controls.
type advancedMermaidEngineState struct {
	mu         sync.Mutex
	request    MermaidRequest
	started    bool
	configured bool
	revision   uint64
	cancel     context.CancelFunc
	closed     bool
	pending    bool
	result     MermaidResult
	svg        *ui.SVG
	err        error
	zoom       float32
	scroll     ui.ScrollState
}

func (s *advancedMermaidEngineState) Close() error {
	s.mu.Lock()
	s.closed = true
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

func (s *advancedMermaidEngineState) update(c *ui.Context, request MermaidRequest, render func(context.Context, MermaidRequest) (MermaidResult, error)) {
	s.mu.Lock()
	if s.closed || s.started && s.request == request && s.configured == (render != nil) {
		s.mu.Unlock()
		return
	}
	if s.cancel != nil {
		s.cancel()
	}
	s.request = request
	s.started = true
	s.configured = render != nil
	s.revision++
	revision := s.revision
	s.result = MermaidResult{}
	s.svg = nil
	s.err = nil
	s.pending = false
	s.zoom = 1
	s.scroll.X, s.scroll.Y = 0, 0
	if strings.TrimSpace(request.Code) == "" {
		s.err = fmt.Errorf("Mermaid 源码为空")
		s.mu.Unlock()
		return
	}
	if len(request.Code) > 64<<10 {
		s.err = fmt.Errorf("Mermaid 源码超过 64 KiB 限额")
		s.mu.Unlock()
		return
	}
	if render == nil {
		s.err = fmt.Errorf("当前宿主未连接官方 Mermaid 引擎；请配置 NewMermaidEngine(window).Render")
		s.mu.Unlock()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	s.cancel = cancel
	s.pending = true
	s.mu.Unlock()
	go func() {
		defer cancel()
		result, err := render(ctx, request)
		var svg *ui.SVG
		if err == nil {
			if len(result.SVG) > 8<<20 {
				err = fmt.Errorf("Mermaid SVG 超过 8 MiB 限额")
			} else {
				svg, err = ui.ParseSVG([]byte(result.SVG))
			}
			if err == nil && svg != nil {
				w, h := svg.Size()
				if w <= 0 || h <= 0 {
					err = fmt.Errorf("Mermaid SVG 没有可绘制尺寸")
				}
			}
		}
		s.mu.Lock()
		if s.closed || revision != s.revision {
			s.mu.Unlock()
			return
		}
		s.result, s.svg, s.err, s.pending = result, svg, err, false
		s.cancel = nil
		s.mu.Unlock()
		c.Invalidate()
	}()
}

func advancedOfficialMermaid(c *ui.Context, n Node, o Options) ui.Element {
	box := ui.Column(c).FillWidth().Gap(12 * o.scale())
	st := ui.Local(box, "official-mermaid", func() advancedMermaidEngineState { return advancedMermaidEngineState{zoom: 1} })
	notice := ui.Local(box, "notice", func() advancedNotice { return advancedNotice{} })
	theme := c.Theme()
	css := func(color ui.Color) string { return fmt.Sprintf("#%02x%02x%02x", color.R, color.G, color.B) }
	font := theme.Font
	if font == "" {
		font = "Segoe UI, sans-serif"
	}
	width := box.Bounds().W
	if width <= 0 {
		viewport, _ := c.Size()
		width = max(40, viewport-28)
	}
	// A small width bucket avoids expensive relayout for subpixel rounding.
	layoutWidth := float32(math.Round(float64(width)/16) * 16)
	request := MermaidRequest{Code: n.String("code"), FontFamily: font, FontSize: 14 * o.scale(), Width: layoutWidth, Dark: theme.Dark, Text: css(theme.Text), Muted: css(theme.TextMuted), Surface: css(theme.Surface), Border: css(theme.Border), Accent: css(theme.Accent)}
	render := o.Mermaid
	if render == nil {
		render = defaultMermaidRenderer()
	}
	st.update(c, request, render)
	st.mu.Lock()
	pending, result, svg, err := st.pending, st.result, st.svg, st.err
	st.mu.Unlock()
	emit := func(action string, value any) {
		if o.OnAction != nil && n.String("action") != "" {
			o.OnAction(Action{Kind: "mermaid", ID: n.String("action"), Value: map[string]any{"action": action, "value": value}})
		}
	}
	fitView := func() {
		st.zoom = 1
		st.scroll.X, st.scroll.Y = 0, 0
		emit("fit", 1)
	}
	box.Children(func() {
		advancedTitle(c, n.String("title"), o)
		if pending {
			ui.Text(c, "正在生成 Mermaid 图形…").FontSize(14 * o.scale()).TextColor(theme.TextMuted)
			return
		}
		if err != nil {
			advancedError(c, "Mermaid 无法绘制："+err.Error(), o)
			ui.Row(c).Gap(8 * o.scale()).Wrap().Children(func() {
				if controlsButtonLook(c, "重试", "primary").Label("重试 Mermaid").Disabled(o.Disabled).Clicked() {
					st.mu.Lock()
					st.started = false
					st.mu.Unlock()
					c.Invalidate()
				}
				if advancedCopyButton(c, box, "failed-source", "复制 Mermaid 源码", request.Code, o).Clicked() {
					emit("copy-source", request.Code)
				}
			})
			return
		}
		if svg == nil {
			advancedError(c, "Mermaid 官方引擎没有返回可绘制图形", o)
			return
		}
		w, h := svg.Size()
		fit := min(float32(1), max(40, width-24*o.scale())/w)
		drawW, drawH := w*fit*st.zoom, h*fit*st.zoom
		height := min(float32(520)*o.scale(), max(180*o.scale(), h*fit+60*o.scale()))
		if value, ok := n.Number("height"); ok && value > 0 {
			height = max(80, min(1200, float32(value))) * o.scale()
		}
		ui.Box(c).FillWidth().Height(height).Radius(14 * o.scale()).Children(func() {
			ui.ScrollBoth(c).Fill().TrackScroll(&st.scroll).Scrollbars(true).Padding(48*o.scale(), 12*o.scale(), 12*o.scale()).Label("Mermaid 图形").Children(func() {
				ui.Image(c, svg).Size(drawW, drawH).Fit(ui.Contain).Label(n.String("title"))
			})
			advancedToolbar(c, o).Children(func() {
				// One compact chip carries the zoom state and reveals every
				// secondary tool, so the graph stays the loudest element.
				controlsButtonLook(c, fmt.Sprintf("%.0f%%", 100*st.zoom), "ghost").Label("Mermaid 工具").Tooltip("缩放、适应宽度与复制").
					Padding(5*o.scale(), 9*o.scale()).MinHeight(28*o.scale()).Disabled(o.Disabled).PopoverMenuButton(func(m *ui.Menu) {
					if m.Item("缩小").Disabled(st.zoom <= .25).Chosen() {
						st.zoom = max(.25, st.zoom/1.25)
						emit("zoom", st.zoom)
					}
					if m.Item("放大").Disabled(st.zoom >= 8).Chosen() {
						st.zoom = min(8, st.zoom*1.25)
						emit("zoom", st.zoom)
					}
					if m.Item("适应宽度").Disabled(st.zoom == 1 && st.scroll.X == 0 && st.scroll.Y == 0).Chosen() {
						fitView()
					}
					m.Separator()
					if m.Item("复制源码").Chosen() {
						c.WriteClipboard(request.Code)
						notice.show(c, "源码已复制")
						emit("copy-source", request.Code)
					}
					if m.Item("复制 SVG").Chosen() {
						c.WriteClipboard(result.SVG)
						notice.show(c, "SVG 已复制")
						emit("copy-svg", result.SVG)
					}
				}, advancedMenuLook(c, o))
			})
		})
		if message := notice.visible(c); message != "" {
			ui.Text(c, message).FontSize(12 * o.scale()).TextColor(theme.Success)
		}
		for _, warning := range result.Warnings {
			advancedError(c, warning, o)
		}
		if missing := svg.Unsupported(); len(missing) > 0 {
			advancedError(c, "SVG 未绘制的语义："+strings.Join(missing, ", "), o)
		}
		if len(result.Links) > 0 {
			ui.Row(c).FillWidth().Wrap().Gap(8 * o.scale()).Children(func() {
				for _, link := range result.Links {
					advancedLink(c, link.Title, link.Href, o)
				}
			})
		}
	})
	return box
}
