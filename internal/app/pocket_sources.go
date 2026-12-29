package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Keep stable provider IDs and public song pages, never cookies, expiring
// playback links or the temporary path of a buffered song.
type pocketTrack struct {
	ID, Title, Artist, Path, Source, URL string
}

const (
	pocketNetease = "网易云音乐"
	pocketQQ      = "QQ音乐"
)

var (
	errPocketSource      = errors.New("请选择本机 MP3、WAV、歌单文件或网易云音乐、QQ 音乐的分享链接")
	errPocketList        = errors.New("歌单为空、未公开或格式不受支持")
	errPocketPartial     = errors.New("平台返回的曲目不完整，请重试或导入本地清单")
	errPocketFields      = errors.New("曲名不能为空，曲名、歌手和文件路径不能包含无效字符")
	errPocketNetwork     = errors.New("暂时无法连接音乐平台，请稍后重试")
	errPocketUnavailable = errors.New("暂时无法播放这首歌")
	errPocketStaleMedia  = errors.New("播放链接失效")
	pocketNumber         = regexp.MustCompile(`^[1-9][0-9]{0,17}$`)
	pocketMid            = regexp.MustCompile(`^[a-zA-Z0-9]{10,20}$`)
	pocketShortToken     = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,80}$`)
	pocketShare          = regexp.MustCompile(`(?i)https?://[a-z0-9.-]+/[a-z0-9_~/.?&%#+=-]+`)
)

func pocketLocalTrack(path string) pocketTrack {
	path = filepath.Clean(path)
	title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return pocketTrack{
		ID:    fmt.Sprintf("local:%.16x", sha256.Sum256([]byte(strings.ToLower(path)))),
		Title: title, Path: path, Source: "本地",
	}
}

func pocketMetadataID(source, title, artist string) string {
	hash := sha256.Sum256([]byte(source + "\x00" + title + "\x00" + artist))
	return fmt.Sprintf("metadata:%.16x", hash)
}

// Validate records before storing and again after loading. No source may
// smuggle a private path or an arbitrary browser destination under another ID.
func validPocketTrack(t pocketTrack) bool {
	if strings.TrimSpace(t.Title) == "" {
		return false
	}
	for _, s := range []string{t.Title, t.Artist, t.Path} {
		if !utf8.ValidString(s) || strings.IndexFunc(s, unicode.IsControl) >= 0 {
			return false
		}
	}
	if t.Path != "" {
		return t.Source == "本地" && t.URL == "" && pocketLocalPath(t.Path) && filepath.Clean(t.Path) == t.Path &&
			pocketAudioFile(t.Path) && pocketLocalTrack(t.Path).ID == t.ID
	}
	if t.URL == "" {
		return (t.Source == "清单" || t.Source == pocketNetease || t.Source == pocketQQ) &&
			pocketMetadataID(t.Source, t.Title, t.Artist) == t.ID
	}
	return pocketTrackURL(t) == t.URL && (t.Source == pocketNetease && (strings.HasPrefix(t.ID, "netease:") || t.isProgram()) ||
		t.Source == pocketQQ && strings.HasPrefix(t.ID, "qq:"))
}

// Reconstruct the page from a validated ID even when an imported playlist
// supplied a URL. No file, remote command or arbitrary website is forwarded.
func pocketTrackURL(track pocketTrack) string {
	kind, id, _ := strings.Cut(track.ID, ":")
	switch {
	case kind == "program":
		if episode, _, ok := pocketProgramIDs(track.ID); ok {
			return "https://music.163.com/program?id=" + episode
		}
	case kind == "netease" && pocketNumber.MatchString(id):
		return "https://music.163.com/song?id=" + id
	case kind == "qq" && pocketMid.MatchString(id):
		return "https://y.qq.com/n/ryqq/songDetail/" + id
	}
	return ""
}

func pocketProviderTrack(source, id, title, artist string) pocketTrack {
	prefix := "netease:"
	if source == pocketQQ {
		prefix = "qq:"
	}
	t := pocketTrack{ID: prefix + id, Source: source, Title: strings.TrimSpace(title), Artist: strings.TrimSpace(artist)}
	t.URL = pocketTrackURL(t)
	if t.URL == "" {
		return pocketTrack{}
	}
	if t.Title == "" {
		t.Title = source + " · " + id
	}
	return t
}

func importPocketSource(ctx context.Context, input string) ([]pocketTrack, error) {
	tracks, _, _, err := importPocketNamedSource(ctx, input)
	return tracks, err
}

func importPocketNamedSource(ctx context.Context, input string) (tracks []pocketTrack, name, sourceID string, err error) {
	if err := ctx.Err(); err != nil {
		return nil, "", "", err
	}
	input = strings.TrimSpace(input)
	if filepath.IsAbs(input) {
		if !pocketLocalPath(input) {
			return nil, "", "", errPocketSource
		}
		if pocketAudioFile(input) {
			tracks = []pocketTrack{pocketLocalTrack(input)}
		} else {
			tracks, err = readPocketExport(input)
			name = strings.TrimSpace(strings.TrimSuffix(filepath.Base(input), filepath.Ext(input)))
			if !validPocketPlaylistName(name) {
				name = "本地歌单"
			}
		}
	} else {
		tracks, name, sourceID, err = pocketProviderClient().importNamedShare(ctx, pocketShare.FindString(input))
	}
	if err != nil {
		return nil, "", "", err
	}
	seen := make(map[string]bool, len(tracks))
	result := tracks[:0]
	for _, t := range tracks {
		if err := ctx.Err(); err != nil {
			return nil, "", "", err
		}
		if t.ID == "" || seen[t.ID] {
			continue
		}
		if !validPocketTrack(t) {
			return nil, "", "", errPocketFields
		}
		seen[t.ID] = true
		result = append(result, t)
	}
	if len(result) == 0 {
		return nil, "", "", errPocketList
	}
	if err := ctx.Err(); err != nil {
		return nil, "", "", err
	}
	return result, name, sourceID, nil
}

func pocketLocalPath(path string) bool {
	if !filepath.IsAbs(path) || !utf8.ValidString(path) || strings.ContainsRune(path, 0) {
		return false
	}
	vol := filepath.VolumeName(path)
	return (vol == "" || len(vol) == 2 && vol[1] == ':') && !strings.Contains(path[len(vol):], ":")
}

// All providers are accessed as a guest.
// Every redirect is examined before issuing another request.
type pocketSourceClient struct {
	*http.Client
	resolveMissing bool
}

func pocketProviderClient() pocketSourceClient {
	return pocketSourceClient{Client: &http.Client{
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c pocketSourceClient) get(ctx context.Context, endpoint string) (*http.Response, error) {
	return c.getRange(ctx, endpoint, "")
}

func (c pocketSourceClient) getRange(ctx context.Context, endpoint, byteRange string) (*http.Response, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil || req.URL.Scheme != "https" || req.URL.User != nil || req.URL.Port() != "" {
		return nil, errPocketSource
	}
	switch host := req.URL.Host; host {
	case "api.bugpk.com":
		if !c.resolveMissing || req.URL.Path != "/api/163_music" || req.URL.RawPath != "" || byteRange != "" {
			return nil, errPocketSource
		}
	case "music.163.com", "u.y.qq.com", "163cn.tv", "c6.y.qq.com", "c.y.qq.com", "aqqmusic.tc.qq.com", "y.gtimg.cn":
	default:
		if !strings.HasSuffix(host, ".music.126.net") && !strings.HasSuffix(host, ".stream.qqmusic.qq.com") {
			return nil, errPocketSource
		}
	}
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
		req.Header.Set("Accept-Encoding", "identity")
	}
	resp, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// HTTP errors can contain a signed playback URL.
		return nil, errPocketNetwork
	}
	return resp, nil
}

type pocketShareRef struct {
	source, id string
	playlist   bool
}

func parsePocketShare(u *url.URL) (pocketShareRef, bool) {
	if u == nil || u.User != nil || u.Port() != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return pocketShareRef{}, false
	}
	if strings.HasPrefix(u.Fragment, "/") {
		if page, err := url.ParseRequestURI(u.Fragment); err == nil {
			u = &url.URL{Host: u.Host, Path: page.Path, RawQuery: page.RawQuery}
		}
	}
	path := strings.ToLower(strings.TrimSuffix(u.Path, "/"))
	q := u.Query()
	ref := pocketShareRef{id: q.Get("id")}
	switch strings.ToLower(u.Host) {
	case "music.163.com", "y.music.163.com", "m.music.163.com":
		ref.source = pocketNetease
		switch path {
		case "/playlist", "/m/playlist", "/my/m/music/playlist":
			ref.playlist = true
		case "/song", "/m/song":
		default:
			return pocketShareRef{}, false
		}
	case "y.qq.com", "i.y.qq.com", "i2.y.qq.com", "m.y.qq.com", "qqmusic.qq.com":
		ref.source = pocketQQ
		switch {
		case strings.Contains(path, "/playlist/"), strings.Contains(path, "/songdetail/"):
			ref.playlist = strings.Contains(path, "/playlist/")
			ref.id = filepath.Base(strings.TrimSuffix(u.Path, "/"))
		case strings.HasSuffix(path, "/taoge.html"), strings.HasSuffix(path, "/playlist.html"):
			ref.playlist = true
			if ref.id == "" {
				ref.id = q.Get("disstid")
			}
		case strings.HasSuffix(path, "/song.html"), strings.HasSuffix(path, "/songdetail.html"):
			ref.id = q.Get("songmid")
			if ref.id == "" {
				ref.id = q.Get("songMid")
			}
		default:
			return pocketShareRef{}, false
		}
	default:
		return pocketShareRef{}, false
	}
	if ref.source == pocketQQ && !ref.playlist {
		return ref, pocketMid.MatchString(ref.id)
	}
	return ref, pocketNumber.MatchString(ref.id)
}

func (c pocketSourceClient) importShare(ctx context.Context, raw string) ([]pocketTrack, error) {
	tracks, _, _, err := c.importNamedShare(ctx, raw)
	return tracks, err
}

func (c pocketSourceClient) importNamedShare(ctx context.Context, raw string) (tracks []pocketTrack, name, sourceID string, err error) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Port() != "" {
		return nil, "", "", errPocketSource
	}
	// Forward only the short-link token. Ignore other parameters such as
	// the sender's ID, device type and campaign tracking.
	var short string
	switch u.Host {
	case "163cn.tv", "www.163cn.tv":
		if token := strings.TrimPrefix(u.Path, "/"); pocketShortToken.MatchString(token) {
			short = "https://163cn.tv/" + token
		}
	case "c6.y.qq.com", "c.y.qq.com":
		if u.Path == "/base/fcgi-bin/u" && pocketShortToken.MatchString(u.Query().Get("__")) {
			short = "https://" + u.Host + u.Path + "?__=" + url.QueryEscape(u.Query().Get("__"))
		}
	}
	if short != "" {
		resp, err := c.get(ctx, short)
		if err != nil {
			return nil, "", "", err
		}
		resp.Body.Close()
		u, err = resp.Location()
		if err != nil {
			return nil, "", "", errPocketList
		}
	}
	ref, ok := parsePocketShare(u)
	if !ok {
		return nil, "", "", errPocketSource
	}
	if ref.source == pocketNetease {
		tracks, name, err = c.neteaseTracks(ctx, ref)
		sourceID = "netease:" + ref.id
	} else {
		tracks, name, err = c.qqTracks(ctx, ref)
		sourceID = "qq:" + ref.id
	}
	if err != nil || !ref.playlist {
		return tracks, "", "", err
	}
	name = strings.TrimSpace(name)
	if !validPocketPlaylistName(name) {
		name = ref.source + " · " + ref.id
	}
	return tracks, name, sourceID, nil
}

// The caller owns the cleanup function until the player closes or replaces
// this track. Stream to disk, not a byte slice or an unbounded media cache.
func resolvePocketTrack(ctx context.Context, track pocketTrack, dir string) (string, func(), error) {
	return pocketPlaybackClient().resolve(ctx, track, dir)
}

func (c pocketSourceClient) resolve(ctx context.Context, track pocketTrack, dir string) (string, func(), error) {
	return c.resolveTrack(ctx, &track, dir, false)
}

func (c pocketSourceClient) resolveTrack(ctx context.Context, track *pocketTrack, dir string, alternate bool) (string, func(), error) {
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if track.Path != "" && pocketAudioFile(track.Path) && pocketLocalPath(track.Path) {
		return track.Path, func() {}, nil
	}
	if pocketTrackURL(*track) == "" {
		return "", nil, errPocketUnavailable
	}
	source, id, _ := strings.Cut(track.ID, ":")
	if source == "program" {
		return c.resolveProgram(ctx, *track, dir)
	}
	var endpoint string
	var err error
	if source == "netease" {
		endpoint, err = c.neteaseMedia(ctx, id)
	} else {
		endpoint, err = c.qqMedia(ctx, track, alternate)
	}
	var path string
	var cleanup func()
	if err == nil {
		path, cleanup, err = c.bufferMedia(ctx, endpoint, dir, 0)
	}
	// Pay for a second lookup only after a broken public link or transfer.
	// An explicit denial or unsafe redirect never triggers another attempt.
	if source == "netease" && (err == errPocketStaleMedia || err == errPocketNetwork) {
		var size int64
		endpoint, size, err = c.cloudPlayerMedia(ctx, id)
		if err == nil {
			path, cleanup, err = c.bufferMedia(ctx, endpoint, dir, size)
		}
	}
	if err == errPocketStaleMedia {
		err = errPocketUnavailable
	}
	return path, cleanup, err
}

func pocketTemporaryStatus(code int) bool {
	return code == http.StatusRequestTimeout || code == http.StatusTooManyRequests || code >= 500 && code < 600
}

func (c pocketSourceClient) bufferMedia(ctx context.Context, endpoint, dir string, expected int64) (string, func(), error) {
	r, err := c.get(ctx, endpoint)
	if err != nil {
		return "", nil, err
	}
	defer r.Body.Close()
	if pocketTemporaryStatus(r.StatusCode) {
		return "", nil, errPocketNetwork
	}
	if r.StatusCode == http.StatusNotFound {
		return "", nil, errPocketStaleMedia
	}
	if r.StatusCode != http.StatusOK {
		return "", nil, errPocketUnavailable
	}
	if mime := strings.ToLower(r.Header.Get("Content-Type")); strings.HasPrefix(mime, "text/") || strings.HasPrefix(mime, "application/json") {
		return "", nil, errPocketStaleMedia
	}
	if expected > 0 && r.ContentLength > 0 && r.ContentLength != expected {
		return "", nil, errPocketUnavailable
	}
	// Check the signature before writing any content. The HTTP client's
	// request timeout covers the whole copy, including chunked responses.
	var header [3]byte
	if _, err := io.ReadFull(r.Body, header[:]); err != nil ||
		(string(header[:]) != "ID3" && !(header[0] == 0xff && header[1]&0xe6 == 0xe2)) {
		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}
		return "", nil, errPocketStaleMedia
	}
	if dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", nil, err
		}
		st, err := os.Lstat(dir)
		if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return "", nil, errPocketSource
		}
	}
	f, err := os.CreateTemp(dir, "pocket-play-*.mp3")
	if err != nil {
		return "", nil, err
	}
	path := f.Name()
	cleanup := func() { _ = os.Remove(path) }
	src := io.MultiReader(bytes.NewReader(header[:]), r.Body)
	if expected > 0 {
		src = io.LimitReader(src, expected+1)
	}
	n, err := io.Copy(f, src)
	closeErr := f.Close()
	if err != nil || closeErr != nil || (r.ContentLength > 0 && n != r.ContentLength) ||
		(expected > 0 && n != expected) || ctx.Err() != nil {
		cleanup()
		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}
		var diskErr *os.PathError
		if closeErr != nil || errors.As(err, &diskErr) {
			return "", nil, errPocketUnavailable
		}
		return "", nil, errPocketStaleMedia
	}
	return path, cleanup, nil
}
