package app

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestPocketCloudPlaylistIndex(t *testing.T) {
	for _, counts := range []struct{ advertised, entries int }{{1478, 1486}, {1486, 1478}} {
		c := pocketProviderClient()
		calls := 0
		c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls != 1 || r.URL.String() != "https://music.163.com/api/v6/playlist/detail?id=42&n=0&s=0" ||
				r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
				t.Fatal("index must not fetch song details", r.URL)
			}
			var body strings.Builder
			fmt.Fprintf(&body, `{"code":200,"playlist":{"name":" 云层 ","trackCount":%d,"trackIds":[`, counts.advertised)
			for i := range counts.entries {
				if i > 0 {
					body.WriteByte(',')
				}
				fmt.Fprintf(&body, `{"id":%d}`, counts.entries-i)
			}
			body.WriteString("]}}")
			return pocketCloudResponse(body.String()), nil
		})
		tracks, name, err := c.cloudPlaylistIndex(t.Context(), "42")
		if err != nil || name != "云层" || len(tracks) != counts.entries || calls != 1 {
			t.Fatal(counts, len(tracks), name, calls, err)
		}
		for i, track := range tracks {
			if track != (pocketTrack{ID: "netease:" + strconv.Itoa(counts.entries-i)}) {
				t.Fatal(i, track)
			}
		}
	}
}

func TestPocketCloudSongDetailsKeepMissingTracks(t *testing.T) {
	// The playlist lists 1486 IDs, but the bulk responses describe 1478.
	// Retry just the omitted eight, preserve their slots even if unavailable.
	const entries, described = 1486, 1478
	c := pocketProviderClient()
	pages, singles := 0, 0
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		var body strings.Builder
		switch r.URL.Path {
		case "/api/v6/playlist/detail":
			fmt.Fprintf(&body, `{"code":200,"playlist":{"name":"晴空","trackCount":%d,"trackIds":[`, described)
			for i := 1; i <= entries; i++ {
				if i > 1 {
					body.WriteByte(',')
				}
				fmt.Fprintf(&body, `{"id":%d}`, i)
			}
			body.WriteString("]}}")
		case "/api/song/detail":
			var ids []int
			if err := json.Unmarshal([]byte(r.URL.Query().Get("ids")), &ids); err != nil || len(ids) == 0 {
				t.Fatal(ids, err)
			}
			if len(ids) == 1 {
				singles++
				if ids[0] != described+singles {
					t.Fatal("unexpected retry", ids)
				}
				if ids[0] == entries {
					return pocketCloudResponse(`{"code":403}`), nil
				}
				if ids[0] == entries-1 {
					return pocketCloudResponse(`{"code":200,"songs":[{"id":1,"name":"wrong song"}]}`), nil
				}
			} else {
				pages++
			}
			body.WriteString(`{"code":200,"songs":[`)
			first := true
			for i := len(ids) - 1; i >= 0; i-- {
				if len(ids) > 1 && ids[i] > described {
					continue
				}
				if !first {
					body.WriteByte(',')
				}
				first = false
				fmt.Fprintf(&body, `{"id":%d,"name":"曲目%[1]d","ar":[{"name":"歌手"}]}`, ids[i])
			}
			body.WriteString("]}")
		default:
			t.Fatal(r.URL)
		}
		return pocketCloudResponse(body.String()), nil
	})
	tracks, name, err := c.neteaseTracks(t.Context(), pocketShareRef{pocketNetease, "42", true})
	if err != nil || len(tracks) != entries || name != "晴空" || pages != 15 || singles != entries-described {
		t.Fatal(len(tracks), name, pages, singles, err)
	}
	for i, track := range tracks {
		id := strconv.Itoa(i + 1)
		want := pocketProviderTrack(pocketNetease, id, "曲目"+id, "歌手")
		if i >= entries-2 {
			want = pocketProviderTrack(pocketNetease, id, id, "")
		}
		if track != want || !validPocketTrack(track) {
			t.Fatal(i, track, want)
		}
	}
}

func TestPocketCloudDetailsValidation(t *testing.T) {
	c := pocketProviderClient()
	calls := 0
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		return pocketCloudResponse(`{"code":403}`), nil
	})
	for _, bad := range []string{"", "netease:123", "1,2", "123&uid=1", "0", "-1"} {
		if _, _, err := c.cloudPlaylistIndex(t.Context(), bad); !errors.Is(err, errPocketSource) {
			t.Fatal(bad, err)
		}
		if _, err := c.cloudSongDetails(t.Context(), []string{"123", bad}); !errors.Is(err, errPocketSource) {
			t.Fatal(bad, err)
		}
	}
	if calls != 0 {
		t.Fatal("sent invalid id")
	}
	if tracks, err := c.cloudSongDetails(t.Context(), []string{"1", "2"}); !errors.Is(err, errPocketList) || len(tracks) != 0 || calls != 1 {
		t.Fatal("retried rejected batch", calls, tracks, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Query().Get("ids") == "[2]" {
			cancel()
			return nil, context.Canceled
		}
		return pocketCloudResponse(`{"code":200,"songs":[{"id":1,"name":"first"}]}`), nil
	})
	if tracks, err := c.cloudSongDetails(ctx, []string{"1", "2"}); !errors.Is(err, context.Canceled) || len(tracks) != 0 {
		t.Fatal("lost cancellation", tracks, err)
	}
}
