package app

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"dsh-mygo/internal/features/shelf"
)

type pocketMusicLibrary struct {
	Tracks    []pocketTrack
	Favorites map[string]bool
	Playlists []pocketPlaylist
}

// Named playlists reference this catalog by ID. Rebuild public links on load.
// Playback URLs, buffered files, requests and the live queue have no fields here.
type pocketMusicRecord struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Artist   string `json:"artist,omitempty"`
	Source   string `json:"source"`
	Path     string `json:"path,omitempty"`
	Favorite bool   `json:"favorite,omitempty"`
}

func (f *shelfFiles) pocketMusicPath() (string, error) {
	if f.dir == "" {
		return "", nil // In-memory profile.
	}
	if !f.safeLayout() {
		return "", shelf.ErrStorage
	}
	path := filepath.Join(f.dir, "pocket-music.json")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", shelf.ErrStorage
	}
	return path, nil
}

func (f *shelfFiles) loadPocketMusic() (pocketMusicLibrary, error) {
	empty := pocketMusicLibrary{Favorites: make(map[string]bool)}
	path, err := f.pocketMusicPath()
	if err != nil || path == "" {
		return empty, err
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	defer file.Close()
	d := json.NewDecoder(file)
	d.DisallowUnknownFields()
	start, err := d.Token()
	if err != nil {
		return empty, shelf.ErrStorage
	}
	l := pocketMusicLibrary{Favorites: make(map[string]bool)}
	seen := make(map[string]bool)
	// Prior versions stored a single array. Leave that file untouched until
	// the first named playlist is saved, then commit both arrays together.
	switch start {
	case json.Delim('['):
		if !l.readMusicRecords(d, seen) {
			return empty, shelf.ErrStorage
		}
	case json.Delim('{'):
		var tracks, playlists bool
		for d.More() {
			key, err := d.Token()
			if err != nil {
				return empty, shelf.ErrStorage
			}
			if begin, err := d.Token(); err != nil || begin != json.Delim('[') {
				return empty, shelf.ErrStorage
			}
			switch {
			case key == "tracks" && !tracks:
				tracks = l.readMusicRecords(d, seen)
				if !tracks {
					return empty, shelf.ErrStorage
				}
			case key == "playlists" && !playlists:
				playlists = true
				for d.More() {
					var list pocketPlaylist
					if d.Decode(&list) != nil {
						return empty, shelf.ErrStorage
					}
					l.Playlists = append(l.Playlists, list)
				}
				if end, err := d.Token(); err != nil || end != json.Delim(']') {
					return empty, shelf.ErrStorage
				}
			default:
				return empty, shelf.ErrStorage
			}
		}
		if end, err := d.Token(); err != nil || end != json.Delim('}') || !tracks || !playlists || !l.validPlaylists(seen) {
			return empty, shelf.ErrStorage
		}
	default:
		return empty, shelf.ErrStorage
	}
	if _, err := d.Token(); err != io.EOF {
		return empty, shelf.ErrStorage
	}
	return l, nil
}

func (l *pocketMusicLibrary) readMusicRecords(d *json.Decoder, seen map[string]bool) bool {
	for d.More() {
		var r pocketMusicRecord
		if d.Decode(&r) != nil || seen[r.ID] {
			return false
		}
		t := pocketTrack{ID: r.ID, Title: r.Title, Artist: r.Artist, Source: r.Source, Path: r.Path}
		t.URL = pocketTrackURL(t)
		if !validPocketTrack(t) {
			return false
		}
		seen[t.ID] = true
		l.Tracks = append(l.Tracks, t)
		if r.Favorite {
			l.Favorites[t.ID] = true
		}
	}
	end, err := d.Token()
	return err == nil && end == json.Delim(']')
}

func (f *shelfFiles) savePocketMusic(l pocketMusicLibrary) error {
	seen := make(map[string]bool, len(l.Tracks))
	for _, t := range l.Tracks {
		if seen[t.ID] || !validPocketTrack(t) {
			return shelf.ErrStorage
		}
		seen[t.ID] = true
	}
	for id, favorite := range l.Favorites {
		if favorite && !seen[id] {
			return shelf.ErrStorage
		}
	}
	if !l.validPlaylists(seen) {
		return shelf.ErrStorage
	}
	path, err := f.pocketMusicPath()
	if err != nil || path == "" {
		return err
	}
	// Keep the same directory and commit order as writeStateFile, but stream
	// records to disk so a save never needs a second copy of the entire catalog.
	if err := os.MkdirAll(f.dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(f.dir, ".dsh-state-*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()
	if err := l.encodeMusic(tmp); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (l pocketMusicLibrary) encodeMusic(w io.Writer) error {
	// bufio.Writer retains the first write error and reports it from Flush.
	data := bufio.NewWriter(w)
	encoder := json.NewEncoder(data)
	encoder.SetEscapeHTML(false)
	if len(l.Playlists) > 0 {
		data.WriteString(`{"tracks":`)
	}
	data.WriteByte('[')
	for i, t := range l.Tracks {
		if i != 0 {
			data.WriteByte(',')
		}
		if err := encoder.Encode(pocketMusicRecord{
			ID: t.ID, Title: t.Title, Artist: t.Artist, Source: t.Source,
			Path: t.Path, Favorite: l.Favorites[t.ID],
		}); err != nil {
			return err
		}
	}
	data.WriteByte(']')
	if len(l.Playlists) > 0 {
		data.WriteString(`,"playlists":[`)
		for i, list := range l.Playlists {
			if i > 0 {
				data.WriteByte(',')
			}
			if err := encoder.Encode(list); err != nil {
				return err
			}
		}
		data.WriteString("]}")
	}
	return data.Flush()
}
