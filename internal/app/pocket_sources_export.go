package app

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Exports are read offline, even when a row contains a URL. A playlist
// cannot start network requests, open nested playlists or run a command.
func readPocketExport(path string) ([]pocketTrack, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".csv", ".m3u", ".m3u8", ".txt", ".json":
	default:
		return nil, errPocketSource
	}
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		return nil, errPocketSource
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errPocketSource
	}
	defer f.Close()
	r := bufio.NewReader(f)
	if prefix, _ := r.Peek(3); bytes.Equal(prefix, []byte("\xef\xbb\xbf")) {
		_, _ = r.Discard(3)
	}
	dir := filepath.Dir(path)
	switch ext {
	case ".csv":
		return pocketExportCSV(r, dir)
	case ".json":
		return pocketExportJSON(r, dir)
	}
	var tracks []pocketTrack
	var title, artist string
	scan := bufio.NewScanner(r)
	scan.Buffer(make([]byte, 4096), int(st.Size())+1)
	for scan.Scan() {
		line := strings.TrimSpace(scan.Text())
		if !utf8.ValidString(line) || strings.ContainsRune(line, 0) {
			return nil, errPocketList
		}
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#EXTINF:") {
			_, label, _ := strings.Cut(line, ",")
			left, right, ok := strings.Cut(label, " - ")
			title, artist = left, ""
			if ok {
				title, artist = right, left
			}
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		row := pocketExportRow{title: title, artist: artist, location: line}
		if ext == ".txt" && !pocketAudioFile(line) && !strings.Contains(line, "://") {
			row.title, row.artist, _ = strings.Cut(line, " - ")
			row.location = ""
		}
		if t := row.track(dir); t.ID != "" {
			tracks = append(tracks, t)
		}
		title, artist = "", ""
	}
	if scan.Err() != nil {
		return nil, errPocketList
	}
	return tracks, nil
}

type pocketExportRow struct{ title, artist, location, source, id string }

func (row *pocketExportRow) set(key, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "歌曲", "歌曲名称", "歌名", "歌曲名", "名称", "title", "name", "song", "songname", "track name", "trackname":
		row.title = value
	case "歌手", "歌手名", "艺术家", "artist", "artists", "singer", "singername", "artist name", "artistname", "ar":
		row.artist = value
	case "路径", "文件路径", "链接", "歌曲链接", "path", "file", "url", "link", "source_url", "songh5url":
		row.location = value
	case "来源", "平台", "音源", "source", "platform", "provider":
		row.source = value
	case "mid", "songmid":
		row.id = value
		row.source = pocketQQ
	case "歌曲id", "id", "songid":
		if row.id == "" {
			row.id = value
		}
	}
}

func (row pocketExportRow) track(dir string) pocketTrack {
	title, artist := strings.TrimSpace(row.title), strings.TrimSpace(row.artist)
	location := row.location
	if u, err := url.Parse(location); err == nil {
		if ref, ok := parsePocketShare(u); ok && !ref.playlist {
			return pocketProviderTrack(ref.source, ref.id, title, artist)
		}
		if u.Scheme == "file" && u.Host == "" {
			location = u.Path
			if len(location) > 3 && location[0] == '/' && location[2] == ':' {
				location = location[1:]
			}
		}
	}
	if location != "" && !strings.Contains(location, "://") && pocketAudioFile(location) {
		if !filepath.IsAbs(location) {
			location = filepath.Join(dir, location)
		}
		if pocketLocalPath(location) {
			t := pocketLocalTrack(location)
			if title != "" {
				t.Title = title
			}
			t.Artist = artist
			return t
		}
	}
	if raw, ok := strings.CutPrefix(row.id, "netrack_"); ok {
		row.source, row.id = pocketNetease, raw
	}
	if raw, ok := strings.CutPrefix(row.id, "qqtrack_"); ok {
		row.source, row.id = pocketQQ, raw
	}
	switch strings.ToLower(row.source) {
	case "netease", "neteasecloudmusic", "网易云", "网易云音乐", "网易", "wy", "ncm":
		row.source = pocketNetease
	case "qq", "qq音乐", "qqmusic", "qq 音乐":
		row.source = pocketQQ
	default:
		row.source = "清单"
	}
	if row.source != "清单" {
		if t := pocketProviderTrack(row.source, row.id, title, artist); t.ID != "" {
			return t
		}
	}
	if title == "" {
		return pocketTrack{}
	}
	// Keep the imported identity stable. Resolve a recording at playback time.
	return pocketTrack{ID: pocketMetadataID(row.source, title, artist), Title: title, Artist: artist, Source: row.source}
}

func pocketExportCSV(data io.Reader, dir string) ([]pocketTrack, error) {
	// A pathological row of just commas can otherwise force csv.Reader
	// to allocate an index and string slice for hundreds of thousands of
	// columns, even within a small file.
	r := csv.NewReader(&pocketCSVInput{Reader: data})
	r.ReuseRecord = true
	header, err := r.Read()
	if err != nil {
		return nil, errPocketList
	}
	header = append([]string(nil), header...)
	var tracks []pocketTrack
	for {
		fields, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errPocketList
		}
		var row pocketExportRow
		for i, s := range fields {
			row.set(header[i], s)
		}
		if t := row.track(dir); t.ID != "" {
			tracks = append(tracks, t)
		}
	}
	return tracks, nil
}

type pocketCSVInput struct {
	io.Reader
	commas int
}

func (r *pocketCSVInput) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	for _, b := range p[:n] {
		switch b {
		case '\n':
			r.commas = 0
		case ',':
			r.commas++
			if r.commas > 128 {
				return 0, errPocketList
			}
		}
	}
	return n, err
}

func pocketExportJSON(data io.Reader, dir string) ([]pocketTrack, error) {
	// Support a plain array, NetEase detail exports, QQ trackList and
	// common aggregator exports. Parse one row at a time.
	d := jsontext.NewDecoder(data)
	tracks, err := pocketReadJSONTracks(d, dir, "")
	if err != nil {
		return nil, err
	}
	if _, err := d.ReadToken(); err != io.EOF {
		return nil, errPocketList
	}
	return tracks, nil
}

func pocketReadJSONTracks(d *jsontext.Decoder, dir, source string) ([]pocketTrack, error) {
	start, err := d.ReadToken()
	if err != nil || d.StackDepth() > 3 {
		return nil, errPocketList
	}
	var tracks []pocketTrack
	if start.Kind() == '{' {
		for d.PeekKind() != '}' {
			key, err := d.ReadToken()
			if err != nil {
				return nil, errPocketList
			}
			switch strings.ToLower(key.String()) {
			case "source":
				val, e := d.ReadToken()
				if e != nil || val.Kind() != '"' {
					return nil, errPocketList
				}
				source = val.String()
			case "playlist", "result":
				tracks, err = pocketReadJSONTracks(d, dir, pocketNetease)
			case "tracks", "songs":
				tracks, err = pocketReadJSONTracks(d, dir, source)
			case "songlist", "tracklist":
				tracks, err = pocketReadJSONTracks(d, dir, pocketQQ)
			default:
				err = d.SkipValue()
			}
			if err != nil {
				return nil, err
			}
		}
		_, err = d.ReadToken()
		return tracks, err
	}
	if start.Kind() != '[' {
		return nil, errPocketList
	}
	for d.PeekKind() != ']' {
		row := pocketExportRow{source: source}
		if err := row.decodeJSON(d); err != nil {
			return nil, errPocketList
		}
		if t := row.track(dir); t.ID != "" {
			tracks = append(tracks, t)
		}
	}
	_, err = d.ReadToken()
	return tracks, err
}

// Consume only scalar fields and artists. In particular do not build a
// generic JSON tree of each album, lyric, artwork or provider object.
func (row *pocketExportRow) decodeJSON(d *jsontext.Decoder) error {
	start, err := d.ReadToken()
	if err != nil || start.Kind() != '{' {
		return errPocketList
	}
	for d.PeekKind() != '}' {
		name, err := d.ReadToken()
		if err != nil {
			return err
		}
		key := strings.ToLower(name.String())
		switch kind := d.PeekKind(); {
		case kind == '"' || kind == '0':
			value, e := d.ReadToken()
			if e != nil {
				return e
			}
			row.set(key, value.String())
		case kind == '[' && (key == "ar" || key == "artists" || key == "singer" || key == "artist"):
			if key == "ar" && row.source == "" {
				row.source = pocketNetease
			}
			if _, err = d.ReadToken(); err != nil {
				return err
			}
			var names []string
			for d.PeekKind() != ']' {
				if len(names) > 64 {
					return errPocketList
				}
				if d.PeekKind() == '"' {
					a, e := d.ReadToken()
					if e != nil {
						return e
					}
					names = append(names, a.String())
				} else {
					var a pocketArtist
					if err = json.UnmarshalDecode(d, &a, json.MatchCaseInsensitiveNames(true)); err != nil {
						return err
					}
					names = append(names, a.Name)
				}
			}
			if _, err = d.ReadToken(); err != nil {
				return err
			}
			row.set(key, strings.Join(names, " / "))
		default:
			if err = d.SkipValue(); err != nil {
				return err
			}
		}
	}
	_, err = d.ReadToken()
	return err
}
