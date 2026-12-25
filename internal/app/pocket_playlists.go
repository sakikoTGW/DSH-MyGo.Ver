package app

import (
	"crypto/rand"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ID belongs to Pocket. SourceID is the stable public playlist identity,
// independent of both its current name and the account used to find it.
type pocketPlaylist struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	SourceID string   `json:"sourceId,omitempty"`
	Cover    string   `json:"cover,omitempty"` // Canonical NetEase image host and path only.
	TrackIDs []string `json:"trackIds"`
}

type pocketPlaylistImport struct {
	Name, SourceID string
	Cover          string
	Tracks         []pocketTrack
}

// Round-trip the stored reference through the same CDN allowlist as previews.
// Query parameters (including signatures and thumbnail size) never belong on disk.
func (l pocketPlaylist) coverURL() string {
	if l.Cover == "" || !strings.HasPrefix(l.SourceID, "netease:") || !validPocketPlaylistSource(l.SourceID) {
		return ""
	}
	raw := "https://" + l.Cover
	url := pocketCloudPictureURL(raw)
	if base, _, _ := strings.Cut(url, "?"); base != raw {
		return ""
	}
	return url
}

func validPocketPlaylistName(name string) bool {
	return name != "" && name == strings.TrimSpace(name) &&
		utf8.ValidString(name) && strings.IndexFunc(name, unicode.IsControl) < 0
}

func validPocketPlaylistSource(source string) bool {
	provider, id, ok := strings.Cut(source, ":")
	return ok && (provider == "netease" || provider == "qq") && pocketNumber.MatchString(id)
}

func (l pocketMusicLibrary) validPlaylists(tracks map[string]bool) bool {
	ids, sources := make(map[string]bool), make(map[string]bool)
	seen := make(map[string]int)
	for i, list := range l.Playlists {
		if ids[list.ID] || !pocketShortToken.MatchString(list.ID) || !validPocketPlaylistName(list.Name) {
			return false
		}
		ids[list.ID] = true
		if list.SourceID != "" {
			if sources[list.SourceID] || !validPocketPlaylistSource(list.SourceID) {
				return false
			}
			sources[list.SourceID] = true
		}
		if list.Cover != "" && list.coverURL() == "" {
			return false
		}
		if list.TrackIDs == nil || len(list.TrackIDs) > len(tracks) {
			return false
		}
		for _, id := range list.TrackIDs {
			if !tracks[id] || seen[id] == i+1 {
				return false
			}
			seen[id] = i + 1
		}
	}
	return true
}

func (l pocketMusicLibrary) playlistIndex(id string) int {
	return slices.IndexFunc(l.Playlists, func(p pocketPlaylist) bool { return p.ID == id })
}

func (l pocketMusicLibrary) playlist(id string) (pocketPlaylist, bool) {
	if i := l.playlistIndex(id); i >= 0 {
		return l.Playlists[i], true
	}
	return pocketPlaylist{}, false
}

// Resolve the latest catalog metadata without sharing the editable queue.
func (l pocketMusicLibrary) playlistTracks(id string) []pocketTrack {
	list, ok := l.playlist(id)
	if !ok || len(list.TrackIDs) == 0 {
		return nil
	}
	index := make(map[string]int, len(l.Tracks))
	for i, t := range l.Tracks {
		index[t.ID] = i
	}
	out := make([]pocketTrack, 0, len(list.TrackIDs))
	for _, trackID := range list.TrackIDs {
		if i, ok := index[trackID]; ok {
			out = append(out, l.Tracks[i])
		}
	}
	return out
}

// Removing a catalog entry must also remove its references. Copy only the
// affected slices so a rejected write leaves the previous library intact.
func (l *pocketMusicLibrary) prunePlaylists() {
	if len(l.Playlists) == 0 {
		return
	}
	known := make(map[string]bool, len(l.Tracks))
	for _, t := range l.Tracks {
		known[t.ID] = true
	}
	missing := func(id string) bool { return !known[id] }
	copied := false
	for i, list := range l.Playlists {
		if slices.ContainsFunc(list.TrackIDs, missing) {
			if !copied {
				l.Playlists = slices.Clone(l.Playlists)
				copied = true
			}
			l.Playlists[i].TrackIDs = slices.DeleteFunc(slices.Clone(list.TrackIDs), missing)
		}
	}
}

// An empty ID saves a new list, even if its name is already in use.
func (s *shelfController) savePlaylist(id, name string, tracks []pocketTrack) string {
	saved, _ := s.putPlaylists(id, []pocketPlaylistImport{{Name: name, Tracks: tracks}}, nil)
	return saved
}

func (s *shelfController) importPlaylists(batch []pocketPlaylistImport) bool {
	return s.importMusicBatch(batch, nil)
}

func (s *shelfController) importMusicBatch(batch []pocketPlaylistImport, extras []pocketTrack) bool {
	if len(batch) == 0 && len(extras) == 0 {
		s.pocket.notice = s.tr("请先选择歌单", "Choose a playlist first")
		return false
	}
	for _, entry := range batch {
		if len(entry.Tracks) == 0 {
			s.pocket.notice = s.tr("未读取到歌曲，已保留原歌单", "No tracks found. Playlists kept.")
			return false
		}
	}
	_, ok := s.putPlaylists("", batch, extras)
	return ok
}

// Stage all selected lists and their unique tracks together. No write or
// live queue replacement takes place while assembling the batch.
func (s *shelfController) putPlaylists(replaceID string, batch []pocketPlaylistImport, extras []pocketTrack) (string, bool) {
	s.loadMusic()
	p := &s.pocket
	l := p.library
	l.Playlists = slices.Clone(l.Playlists)
	// Catalog entries are immutable here. Copy only on the first append.
	l.Tracks = slices.Clip(l.Tracks)
	known := make(map[string]bool, len(l.Tracks))
	for _, t := range l.Tracks {
		known[t.ID] = true
	}
	add := func(t pocketTrack) bool {
		if !validPocketTrack(t) {
			p.notice = errPocketSource.Error()
			return false
		}
		if !known[t.ID] {
			l.Tracks = append(l.Tracks, t)
			known[t.ID] = true
		}
		return true
	}
	bySource := make(map[string]int)
	for i, list := range l.Playlists {
		if list.SourceID != "" {
			bySource[list.SourceID] = i
		}
	}
	selected := make(map[string]bool)
	var result string
	for _, entry := range batch {
		name := strings.TrimSpace(entry.Name)
		if !validPocketPlaylistName(name) {
			p.notice = s.tr("请输入有效的歌单名称", "Enter a valid playlist name")
			return "", false
		}
		i := -1
		if replaceID != "" {
			i = l.playlistIndex(replaceID)
			if i < 0 {
				p.notice = s.tr("歌单已移除", "Playlist no longer exists")
				return "", false
			}
		} else if source := entry.SourceID; source != "" {
			if !validPocketPlaylistSource(source) || selected[source] {
				p.notice = s.tr("歌单来源无效或重复", "Invalid or duplicate playlist source")
				return "", false
			}
			selected[source] = true
			if existing, ok := bySource[source]; ok {
				i = existing
			}
		}
		if i < 0 {
			i = len(l.Playlists)
			l.Playlists = append(l.Playlists, pocketPlaylist{ID: rand.Text(), SourceID: entry.SourceID})
		}
		list := &l.Playlists[i]
		list.Name = name
		if entry.Cover != "" && strings.HasPrefix(entry.SourceID, "netease:") {
			if url := pocketCloudPictureURL(entry.Cover); url != "" {
				base, _, _ := strings.Cut(url, "?")
				list.Cover = strings.TrimPrefix(base, "https://")
			}
		}
		list.TrackIDs = make([]string, 0, len(entry.Tracks))
		seen := make(map[string]bool)
		for _, t := range entry.Tracks {
			if !add(t) {
				return "", false
			}
			if seen[t.ID] {
				continue
			}
			seen[t.ID] = true
			list.TrackIDs = append(list.TrackIDs, t.ID)
		}
		result = list.ID
	}
	for _, t := range extras {
		if !add(t) {
			return "", false
		}
	}
	if !s.storeMusic(l) {
		return "", false
	}
	p.notice = ""
	return result, true
}

func (s *shelfController) editPlaylist(id string, edit func(*pocketPlaylist) bool) bool {
	s.loadMusic()
	p := &s.pocket
	l := p.library
	i := l.playlistIndex(id)
	if i < 0 {
		p.notice = s.tr("歌单已移除", "Playlist no longer exists")
		return false
	}
	l.Playlists = slices.Clone(l.Playlists)
	if edit == nil {
		l.Playlists = slices.Delete(l.Playlists, i, i+1)
	} else {
		list := &l.Playlists[i]
		list.TrackIDs = slices.Clone(list.TrackIDs)
		if !edit(list) {
			p.notice = s.tr("歌单内容已变化，请重新选择", "Playlist changed. Select the song again.")
			return false
		}
	}
	if !s.storeMusic(l) {
		return false
	}
	p.notice = ""
	return true
}

func (s *shelfController) renamePlaylist(id, name string) bool {
	name = strings.TrimSpace(name)
	if !validPocketPlaylistName(name) {
		s.pocket.notice = s.tr("请输入有效的歌单名称", "Enter a valid playlist name")
		return false
	}
	return s.editPlaylist(id, func(list *pocketPlaylist) bool {
		list.Name = name
		return true
	})
}

func (s *shelfController) deletePlaylist(id string) bool {
	return s.editPlaylist(id, nil)
}

func (s *shelfController) addPlaylistTrack(id string, t pocketTrack) bool {
	s.loadMusic()
	l := s.pocket.library
	list, ok := l.playlist(id)
	if !ok {
		s.pocket.notice = s.tr("歌单已移除", "Playlist no longer exists")
		return false
	}
	if slices.Contains(list.TrackIDs, t.ID) {
		s.pocket.notice = s.tr("歌曲已在歌单中", "Already in this playlist")
		return true
	}
	return s.savePlaylist(id, list.Name, append(l.playlistTracks(id), t)) != ""
}

func (s *shelfController) removePlaylistTrack(id, trackID string) bool {
	return s.editPlaylist(id, func(list *pocketPlaylist) bool {
		i := slices.Index(list.TrackIDs, trackID)
		if i < 0 {
			return false
		}
		list.TrackIDs = slices.Delete(list.TrackIDs, i, i+1)
		return true
	})
}

func (s *shelfController) movePlaylistTrack(id, trackID, targetID string) bool {
	return s.editPlaylist(id, func(list *pocketPlaylist) bool {
		i, j := slices.Index(list.TrackIDs, trackID), slices.Index(list.TrackIDs, targetID)
		if i < 0 || j < 0 {
			return false
		}
		list.TrackIDs = slices.Insert(slices.Delete(list.TrackIDs, i, i+1), j, trackID)
		return true
	})
}
