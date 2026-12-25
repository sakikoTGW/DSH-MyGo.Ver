package genui

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

type dataMapTestTransport func(*http.Request) (*http.Response, error)

func (f dataMapTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func init() {
	// Ordinary behavior tests must never depend on or issue public tile traffic.
	// Network/cache behavior below uses a real local HTTP server. A single real
	// public geography screenshot is opt-in, separate from the regression suite.
	dataMapTiles = newDataMapTileStore("https://map.test/{z}/{x}/{y}.png", "Test tile source", "", &http.Client{Transport: dataMapTestTransport(func(*http.Request) (*http.Response, error) { return nil, fmt.Errorf("offline test tile source") })})
}
func dataMapTestPNG(t *testing.T) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			if x < 128 {
				im.SetRGBA(x, y, color.RGBA{72, 133, 192, 255})
			} else {
				im.SetRGBA(x, y, color.RGBA{109, 167, 100, 255})
			}
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, im); err != nil {
		t.Fatal(err)
	}
	return raw.Bytes()
}
func TestDataMapTilesViewportCoordinates(t *testing.T) {
	st := dataMapState{cx: .5, cy: .5, zoom: 2, width: 512, height: 256}
	tiles := dataMapVisibleTiles(&st)
	if len(tiles) != 4 {
		t.Fatalf("visible only: got %d tiles", len(tiles))
	}
	for _, tile := range tiles {
		if tile.key.z != 2 || tile.key.x < 1 || tile.key.x > 2 || tile.key.y < 1 || tile.key.y > 2 {
			t.Fatalf("wrong XYZ coordinate: %+v", tile)
		}
	}
	st.cx, st.cy, st.zoom = 0, 0, 1.5
	for _, tile := range dataMapVisibleTiles(&st) {
		if tile.key.x < 0 || tile.key.x > 1 || tile.key.y < 0 || tile.key.y > 1 || tile.size < 362 || tile.size > 363 {
			t.Fatalf("dateline/polar/fractional zoom failed: %+v", tile)
		}
	}
	st.cx, st.cy, st.zoom = .5, .5, 20
	overzoom := dataMapVisibleTiles(&st)
	if len(overzoom) != 4 {
		t.Fatalf("overzoom lost visible quadrants: %+v", overzoom)
	}
	for _, tile := range overzoom {
		if tile.key.z != 18 || tile.key.x < 131071 || tile.key.x > 131072 || tile.key.y < 131071 || tile.key.y > 131072 || tile.size != 1024 {
			t.Fatalf("camera zoom20 must enlarge source18 without invalid requests: %+v", tile)
		}
		if tile.x+tile.size <= 0 || tile.x >= st.width || tile.y+tile.size <= 0 || tile.y >= st.height {
			t.Fatalf("overzoom requested offscreen tiles: %+v", tile)
		}
	}
}
func TestDataMapTilesHTTPDiskRevalidationAndOffline(t *testing.T) {
	raw := dataMapTestPNG(t)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Path != "/2/1/1.png" {
			t.Errorf("wrong tile URL %s", r.URL.Path)
		}
		if r.Header.Get("User-Agent") != dataMapTileUserAgent {
			t.Errorf("application identity missing: %q", r.Header.Get("User-Agent"))
		}
		w.Header().Set("Cache-Control", "max-age=3600")
		w.Header().Set("ETag", "\"tile-v1\"")
		if r.Header.Get("If-None-Match") == "\"tile-v1\"" {
			w.WriteHeader(304)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(raw)
	}))
	defer server.Close()
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	store := newDataMapTileStore(server.URL+"/{z}/{x}/{y}.png", "local fixture", t.TempDir(), server.Client())
	store.now = func() time.Time { return now }
	key := dataMapTileKey{2, 1, 1}
	image, meta, err := store.fetch(key)
	if err != nil || image == nil || requests.Load() != 1 || !meta.FreshUntil.Equal(now.Add(time.Hour)) {
		t.Fatalf("download/cache headers: %v requests=%d meta=%+v", err, requests.Load(), meta)
	}
	image, _, err = store.fetch(key)
	if err != nil || image == nil || requests.Load() != 1 {
		t.Fatalf("fresh disk cache made a network request: %v n=%d", err, requests.Load())
	}
	now = now.Add(2 * time.Hour)
	image, meta, err = store.fetch(key)
	if err != nil || image == nil || requests.Load() != 2 || !meta.FreshUntil.Equal(now.Add(time.Hour)) {
		t.Fatalf("conditional 304 failed: %v n=%d meta=%+v", err, requests.Load(), meta)
	}
	server.Close()
	now = now.Add(2 * time.Hour)
	image, _, err = store.fetch(key)
	if image == nil || err == nil || !strings.Contains(err.Error(), "缓存") {
		t.Fatalf("offline did not preserve viewed geography with visible error: image=%v err=%v", image, err)
	}
}
func TestDataMapTilesFailuresAndAsyncLimit(t *testing.T) {
	started := make(chan struct{}, 8)
	release := make(chan struct{})
	raw := dataMapTestPNG(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-release
		w.Header().Set("Cache-Control", "max-age=3600")
		_, _ = w.Write(raw)
	}))
	store := newDataMapTileStore(server.URL+"/{z}/{x}/{y}.png", "test", "", server.Client())
	for x := 0; x < 8; x++ {
		store.request(nil, dataMapTileKey{4, x, 3})
	}
	store.mu.Lock()
	if store.running != 4 {
		t.Fatalf("unbounded/background fetch count %d", store.running)
	}
	done := []chan struct{}{}
	for _, entry := range store.entries {
		if entry.loading {
			done = append(done, entry.done)
		}
	}
	store.mu.Unlock()
	close(release)
	for _, ch := range done {
		select {
		case <-ch:
		case <-time.After(time.Minute):
			t.Fatal("tile worker did not settle")
		}
	}
	server.Close()
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "denied", http.StatusForbidden) }))
	defer broken.Close()
	failed := newDataMapTileStore(broken.URL, "test", "", broken.Client())
	if image, _, err := failed.fetch(dataMapTileKey{}); image != nil || err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("HTTP failure concealed: %v", err)
	}
	if _, err := dataMapTileDecode([]byte("<html>portal</html>")); err == nil {
		t.Fatal("HTML accepted as map imagery")
	}
	old := dataMapTiles
	dataMapTiles = failed
	defer func() { dataMapTiles = old }()
	tt := ui.NewTester(dataTestView(dataTestNode(t, `{"type":"map","center":[0,0],"zoom":0,"height":200}`), Options{}), 420, 500)
	failed.mu.Lock()
	channels := []chan struct{}{}
	for _, e := range failed.entries {
		if e.loading {
			channels = append(channels, e.done)
		}
	}
	failed.mu.Unlock()
	for _, ch := range channels {
		select {
		case <-ch:
		case <-time.After(time.Minute):
			t.Fatal("error load did not settle")
		}
	}
	tt.Frame()
	if !tt.HasText("加载失败") || !tt.HasText("403") {
		t.Fatalf("visible tile error missing: %v", tt.Texts())
	}
}
func TestDataMapNativeTilePixelsAndCachingRules(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		header string
		age    time.Duration
	}{{"max-age=3600, no-cache", 0}, {"max-age=3600, no-store", 0}, {"max-age=3600", time.Hour}, {"", 7 * 24 * time.Hour}} {
		h := http.Header{}
		h.Set("Cache-Control", tc.header)
		if got := dataMapTileFresh(h, now); !got.Equal(now.Add(tc.age)) {
			t.Fatalf("cache header %q: %v", tc.header, got)
		}
	}
	raw := dataMapTestPNG(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "max-age=3600")
		_, _ = w.Write(raw)
	}))
	defer server.Close()
	store := newDataMapTileStore(server.URL+"/{z}/{x}/{y}.png", "native pixel fixture", t.TempDir(), server.Client())
	key := dataMapTileKey{0, 0, 0}
	bitmap, meta, err := store.fetch(key)
	if err != nil {
		t.Fatal(err)
	}
	store.entries[key] = &dataMapTileEntry{image: bitmap, meta: meta, used: now}
	old := dataMapTiles
	dataMapTiles = store
	defer func() { dataMapTiles = old }()
	tt := ui.NewTester(dataTestView(dataTestNode(t, `{"type":"map","center":[0,0],"zoom":0,"height":256}`), Options{}), 420, 500)
	r, ok := tt.Find("地图画布")
	if !ok {
		t.Fatal("native map canvas missing")
	}
	im := tt.Image()
	left := im.RGBAAt(int(r.X+r.W/2-50), int(r.Y+r.H/2+30))
	right := im.RGBAAt(int(r.X+r.W/2+50), int(r.Y+r.H/2+30))
	if left.B <= left.R || right.G <= right.B {
		t.Fatalf("decoded HTTP tile pixels not composed at geographic position: left=%v right=%v", left, right)
	}
	dataTestShot(t, "map-native-tile-composition", im)
}
func TestDataMapNativeRealBasemapProof(t *testing.T) {
	if os.Getenv("GENUI_MAP_REAL_TILE_PROOF") == "" {
		t.Skip("opt-in single public tile proof")
	}
	store := newDataMapTileStore(dataMapTileURL, "© OpenStreetMap contributors", t.TempDir(), nil)
	key := dataMapTileKey{10, 511, 340}
	bitmap, meta, err := store.fetch(key)
	if err != nil {
		t.Fatal(err)
	}
	store.entries[key] = &dataMapTileEntry{image: bitmap, meta: meta, used: time.Now()}
	old := dataMapTiles
	dataMapTiles = store
	defer func() { dataMapTiles = old }()
	node := dataTestNode(t, `{"type":"map","title":"伦敦 · OpenStreetMap 原生底图","zoom":10,"height":256,"locations":[{"id":"london","label":"London","coordinates":[-0.1276,51.5072]},{"id":"westminster","label":"Westminster","coordinates":[-0.1246,51.4995]}],"routes":[{"id":"route","label":"输入坐标连线","coordinates":[[-0.1276,51.5072],[-0.1246,51.4995]]}]}`)
	lon, lat := dataUnproject((float64(key.x)+.5)/1024, (float64(key.y)+.5)/1024)
	node.Fields["center"] = []any{lon, lat}
	tt := ui.NewTester(dataTestView(node, Options{State: NewState()}), 280, 900)
	tt.Frame()
	dataTestClick(t, tt, "地图选项")
	if tt.HasText("加载失败") || !tt.HasText("底图 1/1") {
		t.Fatalf("real tile failed: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	dataTestShot(t, "map-real-osm-basemap", tt.Image())
}
