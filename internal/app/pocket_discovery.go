package app

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
)

// Catalog metadata stays in the browser. Only real tracks may enter a
// playback queue. In particular, a program ID is not a song ID.
type pocketDiscoveryBatch struct {
	items         []pocketDiscoveryItem
	tracks        []pocketTrack
	index, offset int
	more          bool
}

type pocketDiscovery struct {
	kind           string // empty for the account's original daily songs
	singles        bool
	mix, priorMix  *pocketDailyMix
	items          []pocketDiscoveryItem
	offset         int
	more           bool
	opening        bool
	tabs, previous map[string]pocketDiscoveryBatch
}

func (d *pocketDiscovery) activeKind() string {
	if d.kind == "" && !d.singles {
		return "mix"
	}
	return d.kind
}

func (b *pocketMusicBrowser) dailyCount() int {
	if n := len(b.daily.discovery.items); n > 0 {
		return n
	}
	return len(b.tracks)
}

func (b *pocketMusicBrowser) discoveryBatch() pocketDiscoveryBatch {
	d := &b.daily.discovery
	return pocketDiscoveryBatch{items: d.items, tracks: b.tracks, index: b.daily.flow.index, offset: d.offset, more: d.more}
}

func (b *pocketMusicBrowser) rememberDiscoveryBatch() {
	if b.dailyCount() == 0 {
		return
	}
	d := &b.daily.discovery
	if d.previous == nil {
		d.previous = make(map[string]pocketDiscoveryBatch)
	}
	d.previous[d.kind] = b.discoveryBatch()
}

func (s *shelfController) presentDiscovery(b *pocketMusicBrowser, batch pocketDiscoveryBatch) {
	d := &b.daily.discovery
	d.items, d.offset, d.more = batch.items, batch.offset, batch.more
	b.tracks, b.query, b.scroll = batch.tracks, "", ui.ListState{}
	b.daily.flow = dailyFlow{index: batch.index}
	if len(b.tracks) > 0 {
		s.resetDailyFlow(b)
		if !b.daily.flow.follow {
			b.daily.flow.index = batch.index
		}
	}
	b.daily.flow.arriving = b.dailyCount() > 1
	s.pocket.notice = ""
	s.refresh()
}

func (s *shelfController) previousDiscovery(b *pocketMusicBrowser) {
	d := &b.daily.discovery
	if old, ok := d.previous[d.kind]; ok && b.cancel == nil {
		if d.kind == "" {
			d.mix.stop()
			d.mix, d.priorMix = d.priorMix, d.mix
		}
		b.rememberDiscoveryBatch()
		s.presentDiscovery(b, old)
	}
}

func (s *shelfController) expireDaily(b *pocketMusicBrowser) {
	p := b.daily
	p.discovery.mix.stop()
	p.auth, p.flow, p.discovery = true, dailyFlow{}, pocketDiscovery{}
	delete(s.pocket.daily.clients, p.source)
	delete(s.pocket.daily.snapshots, p.source)
	_ = s.files.removeDailySession(p.source)
	b.tracks, b.query = nil, ""
	b.art.stop()
	s.startDailyLogin(b)
}

func (s *shelfController) selectDiscovery(b *pocketMusicBrowser, kind string) {
	d := &b.daily.discovery
	if d.activeKind() == kind || s.pocket.browser != b || b.daily.auth {
		return
	}
	d.mix.stop()
	d.singles = kind == ""
	if kind == "mix" {
		kind = ""
	}
	if d.kind == kind && !d.opening {
		b.daily.flow.list = false
		b.query = ""
		if !d.singles && len(b.tracks) == 0 && b.cancel == nil && d.mix == nil {
			d.mix = newPocketDailyMix(b.daily.source, nil, nil)
		}
		s.refresh()
		return
	}
	if b.cancel != nil {
		b.cancel()
		b.cancel = nil
	}
	d.opening = false
	b.art.stop()
	if d.tabs == nil {
		d.tabs = make(map[string]pocketDiscoveryBatch)
	}
	d.tabs[d.kind] = b.discoveryBatch()
	d.kind = kind
	s.presentDiscovery(b, d.tabs[kind])
	if b.dailyCount() == 0 {
		s.refreshDiscovery(b, false)
	}
}

// Each worker receives only the current platform's session. A response that
// arrives after cancellation or a login change is never used by the page.
func (n *pocketDailyClient) discover(ctx context.Context, kind, id string, offset int) (pocketDiscoveryBatch, error) {
	var result pocketDiscoveryBatch
	n.mu.Lock()
	session := n.session
	n.mu.Unlock()
	if session == nil {
		return result, errPocketDailyAuth
	}
	params := map[string]any{"cookie": *session}
	method := "discover"
	qq := n.source == pocketQQ
	if qq {
		method = "qq_discover"
	}
	content := kind
	switch {
	case kind == "fm":
		method = "discover_fm"
		if qq {
			method, params["page"] = "qq_fm", offset+1
		}
	case id != "":
		if !pocketNumber.MatchString(id) {
			return result, errPocketDailyUnavailable
		}
		params["id"] = id
		switch {
		case kind == "album" && !qq:
			method = "discover_album"
		case kind == "radio" && !qq:
			method, content = "discover_programs", "podcast"
		case kind == "radio" && qq:
			method = "qq_radio"
		default:
			return result, errPocketDailyUnavailable
		}
	default:
		params["kind"], params["offset"] = kind, offset
	}
	body, err := n.request(ctx, method, params, 2<<20)
	if err != nil {
		return result, err
	}
	var info struct {
		Code    int        `json:"code"`
		Items   []struct{} `json:"items"`
		More    bool       `json:"more"`
		Wrapped bool       `json:"wrapped"`
	}
	if json.Unmarshal(body, &info) != nil {
		return result, errPocketDailyUnavailable
	}
	// Offset-based catalogs signal the end with an empty page. Re-read
	// the beginning once. A network failure must never reset the cursor.
	if method == "discover" && offset > 0 && info.Code == 200 && info.Items != nil && len(info.Items) == 0 {
		n.mu.Lock()
		active := n.session == session && ctx.Err() == nil
		n.mu.Unlock()
		if !active {
			return result, errPocketDailyUnavailable
		}
		params["offset"] = 0
		body, err = n.request(ctx, method, params, 2<<20)
		if err != nil {
			return result, err
		}
		offset = 0
	}
	result.offset, result.more = offset, info.More
	if info.Wrapped {
		result.offset = 0
	}
	switch method {
	case "qq_fm", "qq_radio":
		result.tracks, err = decodePocketQQDaily(body)
	case "discover_album":
		result.tracks, err = decodePocketNeteaseSongs(body, 256)
	case "discover_fm":
		result.tracks, err = decodePocketNeteaseDaily(body)
	default:
		result.items, err = decodePocketDiscovery(body, n.source, content)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.session != session || ctx.Err() != nil {
		return pocketDiscoveryBatch{}, errPocketDailyUnavailable
	}
	return result, err
}

func (s *shelfController) refreshDiscovery(b *pocketMusicBrowser, next bool) {
	p := b.daily
	d := &p.discovery
	kind, client := d.kind, p.client
	if kind == "" {
		s.loadDaily(b, next)
		return
	}
	if client == nil || b.cancel != nil {
		return
	}
	offset := 0
	if next && b.dailyCount() > 0 {
		if kind == "fm" {
			if d.more && d.offset < 99 {
				offset = d.offset + 1
			}
		} else if d.offset < 9984 {
			offset = d.offset + 16
		}
	}
	runPocketLookup(s, b, s.tr("正在更新推荐…", "Updating picks…"), func(ctx context.Context) (pocketDiscoveryBatch, error) {
		return client.discover(ctx, kind, "", offset)
	}, func(batch pocketDiscoveryBatch, err error) {
		if errors.Is(err, errPocketDailyAuth) {
			s.expireDaily(b)
			return
		}
		if err != nil {
			s.pocket.notice = s.tr("暂时读不到推荐，请稍后重试。", "Couldn't load picks. Try again later.")
			return
		}
		if next && b.dailyCount() > 0 {
			if slices.Equal(batch.items, d.items) && slices.Equal(batch.tracks, b.tracks) {
				s.pocket.notice = s.tr("暂时没有新的推荐", "No new picks yet")
				return
			}
			b.rememberDiscoveryBatch()
		}
		s.presentDiscovery(b, batch)
		if next && offset > 0 && batch.offset == 0 {
			s.pocket.notice = s.tr("已回到第一批", "Back to the first batch")
		}
	})
}

// Opening the details is an explicit action. It never edits the music
// library or hands off playback while a previous queue is playing.
func (s *shelfController) openDiscoveryItem(b *pocketMusicBrowser, kind string, item pocketDiscoveryItem) {
	if s.pocket.browser != b || b.cancel != nil {
		return
	}
	p := b.daily
	source, client := p.source, p.client
	read := s.pocket.daily.playlist
	if kind == "podcast" {
		s.openDailyProgram(item, source)
		return
	}
	p.discovery.opening = true
	p.discovery.mix.stop()
	runPocketLookup(s, b, s.tr("正在读取详情…", "Loading details…"), func(ctx context.Context) (pocketDiscoveryBatch, error) {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		if kind == "playlist" {
			var result pocketDiscoveryBatch
			link := item.link(source, kind)
			if link == "" {
				return result, errPocketDailyUnavailable
			}
			if read == nil {
				read = pocketProviderClient().importNamedShare
			}
			tracks, _, _, err := read(ctx, link)
			result.tracks = tracks
			return result, err
		}
		return client.discover(ctx, kind, item.ID, 0)
	}, func(batch pocketDiscoveryBatch, err error) {
		p.discovery.opening = false
		if errors.Is(err, errPocketDailyAuth) {
			s.expireDaily(b)
			return
		}
		if err != nil || len(batch.tracks)+len(batch.items) == 0 {
			s.pocket.notice = s.tr("暂时打不开，请稍后重试。", "Can't open this right now. Try again later.")
			return
		}
		detail := &pocketMusicBrowser{page: musicDetail, name: item.Title, parent: b, tracks: batch.tracks, programs: batch.items}
		s.browseMusic(detail)
	})
}

func (b *pocketMusicBrowser) cancelDiscoveryDetail() {
	if b.daily.discovery.opening && b.cancel != nil {
		b.cancel()
		b.cancel = nil
		b.daily.discovery.opening = false
	}
}
