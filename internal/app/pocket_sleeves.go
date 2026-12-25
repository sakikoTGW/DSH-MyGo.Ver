package app

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"math"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
)

// The index is shared by subpages only while the library is open. Decode
// a single visible thumbnail at a time and never write account pictures.
type pocketSleeves struct {
	fetch  func(context.Context, string) []byte
	images map[string]*ui.Bitmap
	order  []string
	cancel context.CancelFunc
}

func (g *pocketSleeves) stop() {
	if g != nil && g.cancel != nil {
		g.cancel()
		g.cancel = nil
	}
}

func (g *pocketSleeves) remember(key string, pic *ui.Bitmap) {
	if _, ok := g.images[key]; ok {
		g.images[key] = pic
		return
	}
	if g.images == nil {
		g.images = make(map[string]*ui.Bitmap)
	}
	if len(g.order) >= 20 {
		delete(g.images, g.order[0])
		g.order = g.order[1:]
	}
	g.order = append(g.order, key)
	g.images[key] = pic
}

func (s *shelfController) sleeveImage(b *pocketMusicBrowser, url string, t pocketTrack) *ui.Bitmap {
	p, w := &s.pocket, s.window
	g := b.art
	if url == "" && t.ID == p.album.id && p.album.cover != nil {
		return p.album.cover
	}
	key := url
	if key == "" {
		key = t.ID
	}
	if key == "" || g == nil {
		return nil
	}
	if pic, ok := g.images[key]; ok {
		return pic
	}
	if g.cancel != nil || b != p.browser || b.cancel != nil || p.motion.kind != "" {
		return nil
	}
	if url == "" && t.Path == "" && t.URL == "" {
		return nil
	}
	fetch := g.fetch
	if w == nil {
		if fetch == nil || url == "" {
			return nil
		}
		a := pocketAlbum{thumb: true}
		a.decodeCover(bytes.NewReader(fetch(s.ctx, url)))
		g.remember(key, a.cover)
		return a.cover
	}
	if fetch == nil {
		fetch = pocketCloudImage
	}
	ctx, cancel := context.WithTimeout(s.ctx, 6*time.Second)
	g.cancel = cancel
	go func() {
		var a pocketAlbum
		a.thumb = true
		switch {
		case url != "":
			if data := fetch(ctx, url); len(data) > 0 {
				a.decodeCover(bytes.NewReader(data))
			}
		case t.Path != "":
			a.local(t.Path)
		default:
			source, id, _ := strings.Cut(t.ID, ":")
			a.onlineCover(ctx, pocketProviderClient(), source, id)
		}
		if ctx.Err() == context.Canceled {
			cancel()
			return
		}
		w.Update(func() {
			defer cancel()
			if s.closed || s.window != w || p.browser != b || ctx.Err() == context.Canceled {
				return
			}
			g.cancel = nil
			g.remember(key, a.cover)
			w.Invalidate()
		})
	}()
	return nil
}

// Paper sleeves for music with no artwork. An etched wave and a cropped
// circle vary with the title, so adjacent records remain distinguishable.
// These are separate from the playback artwork and never enter the catalog.
var pocketPaper [8]struct {
	once  sync.Once
	image *ui.Bitmap
}

func paperIndex(title string) int {
	var n uint32
	for _, r := range title {
		n = n*31 + uint32(r)
	}
	return int((n ^ (n >> 9)) % uint32(len(pocketPaper)))
}

func pocketPaperSleeve(title string) *ui.Bitmap {
	index := paperIndex(title)
	p := &pocketPaper[index]
	p.once.Do(func() {
		palette := [...][3]string{
			{"#102542", "#60afba", "#ebf9d8"}, {"#2f223c", "#bc687b", "#ffd193"},
			{"#19213d", "#837de2", "#f7c7eb"}, {"#183231", "#59977b", "#ffdfaa"},
			{"#2f2431", "#ec785b", "#fff0b0"}, {"#121e33", "#3d79ca", "#e3f1ff"},
			{"#301f43", "#a74a94", "#f9b691"}, {"#1c2430", "#708596", "#edeae4"},
		}[index]
		ink, mid, light := ui.Hex(palette[0]), ui.Hex(palette[1]), ui.Hex(palette[2])
		const size = 92
		dst := image.NewRGBA(image.Rect(0, 0, size, size))
		seed := uint32(index + 1)
		phase := float64(index) * .81
		cx, cy := .49+.21*math.Cos(phase), .36+.12*math.Sin(phase)
		for x := range size {
			u := float64(x) / size
			crest := .55 + .13*math.Sin(phase+u*4.2) + .04*math.Sin(3*phase+u*9)
			for y := range size {
				v := float64(y) / size
				tone := mid.Mix(light, float32(.16+.67*v))
				if (u-cx)*(u-cx)+(v-cy)*(v-cy) < .043 {
					tone = light
				}
				d := v - crest
				if d >= 0 {
					stripe := math.Pow(.5+.5*math.Cos(2*math.Pi*(d*20+4*d*d+u*d*6)), 5)
					tone = ink.Mix(mid, float32(max(.02, .76-d*1.12))).Mix(light, float32(.42*stripe))
				}
				switch index % 4 {
				case 0:
					// A stack of offset rings, each cut into the same ink.
					distance := math.Hypot(u-.15, v-.9)
					tone = ink.Mix(mid, float32(1-.55*distance))
					if distance < .3 {
						tone = light
					} else if math.Mod(distance, .065) < .018 {
						tone = tone.Mix(light, .66)
					}
				case 2:
					wave := .5 + .38*math.Sin(phase+u*3+v*4) + .12*math.Cos(8*u-6*v)
					tone = ink.Mix(mid, float32(wave)).Mix(light, float32(wave*wave*.8))
					if math.Mod((wave+u*.1)*16, 1) < .18 {
						tone = tone.Mix(light, .4)
					}
				case 3:
					radius := math.Hypot(u-.5, v-.46)
					tone = mid.Mix(ink, float32(.2+.7*v))
					if radius < .31 {
						tone = light.Mix(mid, float32(.16+.8*v))
						if v > .46 && math.Mod(v, .052) < .023 {
							tone = ink
						}
					}
					if v > .77 && math.Mod(v, .055) < .011 {
						tone = tone.Mix(light, .5)
					}
				}
				seed = seed*1664525 + 1013904223
				noise := int(seed>>28) - 8
				grain := func(a uint8) uint8 { return uint8(max(0, min(255, int(a)+noise))) }
				dst.SetRGBA(x, y, color.RGBA{grain(tone.R), grain(tone.G), grain(tone.B), 255})
			}
		}
		p.image = ui.NewBitmap(dst)
	})
	return p.image
}

func pocketJacket(c *ui.Context, pic *ui.Bitmap, name string, edge, peek float32) {
	if pic == nil {
		pic = pocketPaperSleeve(name)
	}
	ui.Box(c).Size(edge+peek, edge).Shrink(0).Children(func() {
		if peek > 0 {
			tint := c.Theme().Accent
			ui.Box(c).Absolute().Left(peek).Size(edge, edge).Draw(func(g *ui.Painter, r ui.Rect) { pocketRecord(g, r, tint, 0) })
		}
		ui.Image(c, pic).Size(edge, edge).Fit(ui.Cover).Radius(edge * .14).ZIndex(1)
	})
}

func pocketAvatar(c *ui.Context, pic *ui.Bitmap, name string, size float32) {
	ui.Box(c).Size(size, size).Shrink(0).Children(func() {
		if pic != nil {
			ui.Image(c, pic).Size(size, size).Radius(size / 2).Fit(ui.Cover)
		} else {
			tone := [...]string{"#436974", "#7c475d", "#564879", "#356a5d", "#914e3c", "#395d82", "#75465e", "#425767"}[paperIndex(name)]
			ui.Box(c).Size(size, size).Radius(size / 2).Center().Background(ui.Hex(tone)).Children(func() {
				if name == "" {
					glyph(c, "user-outline-regular", size*.48).TextColor(ui.Hex("#ffffff"))
					return
				}
				initial, _ := utf8.DecodeRuneInString(name)
				ui.Text(c, strings.ToUpper(string(initial))).FontWeight(600).FontSize(size * .44).TextColor(ui.Hex("#ffffff"))
			})
		}
		if size >= 38 {
			ui.Box(c).Absolute().Right(-1).Bottom(-1).Size(19, 19).Center().Radius(10).Background(c.Theme().Surface).Children(func() { pocketIcon(c, "netease", 16) })
		}
	})
}

func pocketSourceMark(c *ui.Context, provider string, edge float32) {
	switch provider {
	case pocketNetease:
		pocketIcon(c, "netease", edge)
	case pocketQQ:
		pocketIcon(c, "qq", edge)
	default:
		pocketIcon(c, "music", edge).TextColor(c.Theme().TextMuted)
	}
}
