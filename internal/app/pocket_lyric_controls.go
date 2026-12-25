package app

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
)

// Zero is the factory value for each setting. All positions are relative
// to the current work area, so a saved style also works on another display.
type pocketLyricStyle struct {
	Size, X, Y, Opacity, Offset, Range, Speed int
}

func (z pocketLyricStyle) values(mode pocketLyricMode) pocketLyricStyle {
	norm := func(v, lo, hi, d int) int {
		if v == 0 {
			return d
		}
		return max(lo, min(v, hi))
	}
	z.Size = norm(z.Size, 65, 145, 100)
	z.X = norm(z.X, 1, 99, 50)
	bottom := 50
	if mode != pocketLyricsStage {
		bottom = 93
	}
	z.Y = norm(z.Y, 1, 99, bottom)
	z.Offset = max(-5000, min(5000, z.Offset))
	z.Speed = norm(z.Speed, 50, 200, 100)
	z.Opacity = norm(z.Opacity, 20, 100, 100)
	z.Range = norm(z.Range, 0, 100, 100)
	return z
}

func (p *pocketPlayerState) lyricStyle() pocketLyricStyle {
	if p.desktopLyrics == pocketLyricsOff {
		return pocketLyricStyle{}.values(pocketLyricsScroll)
	}
	return p.lyricStyles[p.desktopLyrics-1].values(p.desktopLyrics)
}

func (s *shelfController) openLyricControls() {
	p := &s.pocket
	p.lyricEditor = max(p.desktopLyrics, pocketLyricsScroll)
	s.refresh()
}

func (s *shelfController) lyricControls(c *ui.Context) {
	p := &s.pocket
	editor := p.lyricEditor
	raw := &p.lyricStyles[editor-1]
	before := *raw
	v := raw.values(editor)
	ui.Row(c).Height(36).FillWidth().AlignItems(ui.Center).Gap(5).Children(func() {
		if shelfIcon(c, "chevron-left-outline-regular", s.tr("返回随身听", "Back to player"), false).Clicked() {
			p.lyricEditor = pocketLyricsOff
		}
		ui.Text(c, s.tr("桌面歌词", "Desktop lyrics")).FontSize(17).FontWeight(600).Grow(1)
		if pocketButton(c, s.tr("还原", "Reset"), false).Clicked() {
			*raw = pocketLyricStyle{}
		}
	})
	ui.Row(c).Height(37).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
		for _, m := range []pocketLyricMode{pocketLyricsScroll, pocketLyricsStage} {
			name := s.lyricModeName(m)
			btn := ui.ButtonBase(c).Height(30).Grow(1).Radius(10).Label(name).Center().Cursor(ui.CursorPointer)
			if editor == m {
				btn.Background(c.Theme().Text.Alpha(.13))
			} else if btn.Hovered() {
				btn.Background(c.Theme().SurfaceHover)
			}
			btn.Children(func() { ui.Text(c, name).FontSize(13).FontWeight(500) })
			if btn.Clicked() {
				p.lyricEditor = m
			}
		}
	})
	ui.Column(c).Grow(1).FillWidth().Justify(ui.Center).Children(func() {
		row := func(title string, value *int, shown int, lo, hi, step int, unit string) {
			ui.Row(c).FillWidth().Height(36).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).Width(71).FontSize(13).SingleLine()
				n := float64(shown)
				if ui.Slider(c.Key(title), &n, float64(lo), float64(hi)).Step(float64(step)).Label(title).Grow(1).MinWidth(0).Height(30).Changed() {
					*value = int(math.Round(n))
					if value == &raw.Range && *value == 0 {
						*value = -1
					}
				}
				caption := fmt.Sprint(int(n)) + unit
				if unit == "s" {
					caption = fmt.Sprintf("%+.2fs", n/1000)
				}
				ui.Text(c, caption).Width(58).TextAlign(ui.End).FontSize(12).SingleLine().TextColor(c.Theme().TextMuted)
			})
		}
		row(s.tr("字号", "Size"), &raw.Size, v.Size, 65, 145, 5, "%")
		row(s.tr("不透明度", "Opacity"), &raw.Opacity, v.Opacity, 20, 100, 5, "%")
		row(s.tr("水平位置", "Left"), &raw.X, v.X, 1, 99, 1, "%")
		row(s.tr("垂直位置", "Top"), &raw.Y, v.Y, 1, 99, 1, "%")
		row(s.tr("时间偏移", "Timing"), &raw.Offset, v.Offset, -5000, 5000, 50, "s")
		if editor == pocketLyricsStage {
			row(s.tr("移动范围", "Travel"), &raw.Range, v.Range, 0, 100, 5, "%")
		}
		row(s.tr("动画速度", "Speed"), &raw.Speed, v.Speed, 50, 200, 5, "%")
	})
	ui.Row(c).Height(54).FillWidth().AlignItems(ui.Center).Gap(5).Children(func() {
		ui.Text(c, s.tr("正值提前，负值延后", "Positive shifts earlier")).Grow(1).MinWidth(0).SingleLine().FontSize(12).TextColor(c.Theme().TextMuted)
		on := editor == p.desktopLyrics
		label := s.tr("在桌面显示", "Show lyrics")
		if on {
			label = s.tr("关闭显示", "Hide lyrics")
		}
		if pocketButton(c, label, !on).Clicked() {
			p.desktopLyrics = editor
			if on {
				p.desktopLyrics = pocketLyricsOff
			} else {
				s.loadPocketAlbum()
			}
			s.refreshDesktopLyrics()
			s.refresh()
		}
	})
	if *raw != before {
		p.rememberMusic()
		if p.desktopLyrics == editor {
			s.refreshDesktopLyrics()
		}
	}
}
