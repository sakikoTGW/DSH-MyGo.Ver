package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type pocketCloudPublicList struct {
	ID, Name string
	Count    int
	Owned    bool
	Cover    string
}

func (l pocketCloudPublicList) URL() string {
	if !pocketNumber.MatchString(l.ID) {
		return ""
	}
	return "https://music.163.com/playlist?id=" + l.ID
}

var pocketCloudPicturePath = regexp.MustCompile(`^/[A-Za-z0-9_-]{22}(?:==)?/[1-9][0-9]{0,18}\.(?:jpe?g|png)$`)

// Accept only a public picture key and numeric image ID. Rebuild the URL
// so provider query strings, fragments and other cache metadata stay local.
func pocketCloudPictureURL(rawURL string) string {
	if rawURL == "" || len(rawURL) > 2048 {
		return ""
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil ||
		u.RawPath != "" || !pocketCloudPicturePath.MatchString(u.Path) {
		return ""
	}
	host := strings.ToLower(u.Host)
	switch host {
	case "p1.music.126.net", "p2.music.126.net", "p3.music.126.net", "p4.music.126.net":
		return "https://" + host + u.Path + "?param=96y96"
	}
	return ""
}

func pocketCloudImage(ctx context.Context, rawURL string) []byte {
	return pocketProviderClient().cloudImage(ctx, rawURL)
}

func (c pocketSourceClient) cloudImage(ctx context.Context, rawURL string) []byte {
	endpoint := pocketCloudPictureURL(rawURL)
	if endpoint == "" || ctx.Err() != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	r, err := c.get(ctx, endpoint)
	if err != nil {
		return nil
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK || r.ContentLength > maxPocketCover {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxPocketCover+1))
	if err != nil || len(data) > maxPocketCover || ctx.Err() != nil {
		return nil
	}
	// A small compressed file can still advertise a very large bitmap.
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (kind != "jpeg" && kind != "png") ||
		cfg.Width < 1 || cfg.Width > 256 || cfg.Height < 1 || cfg.Height > 256 {
		return nil
	}
	return data
}

// Only the chosen profile ID goes into a request. A sender's userid on a
// shared song or playlist does not identify a profile the user selected.
func pocketCloudProfileID(input string) (string, bool) {
	input = strings.TrimSpace(input)
	if pocketNumber.MatchString(input) {
		return input, true
	}
	raw := input
	if !strings.HasPrefix(strings.ToLower(input), "http") {
		raw = pocketShare.FindString(input)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Port() != "" {
		return "", false
	}
	switch strings.ToLower(u.Host) {
	case "music.163.com", "y.music.163.com", "m.music.163.com":
	default:
		return "", false
	}
	if strings.HasPrefix(u.Fragment, "/") {
		u, err = url.ParseRequestURI(u.Fragment)
		if err != nil {
			return "", false
		}
	}
	switch strings.TrimSuffix(u.Path, "/") {
	case "/user/home", "/m/user", "/m/user/home":
	default:
		return "", false
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(q["id"]) != 1 || !pocketNumber.MatchString(q.Get("id")) {
		return "", false
	}
	return q.Get("id"), true
}

func pocketCloudPublicLists(ctx context.Context, input string) ([]pocketCloudPublicList, error) {
	return pocketProviderClient().cloudPublicLists(ctx, input)
}

// Discovery is read-only. Preserve earlier pages with a warning if a later
// page fails. Only explicitly selected playlists need track detail requests.
func (c pocketSourceClient) cloudPublicLists(ctx context.Context, input string) ([]pocketCloudPublicList, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	uid, ok := pocketCloudProfileID(input)
	if !ok {
		return nil, errors.New("请输入网易云音乐用户 ID 或个人主页链接")
	}
	const pageSize = 50
	var lists []pocketCloudPublicList
	seen := make(map[int64]bool)
	for offset := 0; ; offset += pageSize {
		var page struct {
			Code     int
			More     bool
			Playlist []struct {
				ID, UserID          int64
				Name, CoverImgURL   string
				TrackCount, Privacy int
			}
		}
		endpoint := fmt.Sprintf("https://music.163.com/api/user/playlist?uid=%s&offset=%d&limit=%d", uid, offset, pageSize)
		err := c.metadata(ctx, endpoint, &page)
		if ctx.Err() == context.Canceled {
			return nil, context.Canceled
		}
		// The first page can contain one extra pinned favorites playlist.
		// Offset counts regular entries only, so always advance by pageSize.
		if err != nil || page.Code != 200 {
			if len(lists) > 0 {
				return lists, errors.New("只读到部分歌单，可重试或直接粘贴歌单链接")
			}
			return nil, errors.New("暂时无法读取公开歌单，请重试或导入本地清单")
		}
		before := len(seen)
		for _, item := range page.Playlist {
			id := strconv.FormatInt(item.ID, 10)
			if !pocketNumber.MatchString(id) || seen[item.ID] {
				continue
			}
			seen[item.ID] = true
			name := strings.TrimSpace(item.Name)
			if item.Privacy != 0 || item.TrackCount < 0 || !validPocketPlaylistName(name) {
				continue
			}
			lists = append(lists, pocketCloudPublicList{
				ID: id, Name: name, Count: item.TrackCount, Owned: strconv.FormatInt(item.UserID, 10) == uid,
				Cover: pocketCloudPictureURL(item.CoverImgURL),
			})
		}
		if !page.More {
			if len(lists) == 0 {
				return nil, errors.New("没有找到公开歌单，可粘贴歌单链接或导入本地清单")
			}
			return lists, nil
		}
		if len(seen) == before {
			break
		}
	}
	return lists, errors.New("未能读完所有歌单，可粘贴其他歌单链接导入")
}
