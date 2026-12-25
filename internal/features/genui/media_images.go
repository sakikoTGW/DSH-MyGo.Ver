package genui

import (
	"encoding/base64"
	"fmt"
	"math"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/netimage"
)

type mediaImageState struct {
	source string
	image  ui.ImageSource
	err    error
}

// mediaLocalPath understands the host's authenticated file URL on desktop;
// browsers keep the URL so their existing authenticated fetch handles it.
func mediaLocalPath(source string) string {
	parsed, err := url.Parse(source)
	if err == nil {
		if parsed.Path == "/api/file" && parsed.Query().Get("path") != "" {
			return parsed.Query().Get("path")
		}
		if parsed.Scheme == "file" {
			p, _ := url.PathUnescape(parsed.Path)
			if len(p) > 2 && p[0] == '/' && p[2] == ':' {
				p = p[1:]
			}
			return p
		}
	}
	return source
}
func mediaLoadImage(c *ui.Context, owner ui.Element, source string) (ui.ImageSource, error) {
	if runtime.GOOS != "js" {
		source = mediaLocalPath(source)
	}
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") || (runtime.GOOS == "js" && !strings.HasPrefix(source, "data:")) {
		return netimage.Load(c, source)
	}
	state := ui.Local(owner, "image:"+source, func() mediaImageState { return mediaImageState{source: source} })
	if state.image != nil || state.err != nil {
		return state.image, state.err
	}
	var data []byte
	if strings.HasPrefix(source, "data:") {
		header, payload, ok := strings.Cut(source, ",")
		if !ok {
			state.err = fmt.Errorf("无效图片 data URL")
		} else if strings.HasSuffix(header, ";base64") {
			data, state.err = base64.StdEncoding.DecodeString(payload)
		} else {
			var text string
			text, state.err = url.PathUnescape(payload)
			data = []byte(text)
		}
	} else if source == "" {
		state.err = fmt.Errorf("未提供图片地址")
	} else {
		data, state.err = os.ReadFile(mediaLocalPath(source))
	}
	if state.err == nil {
		state.image, state.err = ui.DecodeImage(data)
	}
	return state.image, state.err
}
func mediaPicture(c *ui.Context, source, alt string, height float32, fit ui.Fit, opts Options) ui.Element {
	picture, _ := mediaPictureStatus(c, source, alt, height, fit, opts)
	return picture
}

// mediaImageGeometry follows the centered fit used by ui.Image. It describes
// visible source pixels, not the protocol frame or its larger input target.
// Unavailable dimensions keep the existing frame as a safe loading/error anchor.
type mediaImageGeometry struct {
	width, height float32
	fit           ui.Fit
}

func (g mediaImageGeometry) rect(frame ui.Rect) ui.Rect {
	if frame.W <= 0 || frame.H <= 0 {
		return ui.Rect{X: frame.X, Y: frame.Y, W: max(0, frame.W), H: max(0, frame.H)}
	}
	if g.width <= 0 || g.height <= 0 || math.IsNaN(float64(g.width)) || math.IsNaN(float64(g.height)) || math.IsInf(float64(g.width), 0) || math.IsInf(float64(g.height), 0) {
		return frame
	}
	if g.fit == ui.Cover || g.fit == ui.FillBox {
		return frame
	}
	scale := float32(1)
	switch g.fit {
	case ui.Contain:
		scale = min(frame.W/g.width, frame.H/g.height)
	case ui.ScaleDown:
		scale = min(frame.W/g.width, frame.H/g.height, 1)
	}
	w, h := min(frame.W, g.width*scale), min(frame.H, g.height*scale)
	return ui.Rect{X: frame.X + (frame.W-w)/2, Y: frame.Y + (frame.H-h)/2, W: w, H: h}
}

func mediaImageToolRect(content ui.Rect, scale float32) ui.Rect {
	size := min(32*scale, content.W, content.H)
	insetX, insetY := min(8*scale, max(0, (content.W-size)/2)), min(8*scale, max(0, (content.H-size)/2))
	return ui.Rect{X: content.X + content.W - size - insetX, Y: content.Y + content.H - size - insetY, W: size, H: size}
}

func mediaPictureStatus(c *ui.Context, source, alt string, height float32, fit ui.Fit, opts Options) (ui.Element, error) {
	box, _, err := mediaPictureSource(c, source, alt, height, fit, opts)
	return box, err
}

func mediaPictureSource(c *ui.Context, source, alt string, height float32, fit ui.Fit, opts Options) (ui.Element, mediaImageGeometry, error) {
	box := ui.Box(c).FillWidth().Height(height).Radius(10 * opts.scale()).Background(c.Theme().Background).Clip().Role(ui.RoleImage).Label(alt)
	image, err := mediaLoadImage(c, box, opts.mediaURL(source))
	width, sourceHeight := ui.ImageSize(image)
	geometry := mediaImageGeometry{width: width, height: sourceHeight, fit: fit}
	box.Children(func() {
		if image != nil {
			ui.Image(c, image).Fill().Fit(fit).IgnoreInput(true)
		} else if err != nil {
			ui.Text(c, "图片加载失败: "+err.Error()).FontSize(12).TextColor(c.Theme().Danger)
		} else {
			ui.Text(c, "正在加载图片…").FontSize(12).TextColor(c.Theme().TextMuted)
		}
	})
	return box, geometry, err
}
func mediaImageAffordance(c *ui.Context, picture ui.Element, geometry mediaImageGeometry, opts Options) ui.Element {
	s := opts.scale()
	fill := c.Theme().Surface.Alpha(.94)
	if picture.Hovered() {
		fill = c.Theme().SurfaceHover
	}
	fill = picture.AnimateColor("media:image-tool", fill, ui.Animation{Duration: 140 * time.Millisecond, NonMotion: true})
	picture.DrawOver(func(p *ui.Painter, r ui.Rect) {
		button := mediaImageToolRect(geometry.rect(r), s)
		if button.W <= 0 || button.H <= 0 {
			return
		}
		p.Fill(button, fill, min(8*s, button.W/4))
		iconSize := min(16*s, button.W/2)
		p.SVG(mediaIconSVG("expand"), ui.Rect{X: button.X + (button.W-iconSize)/2, Y: button.Y + (button.H-iconSize)/2, W: iconSize, H: iconSize}, 0, c.Theme().Text)
	})
	return designFeedback(c, picture)
}
func mediaImage(c *ui.Context, node Node, opts Options) ui.Element {
	root := ui.Column(c).FillWidth().Gap(6)
	open := ui.Local(root, "lightbox", func() bool { return false })
	name := node.String("alt")
	if node.Any("alt") == nil {
		name = "图片"
	}
	_, viewportHeight := c.Size()
	// The official media image has a 16:9 frame, contained source pixels,
	// and a cap of min(70vh, 720px), rather than a fixed preview height.
	height := min(mediaContainerWidth(c, root)*9/16, viewportHeight*.7, 720*opts.scale())
	root.Children(func() {
		mediaTitle(c, name, opts)
		picture, geometry, err := mediaPictureSource(c, node.String("src"), node.String("alt"), height, ui.Contain, opts)
		if mediaImageAffordance(c, picture, geometry, opts).Focusable().Disabled(err != nil).Label("查看图片 " + name).Clicked() {
			*open = true
		}
		if text := node.String("caption"); text != "" {
			ui.Text(c, text).FontSize(12 * opts.scale()).TextColor(c.Theme().TextMuted)
		}
		mediaLightbox(c, open, []Node{node}, nil, name, opts)
	})
	return root
}
func mediaLightbox(c *ui.Context, open *bool, images []Node, index *int, title string, opts Options) {
	if len(images) == 0 {
		*open = false
		return
	}
	i := 0
	if index != nil {
		i = max(0, min(*index, len(images)-1))
	}
	ui.Modal(c, open, func() {
		_, viewportHeight := c.Size()
		pane := ui.Column(c).Width(720 * opts.scale()).MaxWidth(mediaViewportWidth(c)).Gap(10).Label(title)
		pane.Children(func() {
			if title != "" {
				mediaTitle(c, title, opts)
			}
			ui.Row(c).FillWidth().Gap(8 * opts.scale()).AlignItems(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprintf("%d / %d", i+1, len(images))).FontSize(12 * opts.scale()).TextColor(c.Theme().TextMuted).Shrink(0)
				ui.Box(c).Grow(1)
				if index != nil && mediaButton(c, "left", "", "上一张", "ghost", opts).Disabled(i == 0).Clicked() {
					*index = i - 1
					c.Invalidate()
				}
				if index != nil && mediaButton(c, "right", "", "下一张", "ghost", opts).Disabled(i == len(images)-1).Clicked() {
					*index = i + 1
					c.Invalidate()
				}
				if mediaButton(c, "close", "", "关闭", "ghost", opts).Clicked() {
					*open = false
					c.Invalidate()
				}
			})
			ui.Scroll(c).FillWidth().MaxHeight(max(80, viewportHeight-200*opts.scale())).Children(func() {
				alt := images[i].String("alt")
				if images[i].Any("alt") == nil {
					alt = title
				}
				mediaPicture(c, images[i].String("src"), alt, min(460*opts.scale(), max(80, viewportHeight-240*opts.scale())), ui.Contain, opts)
				if text := images[i].String("caption"); text != "" {
					ui.Text(c, text).FontSize(12).FillWidth()
				}
			})
		})
		if index != nil {
			switch {
			case pane.Shortcut(0, ui.KeyLeft):
				*index = max(0, i-1)
			case pane.Shortcut(0, ui.KeyRight):
				*index = min(len(images)-1, i+1)
			case pane.Shortcut(0, ui.KeyHome):
				*index = 0
			case pane.Shortcut(0, ui.KeyEnd):
				*index = len(images) - 1
			}
		}
	})
}
func mediaViewportWidth(c *ui.Context) float32 { w, _ := c.Size(); return max(120, w-88) }

type mediaGalleryState struct {
	Open       bool
	Index      int
	Source     string
	Occurrence int
}

func (s *mediaGalleryState) selectImage(images []Node, index int) {
	s.Index = index
	s.Source = images[index].String("src")
	s.Occurrence = 0
	for _, image := range images[:index] {
		if image.String("src") == s.Source {
			s.Occurrence++
		}
	}
}
func (s *mediaGalleryState) reconcile(images []Node) {
	if !s.Open {
		return
	}
	occurrence := 0
	for i, image := range images {
		if image.String("src") == s.Source {
			if occurrence == s.Occurrence {
				s.Index = i
				return
			}
			occurrence++
		}
	}
	s.Open = false
}
func mediaImageGroup(c *ui.Context, node Node, opts Options) ui.Element {
	root := ui.Column(c).FillWidth().Gap(12)
	state := ui.Local(root, "gallery", func() mediaGalleryState { return mediaGalleryState{} })
	images := node.Objects("items")
	state.reconcile(images)
	root.Children(func() {
		title := node.String("title")
		if title == "" {
			title = "图片集"
		}
		mediaTitle(c, title, opts)
		if len(images) == 0 {
			ui.Text(c, "暂无图片").TextColor(c.Theme().TextMuted)
			return
		}
		width := mediaContainerWidth(c, root)
		_, viewportHeight := c.Size()
		ratios := make([]float32, len(images))
		for i, image := range images {
			bitmap, _ := mediaLoadImage(c, root, opts.mediaURL(image.String("src")))
			w, h := ui.ImageSize(bitmap)
			ratios[i] = 4.0 / 3
			if w > 0 && h > 0 {
				ratios[i] = max(.1, min(10, w/h))
			}
		}
		for start := 0; start < len(images); {
			end, sum := start, float32(0)
			for end < len(images) {
				basis := (sum+ratios[end])*160*opts.scale() + float32(end-start)*12
				if end > start && basis > width {
					break
				}
				sum += ratios[end]
				end++
			}
			height := min(360*opts.scale(), viewportHeight*.5, max(100*opts.scale(), (width-float32(end-start-1)*12)/sum))
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Start).Children(func() {
				for i := start; i < end; i++ {
					image := images[i]
					c.Key(fmt.Sprintf("%d:%s", i, image.String("src")))
					ui.Column(c).Width(0).Grow(ratios[i]).MinWidth(0).Gap(4).Children(func() {
						picture, geometry, err := mediaPictureSource(c, image.String("src"), image.String("alt"), height, ui.Contain, opts)
						if mediaImageAffordance(c, picture, geometry, opts).Focusable().Disabled(err != nil).Clicked() {
							state.selectImage(images, i)
							state.Open = true
						}
						if caption := image.String("caption"); caption != "" {
							ui.Text(c, caption).FontSize(12 * opts.scale()).FillWidth().TextColor(c.Theme().TextMuted).Wrap()
						}
					})
				}
			})
			start = end
		}
		oldIndex := state.Index
		mediaLightbox(c, &state.Open, images, &state.Index, title, opts)
		if oldIndex != state.Index {
			state.selectImage(images, state.Index)
		}
	})
	return root
}
func mediaCompare(c *ui.Context, node Node, opts Options) ui.Element {
	root := ui.Column(c).FillWidth().Gap(8)
	ratio := ui.Local(root, "compare-position", func() float64 { return 50 })
	before := mediaObject(node.Any("before"))
	after := mediaObject(node.Any("after"))
	labels := []string{strings.TrimSpace(before.String("label")), strings.TrimSpace(after.String("label"))}
	if labels[0] == "" {
		labels[0] = "改动前"
	}
	if labels[1] == "" {
		labels[1] = "改动后"
	}
	alts := []string{before.String("alt"), after.String("alt")}
	if before.Any("alt") == nil {
		alts[0] = labels[0]
	}
	if after.Any("alt") == nil {
		alts[1] = labels[1]
	}
	opened := ui.Local(root, "compare-lightbox", func() struct {
		Open  bool
		Index int
	} {
		return struct {
			Open  bool
			Index int
		}{}
	})
	height := float32(min(640, max(120, int(mediaNumber(node, "height", 260)+.5)))) * opts.scale()
	panel := func(n Node, i int) {
		ui.Column(c).Grow(1).MinWidth(0).FillWidth().Gap(4).Children(func() {
			mediaTitle(c, labels[i], opts)
			picture, geometry, _ := mediaPictureSource(c, n.String("src"), alts[i], height, ui.Contain, opts)
			if mediaImageAffordance(c, picture, geometry, opts).Focusable().Label("查看对比图片 " + labels[i]).Clicked() {
				opened.Open = true
				opened.Index = i
			}
			if s := n.String("caption"); s != "" {
				ui.Text(c, s).FontSize(12).FillWidth()
			}
		})
	}
	root.Children(func() {
		mediaTitle(c, node.String("title"), opts)
		switch node.String("mode") {
		case "slider":
			s := opts.scale()
			// Keep the entire frame focusable, including any letterbox. The
			// slider maps values to its padded content box (the visible images).
			legend := ui.Row(c).FillWidth().Gap(12 * s)
			frame := ui.SliderBase(c, ratio, 0, 100).Step(1).FillWidth().Height(height).Radius(10 * s).
				Background(c.Theme().Background).Clip().Cursor(ui.CursorResizeEW).Label("拖动前后图片分割线")
			const hint = "方向键微调，Home / End 跳到两端"
			frame.Description(labels[0] + " / " + labels[1] + "。" + hint)
			frameWidth := mediaContainerWidth(c, frame)
			frameRect := ui.Rect{W: frameWidth, H: height}
			var content [2]ui.Rect
			var external bool
			frame.Children(func() {
				afterPicture, afterGeometry, _ := mediaPictureSource(c, after.String("src"), alts[1], height, ui.Contain, opts)
				afterPicture.Absolute().Left(0).Top(0).Fill().IgnoreInput(true)
				beforePicture, beforeGeometry, _ := mediaPictureSource(c, before.String("src"), alts[0], height, ui.Contain, opts)
				beforePicture.Absolute().Left(0).Top(0).Fill().IgnoreInput(true)
				content = [2]ui.Rect{beforeGeometry.rect(frameRect), afterGeometry.rect(frameRect)}
				// Contain centers both sources. Include the wider one's outer
				// pixels so mixed aspects also reveal the whole image at each end.
				inset := min(content[0].X, content[1].X)
				frame.PaddingX(inset)
				designSliderTrackInput(c, frame, ratio, 0, 100, 1, inset, nil)
				fraction := float32(*ratio) / 100
				if c.Direction() == ui.RightToLeft {
					fraction = 1 - fraction
				}
				x := inset + (frameWidth-2*inset)*fraction
				beforePicture.ClipInset(0, frameWidth-x, 0, 0, 0)
				if *ratio <= 0 {
					beforePicture.ClipInset(0, frameWidth, 0, 0, 0)
				} else if *ratio >= 100 {
					beforePicture.ClipInset(0, inset, 0, 0, 0)
					afterPicture.ClipInset(0, 0, 0, frameWidth, 0)
				}
				mediaCompareDivider(c, frame, content, x, frameWidth, height, s)
				external = !mediaCompareBadges(c, content, labels, frameWidth, s)
			})
			// A very narrow portrait still needs room for a pair of short
			// captions. Keep ordinary labels and captions on their source edges.
			maxInset := max(0, (frameWidth-120*s)/2)
			left, right := min(maxInset, content[0].X), min(maxInset, content[1].X)
			legend.Hidden(!external)
			if external {
				legend.Padding(0, right, 0, left).Children(func() {
					ui.Text(c, labels[0]).FontSize(12 * s).FontWeight(550).Basis(0).Grow(1).MinWidth(0).Wrap()
					ui.Text(c, labels[1]).FontSize(12 * s).FontWeight(550).Basis(0).Grow(1).MinWidth(0).TextAlign(ui.End).Wrap()
				})
			}
			if before.String("caption") != "" || after.String("caption") != "" {
				ui.Row(c).FillWidth().Padding(0, right, 0, left).Gap(12 * s).Children(func() {
					ui.Text(c, before.String("caption")).FontSize(12 * s).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0).Wrap()
					ui.Text(c, after.String("caption")).FontSize(12 * s).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0).TextAlign(ui.End).Wrap()
				})
			}
		case "stack":
			ui.Column(c).FillWidth().Gap(10).Children(func() { panel(before, 0); panel(after, 1) })
		default:
			if mediaContainerWidth(c, root) < 560*opts.scale() {
				ui.Column(c).FillWidth().Gap(10).Children(func() { panel(before, 0); panel(after, 1) })
			} else {
				ui.Row(c).FillWidth().Gap(10).Children(func() { panel(before, 0); panel(after, 1) })
			}
		}
		if opened.Open {
			mediaLightbox(c, &opened.Open, []Node{[]Node{before, after}[opened.Index]}, nil, labels[opened.Index], opts)
		}
	})
	return root
}

// The blue core and its light edge remain distinguishable even when one
// source has exactly the accent color. The line follows the clip all the
// way to the endpoints. Only the grip moves inward to keep the arrow visible.
func mediaCompareDivider(c *ui.Context, frame ui.Element, content [2]ui.Rect, x, width, height, s float32) {
	t := c.Theme()
	top, bottom := height/2, height/2
	var inside [2]ui.Rect
	n := 0
	for _, image := range content {
		if x >= image.X && x <= image.X+image.W && image.H > 0 && n < len(inside) {
			inside[n] = image
			n++
		}
	}
	switch n {
	case 1:
		top, bottom = inside[0].Y, inside[0].Y+inside[0].H
	case 2:
		top = max(inside[0].Y, inside[1].Y)
		bottom = min(inside[0].Y+inside[0].H, inside[1].Y+inside[1].H)
	}
	line := func(w float32, color ui.Color) {
		ui.Box(c).Absolute().Left(x - w/2).Top(top).Width(w).Height(max(0, bottom-top)).Background(color).IgnoreInput(true)
	}
	line(4*s, t.AccentText)
	line(2*s, t.Accent)
	hover, press := designInteraction(c, frame)
	size := min(width, (32+4*hover-4*press)*s)
	fill := t.Accent.Mix(t.AccentPressed, press)
	grip := ui.Box(c).Absolute().Left(max(0, min(width-size, x-size/2))).Top(max(0, min(height-size, (top+bottom-size)/2))).
		Size(size, size).Radius(size/2).Background(fill).Border(2*s, t.AccentText).
		Shadow(0, 2*s, 8*s, 0, t.Text.Alpha(.26)).IgnoreInput(true).AlignItems(ui.Center).Justify(ui.Center)
	grip.Children(func() { mediaIcon(c, "split", 20*s, t.AccentText) })
}

// Keep both labels on their own source when they fit. Otherwise the caller
// lays out both names in a wrapping row outside the image, independent of
// the divider position, so moving it never shifts the control under a drag.
func mediaCompareBadges(c *ui.Context, content [2]ui.Rect, labels []string, width, s float32) bool {
	var inset [2]float32
	for i, image := range content {
		inset[i] = min(10*s, image.W/4, image.H/4)
		w, h := c.MeasureText(0, ui.Span{Text: labels[i], Size: 12 * s, Weight: 550})
		if w+20*s+inset[i] > image.W/2 || h+10*s+2*inset[i] > image.H || strings.ContainsAny(labels[i], "\r\n") {
			return false
		}
	}
	t := c.Theme()
	glass := !c.Preferences().HighContrast && !c.Preferences().ReduceTransparency
	for i, image := range content {
		badge := ui.Box(c).Absolute().Top(image.Y+inset[i]).Padding(5*s, 8*s).Radius(8*s).
			Background(t.Surface.Over(t.Background)).Border(s, t.Border).Shadow(0, s, 4*s, 0, t.Text.Alpha(.18)).IgnoreInput(true)
		if glass {
			badge.Background(t.Surface).BackdropBlur(10 * s)
		}
		if i == 0 {
			badge.Left(image.X + inset[i])
		} else {
			badge.Right(width - image.X - image.W + inset[i])
		}
		badge.Children(func() {
			ui.Text(c, labels[i]).FontSize(12 * s).FontWeight(550).TextColor(t.Text).SingleLine().IgnoreInput(true)
		})
	}
	return true
}

func mediaObject(value any) Node { fields, _ := value.(map[string]any); return Node{Fields: fields} }
