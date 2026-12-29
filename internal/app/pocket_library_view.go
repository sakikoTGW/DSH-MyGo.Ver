package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

type pocketBrowserPage uint8

const (
	musicPlaylists pocketBrowserPage = iota
	musicDetail
	musicAddTracks
	musicNewList
	musicRename
	musicDelete
	musicAccounts
	musicCloudLists
	musicCheckSources
)

// Browser state lives only while browsing. The queue, audio device and
// playback clock remain independent of playlist navigation and editing.
type pocketMusicBrowser struct {
	page                pocketBrowserPage
	art                 *pocketSleeves
	fromDeck            bool
	daily               *pocketDailyPage
	programs            []pocketDiscoveryItem
	parent              *pocketMusicBrowser
	listID, query, name string
	focus               bool
	song                pocketTrack
	tracks              []pocketTrack
	selected            map[string]bool
	scroll              ui.ListState
	cloud               pocketCloudPicker
	cancel              context.CancelFunc
	stopDetails         context.CancelFunc
	stopLists           context.CancelFunc
}

func (b *pocketMusicBrowser) stop() {
	if b.daily != nil {
		b.daily.discovery.mix.stop()
		b.daily.clearQR()
	}
	b.art.stop()
	if b.stopDetails != nil {
		b.stopDetails()
		b.stopDetails = nil
	}
	if b.stopLists != nil {
		b.stopLists()
		b.stopLists = nil
	}
	if b.cancel != nil {
		b.cancel()
		b.cancel = nil
	}
}

func (p *pocketPlayerState) closeBrowser() {
	if p.browser != nil {
		p.browser.stop()
		p.browser = nil
		p.notice = ""
	}
}

func (s *shelfController) browseMusic(b *pocketMusicBrowser) {
	p := &s.pocket
	if b != nil && b.art == nil {
		if p.browser != nil && p.browser.art != nil {
			b.art = p.browser.art
		} else {
			b.art = &pocketSleeves{}
		}
	}
	p.closeBrowser()
	p.editMix, p.adding = false, false
	p.browser, p.notice = b, ""
	s.later(s.fitPocket)
	s.refresh()
}

func (s *shelfController) musicBack(b *pocketMusicBrowser) {
	if b.daily != nil && b.daily.flow.list {
		b.daily.flow.list = false
		b.query = ""
		s.refresh()
		return
	}
	if b.cancel != nil && b.daily == nil {
		b.stop()
		s.pocket.notice = s.tr("已取消", "Canceled")
		return
	}
	if b.fromDeck && s.pocket.path != "" {
		s.changePocketFace(faceDeck)
		return
	}
	s.browseMusic(b.parent)
}

func (s *shelfController) playlistsButton(c *ui.Context) {
	name := s.tr("歌单", "Playlists")
	button := ui.ButtonBase(c).Height(31).Padding(0, 6).Center().Radius(8).Cursor(ui.CursorPointer).Label(name).Disabled(s.pocket.importing)
	if button.Hovered() {
		button.Background(c.Theme().SurfaceHover)
	}
	button.Children(func() { ui.Text(c, name).FontSize(15).FontWeight(600) })
	if button.Clicked() {
		b := &pocketMusicBrowser{art: &pocketSleeves{}, fromDeck: s.pocket.deck}
		if b.fromDeck {
			s.morphPocketTo(faceQueue, b)
		} else {
			s.browseMusic(b)
		}
	}
}

func (s *shelfController) choosePlaylistFor(t pocketTrack) {
	s.browseMusic(&pocketMusicBrowser{song: t, parent: s.pocket.browser})
}

func (s *shelfController) musicBrowserView(c *ui.Context, b *pocketMusicBrowser) {
	switch b.page {
	case musicPlaylists:
		s.musicPlaylistsView(c, b)
	case musicDetail, musicAddTracks:
		s.musicDetailView(c, b)
	case musicNewList, musicRename, musicDelete:
		s.musicNameView(c, b)
	case musicAccounts:
		s.musicAccountsView(c, b)
	case musicCloudLists:
		s.musicCloudView(c, b)
	case musicCheckSources:
		s.inspectionView(c, b)
	}
}

func (s *shelfController) musicHeading(c *ui.Context, b *pocketMusicBrowser, title string, actions func()) {
	pocketHeaderRow(c).Height(57).Children(func() {
		if shelfIcon(c, "chevron-left-outline-regular", s.tr("返回上一级", "Go back"), false).Clicked() {
			s.musicBack(b)
		}
		if b.page == musicCloudLists && b.cloud.local {
			pocketAvatar(c, s.sleeveImage(b, b.cloud.avatar, pocketTrack{}), b.name, 32)
			ui.Box(c).Width(2)
		}
		if b.daily != nil && !b.daily.auth {
			s.discoveryTitle(c, b)
		} else {
			ui.Text(c, title).FontSize(19).FontWeight(600).Grow(1).MinWidth(0).SingleLine().Tooltip(title)
		}
		if actions != nil {
			actions()
		}
	})
}

func musicRow(c *ui.Context, label string) ui.Element {
	row := ui.ButtonBase(c).FillWidth().Row().Height(46).Radius(9).Padding(0, 9).Gap(10).AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer)
	if row.Hovered() || row.Pressed() {
		row.Background(c.Theme().SurfaceHover)
	}
	return row
}

func musicCaption(c *ui.Context, title, byline string) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
		ui.Text(c, title).FillWidth().SingleLine().FontSize(14).FontWeight(600).Tooltip(title)
		if byline != "" {
			ui.Text(c, byline).FontSize(12).TextColor(c.Theme().TextMuted).FillWidth().SingleLine().Tooltip(byline)
		}
	})
}

func musicHint(c *ui.Context, text string) {
	ui.Text(c, text).FillWidth().Padding(4, 16, 6, 16).FontSize(12).TextColor(c.Theme().TextMuted)
}

func musicFooter(c *ui.Context, fn func()) {
	ui.Row(c).FillWidth().Padding(9, 16, 12, 16).Gap(8).AlignItems(ui.Center).Children(fn)
}

func musicCheck(c *ui.Context, checked bool) {
	if checked {
		glyph(c, "check-circle-fill-regular", 18).TextColor(shelfAccent(c))
	} else {
		ui.Box(c).Size(17, 17).Radius(9).Border(1, c.Theme().TextMuted.Alpha(.65))
	}
}

func (b *pocketMusicBrowser) toggle(id string) {
	if b.selected[id] {
		delete(b.selected, id)
	} else {
		b.selected[id] = true
	}
}

func (b *pocketMusicBrowser) search(c *ui.Context, hint string) string {
	ui.Row(c).FillWidth().Padding(0, 16, 6, 16).Children(func() {
		q := pocketInput(c, &b.query).Label(hint).Placeholder(hint).FillWidth().Height(30).FontSize(metaSize)
		if q.Changed() {
			b.scroll = ui.ListState{}
		}
	})
	return strings.ToLower(strings.TrimSpace(b.query))
}

func (s *shelfController) musicPlaylistsView(c *ui.Context, b *pocketMusicBrowser) {
	p := &s.pocket
	title := s.tr("我的歌单", "Playlists")
	choosing := b.song.ID != ""
	if choosing {
		title = s.tr("加入歌单", "Add to playlist")
	}
	s.musicHeading(c, b, title, func() {
		if !choosing {
			if pocketButton(c, s.tr("每日推荐", "Daily picks"), false).Height(30).Disabled(p.importing).Clicked() {
				s.openDaily(b, p.daily.source)
			}
		}
		if !choosing && len(p.tracks) > 0 && shelfIcon(c, "save-outline-regular", s.tr("保存当前队列", "Save queue"), false).Clicked() {
			s.browseMusic(&pocketMusicBrowser{page: musicNewList, tracks: p.tracks, parent: b, focus: true})
		}
		if shelfIcon(c, "plus-outline-regular", s.tr("新建歌单", "New playlist"), false).Clicked() {
			next := &pocketMusicBrowser{page: musicNewList, parent: b, focus: true}
			if choosing {
				next.tracks = []pocketTrack{b.song}
			}
			s.browseMusic(next)
		}
	})
	if choosing {
		musicHint(c, b.song.Title)
	}
	lists := p.library.Playlists
	if i := p.library.playlistIndex(p.lastPlaylist); i > 0 {
		lists = slices.Clone(lists)
		last := lists[i]
		copy(lists[1:i+1], lists[:i])
		lists[0] = last
	}
	if !choosing {
		row := musicRow(c, s.tr("全部歌曲", "All tracks")).Height(40).Padding(0, 18).Disabled(p.importing)
		row.Children(func() {
			glyph(c, "search-outline-regular", 17).TextColor(c.Theme().TextMuted)
			ui.Text(c, s.tr("全部歌曲", "All tracks")).FontSize(14).FontWeight(500)
			ui.Text(c, fmt.Sprint(len(p.library.Tracks))).FontSize(12).Grow(1).TextColor(c.Theme().TextMuted)
			glyph(c, "chevron-right-outline-regular", 14).TextColor(c.Theme().TextMuted)
		})
		if row.Clicked() {
			s.openMusicDetail(b, "")
		}
	}
	if len(lists) == 0 {
		ui.Column(c).Grow(1).FillWidth().Center().Gap(14).Children(func() {
			pocketJacket(c, p.album.cover, "Pocket", 72, 28)
			if pocketButton(c, s.tr("创建第一张歌单", "Create a playlist"), false).Clicked() {
				next := &pocketMusicBrowser{page: musicNewList, parent: b, focus: true}
				if choosing {
					next.tracks = []pocketTrack{b.song}
				}
				s.browseMusic(next)
			}
		})
	} else {
		const columns = 3
		ui.List(c, &b.scroll, (len(lists)+columns-1)/columns, func(i int) {
			ui.Row(c).FillWidth().Height(139).Padding(3, 0).Children(func() {
				for j := i * columns; j < min(len(lists), (i+1)*columns); j++ {
					s.musicTile(c, b, lists[j], choosing)
				}
			})
		}).FillWidth().Grow(1).MinHeight(0).Padding(1, 12)
	}
	if p.importing {
		musicHint(c, s.tr("正在导入…", "Importing…"))
	}
	if !choosing {
		if p.adding {
			s.musicImport(c)
		}
		musicFooter(c, func() {
			s.cloudImportButton(c, b)
			if shelfIcon(c, "folder-open-outline-regular", s.tr("本地文件", "Files"), false).Disabled(p.importing).Clicked() {
				s.pickPocketMusic()
			}
			if shelfIcon(c, "link-outline-regular", s.tr("导入歌单链接", "Import playlist link"), p.adding).Clicked() {
				p.adding = !p.adding
			}
		})
	}
}

func (s *shelfController) musicTile(c *ui.Context, b *pocketMusicBrowser, item pocketPlaylist, choosing bool) {
	p := &s.pocket
	has := choosing && slices.Contains(item.TrackIDs, b.song.ID)
	provider := ""
	if strings.HasPrefix(item.SourceID, "netease:") {
		provider = pocketNetease
	}
	if strings.HasPrefix(item.SourceID, "qq:") {
		provider = pocketQQ
	}
	tile := ui.ButtonBase(c).Width(113).Height(132).Padding(4, 6).Radius(9).Label(item.Name).Cursor(ui.CursorPointer).Disabled(has || p.importing).Tooltip(item.Name)
	if tile.Hovered() {
		tile.Background(c.Theme().SurfaceHover)
	}
	tile.Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			var song pocketTrack
			if len(item.TrackIDs) > 0 && item.Cover == "" {
				for _, t := range p.library.Tracks {
					if t.ID == item.TrackIDs[0] {
						song = t
						break
					}
				}
			}
			pic := s.sleeveImage(b, item.coverURL(), song)
			peek := float32(9)
			if tile.Hovered() {
				peek = 17
			}
			if !c.Preferences().ReduceMotion {
				peek = tile.AnimateTo("peek", peek, ui.Animation{Duration: 145 * time.Millisecond, Ease: pocketShift.at})
			}
			pocketJacket(c, pic, item.Name, 83, peek)
			ui.Text(c, item.Name).FillWidth().Margin(5, 0, 0, 0).SingleLine().FontSize(13).FontWeight(600)
			ui.Row(c).AlignItems(ui.Center).Gap(4).FillWidth().Children(func() {
				if provider != "" {
					pocketSourceMark(c, provider, 12)
				}
				ui.Text(c, fmt.Sprintf(s.tr("%d 首", "%d tracks"), len(item.TrackIDs))).FontSize(12).Grow(1).TextColor(c.Theme().TextMuted)
				if has {
					musicCheck(c, true)
				}
			})
		})
	})
	if tile.Clicked() {
		if choosing {
			if s.addPlaylistTrack(item.ID, b.song) {
				s.browseMusic(b.parent)
				p.notice = s.tr("已加入 · ", "Added to ") + item.Name
			}
		} else {
			s.openMusicDetail(b, item.ID)
		}
	}
}

func (s *shelfController) openMusicDetail(parent *pocketMusicBrowser, id string) {
	b := &pocketMusicBrowser{parent: parent, page: musicDetail, listID: id}
	b.tracks = s.pocket.library.Tracks
	if id != "" {
		b.tracks = s.pocket.library.playlistTracks(id)
		s.pocket.lastPlaylist = id
	}
	s.browseMusic(b)
}

func (s *shelfController) musicNameView(c *ui.Context, b *pocketMusicBrowser) {
	title := s.tr("新建歌单", "New playlist")
	hint := s.tr("稍后可以从曲库添加歌曲", "You can add songs from your library later.")
	if len(b.tracks) > 0 {
		hint = fmt.Sprintf(s.tr("将保存 %d 首歌曲", "Save %d tracks"), len(b.tracks))
	}
	if b.page == musicRename {
		title = s.tr("重命名歌单", "Rename playlist")
		hint = ""
	}
	if b.page == musicDelete {
		title = s.tr("删除歌单", "Delete playlist")
		hint = s.tr("只删除歌单，保留曲库、队列和本地文件。", "Songs, queued tracks and files will be kept.")
	}
	s.musicHeading(c, b, title, nil)
	ui.Column(c).FillWidth().Padding(0, 18, 16, 18).Gap(10).Children(func() {
		ui.Row(c).FillWidth().Center().Height(96).Children(func() {
			var pic *ui.Bitmap
			if list, ok := s.pocket.library.playlist(b.listID); ok {
				pic = s.sleeveImage(b, list.coverURL(), pocketTrack{})
			}
			key := b.name
			if b.page == musicNewList {
				key = "Pocket"
			}
			pocketJacket(c, pic, key, 84, 28)
		})
		submit := false
		if b.page == musicDelete {
			ui.Text(c, b.name).FillWidth().MaxLines(2).FontSize(18).FontWeight(600)
		} else {
			prompt := s.tr("歌单名称", "Playlist name")
			input := pocketInput(c, &b.name).Label(prompt).Placeholder(prompt).FillWidth().Height(36)
			if b.focus {
				input.Focus()
				b.focus = false
			}
			submit = input.Submitted()
		}
		if hint != "" {
			ui.Text(c, hint).FillWidth().FontSize(13).TextColor(c.Theme().TextMuted)
		}
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Box(c).Grow(1)
			if pocketButton(c, s.tr("取消", "Cancel"), false).Clicked() {
				s.musicBack(b)
				return
			}
			label := s.tr("保存", "Save")
			if b.page == musicDelete {
				label = s.tr("确认删除", "Delete")
			}
			if !pocketButton(c, label, true).Disabled(strings.TrimSpace(b.name) == "").Clicked() && !submit {
				return
			}
			switch b.page {
			case musicDelete:
				if s.deletePlaylist(b.listID) {
					s.browseMusic(b.parent.parent)
				}
			case musicRename:
				if s.renamePlaylist(b.listID, b.name) {
					s.musicBack(b)
				}
			default:
				if id := s.savePlaylist("", b.name, b.tracks); id != "" {
					if b.parent.song.ID != "" {
						s.browseMusic(b.parent.parent)
						s.pocket.notice = s.tr("已加入 · ", "Added to ") + b.name
					} else {
						s.openMusicDetail(b.parent, id)
					}
				}
			}
		})
	})
}
func (s *shelfController) musicDetailView(c *ui.Context, b *pocketMusicBrowser) {
	p := &s.pocket
	list, saved := p.library.playlist(b.listID)
	choosing := b.page == musicAddTracks
	title := s.tr("全部歌曲", "All tracks")
	if b.cloud.profile != "" || b.daily != nil || b.parent != nil && b.parent.daily != nil {
		title = b.name
	}
	if saved {
		title = list.Name
	}
	if choosing {
		title = s.tr("添加歌曲", "Add songs")
	}
	s.musicHeading(c, b, title, func() {
		if len(b.programs) > 0 {
			return
		}
		if b.daily != nil {
			s.dailyControls(c, b)
			return
		}
		if !choosing {
			s.inspectControl(c, b, b.tracks)
		}
		if !saved || choosing {
			return
		}
		if shelfIcon(c, "edit-outline-regular", s.tr("重命名歌单", "Rename playlist"), false).Clicked() {
			s.browseMusic(&pocketMusicBrowser{parent: b, page: musicRename, listID: list.ID, name: list.Name, focus: true})
		}
		if shelfIcon(c, "trash-outline-regular", s.tr("删除歌单", "Delete playlist"), false).Clicked() {
			s.browseMusic(&pocketMusicBrowser{parent: b, page: musicDelete, listID: list.ID, name: list.Name})
		}
	})
	if len(b.programs) > 0 {
		s.discoveryList(c, b, b.programs)
		return
	}
	if b.daily != nil && s.dailyBody(c, b) {
		return
	}
	q := b.search(c, s.tr("搜索歌名或歌手", "Find a song or artist"))
	tracks := b.tracks
	if q != "" {
		tracks = nil
		for _, t := range b.tracks {
			if strings.Contains(strings.ToLower(t.Title), q) || strings.Contains(strings.ToLower(t.Artist), q) {
				tracks = append(tracks, t)
			}
		}
	}
	if len(tracks) == 0 {
		hint := s.tr("没有匹配的歌曲", "No matches")
		if q == "" {
			hint = s.tr("歌单还没有歌曲", "This playlist is empty")
			if choosing {
				hint = s.tr("曲库中没有更多歌曲", "No more songs in your library")
			}
			if len(p.library.Tracks) == 0 {
				hint = s.tr("先到「我的歌单」导入音乐", "Add music from Playlists first.")
			}
		}
		ui.Box(c).FillWidth().Grow(1).Center().Children(func() { ui.Text(c, hint).FontSize(13).TextColor(c.Theme().TextMuted) })
	} else {
		ui.List(c, &b.scroll, len(tracks), func(i int) {
			t := tracks[i]
			label := s.tr("播放 ", "Play ") + t.Title
			if choosing {
				label = s.tr("选择 ", "Select ") + t.Title
			}
			line := ui.Row(c).FillWidth().AlignItems(ui.Center).Height(46)
			if saved && !choosing {
				if _, over := ui.DragOver[pocketTrackDrag](line); over {
					line.Background(c.Theme().SurfaceHover)
				}
				if drag, ok := ui.Drop[pocketTrackDrag](line); ok && string(drag) != t.ID && s.movePlaylistTrack(list.ID, string(drag), t.ID) {
					b.tracks = p.library.playlistTracks(list.ID)
				}
			}
			line.Children(func() {
				r := musicRow(c, label).Width(0).Grow(1).MinWidth(0)
				if saved && !choosing {
					r.Drag(pocketTrackDrag(t.ID))
				}
				if !choosing {
					r.ContextMenu(func(m *ui.Menu) {
						if m.Item(s.tr("下一首播放", "Play next")).Disabled(p.current.ID == t.ID).Chosen() {
							p.playNext(t)
							s.prepareNextMusic()
							p.notice = s.tr("下一首 · ", "Up next · ") + t.Title
						}
						if m.Item(s.tr("加入歌单", "Add to playlist")).Chosen() {
							s.choosePlaylistFor(t)
						}
					})
				}
				r.Children(func() {
					if choosing {
						musicCheck(c, b.selected[t.ID])
					}
					var pic *ui.Bitmap
					if b.daily == nil {
						pic = s.sleeveImage(b, "", t)
					}
					if pic != nil {
						ui.Image(c, pic).Size(34, 34).Fit(ui.Cover).Radius(6)
					} else {
						ui.Box(c).Size(28, 32).Center().Children(func() {
							if t.ID == p.current.ID && p.playing {
								s.pocketLevels(c)
							} else {
								ui.Text(c, fmt.Sprintf("%02d", i+1)).FontSize(12).TextColor(c.Theme().TextMuted)
							}
						})
					}
					subtitle := t.Source
					if t.Artist != "" {
						subtitle = t.Artist
					}
					if p.missing(t) {
						subtitle = s.tr("暂无音源 · ", "Unavailable · ") + subtitle
					}
					musicCaption(c, t.Title, subtitle)
					if b.daily == nil && !saved && b.cloud.profile == "" && t.URL != "" {
						pocketSourceMark(c, t.Source, 14)
					}
				})
				if r.Clicked() {
					if choosing {
						b.toggle(t.ID)
					} else if !p.switching {
						s.playPlaylist(b, t)
					}
				}
				if choosing {
					return
				}
				if saved {
					remove := shelfIcon(c, "close-outline-regular", s.tr("从歌单移除", "Remove from playlist"), false)
					if !line.Hovered() && !line.FocusWithin() && !remove.Hovered() {
						remove.Opacity(0)
					}
					if remove.Clicked() && s.removePlaylistTrack(list.ID, t.ID) {
						b.tracks = p.library.playlistTracks(list.ID)
					}
				} else if shelfIcon(c, "plus-outline-regular", s.tr("加入歌单", "Add to playlist"), false).Clicked() {
					s.choosePlaylistFor(t)
				}
			})
		}).FillWidth().Grow(1).MinHeight(0).Padding(0, 8)
	}
	musicFooter(c, func() {
		if choosing {
			label := fmt.Sprintf(s.tr("添加所选（%d）", "Add selected (%d)"), len(b.selected))
			if pocketButton(c, label, true).Grow(1).Disabled(len(b.selected) == 0).Clicked() {
				merged := p.library.playlistTracks(list.ID)
				for _, t := range b.tracks {
					if b.selected[t.ID] {
						merged = append(merged, t)
					}
				}
				if s.savePlaylist(list.ID, list.Name, merged) != "" {
					s.openMusicDetail(b.parent.parent, list.ID)
				}
			}
			return
		}
		ui.Text(c, fmt.Sprintf(s.tr("%d 首", "%d tracks"), len(b.tracks))).FontSize(metaSize).TextColor(c.Theme().TextMuted).Grow(1)
		if saved && pocketButton(c, s.tr("添加歌曲", "Add songs"), false).Clicked() {
			current := make(map[string]bool, len(list.TrackIDs))
			for _, id := range list.TrackIDs {
				current[id] = true
			}
			picker := &pocketMusicBrowser{page: musicAddTracks, parent: b, listID: list.ID, selected: make(map[string]bool)}
			for _, t := range p.library.Tracks {
				if !current[t.ID] {
					picker.tracks = append(picker.tracks, t)
				}
			}
			s.browseMusic(picker)
		}
		if pocketButton(c, s.tr("播放全部", "Play all"), true).Disabled(len(b.tracks) == 0 || p.switching).Clicked() {
			queue := pocketQueue{tracks: b.tracks, availability: p.availability}
			if t, ok := queue.nextSong(1, false); ok {
				s.playPlaylist(b, t)
			} else {
				p.notice = s.tr("暂无可播放的歌曲", "No playable songs")
			}
		}
	})
}

func (s *shelfController) playPlaylist(b *pocketMusicBrowser, t pocketTrack) {
	if b.daily != nil {
		b.daily.flow.list = false
		b.query = ""
		s.playDaily(b, t)
		return
	}
	s.browseMusic(nil)
	s.pocket.setQueue(b.tracks, b.listID != "" || b.cloud.profile != "" || b.parent != nil && b.parent.daily != nil)
	s.playTrack(t)
	if b.cloud.profile != "" {
		s.completeCloudTracks(nil, b.cloud.access, b.tracks)
	}
}
