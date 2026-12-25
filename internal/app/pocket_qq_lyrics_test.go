package app

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"testing"
)

func TestPocketQQLyrics(t *testing.T) {
	const mid = "0048yONg1OiVyU"
	raw := base64.StdEncoding.EncodeToString([]byte("[00:01.010]甲 &amp; 乙\n[00:04.500]第二行"))
	for _, legacy := range []bool{false, true} {
		c := pocketProviderClient()
		calls := 0
		c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.Scheme != "https" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Referer") != "" {
				t.Fatal("expected anonymous request", r.URL)
			}
			if calls == 1 {
				var payload map[string]struct {
					Module string            `json:"module"`
					Method string            `json:"method"`
					Param  map[string]string `json:"param"`
				}
				if r.URL.Host+r.URL.Path != "u.y.qq.com/cgi-bin/musicu.fcg" || len(r.URL.Query()) != 1 ||
					json.Unmarshal([]byte(r.URL.Query().Get("data")), &payload) != nil || len(payload) != 1 {
					t.Fatal(r.URL)
				}
				req := payload["req_0"]
				if req.Module != "music.musichallSong.PlayLyricInfo" || req.Method != "GetPlayLyricInfo" ||
					len(req.Param) != 1 || req.Param["songMID"] != mid {
					t.Fatal(req)
				}
				if legacy {
					return pocketCloudResponse(`{"code":0,"req_0":{"code":0,"data":{}}}`), nil
				}
				return pocketCloudResponse(fmt.Sprintf(`{"code":0,"req_0":{"code":0,"data":{"crypt":0,"qrc":0,"lyric":%q}}}`, raw)), nil
			}
			if !legacy || calls != 2 || r.URL.String() != "https://c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg?format=json&songmid="+mid {
				t.Fatal(r.URL)
			}
			return pocketCloudResponse(fmt.Sprintf(`{"code":0,"lyric":%q}`, raw)), nil
		})
		lines := c.qqLyrics(t.Context(), mid)
		if len(lines) != 2 || lines[0].ms != 1010 || lines[0].text != "甲 & 乙" ||
			lines[1].ms != 4500 || lines[1].text != "第二行" {
			t.Fatal(legacy, lines)
		}
	}
}

func TestPocketQQLyricsBoundaries(t *testing.T) {
	const mid = "0048yONg1OiVyU"
	c := pocketProviderClient()
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		t.Fatal("invalid or canceled request", r.URL)
		return nil, nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if c.qqLyrics(ctx, mid) != nil || c.qqLyrics(t.Context(), mid+"&foo=bar") != nil {
		t.Fatal("accepted invalid request")
	}
	for _, body := range []string{
		`{"code":-1310}`,
		`{"req_0":{"code":403,"data":{}}}`,
		`{"req_0":{"data":{"code":403}}}`,
		`{"req_0":{"data":{"crypt":1,"lyric":"WzAwOjAwXXN0YXJ0"}}}`,
		`{"req_0":{"data":{"qrc":1,"lyric":"WzAwOjAwXXN0YXJ0"}}}`,
		`{"req_0":{"data":{"lyric":""}}}`,
		`{"req_0":{"data":{"lyric":"invalid!"}}}`,
		`{"req_0":`,
	} {
		calls := 0
		c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			return pocketCloudResponse(body), nil
		})
		if got := c.qqLyrics(t.Context(), mid); len(got) != 0 || calls != 1 {
			t.Fatal(body, calls, got)
		}
	}
}
