package app

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// mountImageFileDrag offers the original file to native applications; it never
// exports the decoded bitmap (DraggableImage.tsx, image-drag.ts).
func (a *desktop) mountImageFileDrag(c *ui.Context, target ui.Element, source fileActionSource) {
	if fileActionHasOriginal(source) {
		a.mountOriginalFileDrag(c, target, source)
		return
	}
	if a.stateDir != "" {
		a.shelfFileSource(target, source)
	}
	target.DragDataFrom(func() transfer.Data {
		path, available := a.fileActionPath(source)
		if !available {
			a.notice = fileActionText(c, "无法保存文件，请检查源文件和目标位置后重试")
			return transfer.Data{}
		}
		data, err := transfer.FileData(path)
		if err != nil {
			a.notice = err.Error()
			return transfer.Data{}
		}
		return data
	}, transfer.DragOptions{Operations: transfer.Copy, Done: func(result transfer.Result) {
		if result.Err != nil {
			a.notice = result.Err.Error()
		}
	}})
}

// documentImageViewportState belongs to the preview tab, like the upstream
// zoom store. A zero scale selects fit width; fixed scales are 25% through 400%.
type documentImageViewportState struct {
	scale, zoom                   float32
	width, height                 float32
	viewportWidth, viewportHeight float32
	scroll                        ui.ScrollState
	panning                       bool
	pointer                       ui.Point
	controlsUntil                 time.Time
}

func (s *documentImageViewportState) overflowing() bool {
	return s.width*s.zoom+24 > s.viewportWidth || s.height*s.zoom+24 > s.viewportHeight
}

// setZoom retains the point under the pointer, including the margins which
// centre a contained image (ZoomViewport.tsx:109-150).
func (s *documentImageViewportState) setZoom(next, x, y float32) {
	next = min(float32(4), max(float32(.25), next))
	previous := s.zoom
	if previous <= 0 {
		return
	}
	oldWidth, oldHeight := s.width*previous, s.height*previous
	newWidth, newHeight := s.width*next, s.height*next
	oldX := (max(s.viewportWidth, oldWidth+24) - oldWidth) / 2
	oldY := (max(s.viewportHeight, oldHeight+24) - oldHeight) / 2
	newX := (max(s.viewportWidth, newWidth+24) - newWidth) / 2
	newY := (max(s.viewportHeight, newHeight+24) - newHeight) / 2
	s.scroll.X = min(max(float32(0), newWidth+24-s.viewportWidth), max(float32(0), newX+(s.scroll.X+x-oldX)*next/previous-x))
	s.scroll.Y = min(max(float32(0), newHeight+24-s.viewportHeight), max(float32(0), newY+(s.scroll.Y+y-oldY)*next/previous-y))
	s.scale, s.zoom = next, next
}

func (s *documentImageViewportState) input(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputZoom:
		if ev.Scale <= 0 {
			return false
		}
		s.setZoom(s.zoom*ev.Scale, ev.X, ev.Y)
		s.controlsUntil = ev.Time.Add(420 * time.Millisecond)
		return true
	case ui.InputScroll:
		if ev.Mods&ui.Ctrl == 0 {
			return false
		}
		delta := min(float32(40), max(float32(-40), ev.DY))
		s.setZoom(s.zoom*float32(math.Exp(float64(-delta)*.01)), ev.X, ev.Y)
		s.controlsUntil = ev.Time.Add(420 * time.Millisecond)
		return true
	case ui.InputPointerDown:
		if ev.Button != 0 || ev.Pointer != ui.PointerMouse || !s.overflowing() {
			return false
		}
		w, h := s.width*s.zoom, s.height*s.zoom
		x := (max(s.viewportWidth, w+24)-w)/2 - s.scroll.X
		y := (max(s.viewportHeight, h+24)-h)/2 - s.scroll.Y
		if ev.X < x || ev.X > x+w || ev.Y < y || ev.Y > y+h {
			return false
		}
		s.panning, s.pointer = true, ui.Point{X: ev.X, Y: ev.Y}
		return true
	case ui.InputPointerMove:
		if !s.panning {
			return false
		}
		s.scroll.X = min(max(float32(0), s.width*s.zoom+24-s.viewportWidth), max(float32(0), s.scroll.X+s.pointer.X-ev.X))
		s.scroll.Y = min(max(float32(0), s.height*s.zoom+24-s.viewportHeight), max(float32(0), s.scroll.Y+s.pointer.Y-ev.Y))
		s.pointer = ui.Point{X: ev.X, Y: ev.Y}
		return true
	case ui.InputPointerUp:
		if s.panning {
			s.panning = false
			return true
		}
	}
	return false
}

// documentImageViewport reproduces ImageBody's 12px frame, ZoomViewport and
// bindImagePan with native scrolling and input. Overflow pans; contained images
// remain native original-file drag sources (image/pan.ts:12-50).
func (a *desktop) documentImageViewport(c *ui.Context, path string, image ui.ImageSource, s *documentImageViewportState) {
	root := ui.Box(c).Grow(1).MinHeight(0).MinWidth(0).FillWidth().Clip()
	root.Children(func() {
		viewport := ui.ScrollBoth(c).Absolute().Top(0).Right(0).Bottom(0).Left(0).TrackScroll(&s.scroll)
		bounds := viewport.Bounds()
		if bounds.W <= 0 || bounds.H <= 0 {
			c.Invalidate()
		}
		s.viewportWidth, s.viewportHeight = max(float32(1), bounds.W), max(float32(1), bounds.H)
		s.width, s.height = ui.ImageSize(image)
		s.zoom = s.scale
		if s.scale == 0 {
			s.zoom = min(float32(1), max(float32(1), s.viewportWidth-24)/s.width)
		}
		viewport.HandleInput(s.input).DrawOver(func(_ *ui.Painter, r ui.Rect) {
			if r.W != s.viewportWidth || r.H != s.viewportHeight {
				c.Invalidate()
			}
		})
		viewport.Children(func() {
			width, height := s.width*s.zoom, s.height*s.zoom
			frameWidth, frameHeight := max(s.viewportWidth, width+24), max(s.viewportHeight, height+24)
			ui.Box(c).Size(frameWidth, frameHeight).Shrink(0).Children(func() {
				preview := ui.Image(c, image).Size(width, height).Shrink(0).Fit(ui.Contain).Radius(8).
					Margin((frameHeight-height)/2, (frameWidth-width)/2).Label(fileActionName(path)).Focusable()
				source := fileActionSource{Path: path, ImageTarget: true, SessionID: a.sessionID, ProjectPath: a.project.Path}
				a.mountFileActionMenu(c, preview, source)
				if s.overflowing() {
					cursor := ui.CursorGrab
					if s.panning {
						cursor = ui.CursorGrabbing
					}
					preview.Cursor(cursor)
				} else {
					a.mountImageFileDrag(c, preview, source)
				}
			})
		})
		_, y, over := root.PointerPosition()
		a.documentImageZoomControls(c, s, over && y >= s.viewportHeight-72)
	})
}

func (a *desktop) documentImageZoomControls(c *ui.Context, s *documentImageViewportState, reveal bool) {
	toolbar := ui.Row(c).Absolute().Bottom(14).LeftPercent(50).TranslatePercent(-50, 0).
		Padding(4, 6).Gap(2).AlignItems(ui.Center).Radius(12).Background(c.Theme().Surface).
		Border(.5, c.Theme().Border).Label(officialText(c, "缩放控件"))
	active := reveal || toolbar.Hovered()
	toolbar.Children(func() {
		button := func(label string) ui.Element {
			b := ui.ButtonBase(c).Size(28, 28).Center().Radius(6).Label(label).Tooltip(label)
			if b.Hovered() {
				b.Background(c.Theme().SurfaceHover)
			}
			active = active || b.Focused()
			return b
		}
		out := button(officialText(c, "缩小")).Disabled(s.zoom <= .25)
		out.Children(func() { appText(c, "−").FontSize(16) })
		set := func(next float32) {
			s.setZoom(next, s.viewportWidth/2, s.viewportHeight/2)
			s.controlsUntil = c.Now().Add(420 * time.Millisecond)
			c.Invalidate()
		}
		if out.Clicked() {
			set(float32(math.Ceil(float64(s.zoom)/.25)-1) * .25)
		}
		percent := button(officialText(c, "选择缩放比例")).Row().Gap(2).Width(70)
		percent.Children(func() {
			appText(c, fmt.Sprintf("%.0f%%", s.zoom*100)).FontSize(12)
			glyph(c, "chevron-down-outline-regular", 12)
		})
		percent.Menu(func(m *ui.Menu) {
			s.controlsUntil = c.Now().Add(420 * time.Millisecond)
			if m.Item(officialText(c, "适应宽度")).ID("fit").Checked(s.scale == 0).Chosen() {
				s.scale = 0
				c.Invalidate()
			}
			m.Separator()
			for _, value := range []float32{.25, .5, 1, 1.5, 2} {
				if m.Item(fmt.Sprintf("%.0f%%", value*100)).ID(fmt.Sprint(value)).Checked(s.scale == value).Chosen() {
					set(value)
				}
			}
		})
		into := button(officialText(c, "放大")).Disabled(s.zoom >= 4)
		into.Children(func() { glyph(c, "plus-outline-regular", 14) })
		if into.Clicked() {
			set(float32(math.Floor(float64(s.zoom)/.25)+1) * .25)
		}
	})
	if active {
		s.controlsUntil = c.Now().Add(420 * time.Millisecond)
	}
	visible := active || c.Now().Before(s.controlsUntil)
	if visible && !active {
		c.After(max(time.Millisecond, s.controlsUntil.Sub(c.Now())))
	} else if !visible {
		toolbar.Opacity(0).Disabled(true)
	}
}
