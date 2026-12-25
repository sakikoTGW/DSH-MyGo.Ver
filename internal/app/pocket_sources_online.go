package app

import (
	"context"
	"encoding/json/v2"
	"errors"
	"html"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// Catalog clients only contact the selected platform. Playback clients
// can also resolve a missing recording by its public song ID.
func (c pocketSourceClient) metadata(ctx context.Context, endpoint string, result any) error {
	resp, err := c.get(ctx, endpoint)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if pocketTemporaryStatus(resp.StatusCode) {
		return errPocketNetwork
	}
	if resp.StatusCode != http.StatusOK {
		return errPocketList
	}
	// Decode directly from this request's stream. The client timeout starts
	// afresh on every page, and the caller may cancel the entire import.
	if err = json.UnmarshalRead(resp.Body, result, json.MatchCaseInsensitiveNames(true)); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return errPocketNetwork
		}
		return errPocketList
	}
	return ctx.Err()
}

type pocketArtist struct{ Name string }

func pocketArtists(artists []pocketArtist) string {
	names := make([]string, 0, len(artists))
	for _, a := range artists {
		if a.Name != "" {
			names = append(names, a.Name)
		}
	}
	return strings.Join(names, " / ")
}

type pocketCloudSong struct {
	ID          int64
	Name        string
	Ar, Artists []pocketArtist
}

func (s pocketCloudSong) track() pocketTrack {
	artists := s.Ar
	if len(artists) == 0 {
		artists = s.Artists
	}
	return pocketProviderTrack(pocketNetease, strconv.FormatInt(s.ID, 10), s.Name, pocketArtists(artists))
}

// A playlist's advertised count can lag behind changes. The ordered ID
// list is authoritative and can be queued before fetching song metadata.
func (c pocketSourceClient) cloudPlaylistIndex(ctx context.Context, id string) ([]pocketTrack, string, error) {
	if !pocketNumber.MatchString(id) {
		return nil, "", errPocketSource
	}
	var reply struct {
		Code     int
		Playlist struct {
			Name     string
			TrackIDs []struct{ ID int64 }
		}
	}
	endpoint := "https://music.163.com/api/v6/playlist/detail?id=" + id + "&n=0&s=0"
	if err := c.metadata(ctx, endpoint, &reply); err != nil {
		return nil, "", err
	}
	list := reply.Playlist
	if reply.Code != 200 || len(list.TrackIDs) == 0 {
		return nil, "", errPocketList
	}
	tracks := make([]pocketTrack, len(list.TrackIDs))
	for i, entry := range list.TrackIDs {
		id := strconv.FormatInt(entry.ID, 10)
		if !pocketNumber.MatchString(id) {
			return nil, "", errPocketList
		}
		tracks[i].ID = "netease:" + id
	}
	name := strings.TrimSpace(list.Name)
	if !validPocketPlaylistName(name) {
		name = pocketNetease + " · " + id
	}
	return tracks, name, nil
}

func (c pocketSourceClient) cloudSongDetails(ctx context.Context, ids []string) ([]pocketTrack, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if !pocketNumber.MatchString(id) {
			return nil, errPocketSource
		}
	}
	fetch := func(batch []string) (map[string]pocketTrack, error) {
		var reply struct {
			Code  int
			Songs []pocketCloudSong
		}
		endpoint := "https://music.163.com/api/song/detail?ids=" + url.QueryEscape("["+strings.Join(batch, ",")+"]")
		if err := c.metadata(ctx, endpoint, &reply); err != nil {
			return nil, err
		}
		if reply.Code != 200 {
			return nil, errPocketList
		}
		byID := make(map[string]pocketTrack, len(batch))
		for _, song := range reply.Songs {
			if strings.TrimSpace(song.Name) == "" {
				continue
			}
			if t := song.track(); validPocketTrack(t) {
				byID[strconv.FormatInt(song.ID, 10)] = t
			}
		}
		return byID, nil
	}
	tracks := make([]pocketTrack, 0, len(ids))
	for len(ids) > 0 {
		batch := ids[:min(100, len(ids))]
		byID, err := fetch(batch)
		if err != nil {
			return nil, err
		}
		for _, id := range batch {
			t, ok := byID[id]
			if !ok {
				// Retry only missing rows on the same public endpoint.
				// An unavailable recording still has a stable public page.
				if len(batch) > 1 {
					single, _ := fetch([]string{id})
					if err := ctx.Err(); err != nil {
						return nil, err
					}
					t = single[id]
				}
				if t.ID == "" {
					t = pocketProviderTrack(pocketNetease, id, id, "")
				}
				byID[id] = t
			}
			tracks = append(tracks, t)
		}
		ids = ids[len(batch):]
	}
	return tracks, nil
}

func (c pocketSourceClient) neteaseTracks(ctx context.Context, ref pocketShareRef) ([]pocketTrack, string, error) {
	ids := []string{ref.id}
	var name string
	if ref.playlist {
		index, title, err := c.cloudPlaylistIndex(ctx, ref.id)
		if err != nil {
			return nil, "", err
		}
		name = title
		ids = make([]string, len(index))
		for i, track := range index {
			ids[i] = strings.TrimPrefix(track.ID, "netease:")
		}
	}
	tracks, err := c.cloudSongDetails(ctx, ids)
	if err != nil {
		return nil, "", err
	}
	return tracks, name, nil
}

// Both NetEase routes must point directly to a public MP3 on its audio CDN.
// No redirect from the CDN itself is followed.
func pocketCloudMP3(u *url.URL) string {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil ||
		!strings.HasSuffix(u.Host, ".music.126.net") || strings.HasPrefix(u.Host, ".") || u.Port() != "" ||
		u.Fragment != "" || u.RawPath != "" ||
		!strings.HasSuffix(u.Path, ".mp3") || path.Clean(u.Path) != u.Path || strings.Contains(u.Path, "\\") {
		return ""
	}
	u.Scheme = "https"
	return u.String()
}

func (c pocketSourceClient) neteaseMedia(ctx context.Context, id string) (string, error) {
	media, err := c.cloudOuterMedia(ctx, id)
	if err == errPocketMissingOuter {
		return "", errPocketStaleMedia
	}
	return media, err
}

var errPocketMissingOuter = errors.New("网易云外链未提供这首歌")

func (c pocketSourceClient) cloudOuterMedia(ctx context.Context, id string) (string, error) {
	if !pocketNumber.MatchString(id) {
		return "", errPocketSource
	}
	r, err := c.get(ctx, "https://music.163.com/song/media/outer/url?id="+id+".mp3")
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	if r.StatusCode == http.StatusNotFound {
		return "", errPocketMissingOuter
	}
	if pocketTemporaryStatus(r.StatusCode) {
		return "", errPocketNetwork
	}
	if r.StatusCode == http.StatusOK {
		return "", errPocketStaleMedia
	}
	u, err := r.Location()
	if err != nil || r.StatusCode/100 != 3 {
		return "", errPocketUnavailable
	}
	if u.Host == "music.163.com" && u.User == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Path == "/404" {
		return "", errPocketMissingOuter
	}
	media := pocketCloudMP3(u)
	if media == "" {
		return "", errPocketUnavailable
	}
	return media, nil
}

type pocketCloudTrial struct {
	ResConsumable, UserConsumable bool
	CannotListenReason            int
}

type pocketCloudMedia struct {
	ID, Size, Time                             int64
	Code, Fee, Payed                           int
	URL, Type, EncodeType                      string
	FreeTrialInfo                              *struct{}
	FreeTrialPrivilege, FreeTimeTrialPrivilege pocketCloudTrial
}

func (c pocketSourceClient) cloudPlayerRows(ctx context.Context, ids []string) ([]pocketCloudMedia, error) {
	for _, id := range ids {
		if !pocketNumber.MatchString(id) {
			return nil, errPocketSource
		}
	}
	var reply struct {
		Code int
		Data []pocketCloudMedia
	}
	endpoint := "https://music.163.com/api/song/enhance/player/url?ids=" + url.QueryEscape("["+strings.Join(ids, ",")+"]") + "&br=128000"
	if err := c.metadata(ctx, endpoint, &reply); err != nil {
		return nil, err
	}
	if pocketTemporaryStatus(reply.Code) {
		return nil, errPocketNetwork
	}
	if reply.Code != 200 {
		return nil, errPocketList
	}
	return reply.Data, nil
}

// A successful per-song status can still be a restricted preview.
func (song pocketCloudMedia) restricted() bool {
	return (song.Fee != 0 && song.Fee != 8) || song.Payed != 0 || song.FreeTrialInfo != nil ||
		song.FreeTrialPrivilege != (pocketCloudTrial{}) || song.FreeTimeTrialPrivilege != (pocketCloudTrial{})
}

func (song pocketCloudMedia) endpoint() string {
	if song.Code != 200 || song.Time <= 0 || song.Size <= 0 || song.Type != "mp3" ||
		(song.EncodeType != "" && song.EncodeType != "mp3") || song.restricted() {
		return ""
	}
	u, err := url.Parse(song.URL)
	if err != nil {
		return ""
	}
	return pocketCloudMP3(u)
}

// Both playback and inspection require a complete matching recording.
func (c pocketSourceClient) cloudPlayerMedia(ctx context.Context, id string) (string, int64, error) {
	rows, err := c.cloudPlayerRows(ctx, []string{id})
	if err != nil {
		if errors.Is(err, errPocketList) {
			err = errPocketUnavailable
		}
		return "", 0, err
	}
	if len(rows) != 1 || strconv.FormatInt(rows[0].ID, 10) != id {
		return "", 0, errPocketUnavailable
	}
	song := rows[0]
	if pocketTemporaryStatus(song.Code) {
		return "", 0, errPocketNetwork
	}
	media := song.endpoint()
	if media == "" {
		if c.canResolveMissing(song) {
			return c.resolveCloudMP3(ctx, id)
		}
		return "", 0, errPocketUnavailable
	}
	return media, song.Size, nil
}

type pocketQQSong struct {
	Mid, Name, Title string
	Album            struct{ Mid string }
	Singer           []pocketArtist
	File             struct {
		Media string `json:"media_mid"`
	}
	Pay struct {
		Locked int `json:"pay_play"`
	}
}

// QQ may put the version only in title, with the same name for a studio
// recording, live performance and remix.
func (s pocketQQSong) fullTitle() string {
	if strings.TrimSpace(s.Title) != "" {
		return s.Title
	}
	return s.Name
}

func (s pocketQQSong) track() pocketTrack {
	return pocketProviderTrack(pocketQQ, s.Mid, html.UnescapeString(s.fullTitle()), html.UnescapeString(pocketArtists(s.Singer)))
}

type pocketQQData struct {
	Code       int
	Total      int `json:"total_song_num"`
	DirInfo    struct{ Title string }
	Songlist   []pocketQQSong
	Track      pocketQQSong `json:"track_info"`
	Sip        []string
	Midurlinfo []struct {
		Result int
		Purl   string
	}
}

func (c pocketSourceClient) qq(ctx context.Context, module, method string, params map[string]any) (pocketQQData, error) {
	payload, err := json.Marshal(map[string]any{"req_0": map[string]any{"module": module, "method": method, "param": params}})
	if err != nil {
		return pocketQQData{}, err
	}
	var response struct {
		Code    int
		Request struct {
			Code int
			Data pocketQQData
		} `json:"req_0"`
	}
	endpoint := "https://u.y.qq.com/cgi-bin/musicu.fcg?data=" + url.QueryEscape(string(payload))
	if err := c.metadata(ctx, endpoint, &response); err != nil {
		return pocketQQData{}, err
	}
	if response.Code != 0 || response.Request.Code != 0 || response.Request.Data.Code != 0 {
		return pocketQQData{}, errPocketList
	}
	return response.Request.Data, nil
}

func (c pocketSourceClient) qqSong(ctx context.Context, id string) (pocketQQSong, error) {
	data, err := c.qq(ctx, "music.pf_song_detail_svr", "get_song_detail_yqq", map[string]any{"song_mid": id})
	if err != nil {
		return pocketQQSong{}, err
	}
	if data.Track.Mid != id {
		return pocketQQSong{}, errPocketList
	}
	return data.Track, nil
}

func (c pocketSourceClient) qqTracks(ctx context.Context, ref pocketShareRef) ([]pocketTrack, string, error) {
	if !ref.playlist {
		song, err := c.qqSong(ctx, ref.id)
		if err != nil {
			return nil, "", err
		}
		return []pocketTrack{song.track()}, "", nil
	}
	id, _ := strconv.ParseInt(ref.id, 10, 64)
	var result []pocketTrack
	var name string
	var total int
	seen := make(map[string]bool)
	// Request the playlist title along with page one, then only songs.
	onlySong := 0
	for {
		page, err := c.qq(ctx, "music.srfDissInfo.DissInfo", "CgiGetDiss", map[string]any{
			"disstid": id, "song_begin": len(result), "song_num": 100, "onlysong": onlySong,
		})
		if err != nil {
			return nil, "", err
		}
		if onlySong == 0 {
			name = page.DirInfo.Title
			total = page.Total
			onlySong = 1
		}
		if total < 1 {
			return nil, "", errPocketList
		}
		if page.Total != total || len(page.Songlist) == 0 || len(page.Songlist) > total-len(result) {
			return nil, "", errPocketPartial
		}
		before := len(seen)
		for _, song := range page.Songlist {
			if !pocketMid.MatchString(song.Mid) {
				return nil, "", errPocketList
			}
			seen[song.Mid] = true
			result = append(result, song.track())
		}
		// A provider can repeat a full page even when song_begin advanced.
		// Never report a repeated page as the missing tail of the playlist.
		if len(seen) == before {
			return nil, "", errPocketPartial
		}
		if len(result) == total {
			return result, name, nil
		}
	}
}

func (c pocketSourceClient) qqMedia(ctx context.Context, track *pocketTrack, alternate bool) (string, error) {
	id := strings.TrimPrefix(track.ID, "qq:")
	song, err := c.qqSong(ctx, id)
	if err != nil {
		return "", err
	}
	// The detail request is already required for playback. An explicit
	// selection owns its MID, whereas a replacement must still match even
	// when the search result omitted the version or came from a saved ID.
	detail := song.track()
	if alternate && !pocketSameVersion(pocketSongName(track.Title), pocketCredits(track.Artist), detail) {
		return "", errPocketUnavailable
	}
	if validPocketTrack(detail) && strings.TrimSpace(song.fullTitle()) != "" {
		track.Title = detail.Title
		if detail.Artist != "" {
			track.Artist = detail.Artist
		}
	}
	if song.Pay.Locked != 0 {
		return "", errPocketUnavailable
	}
	if !pocketMid.MatchString(song.File.Media) {
		return "", errPocketList
	}
	filename := "M500" + song.File.Media + ".mp3"
	data, err := c.qq(ctx, "vkey.GetVkeyServer", "CgiGetVkey", map[string]any{
		"guid": "0", "uin": "0", "loginflag": 0, "platform": "20",
		"songmid": []string{id}, "filename": []string{filename}, "songtype": []int{0},
	})
	if err != nil {
		return "", err
	}
	if len(data.Midurlinfo) != 1 || data.Midurlinfo[0].Result != 0 {
		return "", errPocketList
	}
	media, err := url.Parse(data.Midurlinfo[0].Purl)
	if err != nil || media.Host != "" || media.Scheme != "" || media.Path != filename || media.RawQuery == "" {
		return "", errPocketList
	}
	for _, base := range data.Sip {
		u, err := url.Parse(base)
		if err == nil && (u.Host == "aqqmusic.tc.qq.com" || strings.HasSuffix(u.Host, ".stream.qqmusic.qq.com")) && u.User == nil {
			return "https://" + u.Host + "/" + filename + "?" + media.RawQuery, nil
		}
	}
	return "", errPocketList
}
