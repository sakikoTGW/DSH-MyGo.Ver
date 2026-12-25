package app

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Synthetic cover for testing the decoder. Never included in the app.
func pocketTestCover(t *testing.T, size int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			u, v := float64(x)/float64(size), float64(y)/float64(size)
			noise := float64((x*19 + y*13 + x*y*15) % 15)
			c := color.RGBA{uint8(115 + v*200 + noise), uint8(112 + v*98 + noise), uint8(160 - v*54 + noise), 255}
			if math.Hypot(u-.62, v-.39) < .139 {
				c = color.RGBA{255, 237, 187, 255}
			}
			for j := range 5 {
				i := float64(j)
				if v > .49+.12*i+.083*math.Sin(6*u+7*i)+.017*math.Sin(16*u+17*i)+noise*.0005 {
					c = color.RGBA{uint8(145 - 32*i + noise), uint8(88 - 15*i + noise), uint8(122 - 16*i + noise), 255}
				}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func pocketTestTag(jpg []byte, v4 bool) []byte {
	payload := append([]byte("\x00image/jpeg\x00\x03\x00"), jpg...)
	buf := append([]byte("ID3\x03\x00\x00\x00\x00\x00\x00APIC\x00\x00\x00\x00\x00\x00"), payload...)
	put := func(b []byte, n int) {
		for j := 3; j >= 0; j-- {
			b[j] = byte(n & 127)
			n >>= 7
		}
	}
	put(buf[6:10], len(buf)-10)
	if v4 {
		buf[3] = 4
		put(buf[14:18], len(payload))
	} else {
		binary.BigEndian.PutUint32(buf[14:18], uint32(len(payload)))
	}
	return buf
}

func TestPocketRealCoverAndLyrics(t *testing.T) {
	dir := t.TempDir()
	song := filepath.Join(dir, "sample.mp3")
	write := func(name string, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("sample.lrc", []byte("[offset:100]\n[00:04][00:09.75]later\n[00:01.05]first\n[04:63]invalid"))
	for _, size := range []int{180, 1024} {
		if size > 640 && runtime.GOOS != "windows" {
			continue
		}
		jpg := pocketTestCover(t, size)
		for _, v4 := range []bool{false, true} {
			write("sample.mp3", pocketTestTag(jpg, v4))
			var a pocketAlbum
			a.local(song)
			if a.cover == nil || a.wash == nil || a.tint.R < 75 {
				t.Fatalf("missing APIC %d v4=%t", size, v4)
			}
			if w, h := a.cover.Size(); w != 180 || h != 180 {
				t.Fatal("oversize", w, h)
			}
			if len(a.lines) != 3 || a.currentLine(949) != -1 || a.currentLine(950) != 0 || a.currentLine(3900) != 1 || a.lines[2].ms != 9650 {
				t.Fatal(a.lines)
			}
		}
	}
	write("sample.mp3", []byte("ID3"))
	write("sample.jpg", pocketTestCover(t, 90))
	var a pocketAlbum
	a.local(song)
	if a.cover == nil {
		t.Fatal("no adjacent cover")
	}
}

func TestPocketProviderCover(t *testing.T) {
	jpg := pocketTestCover(t, 150)
	for _, provider := range []string{pocketNetease, pocketQQ} {
		c := pocketProviderClient()
		id := "123"
		if provider == pocketQQ {
			id = "000aabbccdd123"
		}
		c.Transport = pocketRoundTrip(func(r *http.Request) (*http.Response, error) {
			body := ""
			switch r.URL.Host + r.URL.Path {
			case "music.163.com/api/song/lyric":
				body = `{"lrc":{"lyric":"[00:00]start"}}`
			case "music.163.com/api/song/detail":
				body = `{"songs":[{"id":123,"album":{"picUrl":"https://p1.music.126.net/art.jpg"}}]}`
			case "c.y.qq.com/lyric/fcgi-bin/fcg_query_lyric_new.fcg":
				body = `{"lyric":"WzAwOjAwXXN0YXJ0"}`
			case "u.y.qq.com/cgi-bin/musicu.fcg":
				body = `{"req_0":{"data":{"track_info":{"mid":"000aabbccdd123","album":{"mid":"000aabbccdd321"}}}}}`
			case "p1.music.126.net/art.jpg", "y.gtimg.cn/music/photo_new/T002R150x150M000000aabbccdd321.jpg":
				body = string(jpg)
			default:
				t.Error("unexpected request", r.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		})
		var album pocketAlbum
		album.online(t.Context(), c, pocketProviderTrack(provider, id, "title", "artist"), nil)
		if album.cover == nil || len(album.lines) != 1 || album.lines[0].text != "start" {
			t.Fatal(provider, album.lines)
		}
	}
}

func TestPocketOrder(t *testing.T) {
	a := pocketProviderTrack(pocketNetease, "123", "a", "a")
	b := pocketProviderTrack(pocketNetease, "456", "b", "b")
	q := pocketQueue{tracks: []pocketTrack{a, {Title: "info"}, b}, current: b}
	if _, ok := q.nextSong(1, true); ok {
		t.Fatal("order should stop")
	}
	for _, order := range []pocketOrder{pocketLoop, pocketShuffle} {
		q.mode = order
		if n, ok := q.nextSong(1, true); !ok || n.ID != a.ID {
			t.Fatal(n, order)
		}
	}
}
