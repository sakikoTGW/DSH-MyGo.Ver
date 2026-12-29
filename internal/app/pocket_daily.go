package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"image/png"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

var (
	errPocketDailyAuth        = errors.New("daily recommendations require authorization")
	errPocketDailyUnavailable = errors.New("daily recommendations unavailable")
)

// A snapshot lasts for one local day in this player. It is never merged
// into the user's saved playlists, and it does not own the playback queue.
type pocketDailySnapshot struct {
	date   string
	tracks []pocketTrack
}

type pocketDailyState struct {
	source    string
	clients   map[string]*pocketDailyClient
	snapshots map[string]pocketDailySnapshot
	run       func(context.Context, string, []byte) ([]byte, error)
	playlist  func(context.Context, string) ([]pocketTrack, string, string, error)
	start     func(pocketTrack, pocketAdvance)
}

func (s *shelfController) startDailyTrack(t pocketTrack, advance pocketAdvance) {
	start := s.pocket.daily.start
	if start == nil {
		start = s.startPocketTrack
	}
	start(t, advance)
}

type pocketDailyPage struct {
	discovery          pocketDiscovery
	flow               dailyFlow
	source             string
	client             *pocketDailyClient
	auth               bool
	unsaved            bool
	qr                 *ui.Bitmap
	key, hint          string
	nextCheck, expires time.Time
}

func (d *pocketDailyPage) clearQR() {
	if d.client != nil {
		d.client.cancelQR()
	}
	d.qr, d.key, d.hint = nil, "", ""
}

func (s *shelfController) openDaily(parent *pocketMusicBrowser, source string) {
	d := &s.pocket.daily
	if source == "" {
		source = s.files.dailyStartSource()
	}
	if source != pocketQQ {
		source = pocketNetease
	}
	d.source = source
	page := &pocketDailyPage{source: source, client: d.clients[source], auth: d.clients[source] == nil}
	b := &pocketMusicBrowser{page: musicDetail, daily: page, name: s.tr("每日推荐", "Daily picks"), parent: parent}
	s.browseMusic(b)
	if cached := d.snapshots[source]; !page.auth && cached.date == time.Now().Format(time.DateOnly) && len(cached.tracks) > 0 {
		b.tracks = slices.Clone(cached.tracks)
		s.resetDailyFlow(b)
	} else if !page.auth {
		s.loadDaily(b, false)
	} else {
		// Defer both DPAPI and network activity until this platform is opened.
		runPocketLookup(s, b, s.tr("正在检查登录状态…", "Checking sign-in…"), func(context.Context) (pocketDailySession, error) {
			return s.files.readDailySession(source)
		}, func(saved pocketDailySession, err error) {
			page.client = s.newDailyClient(source, saved.QQSecret)
			if err != nil || saved.Cookie == "" {
				s.startDailyLogin(b)
				return
			}
			page.client.session = &saved.Cookie
			s.dailySignedIn(b, false)
		})
	}
}

func (s *shelfController) newDailyClient(source, secret string) *pocketDailyClient {
	client := newPocketNCMClient(s.app.node)
	if source == pocketQQ {
		if secret == "" {
			var key [32]byte
			rand.Read(key[:])
			secret = base64.RawURLEncoding.EncodeToString(key[:])
			clear(key[:])
		}
		client = newPocketQQClient(s.app.node, secret)
	}
	if run := s.pocket.daily.run; run != nil {
		client.run = run
	}
	return client
}

func (s *shelfController) dailySignedIn(b *pocketMusicBrowser, justScanned bool) {
	d, page := &s.pocket.daily, b.daily
	page.auth = false
	if d.clients == nil {
		d.clients = make(map[string]*pocketDailyClient)
	}
	d.clients[page.source] = page.client
	// Only the active page's accepted 803 can change the saved account.
	// Persist before fetching songs so a network outage cannot lose sign-in.
	if justScanned {
		page.unsaved = s.files.saveDailySession(page.client.credentials()) != nil
	}
	s.loadDaily(b, false)
}

func (s *shelfController) loadDaily(b *pocketMusicBrowser, refresh bool) {
	d := &s.pocket.daily
	client, source := b.daily.client, b.daily.source
	if client == nil || b.cancel != nil {
		return
	}
	view := &b.daily.discovery
	view.mix.stop()
	before := client.credentials()
	runPocketLookup(s, b, s.tr("正在读取推荐…", "Loading picks…"), func(ctx context.Context) ([]pocketTrack, error) {
		return client.daily(ctx, refresh)
	}, func(tracks []pocketTrack, err error) {
		if errors.Is(err, errPocketDailyAuth) {
			s.expireDaily(b)
			return
		}
		if err != nil || len(tracks) == 0 {
			if len(b.tracks) == 0 && view.activeKind() == "mix" && view.mix == nil {
				view.mix = newPocketDailyMix(source, nil, nil)
			}
			s.pocket.notice = s.tr("暂时读不到推荐，请稍后刷新。", "Could not load picks. Try refreshing later.")
			return
		}
		if d.snapshots == nil {
			d.snapshots = make(map[string]pocketDailySnapshot)
		}
		unchanged := slices.Equal(b.tracks, tracks)
		d.snapshots[source] = pocketDailySnapshot{date: time.Now().Format(time.DateOnly), tracks: slices.Clone(tracks)}
		if !unchanged || refresh && view.activeKind() == "mix" {
			if refresh && len(b.tracks) != 0 {
				b.rememberDiscoveryBatch()
				view.priorMix = view.mix
			}
			view.mix = newPocketDailyMix(source, tracks, view.mix)
		}
		if !unchanged {
			b.tracks = tracks
			s.resetDailyFlow(b)
			b.daily.flow.arriving = refresh && len(tracks) > 1 && !b.daily.flow.list
			b.scroll = ui.ListState{}
			b.query = ""
		}
		if saved := client.credentials(); saved != before || (refresh && b.daily.unsaved) {
			b.daily.unsaved = s.files.saveDailySession(saved) != nil
		}
		if b.daily.unsaved {
			s.pocket.notice = s.tr("登录状态未能保存在本机，重启后需重新扫码。", "Could not save sign-in. Scan again after restarting.")
		} else if refresh && unchanged && view.activeKind() != "mix" {
			s.pocket.notice = s.tr("今天的推荐还没有变化", "Today's picks haven't changed")
		}
	})
}

func (s *shelfController) dailyControls(c *ui.Context, b *pocketMusicBrowser) {
	if b.daily.auth {
		return
	}
	d := &s.pocket.daily
	s.discoverySources(c, b)
	shelfIcon(c, "ellipsis-outline-regular", s.tr("连接选项", "Connection options"), false).Menu(func(m *ui.Menu) {
		if mix := b.daily.discovery.mix; mix != nil && b.daily.discovery.activeKind() == "mix" && !c.Preferences().ReduceMotion {
			label := s.tr("暂停流动", "Pause motion")
			if mix.flow.paused {
				label = s.tr("继续流动", "Resume motion")
			}
			if m.Item(label).Chosen() && s.pocket.browser == b {
				mix.flow.paused = !mix.flow.paused
				mix.flow.rest()
				s.refresh()
			}
		}
		if _, ok := b.daily.discovery.previous[b.daily.discovery.kind]; ok {
			if m.Item(s.tr("回到上一批", "Previous batch")).Disabled(b.cancel != nil).Chosen() && s.pocket.browser == b {
				s.previousDiscovery(b)
			}
		}
		if m.Item(s.tr("断开当前账号", "Disconnect account")).Chosen() && s.pocket.browser == b {
			if s.files.removeDailySession(b.daily.source) != nil {
				s.pocket.notice = s.tr("无法清除本机登录状态，请检查目录权限后重试。", "Could not remove saved sign-in. Check folder permissions and retry.")
				return
			}
			delete(d.clients, b.daily.source)
			delete(d.snapshots, b.daily.source)
			s.openDaily(b.parent, b.daily.source)
		}
	})
	if b.cancel != nil {
		appText(c, s.tr("读取中…", "Loading…")).FontSize(12).TextColor(c.Theme().TextMuted)
	} else {
		s.discoveryRefreshButton(c, b)
	}
}

func (p *pocketDailyPage) scanPrompt(s *shelfController) string {
	if p.source == pocketQQ {
		return s.tr("用手机 QQ 扫码", "Scan with QQ")
	}
	return s.tr("用网易云音乐扫码", "Scan with NetEase Music")
}

func (s *shelfController) dailyBody(c *ui.Context, b *pocketMusicBrowser) bool {
	if s.pocket.browser != b {
		return true
	}
	page := b.daily
	if page.auth {
		ui.Row(c).FillWidth().Padding(0, 15, 8, 15).AlignItems(ui.Center).Gap(4).Children(func() { s.discoverySources(c, b) })
	} else {
		s.discoveryTabs(c, b)
	}
	if s.pocket.browser != b {
		return true
	}
	if !page.auth && page.discovery.activeKind() == "mix" && (len(b.tracks) != 0 || page.discovery.mix != nil) {
		s.dailyMixView(c, b)
		return true
	}
	if b.dailyCount() > 0 {
		if page.flow.list && len(page.discovery.items) > 0 {
			s.discoveryList(c, b, page.discovery.items)
			return true
		}
		if page.flow.list {
			return false
		}
		s.dailyPlayer(c, b)
		return true
	}
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Center().Gap(12).Padding(0, 22, 12, 22).Children(func() {
		switch {
		case page.qr != nil:
			s.dailyLoginView(c, b)
		case b.cancel != nil:
			musicHint(c, b.cloud.progress)
		case page.auth:
			if pocketButton(c, s.tr("重新获取二维码", "Get a new code"), true).Clicked() {
				s.startDailyLogin(b)
			}
		default:
			if pocketButton(c, s.tr("重新读取", "Try again"), false).Clicked() {
				s.refreshDiscovery(b, false)
			}
		}
	})
	return true
}

func (s *shelfController) startDailyLogin(b *pocketMusicBrowser) {
	page := b.daily
	client := page.client
	type imageResult struct {
		key   string
		image *ui.Bitmap
	}
	runPocketLookup(s, b, s.tr("正在获取二维码…", "Loading QR code…"), func(ctx context.Context) (imageResult, error) {
		key, data, err := client.qr(ctx)
		if err != nil || key == "" {
			return imageResult{}, errPocketDailyUnavailable
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return imageResult{}, errPocketDailyUnavailable
		}
		return imageResult{key, ui.NewBitmap(img)}, nil
	}, func(res imageResult, err error) {
		if err != nil {
			s.pocket.notice = s.tr("二维码加载失败，请检查网络后重试。", "Check the network and try again.")
			return
		}
		page.key, page.qr = res.key, res.image
		page.hint = page.scanPrompt(s)
		now := time.Now()
		page.nextCheck, page.expires = now.Add(3*time.Second), now.Add(2*time.Minute)
	})
}

func (s *shelfController) dailyLoginView(c *ui.Context, b *pocketMusicBrowser) {
	client, page := b.daily.client, b.daily
	ui.Box(c).Padding(8).Background(ui.Hex("#ffffff")).Radius(12).Children(func() { ui.Image(c, page.qr).Size(160, 160).Fit(ui.Contain) })
	appText(c, page.hint).FontSize(14)
	appText(c, s.tr("非官方接入，登录状态将保存在本机。", "Unofficial integration. Sign-in is saved locally.")).FontSize(13).TextColor(c.Theme().TextMuted)
	// Poll only while the login view is drawn, at most once every 3 s.
	if client == nil || b.cancel != nil || s.pocket.motion.kind != "" {
		return
	}
	now := time.Now()
	if !now.Before(page.expires) {
		page.clearQR()
		s.pocket.notice = s.tr("二维码已过期，请重新扫码。", "QR code expired. Scan a new code.")
		c.AnimationFrame()
		return
	}
	if now.Before(page.nextCheck) {
		c.After(page.nextCheck.Sub(now))
		return
	}
	key := page.key
	runPocketLookup(s, b, "", func(ctx context.Context) (int, error) { return client.check(ctx, key) }, func(code int, err error) {
		page.nextCheck = time.Now().Add(3 * time.Second)
		switch {
		case err != nil:
			page.clearQR()
			s.pocket.notice = s.tr("登录中断，请重新扫码。", "Sign-in interrupted. Scan a new code.")
		case code == 801:
		case code == 802:
			page.hint = s.tr("请在手机上确认", "Confirm on your phone")
		case code == 803:
			page.clearQR()
			s.dailySignedIn(b, true)
		default:
			page.clearQR()
			s.pocket.notice = s.tr("二维码已过期，请重新扫码。", "QR code expired. Scan a new code.")
		}
	})
}
