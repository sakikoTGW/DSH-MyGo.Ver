package app

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPocketDailyMixRestAndReview(t *testing.T) {
	_, v, b := pocketDiscoveryTester(t)
	v.Move(15, 45)
	v.Advance(200 * time.Millisecond)
	m := b.daily.discovery.mix
	for _, label := range []string{"暂停流动", "继续流动"} {
		shelfClick(t, v, "连接选项")
		if err := v.ChooseMenuItem(label); err != nil {
			t.Fatal(err)
		}
		v.Frame()
		x := m.flow.position
		for range 21 {
			v.Advance(time.Second / 30)
		}
		if (label == "暂停流动") != (x == m.flow.position) {
			t.Fatal(label, m.flow)
		}
	}
	v.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1})
	v.Frame()
	x := m.flow.position
	for range 15 {
		v.Advance(time.Second / 30)
	}
	if m.flow.position != x {
		t.Fatal("motion not reduced")
	}
	v.Scroll(152, 264, 0, 132)
	if m.flow.position <= x {
		t.Fatal("forward scrolling disabled")
	}
	v.Scroll(152, 264, 132, 0)
	if delta := m.flow.position - x; delta < -.001 || delta > .001 {
		t.Fatal("reverse drift", delta)
	}
	fresh := newPocketDailyMix(b.daily.source, b.tracks, m)
	fresh.advance()
	if fresh.rows[0].track.ID == m.rows[0].track.ID || b.tracks[0] != m.rows[0].track {
		t.Fatal("didn't prioritize an unseen song", fresh.rows)
	}
}

func TestPocketDailyMixSlowCatalog(t *testing.T) {
	_, v, b := pocketDiscoveryTester(t)
	m := b.daily.discovery.mix
	if len(m.rows) != 1 {
		t.Fatalf("expected the first song while the catalog starts, got %d rows", len(m.rows))
	}
	_, cancel := context.WithCancel(t.Context())
	defer cancel()
	m.cancel = cancel
	m.waitingSince = m.start
	v.Advance(820 * time.Millisecond)
	if len(m.rows) != 2 || m.rows[1].track != b.tracks[1] {
		t.Fatal("a slow catalog blocked ready picks", m.rows)
	}
	m.stop()
	v.Frame()
	if len(m.rows) != dailyMixPage || m.rows[1].track != b.tracks[1] || m.rows[2].kind != "playlist" {
		t.Fatal("late batch changed earlier choices", m.rows)
	}
}

func TestPocketDailyMixDuplicateFM(t *testing.T) {
	m := newPocketDailyMix(pocketQQ, nil, nil)
	t1 := pocketProviderTrack(pocketQQ, "mockTrack00001", "单曲", "甲")
	t2 := pocketProviderTrack(pocketQQ, "mockTrack00002", "新单曲", "乙")
	m.seen[t1.ID] = true
	l := &m.lanes[0]
	m.accept(l, pocketDiscoveryBatch{tracks: []pocketTrack{t1}, more: true})
	if l.done || l.next != 1 || len(l.pending) != 0 {
		t.Fatal("stopped at first duplicate", l)
	}
	m.accept(l, pocketDiscoveryBatch{tracks: []pocketTrack{t1, t2}, more: true})
	if l.done || len(l.pending) != 1 || l.pending[0].track != t2 {
		t.Fatal(l)
	}
	l.pending = nil
	for range 2 {
		m.accept(l, pocketDiscoveryBatch{tracks: []pocketTrack{t1}, more: true})
	}
	if !l.done {
		t.Fatal("repeated empty page loop")
	}
}

func TestPocketDailyMixBrowse(t *testing.T) {
	s, v, b := pocketDiscoveryTester(t)
	p := &s.pocket
	rev, queue := p.revision, slices.Clone(p.tracks)
	p.current, p.playing, p.position = queue[0], true, 15420
	v.Advance(240 * time.Millisecond)
	m := b.daily.discovery.mix
	if m == nil || b.daily.discovery.activeKind() != "mix" || len(m.rows) != dailyMixPage {
		t.Fatal("mixed landing page", v.Texts())
	}
	for i, k := range []string{"song", "playlist", "album", "podcast", "song", "radio"} {
		if m.rows[i].kind != k {
			t.Fatalf("row %d: got %q, want %q", i, m.rows[i].kind, k)
		}
	}
	v.Move(5, 48)
	v.Frame()
	shelfTestImage(t, v, "mixed-top")
	x, y := shelfTestCenter(t, v, "查看歌单 适合在公路上听的慢摇")
	v.Move(x, y)
	v.Frame()
	shelfClick(t, v, "收藏到 Pocket 适合在公路上听的慢摇")
	if len(s.book.Items) != 1 || s.book.Items[0].Text != "https://music.163.com/playlist?id=411" {
		t.Fatal(s.book.Items)
	}
	shelfClick(t, v, "查看歌单 适合在公路上听的慢摇")
	if p.browser.parent != b || !v.HasText("夜行灯") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "返回上一级")
	v.Move(4, 40)
	for range 24 {
		v.Advance(time.Second / 30)
	}
	if m.flow.position <= 0 {
		t.Fatal("no drift")
	}
	x, y = shelfTestCenter(t, v, "查看专辑 海风穿过走廊")
	v.Move(x, y)
	for range 36 {
		v.Advance(time.Second / 30)
	}
	held := m.flow.position
	v.Advance(160 * time.Millisecond)
	if m.flow.position != held {
		t.Fatal("moving target", held, m.flow.position)
	}
	v.Press(x, y)
	for i := 1; i <= 6; i++ {
		v.Move(x+float32(i*7), y)
		v.Advance(16 * time.Millisecond)
	}
	v.Advance(200 * time.Millisecond)
	v.Release(x+42, y)
	v.Frame()
	position := m.flow.position
	if position <= held+.2 || p.browser != b || m.flow.grabbed {
		t.Fatal("drag failed", m.flow)
	}
	s.app.settings.theme = "dark"
	v.SetSize(320, pocketMusicHeight)
	v.Move(5, 54)
	v.Frame()
	v.Frame()
	shelfTestImage(t, v, "mixed-narrow")
	shelfClick(t, v, "查看专辑 海风穿过走廊")
	if p.browser.parent != b || !v.HasText("听见雨停") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "返回上一级")
	shelfClick(t, v, "单曲")
	shelfClick(t, v, "综合")
	v.Frame()
	if m.flow.position != position {
		t.Fatalf("back lost position %v %v", position, m.flow.position)
	}
	v.Wheel(150, 260, 0, 99)
	for range 24 {
		v.Advance(time.Second / 30)
	}
	for range 20 {
		v.Scroll(151, 286, -10, 0)
		v.Advance(16 * time.Millisecond)
	}
	v.Frame()
	if len(m.rows) <= dailyMixPage || !m.seen["playlist:407"] {
		t.Fatalf("not automatically paged: %d %d", len(m.rows), m.target)
	}
	shelfClick(t, v, "刷新推荐")
	v.Advance(220 * time.Millisecond)
	if b.daily.discovery.mix == m || !v.HasText("水面慢半拍 · 2") || b.daily.discovery.mix.rows[1].item.ID == "411" {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "连接选项")
	if err := v.ChooseMenuItem("回到上一批"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if b.daily.discovery.mix != m || b.tracks[0].Title != "水面慢半拍 · 1" {
		t.Fatal("cannot restore previous stream")
	}
	shelfClick(t, v, "刷新推荐")
	if b.daily.discovery.mix != m || p.notice == "" {
		t.Fatal("outage replaced visible mix")
	}
	if !p.playing || p.current != queue[0] || p.position != 15420 || rev != p.revision || !slices.Equal(queue, p.tracks) {
		t.Fatal("browsing changed queue")
	}
}

func TestPocketDailyMixKeepScrolling(t *testing.T) {
	s, v, b := pocketDiscoveryTester(t)
	run := b.daily.client.run
	calls := 0
	b.daily.client.run = func(ctx context.Context, node string, raw []byte) ([]byte, error) {
		var req struct {
			Method string `json:"method"`
			Params struct {
				Offset int    `json:"offset"`
				Kind   string `json:"kind"`
			} `json:"params"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Fatal(err)
		}
		if req.Method != "discover" {
			return run(ctx, node, raw)
		}
		calls++
		if calls > 50 {
			t.Fatal("unbounded prefetch")
		}
		var items []pocketDiscoveryItem
		for i := range 16 {
			// IDs overlap between kinds and across page boundaries.
			id := fmt.Sprint(1400 + req.Params.Offset/16*15 + i)
			items = append(items, pocketDiscoveryItem{ID: id, Title: req.Params.Kind + " " + id, Byline: "夜航电台"})
		}
		return json.Marshal(map[string]any{"code": 200, "items": items})
	}
	v.Advance(230 * time.Millisecond)
	m := b.daily.discovery.mix
	if calls != 4 || len(m.rows) != dailyMixPage {
		t.Fatal(calls, len(m.rows))
	}
	for i := range 50 {
		v.Scroll(155, 300, 0, 141*3)
		v.Advance(30 * time.Millisecond)
		v.Frame()
		first := 2 * int(m.flow.position)
		if first < 1 || len(m.rows) > dailyMixWindow+dailyMixPage || len(m.rows) != len(m.seen) {
			t.Fatal("buffer", i, first, len(m.rows), len(m.seen))
		}
	}
	if calls < 19 || !m.seen["album:1465"] || !m.seen["playlist:1465"] {
		t.Fatal("stopped too early", calls, len(m.rows))
	}
	if s.pocket.browser != b || s.pocket.playing {
		t.Fatal("scroll caused an unintended click")
	}
	t.Logf("catalog pages %d, retained %d rows", calls, len(m.rows))
}

func TestPocketDailyMixActionsAndIsolation(t *testing.T) {
	s, v, b := pocketDiscoveryTester(t)
	v.Advance(200 * time.Millisecond)
	x, y := shelfTestCenter(t, v, "播放 水面慢半拍 · 1")
	v.Move(x, y)
	v.Frame()
	shelfClick(t, v, "收藏歌曲 水面慢半拍 · 1")
	if !s.pocket.library.Favorites[b.tracks[0].ID] {
		t.Fatal("wrong favorite")
	}
	shelfClick(t, v, "播放 水面慢半拍 · 1")
	if !s.pocket.custom || !slices.Equal(b.tracks, s.pocket.tracks) {
		t.Fatal("catalog items in queue", s.pocket.tracks)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	b.daily.discovery.mix.cancel = cancel
	shelfClick(t, v, "QQ 音乐")
	if ctx.Err() == nil {
		t.Fatal("worker survived source change")
	}
	b = s.pocket.browser
	for range 2 {
		b.daily.nextCheck = time.Now().Add(-time.Second)
		v.Frame()
	}
	v.Frame()
	v.Advance(230 * time.Millisecond)
	for _, e := range b.daily.discovery.mix.rows {
		if e.kind == "podcast" || e.kind == "album" || e.kind == "song" && e.track.Source != pocketQQ {
			t.Fatal("wrong provider", e)
		}
	}
	if !v.HasText("半片晚霞") || v.HasText("水面慢半拍 · 1") {
		t.Fatal(v.Texts())
	}
	shelfTestImage(t, v, "mixed-qq")
}

func TestPocketDailyMixExpiry(t *testing.T) {
	s, v, b := pocketDiscoveryTester(t)
	run := b.daily.client.run
	b.daily.client.run = func(ctx context.Context, node string, raw []byte) ([]byte, error) {
		var r struct {
			Method string `json:"method"`
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			t.Fatal(err)
		}
		if r.Method == "discover" {
			return []byte(`{"code":301}`), nil
		}
		return run(ctx, node, raw)
	}
	v.Advance(200 * time.Millisecond)
	v.Frame()
	if !b.daily.auth || b.daily.qr == nil || b.daily.discovery.mix != nil || s.pocket.daily.clients[pocketNetease] != nil || len(b.tracks) > 0 {
		t.Fatal("expired session retained catalog")
	}
}
