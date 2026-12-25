//go:build windows

package app

import (
	"bufio"
	"context"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestPocketCloudAudioProxy(t *testing.T) {
	const host = "api.bugpk.com"
	if p := pocketProxyForHost(host, "http=localhost:8080;https=127.0.0.1:8888", "<local>;*.example.com"); p == nil || p.String() != "http://127.0.0.1:8888" {
		t.Fatal("wrong HTTPS proxy")
	}
	if pocketProxyForHost(host, "127.0.0.1:8080", "*.bugpk.com") != nil || pocketProxyForHost(host, "http=localhost:8080", "") != nil || pocketProxyForHost(host, "http://user:pass@localhost:8080", "") != nil {
		t.Fatal("proxy bypass or protocol ignored")
	}
}

// Exercise the actual queue resolver and MP3 frame indexer without opening
// an audio device, a UI window or any of the user's playback state.
func TestPocketCloudAudioLive(t *testing.T) {
	if os.Getenv("MYGO_TEST_POCKET_AUDIO") != "1" {
		t.Skip("optional public network check")
	}
	c := pocketPlaybackClient()
	c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
		begin := time.Now()
		res, e := pocketAudioTransport.RoundTrip(r)
		if e != nil {
			t.Logf("%s %T after %s", r.URL.Host, e, time.Since(begin))
		} else {
			t.Logf("%s status %d after %s", r.URL.Host, res.StatusCode, time.Since(begin))
		}
		return res, e
	})
	dir := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	song := pocketProviderTrack(pocketNetease, "316686", "处处吻", "杨千嬅")
	start := time.Now()
	p, cleanup, err := c.resolve(ctx, song, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var tr pocketAudioTrack
	if err := tr.load(f, bufio.NewReaderSize(f, 32768)); err != nil {
		t.Fatal(err)
	}
	info, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("MP3 %d bytes, %d frames, %d ms, prepared in %s", info.Size(), tr.frames, tr.duration, time.Since(start))
	if tr.duration < 198000 || tr.duration > 200000 {
		t.Fatal("unexpected song length")
	}
	if err := c.probeRecording(ctx, song); err != nil {
		t.Fatal("probe", err)
	}
}
