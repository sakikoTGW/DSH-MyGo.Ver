package app

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Search only the selected provider's public catalog. Candidates preserve
// provider order. Playback eligibility is checked again when resolving audio.
func (c pocketSourceClient) searchTracks(ctx context.Context, provider, keyword string) ([]pocketTrack, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	keyword = strings.TrimSpace(keyword)
	if keyword == "" || !utf8.ValidString(keyword) || strings.IndexFunc(keyword, unicode.IsControl) >= 0 {
		return nil, errPocketSource
	}
	var tracks []pocketTrack
	seen := make(map[string]bool)
	add := func(id, title string, artists []pocketArtist) {
		if strings.TrimSpace(title) == "" {
			return
		}
		t := pocketProviderTrack(provider, id, html.UnescapeString(title), html.UnescapeString(pocketArtists(artists)))
		if t.Artist == "" || seen[t.ID] || !validPocketTrack(t) {
			return
		}
		seen[t.ID] = true
		tracks = append(tracks, t)
	}
	switch provider {
	case pocketNetease:
		var response struct {
			Code   int
			Result *struct {
				Songs []struct {
					ID          int64
					Name        string
					Artists     []pocketArtist
					Fee, Status int
				}
			}
		}
		endpoint := "https://music.163.com/api/search/get/web?type=1&offset=0&limit=20&s=" + url.QueryEscape(keyword)
		if err := c.metadata(ctx, endpoint, &response); err != nil {
			return nil, err
		}
		if response.Code != 200 || response.Result == nil {
			return nil, errPocketUnavailable
		}
		for _, song := range response.Result.Songs {
			if song.Status >= 0 && (song.Fee == 0 || song.Fee == 8) {
				add(strconv.FormatInt(song.ID, 10), song.Name, song.Artists)
			}
		}
	case pocketQQ:
		songs, err := c.qqSearchSongs(ctx, keyword)
		if err != nil {
			return nil, err
		}
		for _, song := range songs {
			if song.Pay.Locked == 0 {
				add(song.Mid, song.fullTitle(), song.Singer)
			}
		}
	default:
		return nil, errPocketSource
	}
	return tracks, ctx.Err()
}

// QQ's desktop search accepts the query in a JSON POST. Keep the guest
// request on the same fixed HTTPS endpoint used by the metadata client.
func (c pocketSourceClient) qqSearchSongs(ctx context.Context, keyword string) ([]pocketQQSong, error) {
	payload, err := json.Marshal(map[string]any{
		"comm": map[string]string{"ct": "19", "cv": "1859", "uin": "0"},
		"req": map[string]any{
			"module": "music.search.SearchCgiService",
			"method": "DoSearchForQQMusicDesktop",
			"param":  map[string]any{"query": keyword, "search_type": 0, "grp": 1, "page_num": 1, "num_per_page": 50},
		},
	})
	if err != nil {
		return nil, errPocketSource
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://u.y.qq.com/cgi-bin/musicu.fcg", bytes.NewReader(payload))
	if err != nil {
		return nil, errPocketSource
	}
	req.Header.Set("Content-Type", "application/json")
	r, err := c.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errPocketNetwork
	}
	defer r.Body.Close()
	var reply struct {
		Code int
		Req  struct {
			Code int
			Data struct {
				Code int
				Body *struct {
					Song struct{ List []pocketQQSong }
				}
			}
		}
	}
	if r.StatusCode != http.StatusOK ||
		json.UnmarshalRead(r.Body, &reply, json.MatchCaseInsensitiveNames(true)) != nil ||
		reply.Code != 0 || reply.Req.Code != 0 || reply.Req.Data.Code != 0 || reply.Req.Data.Body == nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errPocketUnavailable
	}
	return reply.Req.Data.Body.Song.List, nil
}
