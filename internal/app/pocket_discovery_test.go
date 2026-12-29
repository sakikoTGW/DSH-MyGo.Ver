package app

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// Real widget tree with a fixture worker. Neither the account adapter nor the
// playlist reader, artwork service, audio device or shell is contacted.
func pocketDiscoveryTester(t *testing.T) (*shelfController, *ui.Tester, *pocketMusicBrowser) {
	t.Helper()
	s, v, _ := pocketLibraryTester(t)
	s.app.settings.theme = "light"
	s.pocket.layout.Detached = true
	ne, qq := stubPocketDaily(t, s)
	worker := s.pocket.daily.run
	s.pocket.daily.run = func(ctx context.Context, node string, raw []byte) ([]byte, error) {
		var req struct {
			Method string `json:"method"`
			Params struct {
				Cookie string `json:"cookie"`
				Secret string `json:"sessionSecret"`
				Kind   string `json:"kind"`
				ID     string `json:"id"`
				Offset int    `json:"offset"`
				Page   int    `json:"page"`
			} `json:"params"`
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			t.Fatal(err)
		}
		p := req.Params
		switch req.Method {
		case "discover", "discover_album", "discover_programs", "discover_fm":
			if p.Cookie != "fixture-netease" || p.Secret != "" {
				t.Fatal("wrong provider session")
			}
		case "qq_discover", "qq_fm", "qq_radio":
			if p.Cookie != "fixture-qq" || p.Secret == "" || p.Secret != qq.secret {
				t.Fatal("wrong QQ session")
			}
		default:
			return worker(ctx, node, raw)
		}
		switch req.Method {
		case "discover_album", "discover_fm":
			if req.Method == "discover_album" && p.ID != "511" {
				t.Fatal(p.ID)
			}
			return []byte(`{"code":200,"data":{"dailySongs":[{"name":"听见雨停","id":"301","ar":[{"name":"星期三放映室"}]},{"name":"屋檐的另一侧","id":302}]}}`), nil
		case "discover_programs":
			if p.ID != "711" {
				t.Fatal(p.ID)
			}
			return []byte(`{"code":200,"items":[{"id":"801","audioId":"901","title":"从码头出发","byline":"在路上听城市"}]}`), nil
		case "qq_radio", "qq_fm":
			if req.Method == "qq_radio" && p.ID != "711" || req.Method == "qq_fm" && p.Page < 1 {
				t.Fatal("wrong station or page")
			}
			return fmt.Appendf(nil, `{"code":200,"more":true,"songs":[{"mid":"mockTrack0012%d","name":"沿岸 %d","artist":"海鸥"}]}`, p.Page, p.Page), nil
		}
		if p.Offset >= 32 {
			return []byte(`{"code":503}`), nil
		}
		switch p.Kind {
		case "playlist":
			if p.Offset == 16 {
				return []byte(`{"code":200,"items":[{"id":"407","title":"地铁到站前的五分钟","byline":"冬日电台","count":18}]}`), nil
			}
			return []byte(`{"code":200,"items":[{"id":"411","title":"适合在公路上听的慢摇","byline":"西岸日记","count":32},{"id":"412","title":"工作时，给耳朵留一片森林","byline":"植物研究所","count":24},{"id":"413","title":"山谷里的回声","byline":"清晨来信"}]}`), nil
		case "album":
			return []byte(`{"code":200,"items":[{"id":"511","title":"海风穿过走廊","byline":"湖心寄存处","count":12},{"id":"512","title":"水蓝色的房间","byline":"慢半拍"},{"id":"513","title":"岸边","byline":"空岛"}]}`), nil
		case "podcast":
			return []byte(`{"code":200,"items":[{"id":"611","audioId":"911","title":"我们为什么总是记得第一次去海边的那个夏天？","byline":"声音档案馆 · 第 28 期"},{"id":"612","audioId":"912","title":"散步时我在想什么","byline":"街角邮局"},{"id":"613","title":"小城的节奏","byline":"在路上听城市"}]}`), nil
		case "radio":
			return []byte(`{"code":200,"items":[{"id":"711","title":"在路上听城市","byline":"南方公园","count":48},{"id":"712","title":"低速漫游","byline":"无边海岸"}]}`), nil
		}
		t.Fatal("unexpected discovery request", req.Method)
		return nil, errPocketDailyUnavailable
	}
	s.pocket.daily.playlist = func(_ context.Context, link string) ([]pocketTrack, string, string, error) {
		if !strings.HasPrefix(link, "https://music.163.com/playlist?id=") {
			t.Fatal(link)
		}
		return []pocketTrack{pocketProviderTrack(pocketNetease, "809", "夜行灯", "岛屿唱片")}, "测试歌单", "", nil
	}
	shelfClick(t, v, "每日推荐")
	b := s.pocket.browser
	confirmPocketDaily(t, v, b.daily, ne)
	v.Frame()
	v.Frame()
	return s, v, b
}

func TestPocketDiscoveryBrowseAcrossMedia(t *testing.T) {
	s, v, b := pocketDiscoveryTester(t)
	p := &s.pocket
	rev, before := p.revision, slices.Clone(p.tracks)
	p.current, p.playing, p.position = p.tracks[0], true, 18410
	shelfTestImage(t, v, "discover-songs")
	shelfClick(t, v, "歌单")
	v.Advance(400 * time.Millisecond)
	shelfTestImage(t, v, "discover-playlists")
	shelfClick(t, v, "下一个")
	v.Advance(400 * time.Millisecond)
	shelfClick(t, v, "收藏到 Pocket")
	if len(s.book.Items) != 1 || !s.book.Items[0].Pinned || s.book.Items[0].Text != "https://music.163.com/playlist?id=412" {
		t.Fatal(s.book.Items)
	}
	shelfClick(t, v, "查看歌单")
	if p.browser.parent != b || !v.HasText("夜行灯") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "返回上一级")
	shelfClick(t, v, "换一批")
	if !v.HasText("地铁到站前的五分钟") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "换一批")
	if !v.HasText("地铁到站前的五分钟") || p.notice == "" {
		t.Fatal("failed refresh cleared content", v.Texts())
	}
	shelfClick(t, v, "连接选项")
	if err := v.ChooseMenuItem("回到上一批"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !v.HasText("工作时，给耳朵留一片森林") {
		t.Fatal("previous position lost", v.Texts())
	}
	shelfClick(t, v, "专辑")
	v.Advance(400 * time.Millisecond)
	shelfTestImage(t, v, "discover-album")
	shelfClick(t, v, "查看专辑")
	if p.browser.parent != b || !v.HasText("听见雨停") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "返回上一级")
	shelfClick(t, v, "电台")
	shelfClick(t, v, "查看节目")
	if p.browser.parent != b || !v.HasText("从码头出发") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "返回上一级")
	shelfClick(t, v, "私人 FM")
	if !v.HasText("听见雨停") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "播客")
	s.app.settings.theme = "dark"
	v.SetSize(320, pocketMusicHeight)
	v.Move(8, 315)
	v.Advance(400 * time.Millisecond)
	v.Frame()
	v.Frame()
	shelfTestImage(t, v, "discover-podcast")
	if !v.HasText("播放节目") || v.HasText("去网易云听") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "推荐列表")
	if !v.HasText("小城的节奏") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "散步时我在想什么")
	if b.daily.flow.index != 1 || b.daily.flow.list {
		t.Fatal(b.daily.flow)
	}
	shelfClick(t, v, "歌单")
	if b.daily.flow.index != 1 || !v.HasText("工作时，给耳朵留一片森林") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "单曲")
	if !v.HasText("水面慢半拍 · 1") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "刷新推荐")
	if !v.HasText("水面慢半拍 · 2") {
		t.Fatal(v.Texts())
	}
	if p.position != 18410 || !p.playing || p.current != before[0] || rev != p.revision || !slices.Equal(before, p.tracks) {
		t.Fatal("browse or refresh replaced the active queue")
	}
}

func TestPocketDiscoveryCatalogBoundary(t *testing.T) {
	client := newPocketNCMClient("")
	cookie := "fixture-user"
	client.session = &cookie
	var offsets []int
	client.run = func(ctx context.Context, _ string, body []byte) ([]byte, error) {
		var req struct {
			Params struct {
				Offset int `json:"offset"`
			} `json:"params"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			t.Fatal(err)
		}
		offsets = append(offsets, req.Params.Offset)
		if req.Params.Offset == 16 {
			return []byte(`{"code":200,"items":[]}`), nil
		}
		return []byte(`{"code":200,"items":[{"id":"540","title":"第一张唱片"}]}`), nil
	}
	got, err := client.discover(t.Context(), "album", "", 16)
	if err != nil || got.offset != 0 || len(got.items) != 1 || !slices.Equal(offsets, []int{16, 0}) {
		t.Fatal(got, err, offsets)
	}
	client.run = func(context.Context, string, []byte) ([]byte, error) {
		client.mu.Lock()
		client.session = nil
		client.mu.Unlock()
		return []byte(`{"code":200,"items":[{"id":"540","title":"晚到的结果"}]}`), nil
	}
	if got, err := client.discover(t.Context(), "album", "", 0); err == nil || len(got.items) > 0 {
		t.Fatal("late batch leaked across sign-out")
	}
}

func TestPocketDiscoveryInterruptAndExpire(t *testing.T) {
	s, v, b := pocketDiscoveryTester(t)
	shelfClick(t, v, "歌单")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	b.cancel, b.daily.discovery.opening = cancel, true
	x, y := shelfTestCenter(t, v, "浏览推荐")
	v.Press(x, y)
	for step := 1; step <= 8; step++ {
		v.Move(x-float32(step*16), y)
		v.Advance(22 * time.Millisecond)
	}
	v.Release(x-128, y)
	v.Advance(400 * time.Millisecond)
	if b.daily.flow.index != 1 || ctx.Err() == nil || b.cancel != nil {
		t.Fatal("late detail could replace the new selection")
	}
	run := b.daily.client.run
	b.daily.client.run = func(ctx context.Context, node string, data []byte) ([]byte, error) {
		if strings.Contains(string(data), `"discover"`) {
			return []byte(`{"code":301}`), nil
		}
		return run(ctx, node, data)
	}
	shelfClick(t, v, "换一批")
	v.Frame()
	if !b.daily.auth || b.daily.qr == nil || b.dailyCount() != 0 || len(b.daily.discovery.tabs) != 0 || s.pocket.daily.clients[pocketNetease] != nil {
		t.Fatal("expired account retained recommendations", v.Texts())
	}
}

func TestPocketDiscoveryQQFMAndStation(t *testing.T) {
	s, v, _ := pocketDiscoveryTester(t)
	shelfClick(t, v, "QQ 音乐")
	b := s.pocket.browser
	for range 2 {
		b.daily.nextCheck = time.Now().Add(-time.Second)
		v.Frame()
	}
	v.Frame()
	if v.HasText("专辑") || v.HasText("播客") || !v.HasText("半片晚霞") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "私人 FM")
	if !v.HasText("沿岸 1") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "换一批")
	if !v.HasText("沿岸 2") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "电台")
	v.Advance(400 * time.Millisecond)
	shelfTestImage(t, v, "discover-qq")
	shelfClick(t, v, "查看曲目")
	if !v.HasText("沿岸 0") {
		t.Fatal(v.Texts())
	}
	shelfClick(t, v, "返回上一级")
	shelfClick(t, v, "网易云音乐")
	s.app.settings.locale = "en"
	v.SetSize(320, pocketMusicHeight)
	v.Frame()
	v.Frame()
	shelfTestImage(t, v, "discover-en")
	var right float32
	for _, key := range []string{"Mix", "Songs", "Playlists", "Albums", "Podcasts", "Radio", "FM"} {
		if r, ok := v.Find(key); !ok || r.X < right || r.X+r.W > 320 {
			t.Fatal(key, r, v.Texts())
		} else {
			right = r.X + r.W
		}
	}
}
