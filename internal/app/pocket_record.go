package app

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// Scrub continuously in either direction. The audio device is repositioned
// once on release, so dragging a record doesn't repeatedly restart WinMM.
type pocketScrub struct {
	active        bool
	last, preview float64
}

func (p *pocketPlayerState) displayPosition() int {
	if p.scrub.active {
		return int(p.scrub.preview)
	}
	return p.position
}

func (d *pocketScrub) turn(angle float64, position, duration int) {
	if !d.active {
		d.active, d.last, d.preview = true, angle, float64(position)
		return
	}
	delta := math.Remainder(angle-d.last, 2*math.Pi)
	d.last = angle
	d.preview = max(0, min(float64(max(0, duration-1)), d.preview+delta*30000/(2*math.Pi)))
}

func (s *shelfController) finishPocketScrub(commit bool) {
	p := &s.pocket
	if !p.scrub.active {
		return
	}
	ms := p.displayPosition()
	p.scrub = pocketScrub{}
	if commit && p.audio != nil && !p.loading && p.duration > 0 {
		s.seekPocketMusic(ms)
		return
	}
	s.refresh()
}

func (s *shelfController) pocketVinyl(c *ui.Context, edge float32, tint ui.Color) {
	p := &s.pocket
	label := s.tr("转动唱片调节进度", "Turn the record to seek")
	disc := ui.ButtonBase(c).Size(edge, edge).Radius(edge / 2).Cursor(ui.CursorGrab).Label(label).Tooltip(label).Disabled(p.loading || p.duration <= 0)
	x, y, _ := disc.PointerPosition()
	if disc.PressCanceled() || p.loading || p.motion.kind == "hide" || p.motion.kind == "close" {
		s.finishPocketScrub(false)
	} else if disc.Pressed() {
		dx, dy := x-edge/2, y-edge/2
		if dx*dx+dy*dy > 64 {
			wasDragging := p.scrub.active
			p.scrub.turn(math.Atan2(float64(dy), float64(dx)), p.position, p.duration)
			if !wasDragging {
				s.refresh()
			}
		}
	} else {
		s.finishPocketScrub(true)
	}
	if p.scrub.active {
		disc.Tooltip(pocketTime(p.displayPosition()))
	}
	// Interpolate the hardware clock in the record's paint pass. A slow
	// turn should never rebuild the lyrics, controls or the rest of Pocket.
	still := c.Preferences().ReduceMotion || c.Preferences().HighContrast
	disc.Draw(func(g *ui.Painter, r ui.Rect) {
		ms := p.displayPosition()
		if still {
			ms = 0
		} else if p.playing && !p.scrub.active && !p.sampledAt.IsZero() {
			ms += max(0, min(300, int(g.Now().Sub(p.sampledAt)/time.Millisecond)))
			if g.Accelerated() {
				g.AnimationFrameRate(24)
			}
		}
		pocketRecord(g, r, tint, float32(ms%30000)*.012)
		if !still {
			if pulse := p.liveBeat(g.Now()); pulse.attack > 0 {
				g.Stroke(r, ui.Hex("#fff1c2").Mix(tint, .32).Alpha(.75*pulse.attack), edge/2, 1+1.5*pulse.attack)
				g.Fill(r, ui.Hex("#ffefc3").Alpha(.12*pulse.attack), edge/2)
			}
		}
	})
}

func pocketRecord(g *ui.Painter, r ui.Rect, tint ui.Color, angle float32) {
	size := r.W
	circle := func(d float32) ui.Rect { return ui.Rect{X: r.X + (size-d)*.5, Y: r.Y + (size-d)*.5, W: d, H: d} }
	black, white := ui.Hex("#08090c"), ui.Hex("#ffffff")
	if tint.A == 0 {
		tint = ui.Hex("#a8bdc9")
	}
	glint := white.Mix(tint, .58)
	g.Fill(r, black, size/2)
	g.Stroke(r, white.Alpha(.4), size/2, 1)
	// The broad reflection belongs to the light source. Only the fine
	// diffraction and the index on the paper label follow the spindle.
	spin := float64(angle) * math.Pi / 180
	g.FillConicGradient(circle(size-5), ui.ConicGradient{Angle: -4 + float32(4*math.Sin(spin)), Stops: []ui.GradientStop{
		{At: 0, Color: black}, {At: .064, Color: ui.Hex("#262331")}, {At: .114, Color: glint.Mix(black, .41)},
		{At: .136, Color: ui.Hex("#584653")}, {At: .17, Color: black}, {At: .26, Color: ui.Hex("#191a21")},
		{At: .32, Color: black}, {At: .43, Color: ui.Hex("#43475b")}, {At: .47, Color: glint.Mix(black, .48)},
		{At: .53, Color: black}, {At: .65, Color: ui.Hex("#454452")}, {At: .8, Color: black}, {At: .91, Color: ui.Hex("#30303b")}, {At: 1, Color: black},
	}}, size/2)
	for d := size - 9; d > size*.44; d -= 3 {
		g.Stroke(circle(d), white.Alpha(.14), d/2, .65)
	}
	g.Stroke(circle(size*.69), black.Alpha(.7), size/2, 1.4)
	g.Stroke(circle(size*.88), black.Alpha(.6), size/2, 1.3)
	label := size * .414
	g.FillGradient(circle(label), ui.LinearGradient{Angle: 145, From: ui.Hex("#ffedca"), To: tint}, label/2)
	g.Stroke(circle(label*.84), black.Alpha(.27), label, .8)
	g.Fill(circle(size*.058), black, 6)
	x, y := r.X+size/2, r.Y+size/2
	g.Fill(ui.Rect{X: x + size*.135*float32(math.Cos(spin)) - 2, Y: y + size*.135*float32(math.Sin(spin)) - 2, W: 4, H: 4}, black.Alpha(.75), 2)
	// A pair of fine index marks rotates with the pressing.
	for _, a := range []float64{spin - .93, spin + 2.21} {
		for i := range 12 {
			sin, cos := math.Sincos(a + .034*float64(i))
			u, v := float32(cos), float32(sin)
			from, to := size*.5-5, size*.5-3.5
			if i == 0 {
				from -= 2
			}
			g.Line(x+u*from, y+v*from, x+u*to, y+v*to, .85, glint.Alpha(.82-.059*float32(i)))
		}
	}
}

func (m *pocketMotion) opensJacket() bool {
	a, b := m.shape.before.face, m.shape.after.face
	return m.kind == "morph" && (a == facePlayer && b == faceDeck || a == faceDeck && b == facePlayer)
}

// One cover traverses the full distance between the compact thumbnail and
// the jacket. The record slides out only once there is space beside it.
func (s *shelfController) pocketMovingJacket(c *ui.Context, width, height, t float32) {
	p := &s.pocket
	k := (height - pocketMiniHeight) / (pocketDeckHeight - pocketMiniHeight)
	edge := float32(158)
	if len(p.album.lines) == 0 {
		edge = 198
	}
	size := 38 + (edge-38)*k
	left := 8 + ((width-edge-92)/2-8)*k
	top := 15 + 31*k
	radius := 10 + 5*k
	reveal := unitPocket((t - .28) / .63)
	if p.motion.shape.after.face == facePlayer {
		reveal = 1 - unitPocket(t/.36)
	}
	ui.Box(c).Absolute().Top(top).Left(left+92*reveal).Size(size, size).Opacity(reveal).PassThrough().Draw(func(g *ui.Painter, r ui.Rect) {
		pocketRecord(g, r, p.album.tint, 360*float32(p.position%30000)/30000)
	})
	ui.Image(c, p.album.cover).Absolute().Top(top).Left(left).Size(size, size).Radius(radius).Fit(ui.Cover).Border(1, ui.Hex("#ffffff").Alpha(.25)).PassThrough()
}
