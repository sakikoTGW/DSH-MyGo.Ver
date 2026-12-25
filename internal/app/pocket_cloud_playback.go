package app

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

func musicCloudSource() pocketCloudAccess {
	client := pocketProviderClient()
	return pocketCloudAccess{
		accounts: pocketCloudLocalAccounts, public: pocketCloudPublicLists,
		cached: pocketCloudCachedSongs, details: client.cloudSongDetails,
		index: func(ctx context.Context, id string) ([]pocketTrack, error) {
			songs, _, err := client.cloudPlaylistIndex(ctx, id)
			return songs, err
		},
	}
}

// Only discover music profiles when the user opens Music. Don't interrupt
// another navigation, a file selection or an already playing queue.
func (s *shelfController) discoverMusic() {
	p, w := &s.pocket, s.window
	if w == nil || p.path != "" || p.browser != nil {
		return
	}
	access := musicCloudSource()
	ctx, cancel := context.WithCancel(s.ctx)
	p.stopDiscovery = cancel
	go func() {
		accounts, err := access.accounts(ctx)
		w.Update(func() {
			defer cancel()
			if ctx.Err() != nil || s.closed || w != s.window {
				return
			}
			p.stopDiscovery = nil
			p.profiles = accounts
			if err != nil || len(accounts) == 0 || p.page != "music" || p.browser != nil || p.mini || p.deck || p.loading || p.picking || p.adding || p.importing || p.path != "" || len(p.tracks)+len(p.library.Tracks) > 0 {
				return
			}
			s.openDetectedMusic(nil)
		})
	}()
}

func (s *shelfController) openDetectedMusic(parent *pocketMusicBrowser) {
	p := &s.pocket
	access := musicCloudSource()
	if len(p.profiles) == 0 {
		s.openMusicAccounts(parent, access)
		return
	}
	b := &pocketMusicBrowser{page: musicAccounts, parent: parent, art: &pocketSleeves{}, cloud: pocketCloudPicker{access: access, accounts: p.profiles}}
	if len(p.profiles) == 1 {
		s.selectCloudAccount(b, p.profiles[0])
	} else {
		s.browseMusic(b)
	}
}

func (s *shelfController) openCloudButton(c *ui.Context) {
	label := s.tr("网易云音乐", "NetEase Music")
	btn := ui.ButtonBase(c).Size(31, 31).Center().Radius(9).Cursor(ui.CursorPointer).Label(label).Tooltip(label)
	if btn.Hovered() {
		btn.Background(c.Theme().SurfaceHover)
	}
	btn.Children(func() { pocketIcon(c, "netease", 18) })
	if btn.Clicked() {
		s.openDetectedMusic(nil)
	}
}

func (s *shelfController) selectCloudAccount(parent *pocketMusicBrowser, a pocketCloudLocalAccount) {
	name := a.Name
	if name == "" {
		name = pocketNetease
	}
	s.showCloudLists(parent, a.ID, name, a.Lists, true)
	b := s.pocket.browser
	b.cloud.avatar = a.Avatar
	s.extendCloudLists(b)
}

// Publish the desktop index immediately. Resolve public playlists in the
// background, merging by playlist ID without disturbing checks or order.
func (s *shelfController) extendCloudLists(b *pocketMusicBrowser) {
	if b.stopLists != nil {
		b.stopLists()
	}
	fetch, id, w := b.cloud.access.public, b.cloud.profile, s.window
	if fetch == nil {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	b.stopLists = cancel
	apply := func(lists []pocketCloudPublicList, err error) {
		defer cancel()
		if ctx.Err() != nil || s.closed || s.window != w || s.pocket.browser != b {
			return
		}
		b.stopLists = nil
		if err != nil && len(lists) == 0 && len(b.cloud.lists) == 0 {
			s.pocket.notice = err.Error()
		}
		merged := slices.Clone(b.cloud.lists)
		positions := make(map[string]int, len(merged))
		for i, l := range merged {
			positions[l.ID] = i
		}
		for _, l := range lists {
			if i, ok := positions[l.ID]; ok {
				if l.Cover != "" {
					merged[i].Cover = l.Cover
				}
				if merged[i].Count == 0 {
					merged[i].Count = l.Count
				}
				continue
			}
			positions[l.ID] = len(merged)
			merged = append(merged, l)
		}
		b.cloud.lists = merged
		s.refresh()
	}
	if w == nil {
		apply(fetch(ctx, id))
		return
	}
	go func() {
		lists, err := fetch(ctx, id)
		if ctx.Err() == nil {
			w.Update(func() { apply(lists, err) })
		}
	}()
}

// A playlist summary can be from a different revision. The ordered IDs
// define the queue. An ID alone is enough to resolve the selected audio.
func (cloud pocketCloudPicker) songIndex(ctx context.Context, l pocketCloudPublicList) ([]pocketTrack, error) {
	if l.URL() == "" {
		return nil, errPocketList
	}
	var tracks []pocketTrack
	var err error
	if cloud.local && cloud.access.cached != nil {
		tracks, err = cloud.access.cached(ctx, l)
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || len(tracks) == 0 {
		if cloud.access.index == nil {
			return nil, errPocketList
		}
		tracks, err = cloud.access.index(ctx, l.ID)
	}
	if err != nil {
		return nil, err
	}
	if len(tracks) == 0 {
		return nil, errPocketList
	}
	tracks = slices.Clone(tracks)
	for i, t := range tracks {
		id, ok := strings.CutPrefix(t.ID, "netease:")
		if !ok || !pocketNumber.MatchString(id) {
			return nil, errPocketSource
		}
		if t.Title == "" {
			tracks[i] = pocketProviderTrack(pocketNetease, id, "", "")
		}
		if !validPocketTrack(tracks[i]) {
			return nil, errPocketFields
		}
	}
	return tracks, ctx.Err()
}

func needsCloudTitle(t pocketTrack) bool {
	return t.Title == pocketNetease+" · "+strings.TrimPrefix(t.ID, "netease:")
}

// Fill only absent titles. A batch size limits the request, never the
// playlist. Keep positions intact even if two songs have the same title.
func (a pocketCloudAccess) fillTitles(ctx context.Context, tracks []pocketTrack, notify func([]int, []pocketTrack)) error {
	for pos := 0; pos < len(tracks); {
		if err := ctx.Err(); err != nil {
			return err
		}
		var ids []string
		var indexes []int
		for pos < len(tracks) && len(ids) < 100 {
			if needsCloudTitle(tracks[pos]) {
				ids = append(ids, strings.TrimPrefix(tracks[pos].ID, "netease:"))
				indexes = append(indexes, pos)
			}
			pos++
		}
		if len(ids) == 0 {
			break
		}
		songs, err := a.details(ctx, ids)
		if err != nil {
			return err
		}
		if len(songs) != len(ids) {
			return errPocketPartial
		}
		for i, t := range songs {
			if t.ID != tracks[indexes[i]].ID || !validPocketTrack(t) {
				return errPocketPartial
			}
			tracks[indexes[i]] = t
		}
		if notify != nil {
			notify(indexes, songs)
		}
	}
	return ctx.Err()
}

func (s *shelfController) openCloudTracks(b *pocketMusicBrowser, l pocketCloudPublicList, play bool) {
	cloud := b.cloud
	runPocketLookup(s, b, s.tr("正在打开歌单…", "Opening playlist…"), func(ctx context.Context) ([]pocketTrack, error) {
		return cloud.songIndex(ctx, l)
	}, func(tracks []pocketTrack, err error) {
		if err != nil {
			s.pocket.notice = err.Error()
			return
		}
		detail := &pocketMusicBrowser{page: musicDetail, parent: b, name: l.Name, tracks: tracks, cloud: pocketCloudPicker{profile: cloud.profile, access: cloud.access}}
		if play {
			s.playPlaylist(detail, tracks[0])
			return
		}
		s.browseMusic(detail)
		s.completeCloudTracks(detail, cloud.access, tracks)
	})
}

// Audio resolution and metadata are independent. Late batches must never
// change a replacement queue or an unrelated playlist.
func (s *shelfController) completeCloudTracks(b *pocketMusicBrowser, access pocketCloudAccess, tracks []pocketTrack) {
	if access.details == nil || !slices.ContainsFunc(tracks, needsCloudTitle) {
		return
	}
	p, w := &s.pocket, s.window
	ctx, cancel := context.WithCancel(s.ctx)
	if b == nil {
		p.cancelTitles = cancel
	} else {
		b.stopDetails = cancel
	}
	work := slices.Clone(tracks)
	run := func() {
		_ = access.fillTitles(ctx, work, func(indexes []int, songs []pocketTrack) {
			apply := func() {
				if ctx.Err() != nil || s.closed || s.window != w || b != nil && p.browser != b {
					return
				}
				for i, t := range songs {
					tracks[indexes[i]] = t
					if b == nil && t.ID == p.current.ID {
						p.current = t
					}
				}
				if b == nil {
					p.musicTitlesChanged()
				}
				s.refresh()
			}
			if w == nil {
				apply()
			} else {
				w.Update(apply)
			}
		})
	}
	if w == nil {
		run()
	} else {
		go run()
	}
}
