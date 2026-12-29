package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
)

// Keep one small cover per current track. Never persist a media URL.
type pocketLine struct {
	ms          int
	text        string
	translation string
	marks       []pocketWordMark
}
type pocketAlbum struct {
	thumb       bool
	id          string
	cover, wash *ui.Bitmap
	tint        ui.Color
	lines       []pocketLine
}

func (a pocketAlbum) ink(c *ui.Context) ui.Color {
	ink := c.Theme().Text
	if a.tint.A == 0 || c.Preferences().HighContrast {
		return ink
	}
	if c.Theme().Dark {
		return ui.Hex("#fffdf8").Mix(a.tint, .23)
	}
	return ink.Mix(a.tint, .25)
}

const maxPocketCover = 256 << 10
const maxPocketLocalCover = 2 << 20
const maxPocketLRC = 48 << 10

func pocketLyrics(src string) []pocketLine {
	if len(src) > maxPocketLRC || !utf8.ValidString(src) {
		return nil
	}
	var lines []pocketLine
	offset := 0
	repeatBudget := maxPocketLRC
	for line := range strings.SplitSeq(strings.TrimPrefix(src, "\ufeff"), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[offset:") {
			if n, err := strconv.Atoi(strings.TrimSuffix(line[8:], "]")); err == nil && n >= -60000 && n <= 60000 {
				offset = n
			}
			continue
		}
		start := len(lines)
		for strings.HasPrefix(line, "[") {
			tag, tail, found := strings.Cut(line[1:], "]")
			if !found {
				break
			}
			line = tail
			if ms, ok := pocketLyricStamp(tag); ok {
				lines = append(lines, pocketLine{ms: ms})
			}
		}
		if start == len(lines) {
			continue
		}
		line = strings.TrimSpace(line)
		var marks []pocketWordMark
		if strings.Contains(line, "<") {
			line, marks = pocketMarkedText(line, lines[start].ms, false)
		}
		if len(line) > 768 {
			lines = lines[:start]
			continue
		}
		for i := start; i < len(lines); i++ {
			lines[i].text = line
			if i == start {
				lines[i].marks = marks
			} else if len(marks) > 0 && len(marks) <= repeatBudget {
				// A single line can repeat at many timestamps. Keep expansion
				// linear in the LRC size, retaining even pathological repeats.
				repeatBudget -= len(marks)
				lines[i].marks = slices.Clone(marks)
				lines[i].shiftMarks(lines[i].ms - lines[start].ms)
			}
		}
	}
	for i := range lines {
		lines[i].ms = max(0, lines[i].ms-offset)
		lines[i].shiftMarks(-offset)
	}
	slices.SortStableFunc(lines, func(a, b pocketLine) int { return a.ms - b.ms })
	// Bilingual LRC files often store the translation at the same timestamp.
	// Preserve empty timestamps between verses as explicit rests.
	out := lines[:0]
	var translation strings.Builder
	for i, l := range lines {
		if len(out) == 0 || out[len(out)-1].ms != l.ms {
			out = append(out, l)
		} else if prev := &out[len(out)-1]; prev.text == "" || prev.text == l.text && len(l.marks) > len(prev.marks) {
			*prev = l
		} else if l.text != "" && prev.text != l.text {
			if translation.Len() > 0 {
				translation.WriteByte(' ')
			}
			translation.WriteString(l.text)
		}
		if i+1 == len(lines) || l.ms != lines[i+1].ms {
			out[len(out)-1].translation = translation.String()
			translation.Reset()
		}
	}
	return out
}

func (a pocketAlbum) currentLine(ms int) int {
	i, _ := slices.BinarySearchFunc(a.lines, ms+1, func(l pocketLine, n int) int { return l.ms - n })
	return i - 1
}

func (a *pocketAlbum) decodeCover(r io.ReadSeeker) {
	cfg, kind, err := image.DecodeConfig(io.LimitReader(r, maxPocketCover))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return
	}
	limit := 384
	if kind == "jpeg" {
		limit = 640
	} else if kind != "png" {
		return
	}

	if _, err = r.Seek(0, io.SeekStart); err != nil {
		return
	}
	var pic image.Image
	if cfg.Width > limit || cfg.Height > limit {
		pic = pocketLargeCover(r, cfg.Width, cfg.Height)
		if pic == nil {
			return
		}
		cfg.Width, cfg.Height = pic.Bounds().Dx(), pic.Bounds().Dy()
	} else {
		pic, _, err = image.Decode(io.LimitReader(r, maxPocketLocalCover))
		if err != nil || pic.Bounds().Dx() != cfg.Width || pic.Bounds().Dy() != cfg.Height {
			return
		}
	}
	size := min(180, cfg.Width, cfg.Height)
	if a.thumb {
		size = min(size, 72)
	}
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	mid := pic.Bounds().Min.Add(image.Pt(cfg.Width/2, cfg.Height/2))
	edge := min(cfg.Width, cfg.Height)
	crop := image.Rect(0, 0, edge, edge).Add(mid.Sub(image.Pt(edge/2, edge/2)))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), pic, crop, draw.Src, nil)
	a.cover = ui.NewBitmap(dst)
	if a.thumb {
		return
	}
	// Interpolate the cover's low-frequency colours behind the controls.
	// The GPU only needs a 6-by-6 texture instead of a full window blur.
	wash := image.NewRGBA(image.Rect(0, 0, 6, 6))
	draw.ApproxBiLinear.Scale(wash, wash.Bounds(), dst, dst.Bounds(), draw.Src, nil)
	a.wash = ui.NewBitmap(wash)
	// Keep saturated highlights from disappearing into the grey average of
	// a dark jacket. Group by dominant channel so opposite colours don't
	// cancel each other. This runs only when the cover changes.
	type swatch struct{ r, g, b, weight int }
	var palette [4]swatch
	for y := 0; y < size; y += 8 {
		for x := 0; x < size; x += 8 {
			c := dst.RGBAAt(x, y)
			if c.A < 128 {
				continue
			}
			r, g, b := int(c.R), int(c.G), int(c.B)
			high := max(r, g, b)
			chroma := high - min(r, g, b)
			bin, weight := 3, 1
			if chroma >= 20 {
				switch high {
				case r:
					bin = 0
				case g:
					bin = 1
				case b:
					bin = 2
				}
				weight = 1 + (chroma * high >> 9)
			}
			v := &palette[bin]
			v.r += r * weight
			v.g += g * weight
			v.b += b * weight
			v.weight += weight
		}
	}
	lead := palette[3]
	for _, v := range palette[:3] {
		if v.weight > lead.weight {
			lead = v
		}
	}
	if n := lead.weight; n > 0 {
		a.tint = ui.Color{R: uint8(lead.r / n), G: uint8(lead.g / n), B: uint8(lead.b / n), A: 255}
	}
}

// Scan ID3v2.3/2.4 headers without reading the entire tag or audio file.
// An ordinary front-cover APIC is decoded through a bounded section.
func (a *pocketAlbum) embedded(f *os.File) {
	var h [10]byte
	if _, err := f.ReadAt(h[:], 0); err != nil || string(h[:3]) != "ID3" || (h[3] != 3 && h[3] != 4) || h[5]&0xc0 != 0 {
		return
	}
	size := func(b []byte, sync bool) int64 {
		if !sync {
			return int64(binary.BigEndian.Uint32(b))
		}
		var n int64
		for _, v := range b {
			if v >= 128 {
				return -1
			}
			n = n*128 + int64(v)
		}
		return n
	}
	v4 := h[3] == 4
	end := 10 + size(h[6:], true)
	at := int64(10)
	for i := 0; i < 256 && at+10 <= end; i++ {
		if _, err := f.ReadAt(h[:], at); err != nil {
			return
		}
		at += 10
		n := size(h[4:8], v4)
		if n <= 0 || at+n > end {
			return
		}
		if string(h[:4]) == "APIC" && h[9] == 0 && n <= maxPocketLocalCover {
			var info [512]byte
			data := info[:min(n, 512)]
			if _, err := f.ReadAt(data, at); err != nil {
				return
			}
			mime := bytes.IndexByte(data[1:], 0) + 1
			if mime < 2 || mime+2 >= len(data) {
				return
			}
			step := 1
			if data[mime+1] != 3 && data[mime+1] != 0 {
				at += n
				continue
			}
			if data[0] == 1 || data[0] == 2 {
				step = 2
			}
			for j := mime + 2; j+step <= len(data); j += step {
				if data[j] == 0 && data[j+step-1] == 0 {
					off := int64(j + step)
					a.decodeCover(io.NewSectionReader(f, at+off, n-off))
					if a.cover != nil {
						return
					}
					break
				}
			}
		}
		at += n
	}
}

func (a *pocketAlbum) local(path string) {
	base := strings.TrimSuffix(path, filepath.Ext(path))
	if !a.thumb {
		if f, err := pocketLocalFile(base + ".lrc"); err == nil {
			raw, e := io.ReadAll(io.LimitReader(f, maxPocketLRC+1))
			f.Close()
			if e == nil {
				a.lines = pocketLyrics(string(raw))
			}
		}
	}
	if strings.EqualFold(filepath.Ext(path), ".mp3") {
		if f, err := pocketLocalFile(path); err == nil {
			a.embedded(f)
			f.Close()
		}
	}
	for _, name := range []string{base + ".jpg", base + ".jpeg", base + ".png", filepath.Join(filepath.Dir(path), "folder.jpg"), filepath.Join(filepath.Dir(path), "cover.jpg"), filepath.Join(filepath.Dir(path), "cover.png")} {
		if a.cover != nil {
			return
		}
		if f, err := pocketLocalFile(name); err == nil {
			a.decodeCover(f)
			f.Close()
		}
	}
}

func (a *pocketAlbum) online(ctx context.Context, c pocketSourceClient, t pocketTrack, preview func(pocketAlbum)) {
	if pocketTrackURL(t) == "" {
		return
	}
	source, id, _ := strings.Cut(t.ID, ":")
	if source == "program" {
		_, audioID, ok := pocketProgramIDs(t.ID)
		if ok {
			a.onlineCover(ctx, c, "netease", audioID)
		}
		return
	}
	// Independent requests. Publish the first result without holding lyrics
	// behind a slow cover CDN, or delaying artwork for a missing lyric.
	cover := make(chan pocketAlbum, 1)
	go func() {
		var art pocketAlbum
		art.onlineCover(ctx, c, source, id)
		cover <- art
	}()
	lyrics := make(chan []pocketLine, 1)
	go func() { lyrics <- c.onlineLyrics(ctx, source, id) }()
	for i := 0; i < 2; i++ {
		select {
		case art := <-cover:
			a.cover, a.wash, a.tint = art.cover, art.wash, art.tint
		case lines := <-lyrics:
			a.lines = lines
		}
		if i == 0 && preview != nil && (a.cover != nil || len(a.lines) > 0) {
			preview(*a)
		}
	}
}

func (c pocketSourceClient) onlineLyrics(ctx context.Context, source, id string) []pocketLine {
	switch source {
	case "netease":
		// Word times and their aligned translation are optional fields of
		// the same public response. No second request on a track change.
		var lrc struct{ Lrc, Tlyric, Yrc, Ytlrc struct{ Lyric string } }
		if c.metadata(ctx, "https://music.163.com/api/song/lyric?id="+id+"&lv=1&tv=1&yv=0&ytv=0", &lrc) == nil {
			return pocketCloudLyrics(lrc.Lrc.Lyric, lrc.Tlyric.Lyric, lrc.Yrc.Lyric, lrc.Ytlrc.Lyric)
		}
	case "qq":
		return c.qqLyrics(ctx, id)
	}
	return nil
}

func (a *pocketAlbum) onlineCover(ctx context.Context, c pocketSourceClient, source, id string) {
	cover := ""
	switch source {
	case "netease":
		type album struct{ PicURL string }
		var info struct {
			Songs []struct {
				ID        int64
				Album, Al album
			}
		}
		if c.metadata(ctx, "https://music.163.com/api/song/detail?ids="+url.QueryEscape("["+id+"]"), &info) != nil || len(info.Songs) != 1 {
			return
		}
		song := info.Songs[0]
		if strconv.FormatInt(song.ID, 10) != id {
			return
		}
		raw := song.Album.PicURL
		if raw == "" {
			raw = song.Al.PicURL
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !strings.HasSuffix(u.Host, ".music.126.net") || u.User != nil {
			return
		}
		u.Scheme = "https"
		u.RawQuery = "param=180y180"
		cover = u.String()
	case "qq":
		song, err := c.qqSong(ctx, id)
		if err != nil || !pocketMid.MatchString(song.Album.Mid) {
			return
		}
		cover = "https://y.gtimg.cn/music/photo_new/T002R150x150M000" + song.Album.Mid + ".jpg"
	default:
		return
	}
	r, err := c.get(ctx, cover)
	if err != nil {
		return
	}
	defer r.Body.Close()
	if r.StatusCode != 200 || r.ContentLength > maxPocketCover {
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxPocketCover+1))
	if err == nil && len(data) <= maxPocketCover {
		a.decodeCover(bytes.NewReader(data))
	}
}

func (s *shelfController) loadPocketAlbum() {
	p := &s.pocket
	t, w := p.current, s.window
	media := p.recording()
	if t.ID == "" || p.album.id == t.ID || w == nil {
		return
	}
	if p.cancelAlbum != nil {
		p.cancelAlbum()
	}
	ctx, cancel := context.WithTimeout(s.ctx, 8*time.Second)
	p.cancelAlbum = cancel
	p.album = pocketAlbum{id: t.ID}
	publish := func(a pocketAlbum, done bool) {
		if ctx.Err() == context.Canceled {
			return
		}
		w.Update(func() {
			if s.closed || s.window != w || p.current.ID != t.ID || p.album.id != t.ID || media.ID != p.recording().ID {
				return
			}
			p.album = a
			s.refreshDesktopLyrics()
			if done {
				p.cancelAlbum = nil
			}
			w.Invalidate()
		})
	}
	go func() {
		defer cancel()
		a := pocketAlbum{id: t.ID}
		if t.Path != "" {
			a.local(t.Path)
		} else {
			a.online(ctx, pocketProviderClient(), media, func(part pocketAlbum) { publish(part, false) })
		}
		publish(a, true)
	}()
}
