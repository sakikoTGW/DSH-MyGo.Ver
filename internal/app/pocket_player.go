package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type pocketPlayback struct {
	pocketAudio
	retired atomic.Bool
}

// The worker only posts a notification. A new stream may have replaced the
// failed one on the same device before the UI thread receives it.
type pocketAudioEvents struct {
	streamFailed  atomic.Bool
	onStreamError func()
}

func (e *pocketAudioEvents) signalStreamError() {
	e.streamFailed.Store(true)
	if e.onStreamError != nil {
		e.onStreamError()
	}
}

type pocketPlayerState struct {
	profiles      []pocketCloudLocalAccount
	stopDiscovery context.CancelFunc
	pocketQueue
	session                                *pocketSessionStore
	lastPlaylist                           string
	daily                                  pocketDailyState
	browser                                *pocketMusicBrowser
	scrub                                  pocketScrub
	mini, deck, editMix, focusMix, artOpen bool
	desktopLyrics                          pocketLyricMode
	lyricStyles                            [2]pocketLyricStyle
	lyricEditor                            pocketLyricMode
	inspection                             *pocketInspection
	recent                                 *pocketBufferedFile
	recentID                               string
	lyricWindow                            *mygo.Window
	lyricMS                                int
	lyricDrawnMS                           int
	lyricSampledAt                         time.Time
	lyricTimer                             *time.Timer
	lyricArea                              mygo.Rectangle
	lyricScene                             pocketLyricScene
	lyricStill                             bool
	album                                  pocketAlbum
	media                                  pocketTrack
	rhythm                                 pocketRhythm
	cancelAlbum                            context.CancelFunc
	audio                                  *pocketPlayback
	path                                   string
	sampledAt, nextSample                  time.Time
	playbackEpoch                          uint64 // Discontinuities only, never regular progress samples.
	position, duration                     int
	playing, loading, picking, adding      bool
	switching                              bool // WinMM is replacing the device's current source
	pendingID                              string
	peaks                                  [48]float32
	cancel                                 context.CancelFunc
	cleanup                                func()
	end                                    *time.Timer
}

func (p *pocketPlayerState) closeMusic() {
	p.stopInspection()
	p.finishMusicSession()
	p.closeBrowser()
	if p.stopDiscovery != nil {
		p.stopDiscovery()
	}
	if p.cancelTitles != nil {
		p.cancelTitles()
	}
	p.releasePlayback()
	*p = pocketPlayerState{playbackEpoch: p.playbackEpoch}
}

func (p *pocketPlayerState) releasePlayback() {
	p.dropRecent()
	p.lyricEditor = pocketLyricsOff
	p.discardBuffer()
	p.history = nil
	if p.session != nil && p.desktopLyrics != pocketLyricsOff {
		p.session.stoppedLyrics = p.desktopLyrics
	}
	p.desktopLyrics = pocketLyricsOff
	p.destroyLyrics()
	if p.cancelAlbum != nil {
		p.cancelAlbum()
		p.cancelAlbum = nil
	}
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	if p.end != nil {
		p.end.Stop()
		p.end = nil
	}
	if device := p.audio; device != nil {
		device.retired.Store(true)
		device.Close()
		p.audio = nil
		p.playbackEpoch++
	}
	if p.cleanup != nil {
		p.cleanup()
		p.cleanup = nil
	}
	p.current, p.path, p.album = pocketTrack{}, "", pocketAlbum{}
	p.media, p.rhythm = pocketTrack{}, pocketRhythm{}
	p.playing, p.loading, p.artOpen = false, false, false
	p.switching = false
	p.pendingID = ""
	p.sampledAt, p.nextSample = time.Time{}, time.Time{}
	p.position, p.duration, p.peaks, p.scrub = 0, 0, [48]float32{}, pocketScrub{}
	p.nextID, p.failedID, p.notice = "", "", ""
	p.rememberMusic()
}

func (s *shelfController) pickPocketMusic() {
	w := s.window
	if w == nil || s.pocket.picking || s.pocket.importing {
		return
	}
	s.pocket.picking = true
	title := s.tr("添加音乐或导入歌单", "Add music or playlists")
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: w, Multiple: true, Title: title, Filters: []mygo.FileFilter{
			{Name: "MP3 / WAV / M3U / M3U8 / CSV / JSON / TXT", Extensions: []string{"mp3", "wav", "m3u", "m3u8", "csv", "json", "txt"}},
		}})
		w.Update(func() {
			if s.closed || s.window != w {
				return
			}
			s.pocket.picking = false
			if err != nil {
				s.pocket.notice = s.tr("无法打开文件选择器", "Can't open file picker")
			} else if len(paths) > 0 {
				s.importMusic(paths, s.pocket.browser == nil && pocketAudioFile(paths[0]))
			}
		})
	}()
}

func (s *shelfController) pocketTransportIcon(c *ui.Context, size float32) {
	icon := "play-outline-regular"
	if s.pocket.playing {
		icon = "pause-outline-regular"
	}
	glyph(c, icon, size)
}

func pocketTime(ms int) string { return fmt.Sprintf("%d:%02d", ms/60000, ms/1000%60) }

func (s *shelfController) pocketPlayer(c *ui.Context) {
	s.loadMusic()
	p := &s.pocket
	zone := ui.Column(c).Grow(1).MinHeight(0).FillWidth().ZIndex(2)
	zone.ContextMenu(s.pocketMenu)
	if p.browser == nil || p.browser.page == musicPlaylists && p.browser.song.ID == "" {
		d, over, drop := shelfDirectDrop(zone, true)
		if drop {
			s.dropPocketApp("music", d)
		}
		if over {
			zone.Background(shelfTint(c))
		}
	}
	if b := p.browser; b != nil {
		zone.Children(func() {
			s.musicBrowserView(c, b)
			s.programProgress(c, b)
			if p.notice != "" {
				ui.Text(c, p.notice).FillWidth().Padding(3, 16, 8, 16).FontSize(12).MaxLines(3).Tooltip(p.notice).TextColor(c.Theme().TextMuted)
			}
		})
		return
	}
	zone.Children(func() {
		empty := len(p.tracks) == 0 && len(p.library.Tracks) == 0 && p.path == ""
		header := pocketHeaderRow(c).Height(46)
		if width, _ := c.Size(); width < 356 && !empty {
			header.Padding(0, 6).Gap(1)
		}
		header.Children(func() {
			if shelfIcon(c, "chevron-left-outline-regular", s.tr("收起音乐", "Close music"), false).Clicked() {
				s.openPocket("home")
			}
			s.playlistsButton(c)
			s.dailyPicksButton(c)
			if !empty {
				s.openCloudButton(c)
			}
			ui.Box(c).Grow(1)
			if !empty {
				s.pocketMixEntry(c)
				if shelfIcon(c, "like-outline-regular", s.tr("查看我的收藏", "Show favorites"), false).Clicked() {
					s.selectMusicFavorites()
				}
			}
			if shelfIcon(c, "link-outline-regular", s.tr("导入歌单链接", "Import playlist link"), p.adding).Clicked() {
				p.adding = !p.adding
			}
			s.musicAddButton(c)
		})
		if p.adding {
			s.musicImport(c)
		}
		if empty {
			b := ui.ButtonBase(c).Grow(1).MinHeight(0).FillWidth().Center().Cursor(ui.CursorPointer).Label(s.tr("选择或拖入音乐", "Choose or drop music"))
			b.Children(func() {
				ui.Row(c).FillWidth().Padding(0, 18).AlignItems(ui.Center).Gap(20).Children(func() {
					peek := float32(28)
					if b.Hovered() {
						peek = 34
					}
					pocketJacket(c, nil, "Pocket", 96, peek)
					ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
						ui.Text(c, s.tr("选择或拖入音乐", "Choose music")).FontSize(19).FontWeight(600).FillWidth()
						ui.Text(c, s.tr("MP3、WAV 或歌单文件", "MP3, WAV or playlists")).FontSize(12).TextColor(c.Theme().TextMuted).FillWidth()
					})
				})
			})
			if b.Clicked() {
				s.pickPocketMusic()
			}
			ui.Row(c).FillWidth().Padding(6, 16, 14, 16).Children(func() { s.cloudImportButton(c, nil) })
		} else {
			s.musicControls(c)
			s.musicList(c)
		}
		status := p.notice
		if p.importing {
			status = s.tr("正在导入歌单…", "Importing…")
		} else if p.loading && p.path == "" {
			status = s.tr("正在打开歌曲…", "Opening track…")
		}
		if status != "" {
			ui.Text(c, status).FillWidth().Padding(2, 16).FontSize(12).MaxLines(2).Tooltip(status).TextColor(labelSecondary)
		}
	})
}

func (s *shelfController) dailyPicksButton(c *ui.Context) {
	p := &s.pocket
	label := s.tr("每日推荐", "Daily picks")
	button := ui.ButtonBase(c).Height(31).Padding(0, 6).Center().Radius(8).Cursor(ui.CursorPointer).Label(label).Tooltip(label).Disabled(p.importing)
	if button.Hovered() {
		button.Background(c.Theme().SurfaceHover)
	}
	button.Children(func() { ui.Text(c, s.tr("日推", "Daily")).FontSize(15).FontWeight(600).SingleLine() })
	if button.Clicked() {
		s.openDaily(nil, p.daily.source)
	}
}

func (s *shelfController) musicAddButton(c *ui.Context) {
	if shelfIcon(c, "plus-outline-regular", s.tr("打开音频", "Open audio"), false).Tooltip(s.tr("添加本机歌曲或导出的歌单", "Add local music or an exported playlist")).Clicked() {
		s.pickPocketMusic()
	}
}

func (s *shelfController) musicImport(c *ui.Context) {
	p := &s.pocket
	ui.Row(c).FillWidth().Padding(0, 16, 8, 16).AlignItems(ui.Center).Gap(6).Children(func() {
		hint := s.tr("粘贴网易云或 QQ 音乐歌单链接", "NetEase or QQ Music playlist link")
		input := pocketInput(c, &p.source).Label(hint).Placeholder(hint).Grow(1).MinWidth(0).Height(32).FontSize(metaSize)
		submit := pocketButton(c, s.tr("导入", "Import"), false).Disabled(p.importing || strings.TrimSpace(p.source) == "")
		if (submit.Clicked() || input.Submitted()) && strings.TrimSpace(p.source) != "" {
			if !pocketShare.MatchString(p.source) {
				p.notice = errPocketSource.Error()
			} else {
				s.importMusic([]string{p.source}, false)
			}
		}
	})
}

func (s *shelfController) musicControls(c *ui.Context) {
	p := &s.pocket
	title, source := p.current.Title, p.recording().Source
	if p.current.Artist != "" {
		if source == "" {
			source = p.current.Artist
		} else {
			source = p.current.Artist + " · " + source
		}
	}
	if title == "" {
		title = s.tr("选择歌曲播放", "Choose a song")
		source = fmt.Sprintf(s.tr("共 %d 首", "%d tracks"), len(p.tracks))
	}
	ui.Column(c).FillWidth().Padding(4, 18, 4, 18).Gap(11).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
			ui.Box(c).Width(72).Height(56).Children(func() {
				var pic *ui.Bitmap
				if p.album.id == p.current.ID {
					pic = p.album.cover
				}
				pocketJacket(c, pic, title, 55, 11)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				if p.path != "" {
					expand := s.tr("展开随身听", "Expand player")
					btn := ui.ButtonBase(c).FillWidth().Label(expand).Description(title).Tooltip(title + "\n" + expand).Cursor(ui.CursorPointer)
					btn.Children(func() { ui.Text(c, title).FillWidth().FontSize(18).FontWeight(600).SingleLine() })
					if btn.Clicked() {
						s.changePocketFace(faceDeck)
					}
				} else {
					ui.Text(c, title).FillWidth().FontSize(18).FontWeight(600).SingleLine().Tooltip(title)
				}
				ui.Text(c, source).FillWidth().SingleLine().FontSize(13).TextColor(c.Theme().TextMuted).Tooltip(source)
			})
			s.pocketTransport(c, faceQueue)
		})
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, pocketTime(p.position)).FontSize(11).TextColor(c.Theme().TextMuted)
			s.pocketWaveform(c)
			ui.Text(c, pocketTime(p.duration)).FontSize(11).TextColor(c.Theme().TextMuted)
		})
	})
}

type pocketTrackDrag string

func (s *shelfController) musicList(c *ui.Context) {
	p := &s.pocket
	ui.Row(c).FillWidth().Height(36).AlignItems(ui.Center).Padding(0, 14).Gap(2).Children(func() {
		if p.editMix {
			s.pocketMixPrompt(c)
			return
		}
		title := s.tr("播放队列", "Queue")
		if p.custom {
			title = s.tr("临时歌单", "Mix")
		}
		ui.Text(c, fmt.Sprintf("%s · %d", title, len(p.tracks))).FontSize(metaSize).FontWeight(500).Grow(1).MinWidth(0).SingleLine().Margin(0, 4)
		s.inspectControl(c, nil, p.tracks)
		if p.custom {
			if shelfIcon(c, "play-outline-regular", s.tr("从头听", "Play from start"), false).Disabled(len(p.tracks) == 0).Clicked() {
				fresh := pocketQueue{tracks: p.tracks, availability: p.availability}
				if t, ok := fresh.nextSong(1, false); ok {
					s.playTrack(t)
				} else {
					p.notice = s.tr("暂无可播放的歌曲", "No playable songs")
				}
			}
			if shelfIcon(c, "refresh-outline-regular", s.tr("恢复全部", "All tracks"), false).Clicked() {
				p.setQueue(p.library.Tracks, false)
			}
		}
	})
	tracks := p.tracks
	if p.list == nil {
		p.list = &ui.ListState{Key: func(i int) any { return tracks[i].ID }}
	}
	ui.List(c, p.list, len(tracks), func(i int) {
		track := tracks[i]
		selected := p.current.ID == track.ID
		row := ui.Row(c).Height(42).FillWidth().AlignItems(ui.Center).Radius(smallRadius).Gap(4).Padding(0, 6)
		actions := row.Hovered() || row.FocusWithin() || p.failedID == track.ID
		if actions {
			row.Background(c.Theme().SurfaceHover)
		} else if selected {
			pocketSelection(c, row)
		}
		if move, ok := ui.DragOver[pocketTrackDrag](row); ok && string(move) != track.ID {
			row.Background(shelfTint(c))
		}
		if move, ok := ui.Drop[pocketTrackDrag](row); ok {
			p.moveSong(string(move), track.ID)
		}
		row.Children(func() {
			b := ui.ButtonBase(c).Row().AlignItems(ui.Center).Height(40).Grow(1).MinWidth(0).Gap(8).Cursor(ui.CursorPointer).Label(s.tr("播放 ", "Play ") + track.Title).Drag(pocketTrackDrag(track.ID))
			b.ContextMenu(func(m *ui.Menu) {
				if m.Item(s.tr("下一首播放", "Play next")).Disabled(selected).Chosen() {
					p.playNext(track)
					s.prepareNextMusic()
				}
				if m.Item(s.tr("加入歌单", "Add to playlist")).Chosen() {
					s.choosePlaylistFor(track)
				}
				if m.Item(s.tr("从曲库移除", "Remove from library")).Chosen() {
					s.forgetMusic(track.ID)
				}
			})
			if b.Dragging() {
				b.Opacity(.3)
			}
			b.Children(func() {
				if selected {
					ui.Box(c).Size(20, 20).Center().TextColor(shelfAccent(c)).Children(func() { s.pocketTransportIcon(c, 15) })
				} else {
					ui.Text(c, fmt.Sprint(i+1)).Width(20).TextAlign(ui.Center).FontSize(12).TextColor(c.Theme().TextMuted)
				}
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					label := ui.Text(c, track.Title).FillWidth().SingleLine().FontSize(metaSize).Tooltip(track.Title)
					if selected {
						// The playback symbol already carries the accent. Keep the
						// track name readable over the highlighted row in both themes.
						label.FontWeight(600).TextColor(c.Theme().Text)
					}
					source := track.Source
					if track.Artist != "" {
						source = track.Artist
					}
					if p.missing(track) {
						source = s.tr("暂无音源 · ", "Unavailable · ") + source
					}
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
						pocketSourceMark(c, track.Source, 12)
						ui.Text(c, source).FontSize(12).TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0).SingleLine()
					})
				})
			})
			if b.Clicked() {
				if selected {
					s.togglePocketMusic()
				} else {
					s.playTrack(track)
				}
			}
			action := func(icon, label string, active bool) bool {
				btn := shelfIcon(c, icon, label, active)
				if !actions && !active && !btn.Hovered() && !btn.Focused() {
					btn.Opacity(0)
				}
				return btn.Clicked()
			}
			if track.URL != "" && action("right-up-outline-regular", s.tr("在原平台打开", "Open on platform"), false) {
				if openExternalURL(pocketTrackURL(track)) != nil {
					p.notice = s.tr("无法打开歌曲链接", "Couldn't open song link")
				}
			}
			if action("plus-outline-regular", s.tr("加入歌单", "Add to playlist"), false) {
				s.choosePlaylistFor(track)
			}
			fav := p.library.Favorites[track.ID]
			icon, label := "like-outline-regular", s.tr("收藏歌曲", "Favorite song")
			if fav {
				icon, label = "like-fill-regular", s.tr("取消收藏歌曲", "Unfavorite song")
			}
			if action(icon, label, fav) {
				s.toggleMusicFavorite(track)
			}
			if action("close-outline-regular", s.tr("移出队列", "Remove from queue"), false) {
				p.setQueue(slices.Delete(slices.Clone(tracks), i, i+1), true)
			}
		})
	}).FillWidth().Grow(1).MinHeight(0).Padding(0, 8)
}

func (p *pocketQueue) moveSong(id, target string) {
	i, j := p.index(id), p.index(target)
	if i < 0 || j < 0 || i == j {
		return
	}
	order := slices.Clone(p.tracks)
	order = slices.Delete(order, i, i+1)
	p.setQueue(slices.Insert(order, j, p.tracks[i]), true)
}

func (s *shelfController) pocketMixEntry(c *ui.Context) {
	p := &s.pocket
	if shelfIcon(c, "sparkle-regular", s.tr("用 AI 调整歌单", "Edit mix with AI"), p.editMix).Clicked() {
		p.editMix = !p.editMix
		p.focusMix = p.editMix
		p.artOpen = false
	}
}

func (s *shelfController) pocketMixPrompt(c *ui.Context) {
	p := &s.pocket
	label := s.tr("调整临时歌单", "Edit temporary mix")
	hint := s.tr("回车提交给当前模型", "Enter to send to current model")
	if p.mixing {
		hint = s.tr("正在调整…", "Updating…")
	}
	input := pocketInput(c, &p.prompt).Label(label).Placeholder(hint).Grow(1).MinWidth(0).Height(30).FontSize(metaSize).Disabled(p.mixing)
	input.Tooltip(s.tr("回车发送要求、曲库歌名、歌手和队列顺序给当前模型", "Enter sends your request, titles, artists and order to the current model"))
	if p.focusMix {
		input.Focus()
		p.focusMix = false
	}
	if input.Submitted() {
		s.arrangeMusic()
	}
	if shelfIcon(c, "close-outline-regular", s.tr("结束调整", "Dismiss"), false).Clicked() {
		p.editMix = false
	}
}

func (s *shelfController) pocketWaveform(c *ui.Context) {
	p := &s.pocket
	progress, ratio := s.pocketProgress(c)
	peak, deck := &p.peaks, p.deck
	accent, muted := c.Theme().Accent, c.Theme().TextMuted.Alpha(.48)
	if p.mini && !c.Preferences().HighContrast {
		muted = c.Theme().Text.Alpha(.32)
	}
	if p.deck && !c.Preferences().HighContrast {
		accent = p.album.ink(c)
		muted = c.Theme().Text.Alpha(.26)
	}
	react := p.desktopLyrics == pocketLyricsStage && !c.Preferences().ReduceMotion && !c.Preferences().HighContrast
	progress.Draw(func(paint *ui.Painter, r ui.Rect) {
		pitch := (r.W - 6) / float32(len(peak))
		var beat pocketBeat
		if react {
			beat = p.liveBeat(paint.Now())
			if beat.power > 0 && paint.Accelerated() {
				paint.AnimationFrameRate(24)
			}
		}
		for i, a := range peak {
			h := 3 + 15*a
			color := muted
			if float32(i) < float32(len(peak))*ratio {
				color = accent
			}
			if beat.power > 0 {
				d := float32(i) - float32(len(peak))*ratio
				focus := beat.attack * max(0, 1-d*d/30)
				h = min(20, h+6*focus)
				color = color.Mix(ui.Hex("#ffe3a3"), focus)
			}
			paint.Fill(ui.Rect{X: r.X + 3 + pitch*float32(i), Y: r.Y + (r.H-h)/2, W: max(1, pitch-1.6), H: h}, color, 1.25)
		}
		if deck {
			paint.Fill(ui.Rect{X: r.X + 2 + (r.W-6)*ratio, Y: r.Y + 1, W: 2, H: r.H - 2}, accent, 1)
		}
	})
}

func (s *shelfController) pocketProgress(c *ui.Context) (ui.Element, float32) {
	p := &s.pocket
	pos := float64(p.displayPosition())
	// Keep native keyboard, drag and accessibility input. The waveform
	// replaces the stock thumb and its unused press animation.
	progress := ui.SliderBase(c, &pos, 0, float64(max(1, p.duration))).Padding(0, 3).Grow(1).MinWidth(0).Height(22).Label(s.tr("播放进度", "Playback position")).Disabled(p.loading || p.duration == 0)
	ratio := float32(pos) / float32(max(1, p.duration))
	if progress.Changed() {
		s.seekPocketMusic(int(pos))
	}
	return progress, unitPocket(ratio)
}

func (s *shelfController) seekPocketMusic(ms int) {
	p := &s.pocket
	if p.audio == nil || p.loading || p.duration <= 0 {
		return
	}
	if err := p.audio.Seek(max(0, min(ms, p.duration-1))); err != nil {
		p.notice = s.tr("无法定位到这个位置", "Could not seek")
	}
	// Seeking can fail either before or after WinMM has stopped the stream.
	s.updateMusic()
	s.refresh()
}
