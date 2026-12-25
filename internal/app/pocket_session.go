package app

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"dsh-mygo/internal/features/shelf"
)

// The normal queue is the catalog itself. A custom queue references catalog
// entries by ID. Only unsaved provider tracks need display metadata of their
// own. Never persist a playback URL, a temporary download or a local path.
type pocketSessionSong struct {
	ID     string `json:"id"`
	Title  string `json:"title,omitempty"`
	Artist string `json:"artist,omitempty"`
}

type pocketSessionMark struct {
	Mode     pocketOrder         `json:"mode"`
	Lyrics   pocketLyricMode     `json:"lyrics"`
	Styles   [2]pocketLyricStyle `json:"styles"`
	Playlist string              `json:"playlist,omitempty"`
	Current  string              `json:"current,omitempty"`
	Next     string              `json:"next,omitempty"`
	Position int                 `json:"position,omitempty"`
	Duration int                 `json:"duration,omitempty"`
	Custom   bool                `json:"custom,omitempty"`
}

type pocketSessionData struct {
	Version int                 `json:"version"`
	Player  *pocketSessionMark  `json:"player"`
	Queue   []pocketSessionSong `json:"queue,omitempty"`
}

func (f *shelfFiles) pocketSessionPath() (string, error) {
	if !f.safeLayout() {
		return "", shelf.ErrStorage
	}
	path := filepath.Join(f.dir, "pocket-session.json")
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, nil
	}
	if err != nil || !st.Mode().IsRegular() {
		return "", shelf.ErrStorage
	}
	return path, nil
}

var pocketSessionCatalogID = regexp.MustCompile(`^(local|metadata):[0-9a-f]{32}$`)

func validPocketSessionID(id string) bool {
	return pocketSessionCatalogID.MatchString(id) || pocketTrackURL(pocketTrack{ID: id}) != ""
}

func (d pocketSessionData) valid() bool {
	m := d.Player
	if d.Version != 1 || m == nil || m.Mode > pocketShuffle || m.Lyrics > pocketLyricsStage ||
		m.Playlist != "" && !pocketShortToken.MatchString(m.Playlist) ||
		m.Current != "" && !validPocketSessionID(m.Current) || m.Next != "" && !validPocketSessionID(m.Next) ||
		m.Position < 0 || m.Duration < m.Position || m.Current == "" && m.Duration != 0 || !m.Custom && len(d.Queue) != 0 {
		return false
	}
	seen := make(map[string]bool, len(d.Queue))
	for _, song := range d.Queue {
		if seen[song.ID] || !validPocketSessionID(song.ID) {
			return false
		}
		seen[song.ID] = true
		if song.Title != "" || song.Artist != "" {
			if t := song.cloudTrack(); t.URL == "" || !validPocketTrack(t) {
				return false
			}
		}
	}
	return true
}

func (song pocketSessionSong) cloudTrack() pocketTrack {
	source := pocketNetease
	if strings.HasPrefix(song.ID, "qq:") {
		source = pocketQQ
	}
	t := pocketTrack{ID: song.ID, Title: song.Title, Artist: song.Artist, Source: source}
	t.URL = pocketTrackURL(t)
	return t
}

func (f *shelfFiles) readMusicSession() (pocketSessionData, error) {
	var d pocketSessionData
	path, err := f.pocketSessionPath()
	if err != nil {
		return d, err
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	defer file.Close()
	dec := json.NewDecoder(file)
	dec.DisallowUnknownFields()
	if dec.Decode(&d) != nil || dec.Decode(new(any)) != io.EOF || !d.valid() {
		return pocketSessionData{}, shelf.ErrStorage
	}
	return d, nil
}

func (f *shelfFiles) writeMusicSession(d pocketSessionData) error {
	path, err := f.pocketSessionPath()
	if err != nil || !d.valid() {
		return shelf.ErrStorage
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return writeStateFile(path, raw, 0600)
}

func (l pocketMusicLibrary) sessionCatalog() map[string]int {
	known := make(map[string]int, len(l.Tracks))
	for i, t := range l.Tracks {
		known[t.ID] = i
	}
	return known
}

func (s *shelfController) restoreMusicSession() {
	p := &s.pocket
	if s.files.dir == "" || p.readOnly || p.session != nil {
		return
	}
	data, err := s.files.readMusicSession()
	if err != nil {
		// A damaged session must not lock the independent catalog or be
		// overwritten by an empty/default snapshot on shutdown.
		p.notice = s.tr("上次播放记录读取失败，已保留原文件", "Could not restore playback. Original file kept.")
		return
	}
	if data.Version != 0 {
		m := data.Player
		p.mode, p.desktopLyrics, p.lyricStyles = m.Mode, m.Lyrics, m.Styles
		if p.library.playlistIndex(m.Playlist) >= 0 {
			p.lastPlaylist = m.Playlist
		}
		if m.Custom {
			index := p.library.sessionCatalog()
			tracks := make([]pocketTrack, 0, len(data.Queue))
			for _, song := range data.Queue {
				if i, ok := index[song.ID]; ok {
					tracks = append(tracks, p.library.Tracks[i])
				} else if song.Title != "" {
					tracks = append(tracks, song.cloudTrack())
				}
			}
			// Keep an intentionally emptied queue. If all references were
			// deleted from the catalog, fall back to the current catalog.
			if len(tracks) > 0 || len(data.Queue) == 0 {
				p.setQueue(tracks, true)
			}
		}
		if m.Next != "" && p.index(m.Next) >= 0 {
			p.nextID = m.Next
		}
		if m.Current != "" {
			if i := p.index(m.Current); i >= 0 {
				p.current, p.position, p.duration = p.tracks[i], m.Position, m.Duration
			}
		}
	}
	p.session = &pocketSessionStore{files: &s.files}
	p.session.last = p.sessionCursor()
}

// A restored selection is inert. Only the explicit playback path may consume
// the offset; selecting a different track or replaying a finished track starts at 0.
func (p *pocketPlayerState) resumePosition(t pocketTrack) int {
	if p.path == "" && t.ID != "" && t.ID == p.current.ID && p.position > 0 && p.position < p.duration-30 {
		return p.position
	}
	return 0
}

func (p *pocketPlayerState) restoreStoppedLyrics() {
	if s := p.session; s != nil && s.stoppedLyrics != pocketLyricsOff {
		p.desktopLyrics, s.stoppedLyrics = s.stoppedLyrics, pocketLyricsOff
	}
}

type pocketSessionCursor struct {
	pocketSessionMark
	revision           uint64
	catalog, playlists int
	playing            bool
}

func (p *pocketPlayerState) sessionCursor() pocketSessionCursor {
	return pocketSessionCursor{
		pocketSessionMark: pocketSessionMark{
			Mode: p.mode, Lyrics: max(p.desktopLyrics, p.session.stoppedLyrics), Styles: p.lyricStyles,
			Playlist: p.lastPlaylist, Current: p.current.ID, Next: p.nextID, Custom: p.custom,
			Position: p.position, Duration: p.duration,
		},
		revision: p.revision, catalog: len(p.library.Tracks), playlists: len(p.library.Playlists), playing: p.playing,
	}
}

type pocketSessionStore struct {
	files *shelfFiles
	// Only the UI thread reads or changes the cursor and queue cache.
	last          pocketSessionCursor
	queue         []pocketSessionSong
	titlesChanged bool
	queueTime     time.Time
	stoppedLyrics pocketLyricMode

	// A pending snapshot is immutable, including the queue's backing array.
	mu, writer sync.Mutex
	pending    *pocketSessionData
	timer      *time.Timer
}

func (p *pocketPlayerState) musicTitlesChanged() {
	if p.session != nil {
		p.session.titlesChanged = true
	}
}

func (p *pocketPlayerState) sessionQueue() []pocketSessionSong {
	if !p.custom {
		return nil
	}
	known := p.library.sessionCatalog()
	queue := make([]pocketSessionSong, 0, len(p.tracks))
	for _, t := range p.tracks {
		song := pocketSessionSong{ID: t.ID}
		if _, saved := known[t.ID]; !saved {
			if pocketTrackURL(t) == "" {
				continue
			}
			song.Title, song.Artist = t.Title, t.Artist
		}
		queue = append(queue, song)
	}
	return queue
}

func (p *pocketPlayerState) rememberMusic() {
	p.checkpointMusic(false)
}

func (p *pocketPlayerState) checkpointMusic(final bool) {
	s := p.session
	if s == nil {
		return
	}
	now := p.sessionCursor()
	last := s.last
	// Ignore normal progress between checkpoints. Pauses, backwards seeks,
	// track changes and the final shutdown sample always retain their exact time.
	if !final && now.playing && now.Position >= last.Position && now.Position-last.Position < 30000 {
		last.Position = now.Position
	}
	if now == last && !(s.titlesChanged && (final || time.Since(s.queueTime) >= time.Second)) {
		return
	}
	if now.Playlist != "" && p.library.playlistIndex(now.Playlist) < 0 {
		p.lastPlaylist, now.Playlist = "", ""
	}
	if s.titlesChanged || now.revision != last.revision || now.catalog != last.catalog || now.Custom && s.queue == nil {
		s.queue = p.sessionQueue()
		s.queueTime, s.titlesChanged = time.Now(), false
	}
	s.last = now
	mark := now.pocketSessionMark
	data := &pocketSessionData{Version: 1, Player: &mark, Queue: s.queue}
	if now.Current == "" || p.index(now.Current) < 0 {
		data.Player.Current, data.Player.Position, data.Player.Duration = "", 0, 0
	}
	s.mu.Lock()
	s.pending = data
	if s.timer == nil && !final {
		s.timer = time.AfterFunc(400*time.Millisecond, s.flush)
	}
	s.mu.Unlock()
}

func (s *pocketSessionStore) flush() {
	// Serialize a racing timer and shutdown, without holding the UI's pending
	// mutex while encoding, syncing or renaming the file.
	s.writer.Lock()
	defer s.writer.Unlock()
	s.mu.Lock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	data := s.pending
	s.mu.Unlock()
	if data != nil && s.files.writeMusicSession(*data) == nil {
		s.mu.Lock()
		if s.pending == data {
			s.pending = nil
		}
		s.mu.Unlock()
	}
}

func (p *pocketPlayerState) finishMusicSession() {
	if p.session == nil {
		return
	}
	// The hidden player keeps playing without repainting the UI.
	if p.playing && p.path != "" && p.audio != nil && !p.switching {
		if _, pos, duration := p.audio.Status(); duration > 0 {
			p.position, p.duration = pos, duration
		}
	}
	p.checkpointMusic(true)
	p.session.flush()
	p.session = nil
}
