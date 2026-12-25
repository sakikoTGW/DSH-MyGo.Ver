package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

const pocketMediaFixture = "ID3\x04\x00\x00\x00\x00\x00\x00\xff\xfb\x90\x64"

func pocketMediaInfo() string {
	return fmt.Sprintf(`{"code":200,"data":[{"id":23,"code":200,"size":%d,"time":325868,
		"type":"mp3","encodeType":"mp3","fee":8,"payed":0,"freeTrialInfo":null,
		"freeTrialPrivilege":{"resConsumable":false,"userConsumable":false,"cannotListenReason":null},
		"freeTimeTrialPrivilege":{"resConsumable":false,"userConsumable":false},
		"url":"http://m801.music.126.net/public.mp3?key=temporary"}]}`, len(pocketMediaFixture))
}

func TestPocketMediaRefresh(t *testing.T) {
	const outer = "https://music.163.com/song/media/outer/url?id=23.mp3"
	const primary = "https://m701.music.126.net/song.mp3"
	const lookup = "https://music.163.com/api/song/enhance/player/url?ids=%5B23%5D&br=128000"
	const alternate = "https://m801.music.126.net/public.mp3?key=temporary"
	for _, tt := range []struct {
		name  string
		calls int
		ok    bool
	}{
		{"primary", 2, true}, {"missing", 3, true}, {"offline", 3, true},
		{"brokenCDN", 4, true}, {"interrupted", 4, true}, {"html", 4, true},
		{"badRedirect", 1, false}, {"denied", 1, false}, {"cdnRedirect", 2, false},
		{"badAlternate", 4, false}, {"shortAlternate", 4, false}, {"oversizedAlternate", 4, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			c := pocketProviderClient()
			calls := 0
			c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls > tt.calls || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
					t.Fatal("unexpected retry or credentials", calls)
				}
				redirect := func(location string) *http.Response {
					return &http.Response{StatusCode: 302, Header: http.Header{"Location": {location}}, Body: http.NoBody}
				}
				switch r.URL.String() {
				case outer:
					switch tt.name {
					case "missing":
						return redirect("http://music.163.com/404"), nil
					case "offline":
						return nil, io.ErrUnexpectedEOF
					case "badRedirect":
						return redirect("https://m701.music.126.net.example.invalid/song.mp3"), nil
					case "denied":
						return &http.Response{StatusCode: http.StatusForbidden, Body: http.NoBody}, nil
					}
					return redirect("http://m701.music.126.net/song.mp3"), nil
				case primary:
					switch tt.name {
					case "primary":
						return pocketCloudResponse(pocketMediaFixture), nil
					case "cdnRedirect":
						return redirect("https://example.invalid/song.mp3"), nil
					case "html":
						return pocketCloudResponse("<html>missing</html>"), nil
					case "interrupted":
						resp := pocketCloudResponse(pocketMediaFixture)
						resp.ContentLength = int64(len(pocketMediaFixture) + 1)
						return resp, nil
					}
					return &http.Response{StatusCode: http.StatusBadGateway, Body: http.NoBody}, nil
				case lookup:
					if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
						t.Fatal("first transfer left a file", files, err)
					}
					return pocketCloudResponse(pocketMediaInfo()), nil
				case alternate:
					switch tt.name {
					case "badAlternate":
						return pocketCloudResponse("<html>missing</html>"), nil
					case "shortAlternate":
						return pocketCloudResponse(pocketMediaFixture[:10]), nil
					case "oversizedAlternate":
						return pocketCloudResponse(pocketMediaFixture + "extra"), nil
					}
					return pocketCloudResponse(pocketMediaFixture), nil
				}
				t.Fatal("unexpected endpoint", r.URL.Host, r.URL.Path)
				return nil, nil
			})
			path, clear, err := c.resolve(t.Context(), pocketTrack{ID: "netease:23"}, dir)
			if calls != tt.calls {
				t.Fatal("calls", calls, err)
			}
			if tt.ok {
				if err != nil || clear == nil {
					t.Fatal(err)
				}
				b, err := os.ReadFile(path)
				clear()
				if err != nil || string(b) != pocketMediaFixture {
					t.Fatal("invalid download", err)
				}
			} else if path != "" || clear != nil || !errors.Is(err, errPocketUnavailable) {
				t.Fatal("expected unavailable", path, err)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatal("buffer leak", files, err)
			}
		})
	}
}

func TestPocketMediaRejectsTrialAndWrongRecording(t *testing.T) {
	c := pocketProviderClient()
	for _, tt := range []struct{ old, new string }{
		{`"id":23`, `"id":24`},
		{`"id":23,"code":200`, `"id":23,"code":403`},
		{`"freeTrialInfo":null`, `"freeTrialInfo":{"start":0,"end":30}`},
		{`"userConsumable":false`, `"userConsumable":true`},
		{`"cannotListenReason":null`, `"cannotListenReason":1`},
		{`"fee":8`, `"fee":1`},
		{`"payed":0`, `"payed":1`},
		{`"type":"mp3"`, `"type":"flac"`},
		{`"time":325868`, `"time":0`},
		{"public.mp3", "public.html"},
		{"m801.music.126.net", "evil.invalid"},
		{"m801.music.126.net", "m801.music.126.net:8080"},
		{"m801.music.126.net", "guest@m801.music.126.net"},
		{"public.mp3", "../public.mp3"},
	} {
		c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
			return pocketCloudResponse(strings.Replace(pocketMediaInfo(), tt.old, tt.new, 1)), nil
		})
		if endpoint, _, err := c.cloudPlayerMedia(t.Context(), "23"); !errors.Is(err, errPocketUnavailable) || endpoint != "" {
			t.Fatal("accepted", tt.new, err)
		}
	}
}

func TestPocketMediaCancelStopsRefresh(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := pocketProviderClient()
	calls := 0
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		cancel()
		return nil, context.Canceled
	})
	if _, _, err := c.resolve(ctx, pocketTrack{ID: "netease:23"}, t.TempDir()); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatal(calls, err)
	}
}
