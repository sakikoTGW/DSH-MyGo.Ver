package app

import (
	"time"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

type pocketOrder uint8

const (
	pocketSequence pocketOrder = iota
	pocketLoop
	pocketRepeatOne
	pocketShuffle
)

func (s *shelfController) pocketDeck(c *ui.Context) {
	p := &s.pocket
	tint := p.album.tint
	if tint.A == 0 {
		tint = ui.Hex("#849aaf")
	}
	main := ui.Column(c).Fill().ZIndex(2).Padding(5, 18, 13, 18)
	main.Children(func() {
		if p.lyricEditor != pocketLyricsOff {
			s.lyricControls(c)
			return
		}
		bar := ui.Row(c).Height(34).FillWidth().AlignItems(ui.Center).DragWindow()
		bar.Children(func() {
			if shelfIcon(c, "chevron-down-outline-regular", s.tr("收起随身听", "Minimize player"), false).Clicked() {
				s.changePocketFace(facePlayer)
			}
			s.playlistsButton(c)

			ui.Box(c).Grow(1)
			s.pocketLyricsButton(c)
			s.pocketMixEntry(c)
			if p.artOpen {
				s.deckFavorite(c)
			}
		})

		body := ui.Column(c).FillWidth().Grow(1).MinHeight(0)
		body.ContextMenu(s.pocketMenu)
		body.Children(func() {
			if p.artOpen && p.album.cover != nil {
				ui.Row(c).FillWidth().Grow(1).Center().Children(func() { s.pocketCover(c, 264) })
			} else {
				lyrics := len(p.album.lines) > 0 && !p.editMix
				edge := float32(158)
				if !lyrics && !p.editMix {
					edge = 198
				}
				ui.Box(c).Height(edge + 14).FillWidth().Shrink(0).Children(func() {
					left := (pocketMiniWidth - 36 - edge) / 2
					gap := float32(0)
					if p.album.cover != nil {
						gap = 92
					}
					if !p.motion.opensJacket() || p.album.cover == nil {
						ui.Box(c).Absolute().Left(left+gap*.5).Top(7).Size(edge, edge).Children(func() {
							s.pocketVinyl(c, edge, tint)
						})
						if p.album.cover != nil {
							ui.Box(c).Absolute().Left(left-gap*.5).Top(7).Size(edge, edge).ZIndex(1).Children(func() { s.pocketCover(c, edge) })
						}
					}
				})
				ui.Row(c).FillWidth().Grow(1).MinHeight(0).AlignItems(ui.Center).Padding(0, 4).Gap(8).DragWindow().Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, p.current.Title).FillWidth().SingleLine().FontSize(20).FontWeight(600).Tooltip(p.current.Title)
						artist := p.current.Artist
						media := p.recording()
						if artist == "" {
							artist = media.Artist
							if artist == "" {
								artist = media.Source
							}
						}
						ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
							if media.Source == pocketNetease || media.Source == pocketQQ {
								pocketSourceMark(c, media.Source, 14)
							}
							ui.Text(c, artist).FontSize(13).Grow(1).MinWidth(0).SingleLine().TextColor(c.Theme().Text.Alpha(.75))
						})
					})
					s.deckFavorite(c)
				})
				if p.editMix {
					ui.Row(c).FillWidth().Height(58).Gap(4).AlignItems(ui.Center).Children(func() { s.pocketMixPrompt(c) })
				} else if lyrics {
					s.pocketLyricLines(c)
				}
			}
			if p.notice != "" && p.failedID == "" {
				ui.Text(c, p.notice).SingleLine().FillWidth().TextColor(c.Theme().TextMuted).FontSize(11).Tooltip(p.notice)
			}
			ui.Row(c).Height(30).FillWidth().AlignItems(ui.Center).Gap(7).Children(func() {
				ui.Text(c, pocketTime(p.displayPosition())).FontSize(11).TextColor(c.Theme().TextMuted)
				s.pocketWaveform(c)
				ui.Text(c, pocketTime(p.duration)).FontSize(11).TextColor(c.Theme().TextMuted)
			})
			ui.Row(c).FillWidth().Height(66).Padding(0, 8).AlignItems(ui.Center).Children(func() {
				s.pocketPlayOrder(c)
				ui.Box(c).Grow(1)
				s.pocketTransport(c, faceDeck)
				ui.Box(c).Grow(1)
				if shelfIcon(c, "flat-list-outline-regular", s.tr("打开播放队列", "Open queue"), false).Clicked() {
					s.changePocketFace(faceQueue)
				}
			})
		})
	})
}

func (s *shelfController) deckFavorite(c *ui.Context) {
	p := &s.pocket
	fav := p.library.Favorites[p.current.ID]
	icon, label := "like-outline-regular", s.tr("收藏歌曲", "Favorite song")
	if fav {
		icon, label = "like-fill-regular", s.tr("取消收藏歌曲", "Unfavorite song")
	}
	if shelfIcon(c, icon, label, fav).Disabled(!validPocketTrack(p.current)).Clicked() {
		s.toggleMusicFavorite(p.current)
	}
}

func (s *shelfController) pocketCover(c *ui.Context, edge float32) {
	p := &s.pocket
	label := s.tr("放大封面", "Enlarge cover")
	if p.artOpen {
		label = s.tr("返回歌词", "Back to lyrics")
	}
	btn := ui.ButtonBase(c).Size(edge, edge).Shrink(0).Radius(15).Center().Label(label).Tooltip(label).Cursor(ui.CursorPointer)
	x, y, over := btn.PointerPosition()
	angle := float32(135)
	if over && !c.Preferences().ReduceMotion {
		angle += 36 * (x - y) / edge
	}
	btn.Shadow(2, 7, 15, 0, ui.Hex("#0d0b11").Alpha(.38))
	btn.Children(func() {
		ui.Image(c, p.album.cover).Size(edge, edge).Radius(15).Fit(ui.Cover).Border(1, ui.Hex("#ffffff").Alpha(.24))
		ui.Box(c).Absolute().Fill().Radius(15).PassThrough().LinearGradient(ui.LinearGradient{Angle: angle, Stops: []ui.GradientStop{{At: 0, Color: ui.Hex("#ffffff").Alpha(.17)}, {At: .47, Color: ui.Transparent}, {At: .48, Color: ui.Hex("#ffffff").Alpha(.045)}, {At: .8, Color: ui.Transparent}}})
	})
	if btn.Clicked() {
		p.artOpen = !p.artOpen
		s.refresh()
	}
}

func (s *shelfController) pocketLyricLines(c *ui.Context) {
	p := &s.pocket
	active := p.album.currentLine(p.displayPosition())
	start := max(0, min(active-1, len(p.album.lines)-3))
	ui.Box(c).FillWidth().Height(65).Clip().Children(func() {
		for j, line := range p.album.lines[start:min(start+3, len(p.album.lines))] {
			if line.text == "" {
				continue
			}
			focus := start+j == active
			b := ui.ButtonBase(c).Key(line.ms).Absolute().Left(4).Right(4).Top(0).Height(21).Justify(ui.Start).AlignItems(ui.Center).Cursor(ui.CursorPointer).Label(pocketTime(line.ms) + " " + line.text)
			pose := ui.Pose{Y: float32(j * 22)}
			if c.Preferences().ReduceMotion || p.scrub.active {
				b.Translate(0, pose.Y)
			} else {
				b.AnimatePose(pose, ui.Animation{Duration: 250 * time.Millisecond, Ease: ui.EaseOut})
			}
			b.Tooltip(s.tr("点击跳转 · 拖到草稿或暂存板", "Click to seek · Drag to draft or shelf"))
			s.lyricSource(b, line.text)
			b.Children(func() {
				label := ui.Text(c, line.text).FillWidth().SingleLine().FontSize(12).TextColor(c.Theme().Text)
				if focus {
					label.Font("Georgia, SimSun").FontWeight(600).FontSize(17).LetterSpacing(.45).TextColor(p.album.ink(c))
				} else if !c.Preferences().HighContrast {
					label.TextColor(c.Theme().Text.Alpha(.52))
				}
				if b.Hovered() {
					label.TextColor(c.Theme().Accent)
				}
			})
			if b.Clicked() {
				s.seekPocketMusic(line.ms)
			}
		}
	})
}

// Only reclassify a lyric for drag and drop when the visible line changes.
func (s *shelfController) lyricSource(b ui.Element, text string) {
	type verse struct {
		items shelf.Collection
		drag  any
	}
	v := ui.Local(b, "verse", func() verse { return verse{} })
	if len(v.items) == 0 || v.items[0].Text != text {
		v.items = shelf.Collection{shelf.Plain(text)}
		v.drag = shelfDrag{items: v.items}
	}
	b.Drag(v.drag)
	s.app.shelfNativeDrag(b, v.items)
}

func (s *shelfController) pocketPlayOrder(c *ui.Context) {
	p := &s.pocket
	title := [...]string{s.tr("顺序播放", "In order"), s.tr("列表循环", "Repeat queue"), s.tr("单曲循环", "Repeat track"), s.tr("随机播放", "Shuffle")}[p.mode]
	b := ui.ButtonBase(c).Size(28, 28).Radius(8).Center().Label(title).Tooltip(title).Cursor(ui.CursorPointer)
	if b.Hovered() {
		b.Background(c.Theme().SurfaceHover)
	}
	ink := c.Theme().TextMuted
	if p.mode != pocketSequence {
		ink = c.Theme().Text
	}
	b.Children(func() {
		icon := ui.Box(c).Size(20, 20)
		arrows := ui.Local(icon, "order", func() ui.Path { return ui.Path{} })
		icon.Draw(func(g *ui.Painter, r ui.Rect) {
			x, y := r.X, r.Y
			arrows.Reset()
			if p.mode == pocketSequence {
				arrows.MoveTo(x+2, y+5).LineTo(x+14, y+5).MoveTo(x+2, y+10).LineTo(x+10, y+10).MoveTo(x+2, y+15).LineTo(x+18, y+15).MoveTo(x+15, y+12).LineTo(x+18, y+15).LineTo(x+15, y+18)
			} else if p.mode == pocketShuffle {
				for _, d := range []float32{-5, 5} {
					arrows.MoveTo(x+2, y+10-d).CubeTo(x+10, y+10-d, x+10, y+10+d, x+18, y+10+d).MoveTo(x+15, y+7+d).LineTo(x+18, y+10+d).LineTo(x+15, y+13+d)
				}
			} else {
				arrows.MoveTo(x+2, y+11).LineTo(x+2, y+8).QuadTo(x+2, y+4, x+6, y+4).LineTo(x+17, y+4).LineTo(x+14, y+1)
				arrows.MoveTo(x+18, y+9).LineTo(x+18, y+12).QuadTo(x+18, y+16, x+14, y+16).LineTo(x+3, y+16).LineTo(x+6, y+19)
				if p.mode == pocketRepeatOne {
					arrows.MoveTo(x+8, y+9).LineTo(x+10, y+7).LineTo(x+10, y+13)
				}
			}
			g.StrokePath(arrows, 1.5, ink)
		})
	})
	if b.Clicked() {
		p.discardBuffer()
		p.mode = (p.mode + 1) % 4
		s.prepareNextMusic()
		s.refresh()
	}
}
