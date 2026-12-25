package app

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestPocketSearchTracks(t *testing.T) {
	const keyword = "Rain & 雨 + \"Mix\""
	for _, provider := range []string{pocketNetease, pocketQQ} {
		t.Run(provider, func(t *testing.T) {
			c := pocketProviderClient()
			calls := 0
			c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls > 1 || r.URL.Scheme != "https" || r.URL.User != nil || r.Header.Get("Authorization") != "" ||
					r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" {
					t.Fatal("unexpected request", r.URL.Host)
				}
				if provider == pocketNetease {
					q := r.URL.Query()
					if r.Method != http.MethodGet || r.URL.Host+r.URL.Path != "music.163.com/api/search/get/web" ||
						q.Get("s") != keyword || q.Get("type") != "1" || q.Get("offset") != "0" || len(q) != 4 {
						t.Fatal("unexpected NetEase query", r.URL)
					}
					return pocketCloudResponse(`{"code":200,"result":{"songs":[
						{"id":10,"name":"paid","artists":[{"name":"Artist"}],"fee":1},
						{"id":11,"name":"unavailable","artists":[{"name":"Artist"}],"status":-1},
						{"id":12,"name":"missing artists"},
						{"id":0,"name":"invalid","artists":[{"name":"Artist"}]},
						{"id":1804648011,"name":"Banger Machine","artists":[{"name":"Castion"},{"name":"Sweet Harmony"}],"fee":8,"url":"https://invalid.example/"},
						{"id":1804648011,"name":"duplicate","artists":[{"name":"Singer"}]},
						{"id":13,"name":"Rain &amp; 雨","artists":[{"name":"A &amp; B"}]}
					]}}`), nil
				}
				if r.Method != http.MethodPost || r.URL.String() != "https://u.y.qq.com/cgi-bin/musicu.fcg" || r.Header.Get("Content-Type") != "application/json" {
					t.Fatal("unexpected QQ request", r.URL)
				}
				var query struct {
					Comm map[string]string
					Req  struct {
						Module, Method string
						Param          struct {
							Query      string
							SearchType int `json:"search_type"`
							Page       int `json:"page_num"`
						}
					}
				}
				if err := json.UnmarshalRead(r.Body, &query, json.MatchCaseInsensitiveNames(true)); err != nil ||
					query.Comm["uin"] != "0" || query.Req.Method != "DoSearchForQQMusicDesktop" ||
					query.Req.Module != "music.search.SearchCgiService" || query.Req.Param.Query != keyword ||
					query.Req.Param.SearchType != 0 || query.Req.Param.Page != 1 {
					t.Fatal(query, err)
				}
				return pocketCloudResponse(`{"code":0,"req":{"code":0,"data":{"body":{"song":{"list":[
					{"mid":"002p1g2y3RKJ3f","name":"Banger Machine","singer":[{"name":"Castion"}],"pay":{"pay_play":1}},
					{"mid":"../../evil","name":"bad","singer":[{"name":"Singer"}]},
					{"mid":"0048yONg1OiVyU","name":"若不是因为你","singer":[{"name":"半吨兄弟"}],"pay":{"pay_play":0}},
					{"mid":"0048yONg1OiVyU","name":"duplicate","singer":[{"name":"Singer"}]},
					{"mid":"000aabbccdd123","name":"Rain &amp; 雨","singer":[{"name":"A &amp; B"}]}
				]}}}}}`), nil
			})
			tracks, err := c.searchTracks(t.Context(), provider, "  "+keyword+" ")
			first := pocketProviderTrack(pocketNetease, "1804648011", "Banger Machine", "Castion / Sweet Harmony")
			if provider == pocketQQ {
				first = pocketProviderTrack(pocketQQ, "0048yONg1OiVyU", "若不是因为你", "半吨兄弟")
			}
			if err != nil || calls != 1 || len(tracks) != 2 || tracks[0] != first ||
				tracks[1].Title != "Rain & 雨" || tracks[1].Artist != "A & B" || !validPocketTrack(tracks[1]) {
				t.Fatal(tracks, err)
			}
		})
	}
}

func TestPocketSearchBoundaries(t *testing.T) {
	c := pocketProviderClient()
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		t.Fatal("invalid or canceled search sent")
		return nil, nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.searchTracks(ctx, pocketNetease, "test"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	for _, tt := range []struct{ source, query string }{
		{"unknown", "song"}, {pocketQQ, "  "}, {pocketNetease, "bad\x00query"}, {pocketQQ, "\xff"},
	} {
		if _, err := c.searchTracks(t.Context(), tt.source, tt.query); !errors.Is(err, errPocketSource) {
			t.Fatal(err)
		}
	}
	for _, provider := range []string{pocketNetease, pocketQQ} {
		for _, failure := range []string{"denied", "redirect", "transport", "malformed"} {
			calls := 0
			c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				switch failure {
				case "redirect":
					return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://example.invalid/"}}, Body: http.NoBody}, nil
				case "transport":
					return nil, errors.New("private query")
				case "malformed":
					return pocketCloudResponse(`{"code":`), nil
				}
				if provider == pocketQQ {
					return pocketCloudResponse(`{"code":0,"req":{"code":2001,"data":{"body":{}}}}`), nil
				}
				return pocketCloudResponse(`{"code":-462,"result":{}}`), nil
			})
			got, err := c.searchTracks(t.Context(), provider, "private query")
			if err == nil || len(got) != 0 || calls != 1 || strings.Contains(err.Error(), "private") {
				t.Fatal(provider, failure, calls, got, err)
			}
		}
	}
}
