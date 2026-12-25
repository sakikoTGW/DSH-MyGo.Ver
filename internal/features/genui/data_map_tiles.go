package genui

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// This is a viewport-only XYZ raster layer, not a screenshot of a map. The
// camera, geographic overlays, hit testing and tile composition remain native.
// Providers can be changed without rebuilding; private/self-hosted providers
// must supply their own visible attribution alongside their URL template.
const dataMapTileURL = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"
const dataMapTileUserAgent = "DSH-MyGo/GenUI-native-map"

type dataMapTileKey struct{ z, x, y int }
type dataMapTilePlacement struct {
	key        dataMapTileKey
	x, y, size float32
}
type dataMapTileMeta struct {
	ETag       string    `json:"etag,omitempty"`
	Modified   string    `json:"modified,omitempty"`
	FreshUntil time.Time `json:"freshUntil"`
}
type dataMapTileEntry struct {
	image         *ui.Bitmap
	err           error
	loading       bool
	done          chan struct{}
	used, retryAt time.Time
	meta          dataMapTileMeta
}
type dataMapTileStore struct {
	mu                         sync.Mutex
	entries                    map[dataMapTileKey]*dataMapTileEntry
	waiters                    map[*ui.Context]bool
	running                    int
	template, attribution, dir string
	client                     *http.Client
	now                        func() time.Time
}

var dataMapTilesOnce sync.Once
var dataMapTiles *dataMapTileStore

func dataMapDefaultTiles() *dataMapTileStore {
	dataMapTilesOnce.Do(func() {
		if dataMapTiles != nil {
			return
		}
		template := os.Getenv("DSH_MYGO_MAP_TILE_URL")
		attribution := os.Getenv("DSH_MYGO_MAP_ATTRIBUTION")
		if template == "" {
			template, attribution = dataMapTileURL, "© OpenStreetMap contributors"
		}
		if attribution == "" {
			attribution = "自定义地图提供商（需配置 DSH_MYGO_MAP_ATTRIBUTION）"
		}
		dir := os.Getenv("DSH_MYGO_MAP_CACHE_DIR")
		if dir == "" {
			if base, err := os.UserCacheDir(); err == nil {
				dir = filepath.Join(base, "dsh-mygo", "map-tiles")
			}
		}
		dataMapTiles = newDataMapTileStore(template, attribution, dir, nil)
	})
	return dataMapTiles
}
func newDataMapTileStore(template, attribution, dir string, client *http.Client) *dataMapTileStore {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &dataMapTileStore{entries: map[dataMapTileKey]*dataMapTileEntry{}, waiters: map[*ui.Context]bool{}, template: template, attribution: attribution, dir: dir, client: client, now: time.Now}
}
func dataMapVisibleTiles(st *dataMapState) []dataMapTilePlacement {
	// Camera zoom extends to 20; overzoom the proven raster source range
	// instead of requesting unsupported high-zoom tiles from an XYZ provider.
	z := min(18, max(0, int(math.Floor(st.zoom))))
	n := 1 << z
	size := 256 * math.Exp2(st.zoom-float64(z))
	left, top := st.cx*float64(n)-float64(st.width)/size/2, st.cy*float64(n)-float64(st.height)/size/2
	right, bottom := left+float64(st.width)/size, top+float64(st.height)/size
	out := []dataMapTilePlacement{}
	for y := max(0, int(math.Floor(top+1e-9))); y < min(n, int(math.Ceil(bottom-1e-9))); y++ {
		for x := int(math.Floor(left + 1e-9)); x < int(math.Ceil(right-1e-9)); x++ {
			out = append(out, dataMapTilePlacement{dataMapTileKey{z, ((x % n) + n) % n, y}, float32((float64(x) - left) * size), float32((float64(y) - top) * size), float32(size)})
		}
	}
	// Start at the viewport centre. A request is only started while drawing an
	// actually visible tile; there is no prefetch queue surviving camera moves.
	sort.SliceStable(out, func(i, j int) bool {
		d := func(a dataMapTilePlacement) float64 {
			x, y := float64(a.x+a.size/2-st.width/2), float64(a.y+a.size/2-st.height/2)
			return x*x + y*y
		}
		return d(out[i]) < d(out[j])
	})
	return out
}
func (s *dataMapTileStore) url(k dataMapTileKey) string {
	return strings.NewReplacer("{z}", strconv.Itoa(k.z), "{x}", strconv.Itoa(k.x), "{y}", strconv.Itoa(k.y)).Replace(s.template)
}
func (s *dataMapTileStore) paths(k dataMapTileKey) (string, string) {
	if s.dir == "" {
		return "", ""
	}
	h := sha256.Sum256([]byte(s.url(k)))
	base := filepath.Join(s.dir, hex.EncodeToString(h[:]))
	return base + ".png", base + ".json"
}
func (s *dataMapTileStore) request(c *ui.Context, k dataMapTileKey) (*ui.Bitmap, error, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	e := s.entries[k]
	if e == nil {
		e = &dataMapTileEntry{}
		s.entries[k] = e
	}
	e.used = now
	needs := e.image == nil || !now.Before(e.meta.FreshUntil)
	if needs && c != nil {
		s.waiters[c] = true
	}
	if needs && !e.loading && !now.Before(e.retryAt) && s.running < 4 {
		e.loading = true
		e.done = make(chan struct{})
		s.running++
		go s.load(k, e)
	}
	return e.image, e.err, needs && e.err == nil
}
func (s *dataMapTileStore) load(k dataMapTileKey, e *dataMapTileEntry) {
	bitmap, meta, err := s.fetch(k)
	s.mu.Lock()
	e.loading = false
	s.running--
	e.err = err
	if bitmap != nil {
		e.image, e.meta = bitmap, meta
	}
	if err != nil || !s.now().Before(e.meta.FreshUntil) {
		e.retryAt = s.now().Add(30 * time.Second)
	}
	close(e.done)
	if len(s.entries) > 256 {
		var oldest dataMapTileKey
		var age time.Time
		for key, item := range s.entries {
			if item != e && !item.loading && (age.IsZero() || item.used.Before(age)) {
				oldest, age = key, item.used
			}
		}
		if !age.IsZero() {
			delete(s.entries, oldest)
		}
	}
	waiters := s.waiters
	s.waiters = map[*ui.Context]bool{}
	s.mu.Unlock()
	for c := range waiters {
		c.Invalidate()
	}
}
func dataMapTileDecode(raw []byte) (*ui.Bitmap, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("瓦片不是有效图片: %w", err)
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 1024 || cfg.Height > 1024 || cfg.Width != cfg.Height {
		return nil, fmt.Errorf("无效瓦片尺寸 %d×%d", cfg.Width, cfg.Height)
	}
	return ui.DecodeBitmap(raw)
}
func dataMapTileFresh(h http.Header, now time.Time) time.Time {
	control := strings.ToLower(h.Get("Cache-Control"))
	for _, token := range strings.Split(control, ",") {
		name, _, _ := strings.Cut(strings.TrimSpace(token), "=")
		if name == "no-cache" || name == "no-store" {
			return now
		}
	}
	for _, token := range strings.Split(control, ",") {
		name, value, _ := strings.Cut(strings.TrimSpace(token), "=")
		if name == "max-age" {
			if seconds, err := strconv.ParseInt(strings.Trim(value, "\""), 10, 64); err == nil && seconds >= 0 {
				age, _ := strconv.ParseInt(h.Get("Age"), 10, 64)
				return now.Add(time.Duration(max(0, seconds-age)) * time.Second)
			}
		}
	}
	if expires, err := http.ParseTime(h.Get("Expires")); err == nil {
		return expires
	}
	return now.Add(7 * 24 * time.Hour)
}
func (s *dataMapTileStore) fetch(k dataMapTileKey) (*ui.Bitmap, dataMapTileMeta, error) {
	bodyPath, metaPath := s.paths(k)
	var meta dataMapTileMeta
	var cached []byte
	if bodyPath != "" {
		cached, _ = os.ReadFile(bodyPath)
		if raw, err := os.ReadFile(metaPath); err == nil {
			_ = json.Unmarshal(raw, &meta)
		}
		if len(cached) > 0 && s.now().Before(meta.FreshUntil) {
			if b, err := dataMapTileDecode(cached); err == nil {
				return b, meta, nil
			}
			cached = nil // A damaged file must be repaired rather than trusted.
		}
	}
	fallback := func(err error) (*ui.Bitmap, dataMapTileMeta, error) {
		if len(cached) > 0 {
			if b, decodeErr := dataMapTileDecode(cached); decodeErr == nil {
				return b, meta, fmt.Errorf("显示已看缓存；刷新失败: %w", err)
			}
		}
		return nil, meta, err
	}
	req, err := http.NewRequest(http.MethodGet, s.url(k), nil)
	if err != nil {
		return fallback(err)
	}
	req.Header.Set("User-Agent", dataMapTileUserAgent)
	req.Header.Set("Accept", "image/png,image/*;q=0.8")
	if len(cached) > 0 {
		if meta.ETag != "" {
			req.Header.Set("If-None-Match", meta.ETag)
		}
		if meta.Modified != "" {
			req.Header.Set("If-Modified-Since", meta.Modified)
		}
	}
	response, err := s.client.Do(req)
	if err != nil {
		return fallback(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusNotModified {
		return fallback(fmt.Errorf("底图 HTTP %d", response.StatusCode))
	}
	var raw []byte
	if response.StatusCode == http.StatusNotModified {
		if len(cached) == 0 {
			return nil, meta, fmt.Errorf("底图返回 304 但没有缓存")
		}
		raw = cached
	} else {
		raw, err = io.ReadAll(io.LimitReader(response.Body, (2<<20)+1))
		if err != nil {
			return fallback(err)
		}
		if len(raw) > 2<<20 {
			return fallback(fmt.Errorf("瓦片超过 2 MiB 限制"))
		}
	}
	bitmap, err := dataMapTileDecode(raw)
	if err != nil {
		return fallback(err)
	}
	meta.FreshUntil = dataMapTileFresh(response.Header, s.now())
	if v := response.Header.Get("ETag"); v != "" {
		meta.ETag = v
	}
	if v := response.Header.Get("Last-Modified"); v != "" {
		meta.Modified = v
	}
	if bodyPath != "" && !strings.Contains(response.Header.Get("Cache-Control"), "no-store") {
		if err := os.MkdirAll(s.dir, 0755); err == nil {
			// Separate atomic files: a crash can at worst force revalidation.
			_ = dataMapTileWrite(bodyPath, raw)
			if metadata, e := json.Marshal(meta); e == nil {
				_ = dataMapTileWrite(metaPath, metadata)
			}
			s.pruneDisk()
		}
	}
	return bitmap, meta, nil
}
func dataMapTileWrite(path string, raw []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "tile-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err = f.Write(raw); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
func (s *dataMapTileStore) pruneDisk() {
	// A bounded cache prevents an indefinite trail of viewed map imagery. This
	// does not download anything or build an offline archive.
	files, err := os.ReadDir(s.dir)
	if err != nil || len(files) < 1024 {
		return
	}
	type item struct {
		path string
		size int64
		used time.Time
	}
	items := []item{}
	var total int64
	for _, file := range files {
		if file.IsDir() || !strings.HasSuffix(file.Name(), ".png") {
			continue
		}
		if info, err := file.Info(); err == nil {
			items = append(items, item{filepath.Join(s.dir, file.Name()), info.Size(), info.ModTime()})
			total += info.Size()
		}
	}
	if total <= 256<<20 {
		return
	}
	sort.Slice(items, func(i, j int) bool { return items[i].used.Before(items[j].used) })
	for _, item := range items {
		if total <= 192<<20 {
			break
		}
		_ = os.Remove(item.path)
		_ = os.Remove(strings.TrimSuffix(item.path, ".png") + ".json")
		total -= item.size
	}
}
func dataMapDrawTiles(c *ui.Context, p *ui.Painter, r ui.Rect, st *dataMapState, store *dataMapTileStore) {
	placements := dataMapVisibleTiles(st)
	ready, failed := 0, 0
	firstError := ""
	for _, tile := range placements {
		bitmap, err, _ := store.request(c, tile.key)
		dst := ui.Rect{X: r.X + tile.x, Y: r.Y + tile.y, W: tile.size, H: tile.size}
		if bitmap != nil {
			p.Image(bitmap, dst, ui.Cover)
			ready++
		} else {
			p.Fill(dst, p.Theme().Background, 0)
		}
		if err != nil {
			failed++
			if firstError == "" {
				firstError = err.Error()
			}
		}
	}
	if ready < len(placements) {
		label := "正在加载底图…"
		color := p.Theme().TextMuted
		if failed > 0 {
			label, color = "部分底图未加载", p.Theme().Warning
		}
		w, _ := p.MeasureText(0, ui.Span{Text: label, Size: 12})
		p.Fill(ui.Rect{X: r.X + 8, Y: r.Y + 8, W: w + 16, H: 26}, p.Theme().Surface, 8)
		p.Text(r.X+16, r.Y+14, label, 12, color)
	}
	status := fmt.Sprintf("底图 %d/%d", ready, len(placements))
	if failed > 0 {
		status += fmt.Sprintf(" · %d 块加载失败: %s", failed, firstError)
	} else if ready < len(placements) {
		status += " · 正在加载"
	}
	if status != st.tileStatus {
		st.tileStatus = status
		c.Invalidate()
	}
	st.tileFailed = failed > 0
}
