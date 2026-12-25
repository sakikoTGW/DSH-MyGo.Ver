package app

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPocketSourceLimits(t *testing.T) {
	tr := pocketProviderTrack(pocketNetease, "123", "清晨", "甲")
	if !validPocketTrack(tr) {
		t.Fatal(tr)
	}
	for _, mutate := range []func(*pocketTrack){
		func(t *pocketTrack) { t.URL = "https://example.com/" },
		func(t *pocketTrack) { t.ID = "netease:123?unsafe=1" },
		func(t *pocketTrack) { t.Source = pocketQQ },
		func(t *pocketTrack) { t.Path = "private.mp3" },
		func(t *pocketTrack) { t.Title = "bad\r\nrow" },
		func(t *pocketTrack) { t.Title = "  " },
		func(t *pocketTrack) { t.Artist = "bad\x00name" },
		func(t *pocketTrack) { t.Artist = "\xff" },
	} {
		bad := tr
		mutate(&bad)
		if validPocketTrack(bad) {
			t.Fatal("accepted unsafe record", bad)
		}
	}
	path := filepath.Join(t.TempDir(), "list.txt")
	const count = 1205
	long := strings.Repeat("合", 100)
	var body strings.Builder
	for i := range count {
		fmt.Fprintf(&body, "%d%s - %s\n", i, long, long)
	}
	if err := os.WriteFile(path, []byte(body.String()), 0600); err != nil {
		t.Fatal(err)
	}
	tracks, err := importPocketSource(t.Context(), path)
	if err != nil || len(tracks) != count || tracks[count-1].Title != "1204"+long || tracks[count-1].Artist != long {
		t.Fatal(len(tracks), err)
	}
}

// Run with MYGO_TEST_POCKET_MEMORY=<format> in a fresh process. The total
// heap allocations also bound live Go bytes for this import. They exclude
// the test fixture and do not measure process/GPU memory.
func TestPocketSourceMemory(t *testing.T) {
	const sampleSize = 1000
	ext := os.Getenv("MYGO_TEST_POCKET_MEMORY")
	var row string
	switch ext {
	case "m3u8":
		row = "track-%d.mp3\n"
	case "csv":
		row = "曲目 %d,演唱者,网易云音乐,%[1]d\n"
	case "json":
		row = `{"id":%d,"name":"曲目 %[1]d","ar":[{"name":"甲"},{"name":"乙"}]}`
	default:
		t.Skip("select m3u8, csv or json")
	}
	path := filepath.Join(t.TempDir(), "list."+ext)
	var fixture strings.Builder
	if ext == "json" {
		fixture.WriteString("[")
	}
	if ext == "csv" {
		fixture.WriteString("歌名,歌手,平台,歌曲ID\n")
	}
	for i := 1; i <= sampleSize; i++ {
		if ext == "json" && i > 1 {
			fixture.WriteString(",")
		}
		fmt.Fprintf(&fixture, row, i)
	}
	if ext == "json" {
		fixture.WriteString("]")
	}
	if err := os.WriteFile(path, []byte(fixture.String()), 0600); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	tracks, err := importPocketSource(t.Context(), path)
	runtime.ReadMemStats(&after)
	if err != nil || len(tracks) != sampleSize {
		t.Fatal(err, len(tracks))
	}
	t.Logf("%d %s tracks, %d total allocated bytes, %d new heap bytes", len(tracks), ext, after.TotalAlloc-before.TotalAlloc, int64(after.HeapAlloc)-int64(before.HeapAlloc))
}

func TestPocketSourceExports(t *testing.T) {
	dir := t.TempDir()
	for _, tt := range []struct {
		name, body          string
		wantTitles, wantIDs []string
	}{
		{"音乐.m3u8", "\ufeff#EXTM3U\r\n#EXTINF:12,演唱者 - 日出\r\nA.mp3\r\nA.mp3\nB.WAV\nhttps://music.163.com/song?id=42&userid=12345\nhttps://example.com/evil.mp3\n", []string{"日出", "B", "网易云音乐 · 42"}, []string{"local:", "local:", "netease:42"}},
		{"喜欢.csv", "\ufeff歌名,歌手,平台,歌曲ID\n海面,我,网易云音乐,123\n夜色,你,QQ音乐,0048yONg1OiVyU\n星空,合唱,,\n", []string{"海面", "夜色", "星空"}, []string{"netease:123", "qq:0048yONg1OiVyU", "metadata:"}},
		{"网易云.json", `{"playlist":{"tracks":[{"id":123,"name":"清晨","ar":[{"name":"甲"},{"name":"乙"}]}]}}`, []string{"清晨"}, []string{"netease:123"}},
		{"QQ.json", `{"trackList":[{"songName":"山谷","singerName":"甲","songMid":"0048yONg1OiVyU"}]}`, []string{"山谷"}, []string{"qq:0048yONg1OiVyU"}},
		{"listen1.json", `[{"title":"合奏","artist":"小提琴","id":"netrack_421"},{"title":"原曲","id":"qqtrack_0048yONg1OiVyU"}]`, []string{"合奏", "原曲"}, []string{"netease:421", "qq:0048yONg1OiVyU"}},
		{"曲目.txt", "海风 - 小琴\n晨曲 - 太白", []string{"海风", "晨曲"}, []string{"metadata:", "metadata:"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(dir, tt.name)
			if err := os.WriteFile(path, []byte(tt.body), 0600); err != nil {
				t.Fatal(err)
			}
			tracks, err := importPocketSource(t.Context(), path)
			if err != nil || len(tracks) != len(tt.wantTitles) {
				t.Fatal(tracks, err)
			}
			for i, s := range tracks {
				if s.Title != tt.wantTitles[i] || !strings.HasPrefix(s.ID, tt.wantIDs[i]) || strings.Contains(s.URL, "userid") {
					t.Fatal(s)
				}
				if strings.HasPrefix(s.ID, "local:") && filepath.Dir(s.Path) != dir {
					t.Fatal(s.Path)
				}
			}
		})
	}
}

func TestPocketSourceLinks(t *testing.T) {
	for raw, want := range map[string]pocketShareRef{
		"分享一个歌单 https://music.163.com/#/playlist?id=3778678&userid=1 （来自网易云音乐）": {pocketNetease, "3778678", true},
		"https://y.music.163.com/m/song?id=1234":                   {pocketNetease, "1234", false},
		"https://y.qq.com/n/ryqq/playlist/6684827083":              {pocketQQ, "6684827083", true},
		"https://i2.y.qq.com/n3/m/share/details/taoge.html?id=123": {pocketQQ, "123", true},
		"https://y.qq.com/n/ryqq/songDetail/0048yONg1OiVyU":        {pocketQQ, "0048yONg1OiVyU", false},
	} {
		u, err := url.Parse(pocketShare.FindString(raw))
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := parsePocketShare(u); !ok || got != want {
			t.Fatal(raw, got)
		}
	}
	for _, raw := range []string{"https://music.163.com.evil.invalid/song?id=3", "https://music.163.com:9000/song?id=4", "https://127.0.0.1/song?id=6", "https://music.163.com/playlist?id=3%2F4", "file://server/song.mp3", "https://example.com/file.mp3"} {
		if _, err := importPocketSource(t.Context(), raw); err == nil {
			t.Fatal(raw)
		}
	}
	if u := pocketTrackURL(pocketTrack{ID: "qq:xyz/../../", URL: "file:///wrong"}); u != "" {
		t.Fatal(u)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := importPocketSource(ctx, "https://music.163.com/song?id=5"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

type pocketRoundTrip func(*http.Request) (*http.Response, error)

func (fn pocketRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestPocketSourceLargeProviderPlaylists(t *testing.T) {
	const total = 1205
	for _, link := range []string{"https://music.163.com/playlist?id=22", "https://y.qq.com/n/ryqq/playlist/123"} {
		t.Run(link, func(t *testing.T) {
			c := pocketProviderClient()
			fetched := 0
			c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
				var body strings.Builder
				switch r.URL.Path {
				case "/api/v6/playlist/detail":
					// A large provider description should be skipped during streaming.
					fmt.Fprintf(&body, `{"code":200,"playlist":{"description":"%s","trackCount":%d,"trackIds":[`, strings.Repeat("X", 600<<10), total)
					for i := 1; i <= total; i++ {
						if i != 1 {
							body.WriteByte(',')
						}
						fmt.Fprintf(&body, `{"id":%d}`, i)
					}
					body.WriteString("]}}")
				case "/api/song/detail":
					var ids []int
					if err := json.Unmarshal([]byte(r.URL.Query().Get("ids")), &ids); err != nil || len(ids) != min(100, total-fetched) {
						t.Fatal(ids, err)
					}
					body.WriteString(`{"code":200,"songs":[`)
					// Platform replies may put songs in a different order.
					for i := len(ids) - 1; i >= 0; i-- {
						if i != len(ids)-1 {
							body.WriteByte(',')
						}
						fmt.Fprintf(&body, `{"id":%d,"name":"Track %[1]d"}`, ids[i])
					}
					body.WriteString("]}")
					fetched += len(ids)
				case "/cgi-bin/musicu.fcg":
					var request struct {
						Req struct {
							Param struct {
								Start int `json:"song_begin"`
								Count int `json:"song_num"`
							} `json:"param"`
						} `json:"req_0"`
					}
					if err := json.Unmarshal([]byte(r.URL.Query().Get("data")), &request); err != nil ||
						request.Req.Param.Start != fetched || request.Req.Param.Count != 100 {
						t.Fatal(request, fetched, err)
					}
					fmt.Fprintf(&body, `{"req_0":{"data":{"total_song_num":%d,"songlist":[`, total)
					for i := range min(request.Req.Param.Count, total-fetched) {
						if i != 0 {
							body.WriteByte(',')
						}
						fetched++
						fmt.Fprintf(&body, `{"mid":"QQ%010d","name":"Track %[1]d"}`, fetched)
					}
					body.WriteString("]}}}")
				default:
					t.Fatal(r.URL)
				}
				return pocketCloudResponse(body.String()), nil
			})
			songs, err := c.importShare(t.Context(), link)
			if err != nil || len(songs) != total || fetched != total {
				t.Fatal(len(songs), fetched, err)
			}
			for i, song := range songs {
				if song.Title != fmt.Sprintf("Track %d", i+1) || !validPocketTrack(song) {
					t.Fatal(i, song)
				}
			}
		})
	}
}

func TestPocketSourceStalledPage(t *testing.T) {
	c := pocketProviderClient()
	calls := 0
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls > 2 {
			t.Fatal("requested another page after no progress")
		}
		return pocketCloudResponse(`{"req_0":{"data":{"total_song_num":2,"songlist":[{"mid":"0048yONg1OiVyU"}]}}}`), nil
	})
	songs, err := c.importShare(t.Context(), "https://y.qq.com/n/ryqq/playlist/123")
	if !errors.Is(err, errPocketPartial) || len(songs) != 0 || calls != 2 {
		t.Fatal(songs, err, calls)
	}
}

func TestPocketSourceStreamCompletion(t *testing.T) {
	dir := t.TempDir()
	c := pocketProviderClient()
	const data = "ID3\x04\x00\x00\x00\x00\x00\x00\xff\xfb\x90\x64"
	for _, length := range []int64{-1, int64(len(data)), int64(len(data)) + 1, 65 << 20} {
		body := strings.NewReader(data)
		c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "music.163.com" {
				return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://m1.music.126.net/demo.mp3"}}, Body: http.NoBody}, nil
			}
			return &http.Response{StatusCode: 200, ContentLength: length, Body: io.NopCloser(body)}, nil
		})
		path, cleanup, err := c.resolve(t.Context(), pocketTrack{ID: "netease:12"}, dir)
		if body.Len() != 0 {
			t.Fatal("refused to stream", length)
		}
		if length < 0 || length == int64(len(data)) {
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			cleanup()
			if err != nil || string(raw) != data {
				t.Fatal(err)
			}
		} else if !errors.Is(err, errPocketUnavailable) || path != "" {
			t.Fatal("accepted incomplete audio", path, err)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
			t.Fatal("leaked buffered audio", files, err)
		}
	}
}

func TestPocketSourceProviderBoundaries(t *testing.T) {
	c := pocketProviderClient()
	dir := t.TempDir()
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || strings.Contains(r.URL.String(), "private") || r.Header.Get("Cookie") != "" {
			t.Fatalf("leaked input in request")
		}
		resp := &http.Response{StatusCode: 200, Header: make(http.Header), Request: r}
		var body string
		switch r.URL.Host {
		case "music.163.com":
			if strings.Contains(r.URL.Path, "playlist") {
				body = `{"code":200,"playlist":{"trackCount":1,"trackIds":[{"id":12}]}}`
			} else if strings.Contains(r.URL.Path, "song/detail") {
				body = `{"code":200,"songs":[{"id":12,"name":"雨后","artists":[{"name":"甲"}]}]}`
			} else {
				resp.StatusCode = 302
				loc := "http://m1.music.126.net/demo.mp3"
				if r.URL.Query().Get("id") != "12.mp3" {
					loc = "http://localhost/evil.mp3"
				}
				resp.Header.Set("Location", loc)
			}
		case "m1.music.126.net", "aqqmusic.tc.qq.com":
			body = "ID3\x04\x00\x00\x00\x00\x00\x00\xff\xfb\x90\x64"
		case "u.y.qq.com":
			payload := r.URL.Query().Get("data")
			switch {
			case strings.Contains(payload, "CgiGetVkey"):
				body = `{"code":0,"req_0":{"code":0,"data":{"sip":["http://localhost/","http://aqqmusic.tc.qq.com/"],"midurlinfo":[{"result":0,"purl":"M5000048yONg1OiVyU.mp3?vkey=guest"}]}}}`
			case strings.Contains(payload, "get_song_detail_yqq"):
				body = `{"code":0,"req_0":{"code":0,"data":{"track_info":{"mid":"0048yONg1OiVyU","file":{"media_mid":"0048yONg1OiVyU"}}}}}`
			case strings.Contains(payload, `"song_begin":0`):
				body = `{"code":0,"req_0":{"code":0,"data":{"total_song_num":2,"songlist":[{"name":"晨间","mid":"0048yONg1OiVyU","singer":[{"name":"甲"}]}]}}}`
			default:
				body = `{"code":0,"req_0":{"code":0,"data":{"total_song_num":2,"songlist":[{"name":"晚间","mid":"0048yONg1OiVyX"}]}}}`
			}
		default:
			t.Fatalf("unexpected request host %s", r.URL.Host)
		}
		resp.Body = io.NopCloser(strings.NewReader(body))
		return resp, nil
	})
	for link, want := range map[string]int{"https://music.163.com/#/playlist?id=22&userid=private": 1, "https://y.qq.com/n/ryqq/playlist/123?userid=private": 2} {
		songs, err := c.importShare(t.Context(), link)
		if err != nil || len(songs) != want || songs[0].Artist != "甲" {
			t.Fatal(songs, err)
		}
		path, cleanup, err := c.resolve(t.Context(), songs[0], dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = os.Stat(path); err != nil {
			t.Fatal(err)
		}
		cleanup()
		if _, err = os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("leaked song", err)
		}
	}
	if _, _, err := c.resolve(t.Context(), pocketTrack{ID: "netease:1234"}, dir); !errors.Is(err, errPocketUnavailable) {
		t.Fatal(err)
	}
}

// Explicit opt-in only. Use public, non-personal samples and discard all
// media at the end of the test. Normal tests run entirely offline.
func TestPocketSourceLive(t *testing.T) {
	if os.Getenv("MYGO_TEST_POCKET_SOURCES") != "1" {
		t.Skip("public music endpoints")
	}
	for _, raw := range []string{"https://music.163.com/#/playlist?id=3778678", "https://y.qq.com/n/ryqq/playlist/6684827083", "https://music.163.com/song?id=1330348068", "https://y.qq.com/n/ryqq/songDetail/0048yONg1OiVyU"} {
		t.Run(raw, func(t *testing.T) {
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			songs, err := importPocketSource(t.Context(), raw)
			if err != nil || len(songs) == 0 {
				t.Fatal(err)
			}
			runtime.ReadMemStats(&after)
			t.Logf("%s %d tracks, %d total allocated bytes", songs[0].Source, len(songs), after.TotalAlloc-before.TotalAlloc)
			if len(songs) > 1 {
				return
			}
			before = after
			path, cleanup, err := resolvePocketTrack(t.Context(), songs[0], t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer cleanup()
			st, err := os.Stat(path)
			if err != nil || st.Size() < 1000 {
				t.Fatal(err)
			}
			runtime.ReadMemStats(&after)
			t.Logf("MP3 %d bytes, %d total allocated bytes", st.Size(), after.TotalAlloc-before.TotalAlloc)
		})
	}
}
