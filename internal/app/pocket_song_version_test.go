package app

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestPocketSongVersion(t *testing.T) {
	const dj = `{"mid":"000MRRQh4Vc0UN","name":"处处吻","title":"处处吻 (完整版|DJ版)","singer":[{"name":"杨千嬅"}],"file":{"media_mid":"000MRRQh4Vc0UN"}}`
	const plain = `{"mid":"000MRRQh4Vc0UN","name":"处处吻","singer":[{"name":"杨千嬅"}],"file":{"media_mid":"000MRRQh4Vc0UN"}}`
	original := pocketProviderTrack(pocketNetease, "316686", "处处吻", "杨千嬅")
	var calls []string
	search, detail := dj, dj
	client := pocketProviderClient()
	client.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query().Get("data")
		switch {
		case r.URL.Path == "/song/media/outer/url":
			calls = append(calls, "outer")
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://music.163.com/404"}}, Body: http.NoBody}, nil
		case r.URL.Path == "/api/song/enhance/player/url":
			calls = append(calls, "player")
			return pocketCloudResponse(`{"code":200,"data":[{"id":316686,"code":-110,"fee":1,"url":null}]}`), nil
		case r.URL.Path == "/api/search/get/web":
			calls = append(calls, "NetEase search")
			return pocketCloudResponse(`{"code":200,"result":{"songs":[]}}`), nil
		case r.URL.Host == "u.y.qq.com" && r.Method == http.MethodPost:
			calls = append(calls, "QQ search")
			return pocketCloudResponse(`{"req":{"data":{"body":{"song":{"list":[` + search + `]}}}}}`), nil
		case strings.Contains(q, "get_song_detail_yqq"):
			calls = append(calls, "detail")
			return pocketCloudResponse(`{"req_0":{"data":{"track_info":` + detail + `}}}`), nil
		case strings.Contains(q, "CgiGetVkey"):
			calls = append(calls, "key")
			return pocketCloudResponse(`{"req_0":{"data":{"sip":["https://aqqmusic.tc.qq.com/"],"midurlinfo":[{"result":0,"purl":"M500000MRRQh4Vc0UN.mp3?vkey=guest"}]}}}`), nil
		case r.URL.Host == "aqqmusic.tc.qq.com":
			if r.Header.Get("Range") != "" {
				calls = append(calls, "probe")
				return pocketProbeRange(t, r, pocketProbeFrames(), 0), nil
			}
			calls = append(calls, "download")
			return pocketCloudResponse(pocketMediaFixture), nil
		}
		t.Errorf("unexpected request %s", r.URL.Path)
		return nil, errors.New("unexpected request")
	})
	checkCalls := func(want ...string) {
		t.Helper()
		if !slices.Equal(calls, want) {
			t.Fatalf("got %v, want %v", calls, want)
		}
		calls = nil
	}
	file := client.findRecording(t.Context(), original, t.TempDir())
	if !errors.Is(file.err, errPocketUnavailable) {
		t.Fatal("substituted DJ remix for original", file.recording, file.err)
	}
	checkCalls("outer", "player", "NetEase search", "QQ search")

	// The same MID remains playable when explicitly selected, even if an
	// old playlist only carried the base name.
	selected := pocketProviderTrack(pocketQQ, "000MRRQh4Vc0UN", original.Title, original.Artist)
	file = client.findRecording(t.Context(), selected, t.TempDir())
	if file.err != nil || file.recording.ID != selected.ID || file.recording.Title != "处处吻 (完整版|DJ版)" {
		t.Fatal("lost explicit selection", file.recording, file.err)
	}
	file.cleanup()
	checkCalls("detail", "key", "download")

	// A shortened search hit still has to pass the existing detail lookup.
	search = plain
	f := &shelfFiles{dir: t.TempDir()}
	index := loadPocketAvailability(f)
	if err := client.inspectSongs(t.Context(), []pocketTrack{original}, index, false, nil); err != nil {
		t.Fatal(err)
	}
	checkCalls("player", "outer", "NetEase search", "QQ search", "detail")
	if got, known := index.lookup(original); !known || got.ID != "" {
		t.Fatal("inspection accepted a different version", got, known)
	}
	file = client.findRecording(t.Context(), original, t.TempDir())
	if !errors.Is(file.err, errPocketUnavailable) {
		t.Fatal("playback accepted a different version", file.recording, file.err)
	}
	checkCalls("outer", "player", "NetEase search", "QQ search", "detail")

	// A genuine match needs no catalog search on subsequent plays.
	detail = plain
	if err := client.inspectSongs(t.Context(), []pocketTrack{original}, index, true, nil); err != nil {
		t.Fatal(err)
	}
	checkCalls("player", "outer", "NetEase search", "QQ search", "detail", "key", "probe")
	file = client.cachedRecording(t.Context(), original, t.TempDir(), loadPocketAvailability(f))
	if file.err != nil || file.recording != selected {
		t.Fatal("lost verified fallback", file.recording, file.err)
	}
	file.cleanup()
	checkCalls("detail", "key", "download")
}

func TestPocketSongVersionTemporaryFailure(t *testing.T) {
	for _, status := range []int{http.StatusTooManyRequests, http.StatusServiceUnavailable} {
		client := pocketProviderClient()
		client.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
			switch r.URL.Path {
			case "/api/search/get/web":
				return pocketCloudResponse(`{"code":200,"result":{"songs":[]}}`), nil
			case "/cgi-bin/musicu.fcg":
				return pocketCloudResponse(`{"req":{"data":{"body":{"song":{"list":[]}}}}}`), nil
			}
			return &http.Response{StatusCode: status, Body: http.NoBody}, nil
		})
		index := loadPocketAvailability(nil)
		track := pocketProviderTrack(pocketNetease, "316686", "处处吻", "杨千嬅")
		file := client.cachedRecording(t.Context(), track, t.TempDir(), index)
		if _, known := index.lookup(track); known || !errors.Is(file.err, errPocketNetwork) {
			t.Fatal("cached temporary failure", status, file.err)
		}
	}
}
