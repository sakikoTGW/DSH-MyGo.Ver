package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pocketProbeFrames() []byte {
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0x64})
	return bytes.Repeat(frame, 8)
}

func TestPocketProbeLocal(t *testing.T) {
	c := pocketProviderClient()
	c.Transport = pocketRoundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("sent local information")
		return nil, nil
	})
	wav := make([]byte, 44+16)
	copy(wav, "RIFF")
	copy(wav[8:], "WAVEfmt ")
	copy(wav[36:], "data")
	for at, value := range map[int]uint32{4: 52, 16: 16, 24: 8000, 28: 8000, 40: 16} {
		binary.LittleEndian.PutUint32(wav[at:], value)
	}
	wav[20], wav[22], wav[32], wav[34] = 1, 1, 1, 8
	for _, tc := range []struct {
		name string
		body []byte
		want error
	}{
		{"song.wav", wav, nil},
		{"short.wav", wav[:46], errPocketUnavailable},
		{"song.mp3", pocketProbeFrames(), nil},
		{"one.mp3", pocketProbeFrames()[:417], errPocketUnavailable},
		{"empty.mp3", []byte{}, errPocketUnavailable},
		{"gone.mp3", nil, errPocketUnavailable},
	} {
		path := filepath.Join(t.TempDir(), tc.name)
		if tc.body != nil {
			if err := os.WriteFile(path, tc.body, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if err := c.probeRecording(t.Context(), pocketLocalTrack(path)); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
		}
	}
}

func pocketProbeRange(t *testing.T, r *http.Request, body []byte, off int) *http.Response {
	t.Helper()
	end := off + pocketProbeBytes
	if r.Header.Get("Range") != fmt.Sprintf("bytes=%d-%d", off, end-1) || r.Header.Get("Accept-Encoding") != "identity" {
		t.Fatal("incorrect range or compression requested")
	}
	return &http.Response{StatusCode: http.StatusPartialContent, ContentLength: pocketProbeBytes,
		Header: http.Header{"Content-Type": {"audio/mpeg"}, "Content-Range": {fmt.Sprintf("bytes %d-%d/%d", off, end-1, len(body))}},
		Body:   io.NopCloser(bytes.NewReader(body[off:end]))}
}

func TestPocketProbeCloudRecordings(t *testing.T) {
	c := pocketProviderClient()
	var meta, samples, outer int
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Fatal("account information sent")
		}
		switch r.URL.Host {
		case "music.163.com":
			switch r.URL.Path {
			case "/api/song/enhance/player/url":
				meta++
				if r.URL.Query().Get("ids") != "[11,22,33,44,55,66]" {
					t.Fatal("wrong batch")
				}
				return pocketCloudResponse(`{"code":200,"data":[
					{"id":22,"code":200,"freeTrialInfo":{"start":0,"end":30}},
					{"id":11,"code":200,"size":3336,"time":210,"type":"mp3","url":"http://m1.music.126.net/a.mp3"},
					{"id":44,"code":404},{"id":55,"code":500},{"id":66,"code":200,"url":null}]}`), nil
			case "/song/media/outer/url":
				outer++
				location := "http://m1.music.126.net/b.mp3"
				switch r.URL.Query().Get("id") {
				case "33.mp3", "66.mp3":
				case "44.mp3":
					location = "http://music.163.com/404"
				case "55.mp3":
					return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
				default:
					t.Fatal("unnecessary or restricted retry")
				}
				return &http.Response{StatusCode: 302, Header: http.Header{"Location": {location}}, Body: http.NoBody}, nil
			}
		case "m1.music.126.net":
			samples++
			return pocketProbeRange(t, r, pocketProbeFrames(), 0), nil
		}
		t.Fatal("untrusted endpoint")
		return nil, nil
	})
	got := c.probeCloudRecordings(t.Context(), []string{"11", "22", "33", "44", "55", "66", "11", "bad"})
	if meta != 1 || outer != 4 || samples != 3 || len(got) != 7 {
		t.Fatal(meta, outer, samples, got)
	}
	for id, expected := range map[string]error{"11": nil, "22": errPocketUnavailable, "33": nil, "44": errPocketUnavailable,
		"55": errPocketNetwork, "66": nil, "bad": errPocketSource} {
		if err, ok := got[id]; !ok || !errors.Is(err, expected) {
			t.Errorf("%s: got %v, want %v", id, err, expected)
		}
	}
}

func TestPocketProbeCloudFailureAndCancel(t *testing.T) {
	for _, body := range []string{"<html>", `{"code":429}`, `{"code":503}`} {
		c := pocketProviderClient()
		calls := 0
		c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			return pocketCloudResponse(body), nil
		})
		if err := c.probeRecording(t.Context(), pocketTrack{ID: "netease:23"}); !errors.Is(err, errPocketNetwork) {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		got := c.probeCloudRecordings(ctx, []string{"23", "24"})
		if calls != 1 || !errors.Is(got["23"], context.Canceled) || !errors.Is(got["24"], context.Canceled) {
			t.Fatal(calls, got)
		}
	}
}

func TestPocketProbeQQ(t *testing.T) {
	for _, tc := range []struct {
		locked int
		answer string
		want   error
	}{
		{0, `{"req_0":{"data":{"sip":["https://aqqmusic.tc.qq.com/"],"midurlinfo":[{"result":0,"purl":"M5000048yONg1OiVyU.mp3?vkey=guest"}]}}}`, nil},
		{1, "", errPocketUnavailable},
		{0, `{"req_0":{"data":{}}}`, errPocketNetwork},
	} {
		c := pocketProviderClient()
		c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
				t.Fatal("account information sent")
			}
			switch r.URL.Host {
			case "u.y.qq.com":
				data := r.URL.Query().Get("data")
				switch {
				case strings.Contains(data, "get_song_detail_yqq"):
					return pocketCloudResponse(fmt.Sprintf(`{"req_0":{"data":{"track_info":{"mid":"0048yONg1OiVyU","pay":{"pay_play":%d},"file":{"media_mid":"0048yONg1OiVyU"}}}}}`, tc.locked)), nil
				case strings.Contains(data, "CgiGetVkey") && tc.locked == 0:
					return pocketCloudResponse(tc.answer), nil
				}
			case "aqqmusic.tc.qq.com":
				return pocketProbeRange(t, r, pocketProbeFrames(), 0), nil
			}
			t.Fatal("unexpected or restricted request")
			return nil, nil
		})
		err := c.probeRecording(t.Context(), pocketTrack{ID: "qq:0048yONg1OiVyU"})
		if !errors.Is(err, tc.want) {
			t.Errorf("got %v, want %v", err, tc.want)
		}
	}
}

func TestPocketProbeSkipsArtworkAndLimitsIgnoredRange(t *testing.T) {
	const endpoint = "https://m1.music.126.net/public.mp3"
	c := pocketProviderClient()
	art := make([]byte, 4106)
	copy(art, []byte{'I', 'D', '3', 4, 0, 0, 0, 0, 32, 0})
	audio := append(art, pocketProbeFrames()...)
	calls := 0
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		off := calls * len(art)
		calls++
		return pocketProbeRange(t, r, audio, off), nil
	})
	if err := c.probeMedia(t.Context(), endpoint, int64(len(audio))); err != nil || calls != 2 {
		t.Fatal(err, calls)
	}
	stream := bytes.NewReader(pocketProbeFrames())
	c.Transport = pocketRoundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, ContentLength: stream.Size(), Body: io.NopCloser(stream)}, nil
	})
	if err := c.probeMedia(t.Context(), endpoint, 0); err != nil || stream.Len() != int(stream.Size())-pocketProbeBytes {
		t.Fatal(err, stream.Len())
	}
}

func TestPocketProbeRejectsNonAudioAndStaleResponses(t *testing.T) {
	for _, tc := range []string{"html", "one frame", "redirect", "wrong range", "wrong size", "429"} {
		c := pocketProviderClient()
		c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
			res := pocketProbeRange(t, r, pocketProbeFrames(), 0)
			switch tc {
			case "html":
				res.Header.Set("Content-Type", "text/html")
			case "one frame":
				res.Body = io.NopCloser(bytes.NewReader(append(pocketProbeFrames()[:417:417], make([]byte, pocketProbeBytes-417)...)))
			case "redirect":
				res.StatusCode = 302
				res.Header.Set("Location", "https://example.invalid/x.mp3")
			case "wrong range":
				res.Header.Set("Content-Range", "bytes 1-1536/3336")
			case "wrong size":
				res.Header.Set("Content-Range", "bytes 0-1535/3337")
			case "429":
				res.StatusCode = 429
			}
			return res, nil
		})
		if err := c.probeMedia(t.Context(), "https://m1.music.126.net/public.mp3", 3336); !errors.Is(err, errPocketNetwork) {
			t.Error(tc, err)
		}
	}
}
