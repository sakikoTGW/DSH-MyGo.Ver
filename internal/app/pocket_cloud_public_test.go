package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const pocketTestCloudPhoto = "/abcdefghijklmnopqrstuv==/123456789012345678.jpg"

func TestPocketCloudPublicPictureURL(t *testing.T) {
	for _, host := range []string{"p1.music.126.net", "p2.music.126.net", "p3.music.126.net", "p4.music.126.net"} {
		raw := "http://" + host + pocketTestCloudPhoto + "?param=999y999&token=private#private"
		want := "https://" + host + pocketTestCloudPhoto + "?param=96y96"
		if got := pocketCloudPictureURL(raw); got != want || pocketCloudPictureURL(got) != want {
			t.Fatal(got)
		}
	}
	for _, raw := range []string{
		"//p1.music.126.net" + pocketTestCloudPhoto,
		"file://p1.music.126.net" + pocketTestCloudPhoto,
		"https://p1.music.126.net:443" + pocketTestCloudPhoto,
		"https://p1.music.126.net.evil.invalid" + pocketTestCloudPhoto,
		"https://unknown.music.126.net" + pocketTestCloudPhoto,
		"https://user:private@p1.music.126.net" + pocketTestCloudPhoto,
		"https://p1.music.126.net/.." + pocketTestCloudPhoto,
		"https://p1.music.126.net" + strings.Replace(pocketTestCloudPhoto, "==/", "==%2F", 1),
		"https://p1.music.126.net" + pocketTestCloudPhoto + ".exe",
		"https://p1.music.126.net/api/123.jpg",
	} {
		if got := pocketCloudPictureURL(raw); got != "" {
			t.Fatalf("unexpected picture URL %q", got)
		}
	}
}

func TestPocketCloudPublicPictureRequest(t *testing.T) {
	const raw = "http://p1.music.126.net" + pocketTestCloudPhoto + "?token=private"
	jpg := pocketTestCover(t, 96)
	for _, test := range []struct {
		status int
		body   []byte
		length int64
		valid  bool
	}{
		{200, jpg, int64(len(jpg)), true},
		{302, jpg, -1, false},
		{403, jpg, -1, false},
		{200, jpg, maxPocketCover + 1, false},
		{200, append(bytes.Clone(jpg), make([]byte, maxPocketCover)...), -1, false},
		{200, []byte("<html>error</html>"), -1, false},
		{200, pocketTestCover(t, 257), -1, false},
	} {
		c := pocketProviderClient()
		calls := 0
		c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			deadline, ok := r.Context().Deadline()
			if calls > 1 || !ok || time.Until(deadline) > 4*time.Second ||
				r.URL.String() != "https://p1.music.126.net"+pocketTestCloudPhoto+"?param=96y96" ||
				r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
				t.Fatal("unexpected image request", r.URL)
			}
			return &http.Response{
				StatusCode: test.status, Body: io.NopCloser(bytes.NewReader(test.body)), ContentLength: test.length,
				Header: http.Header{"Location": []string{"https://example.invalid/redirect"}},
			}, nil
		})
		got := c.cloudImage(t.Context(), raw)
		if calls != 1 || test.valid && !bytes.Equal(got, jpg) || !test.valid && got != nil {
			t.Fatal(test.status, test.length, len(got))
		}
	}
}

func TestPocketCloudPublicProfile(t *testing.T) {
	for _, input := range []string{
		" 123 ", "https://music.163.com/#/user/home?id=123",
		"http://music.163.com/user/home?id=123&userid=9",
		"分享用户 https://y.music.163.com/m/user?id=123&userid=9 （来自网易云音乐）",
	} {
		if got, ok := pocketCloudProfileID(input); !ok || got != "123" {
			t.Fatal(input, got, ok)
		}
	}
	for _, input := range []string{
		"", "0", "-5", "1234567890123456789", "01", "123&other=1",
		"https://music.163.com.evil.invalid/user/home?id=123",
		"https://user@music.163.com/user/home?id=123",
		"https://music.163.com:9000/user/home?id=123",
		"https://music.163.com/user/home?id=123&id=4",
		"https://music.163.com/user/home?id=123%2f4",
		"https://music.163.com/#/playlist?id=123&userid=9",
		"https://music.163.com/song?id=123&userid=9",
		"https://music.163.com/user/home?userid=9",
	} {
		if got, ok := pocketCloudProfileID(input); ok || got != "" {
			t.Fatal(input, got)
		}
	}
	if (pocketCloudPublicList{ID: "123&other=1"}).URL() != "" {
		t.Fatal("invalid ID generated a URL")
	}
}

func pocketCloudResponse(body string) *http.Response {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}
}

func TestPocketCloudPublicPages(t *testing.T) {
	c := pocketProviderClient()
	calls := 0
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		want := fmt.Sprintf("https://music.163.com/api/user/playlist?uid=123&offset=%d&limit=50", calls*50)
		if r.URL.String() != want || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected request %s", r.URL)
		}
		calls++
		switch calls {
		case 1:
			// Pinned favorites plus a regular page. Malformed and private
			// rows must not be selectable or influence the next offset.
			body := `{"code":200,"more":true,"playlist":[
				{"id":1,"name":"  雨  ","userId":123,"privacy":0,"trackCount":8,"coverImgUrl":"http://p1.music.126.net/abcdefghijklmnopqrstuv==/123456789012345678.jpg?token=private"},
				{"id":2,"name":"私人","privacy":10},
				{"id":0,"name":"无效"},
				{"id":3,"name":"不\n合法"},
				{"id":4,"name":"无效","trackCount":-1}` +
				strings.Repeat(`,{"id":5,"name":"重复","privacy":10}`, 46) + "]}"
			return pocketCloudResponse(body), nil
		case 2:
			return pocketCloudResponse(`{"code":200,"more":false,"playlist":[
				{"id":1,"name":"重叠","userId":123,"trackCount":8},
				{"id":123456789012345678,"name":"雨","userId":9,"trackCount":1100,"coverImgUrl":"https://evil.invalid/cover.jpg"}
			]}`), nil
		default:
			t.Fatal("unexpected extra request")
			return nil, nil
		}
	})
	got, err := c.cloudPublicLists(t.Context(), "https://music.163.com/#/user/home?id=123&userid=private")
	want := []pocketCloudPublicList{
		{ID: "1", Name: "雨", Count: 8, Owned: true, Cover: "https://p1.music.126.net" + pocketTestCloudPhoto + "?param=96y96"},
		{ID: "123456789012345678", Name: "雨", Count: 1100},
	}
	if err != nil || !slices.Equal(got, want) || got[0].URL() != "https://music.163.com/playlist?id=1" {
		t.Fatal(got, err)
	}
}

func TestPocketCloudPublicAllPages(t *testing.T) {
	const total = 1234
	c := pocketProviderClient()
	offset := 0
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		limit, err := strconv.Atoi(q.Get("limit"))
		if err != nil || limit <= 0 || q.Get("offset") != strconv.Itoa(offset) || offset >= total {
			t.Fatal(r.URL, offset)
		}
		n := min(limit, total-offset)
		var body strings.Builder
		fmt.Fprintf(&body, `{"code":200,"more":%t,"playlist":[`, offset+n < total)
		for i := range n {
			if i > 0 {
				body.WriteByte(',')
			}
			offset++
			fmt.Fprintf(&body, `{"id":%d,"name":"同名","userId":123,"trackCount":2200}`, offset)
		}
		body.WriteString("]}")
		return pocketCloudResponse(body.String()), nil
	})
	got, err := c.cloudPublicLists(t.Context(), "123")
	if err != nil || len(got) != total || offset != total {
		t.Fatal(len(got), offset, err)
	}
	for i, list := range got {
		if list.ID != strconv.Itoa(i+1) || list.Count != 2200 || !list.Owned {
			t.Fatal(i, list)
		}
	}
}

func TestPocketCloudPublicFailures(t *testing.T) {
	const page = `{"code":200,"more":true,"playlist":[{"id":1,"name":"喜欢","trackCount":1}]}`
	for _, test := range []struct {
		body    string
		partial bool
	}{
		{`{"code":301}`, false},
		{`{"code":200,"playlist":[]}`, false},
		{`{"code":200,"playlist":[{"id":1,"privacy":10,"name":"私人"}]}`, false},
		{`{"code":200,"playlist":"malformed"}`, false},
		{`{"code":200,`, true},
		{page, true},
	} {
		c := pocketProviderClient()
		calls := 0
		c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			if test.partial && calls == 1 {
				return pocketCloudResponse(page), nil
			}
			return pocketCloudResponse(test.body), nil
		})
		lists, err := c.cloudPublicLists(t.Context(), "123")
		if err == nil || !strings.Contains(err.Error(), "歌单") || strings.Contains(err.Error(), "123") ||
			test.partial && (calls != 2 || len(lists) != 1) || !test.partial && (calls != 1 || len(lists) != 0) {
			t.Fatal(calls, lists, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := pocketCloudPublicLists(ctx, "123"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestPocketNamedLocalSource(t *testing.T) {
	dir := t.TempDir()
	for _, tt := range []struct{ file, want string }{{"雨.夜.txt", "雨.夜"}, {"雨.夜.mp3", ""}} {
		path := filepath.Join(dir, tt.file)
		if err := os.WriteFile(path, []byte("晚风 - 演唱者"), 0600); err != nil {
			t.Fatal(err)
		}
		tracks, name, id, err := importPocketNamedSource(t.Context(), path)
		if err != nil || len(tracks) != 1 || name != tt.want || id != "" {
			t.Fatal(tracks, name, id, err)
		}
	}
}

func TestPocketNamedShares(t *testing.T) {
	for _, tt := range []struct {
		link, want, source string
		requests           int
	}{
		{"https://music.163.com/#/playlist?id=22&userid=private", "雨后", "netease:22", 2},
		{"https://music.163.com/playlist?id=33", "网易云音乐 · 33", "netease:33", 2},
		{"https://music.163.com/song?id=12", "", "", 1},
		{"https://y.qq.com/n/ryqq/playlist/123", "日出", "qq:123", 2},
	} {
		c := pocketProviderClient()
		calls := 0
		c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			if strings.Contains(r.URL.String(), "private") || calls > tt.requests {
				t.Fatal(r.URL)
			}
			switch r.URL.Path {
			case "/api/v6/playlist/detail":
				name := "  雨后 "
				if r.URL.Query().Get("id") == "33" {
					name = ""
				}
				return pocketCloudResponse(fmt.Sprintf(`{"code":200,"playlist":{"name":%q,"trackIds":[{"id":12}]}}`, name)), nil
			case "/api/song/detail":
				return pocketCloudResponse(`{"code":200,"songs":[{"id":12,"name":"歌"}]}`), nil
			case "/cgi-bin/musicu.fcg":
				payload := r.URL.Query().Get("data")
				if calls == 1 && strings.Contains(payload, `"onlysong":0`) {
					return pocketCloudResponse(`{"req_0":{"data":{"dirinfo":{"title":"日出"},"total_song_num":2,"songlist":[{"mid":"0048yONg1OiVyU"}]}}}`), nil
				}
				if calls == 2 && strings.Contains(payload, `"onlysong":1`) {
					return pocketCloudResponse(`{"req_0":{"data":{"total_song_num":2,"songlist":[{"mid":"0048yONg1OiVyX"}]}}}`), nil
				}
			}
			t.Fatal(r.URL)
			return nil, nil
		})
		tracks, name, id, err := c.importNamedShare(t.Context(), tt.link)
		if err != nil || calls != tt.requests || len(tracks) == 0 || name != tt.want || id != tt.source {
			t.Fatal(tt.link, tracks, calls, name, id, err)
		}
	}
}
