package app

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const pocketCloudCatalogFixture = `{"code":200,"songs":[{"id":316686,"name":"处处吻","duration":199012,
 "artists":[{"name":"杨千嬅"}],"album":{"name":"Simply Me"},"bMusic":{"size":3336,"extension":"mp3","playTime":199012}}]}`
const pocketCloudLinkFixture = `{"status":200,"name":"处处吻","ar_name":"杨千嬅","al_name":"Simply Me","url":"http://m801.music.126.net/studio.mp3"}`

func TestPocketCloudAudioFallback(t *testing.T) {
	c := pocketPlaybackClient()
	song := pocketProviderTrack(pocketNetease, "316686", "处处吻", "杨千嬅")
	body := pocketProbeFrames()
	links := 0
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.Method != "GET" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Fatal("unexpected request")
		}
		switch r.URL.Host + r.URL.Path {
		case "music.163.com/song/media/outer/url":
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://music.163.com/404"}}, Body: http.NoBody}, nil
		case "music.163.com/api/song/enhance/player/url":
			return pocketCloudResponse(`{"code":200,"data":[{"id":316686,"code":-110,"fee":1,"url":null}]}`), nil
		case "music.163.com/api/song/detail":
			return pocketCloudResponse(pocketCloudCatalogFixture), nil
		case "api.bugpk.com/api/163_music":
			if r.URL.RawQuery != "type=json&ids=316686&level=standard" || r.Body != nil {
				t.Fatal("unexpected resolver data")
			}
			links++
			return pocketCloudResponse(pocketCloudLinkFixture), nil
		case "m801.music.126.net/studio.mp3":
			if r.Header.Get("Range") != "" {
				return pocketProbeRange(t, r, body, 0), nil
			}
			return pocketCloudResponse(string(body)), nil
		}
		t.Fatal("unrelated fallback", r.URL.Host)
		return nil, nil
	})
	dir := t.TempDir()
	a := loadPocketAvailability(nil)
	if err := c.inspectSongs(t.Context(), []pocketTrack{song}, a, false, nil); err != nil {
		t.Fatal(err)
	}
	if got, known := a.lookup(song); !known || got.ID != song.ID {
		t.Fatal("inspection missed original", got)
	}
	for _, truncated := range []bool{false, true} {
		if truncated {
			body = body[:1500]
		}
		p, clean, err := c.resolve(t.Context(), song, dir)
		if truncated {
			if err == nil || clean != nil || p != "" {
				t.Fatal("accepted short media")
			}
		} else {
			if err != nil {
				t.Fatal(err)
			}
			clean()
		}
		if entries, e := os.ReadDir(dir); e != nil || len(entries) != 0 {
			t.Fatal("left temporary audio")
		}
	}
	if links != 3 {
		t.Fatal("resolver calls", links)
	}
}

func TestPocketCloudAudioValidation(t *testing.T) {
	c := pocketPlaybackClient()
	if _, _, err := pocketProviderClient().resolveCloudMP3(t.Context(), "316686"); !errors.Is(err, errPocketSource) {
		t.Fatal("catalog can contact resolver")
	}
	for _, row := range []pocketCloudMedia{{Code: 403}, {Code: 500}, {Code: 200, URL: "https://example.org/test.mp3"}} {
		if c.canResolveMissing(row) {
			t.Fatal("unexpected fallback")
		}
	}
	for _, test := range []struct {
		old, new string
		want     error
	}{
		{"处处吻", "处处吻 (DJ版)", errPocketUnavailable},
		{"杨千嬅", "其他歌手", errPocketUnavailable},
		{"Simply Me", "Live", errPocketUnavailable},
		{"m801.music.126.net", "m801.music.126.net.example", errPocketUnavailable},
		{"studio.mp3", "studio.mp4", errPocketUnavailable},
		{`"status":200`, `"status":200,"freeTrialInfo":{}`, errPocketUnavailable},
		{`"status":200`, `"status":503`, errPocketNetwork},
	} {
		c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host == "music.163.com" {
				return pocketCloudResponse(pocketCloudCatalogFixture), nil
			}
			return pocketCloudResponse(strings.Replace(pocketCloudLinkFixture, test.old, test.new, 1)), nil
		})
		if _, _, err := c.resolveCloudMP3(t.Context(), "316686"); !errors.Is(err, test.want) {
			t.Errorf("%s: %v", test.new, err)
		}
	}
}

func TestPocketCloudAudioOldMiss(t *testing.T) {
	f := &shelfFiles{dir: t.TempDir()}
	if err := os.WriteFile(filepath.Join(f.dir, "pocket-availability.json"), []byte(`{"version":"2","netease:316686":"-","netease:123":"netease:123"}`), 0600); err != nil {
		t.Fatal(err)
	}
	a := loadPocketAvailability(f)
	if len(a.catalog) != 1 || a.catalog["netease:123"] != "netease:123" {
		t.Fatal(a.catalog)
	}
}
