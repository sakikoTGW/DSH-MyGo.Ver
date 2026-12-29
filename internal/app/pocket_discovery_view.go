package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

func (s *shelfController) discoveryTitle(c *ui.Context, b *pocketMusicBrowser) {
	ui.Column(c).Grow(1).MinWidth(0).Children(func() {
		appText(c, s.tr("每日推荐", "Daily picks")).FontSize(17).FontWeight(600).SingleLine()
		if date, err := time.Parse(time.DateOnly, s.pocket.daily.snapshots[b.daily.source].date); err == nil {
			appText(c, date.Format(s.tr("1 月 2 日", "Jan 2"))).FontSize(12).TextColor(c.Theme().TextMuted).SingleLine()
		}
	})
}

func (s *shelfController) discoverySources(c *ui.Context, b *pocketMusicBrowser) {
	full := b.daily.auth
	for _, source := range []string{pocketNetease, pocketQQ} {
		label, key := s.tr("网易云音乐", "NetEase"), "netease"
		if source == pocketQQ {
			label, key = s.tr("QQ 音乐", "QQ Music"), "qq"
		}
		active := b.daily.source == source
		btn := ui.ButtonBase(c.Key(source)).Height(32).Row().Radius(16).Center().Gap(5).Label(label).Role(ui.RoleRadio).Checked(active).Cursor(ui.CursorPointer)
		if full {
			btn.Grow(1)
		} else {
			btn.Width(32).Tooltip(label)
		}
		if active {
			btn.Background(c.Theme().Text.Alpha(.095))
		} else if btn.Hovered() {
			btn.Background(c.Theme().SurfaceHover)
		} else {
			btn.Opacity(.72)
		}
		btn.Children(func() {
			pocketIcon(c, key, 18)
			if full {
				appText(c, label).FontSize(14).SingleLine()
			}
		})
		if btn.Clicked() && !active {
			s.openDaily(b.parent, source)
		}
	}
}

func (s *shelfController) discoveryRefreshButton(c *ui.Context, b *pocketMusicBrowser) {
	title, caption := s.tr("刷新推荐", "Refresh daily picks"), s.tr("刷新", "Refresh")
	if b.daily.discovery.kind != "" {
		title, caption = s.tr("换一批", "New batch"), s.tr("换一批", "More")
	}
	btn := ui.ButtonBase(c).Height(32).Row().Center().Padding(0, 6).Gap(4).Radius(16).Label(title).Tooltip(title).Cursor(ui.CursorPointer)
	if btn.Hovered() {
		btn.Background(c.Theme().SurfaceHover)
	}
	btn.Children(func() {
		glyph(c, "refresh-outline-regular", 15)
		if w, _ := c.Size(); w >= 350 || !s.english() {
			appText(c, caption).FontSize(13).SingleLine()
		}
	})
	if btn.Clicked() {
		s.refreshDiscovery(b, true)
	}
}

func (s *shelfController) discoveryTabs(c *ui.Context, b *pocketMusicBrowser) {
	english := s.english()
	inset := float32(12)
	if w, _ := c.Size(); english && b.daily.source != pocketQQ && w < 340 {
		inset = 6
	}
	ui.Row(c).FillWidth().Height(39).Shrink(0).Padding(0, inset, 5, inset).AlignItems(ui.Center).Children(func() {
		selected := b.daily.discovery.activeKind()
		for _, tab := range []struct {
			key, cn, en string
			widthEN     float32
		}{
			{"mix", "综合", "Mix", 30}, {"", "单曲", "Songs", 43}, {"playlist", "歌单", "Playlists", 55},
			{"album", "专辑", "Albums", 52}, {"podcast", "播客", "Podcasts", 60}, {"radio", "电台", "Radio", 40}, {"fm", "私人 FM", "FM", 28},
		} {
			if b.daily.source == pocketQQ && (tab.key == "album" || tab.key == "podcast") {
				continue
			}
			label := s.tr(tab.cn, tab.en)
			caption := label
			if tab.key == "fm" {
				caption = "FM"
			}
			active := tab.key == selected
			btn := ui.ButtonBase(c.Key("discover-" + tab.key)).Height(32).Grow(1).Center().Radius(16).Label(label).Role(ui.RoleRadio).Checked(active).Cursor(ui.CursorPointer)
			if english {
				btn.Basis(tab.widthEN).Shrink(1).MinWidth(0)
			}
			if btn.Hovered() && !active {
				btn.Background(c.Theme().SurfaceHover)
			} else if !active {
				btn.TextColor(c.Theme().TextMuted)
			}
			btn.Children(func() {
				text := appText(c, caption).FontSize(13).SingleLine()
				if active {
					text.FontWeight(600)
					ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(3).Center().PassThrough().Children(func() {
						ui.Box(c).Width(16).Height(2.5).Radius(2).Background(c.Theme().Text).PassThrough()
					})
				}
			})
			if btn.Clicked() && !active {
				s.selectDiscovery(b, tab.key)
			}
		}
	})
}

func (s *shelfController) discoveryCaption(b *pocketMusicBrowser, i int) (string, string) {
	p := &s.pocket
	d := &b.daily.discovery
	if len(d.items) > 0 {
		item := d.items[i]
		meta := item.Byline
		if item.Count > 0 {
			format := s.tr("%d 首", "%d tracks")
			if d.kind == "radio" {
				format = s.tr("%d 期", "%d episodes")
			}
			if meta != "" {
				meta += " · "
			}
			meta += fmt.Sprintf(format, item.Count)
		}
		if meta == "" {
			meta = b.daily.source
		}
		return item.Title, meta
	}
	t := b.tracks[i]
	meta := t.Artist
	if meta == "" {
		meta = t.Source
	}
	if p.pendingID == t.ID && p.loading {
		meta = s.tr("正在准备播放…", "Preparing playback…")
	} else if p.missing(t) && !(p.current.ID == t.ID && p.playing) {
		meta = s.tr("暂无音源 · ", "Unavailable · ") + meta
	}
	return t.Title, meta
}

// Dedicated thumbnail requests never inherit a session or follow redirects.
// Only the canonical public artwork URL reconstructed by the decoder is used.
func pocketDiscoveryImage(ctx context.Context, raw string) []byte {
	url := pocketDiscoveryCover(raw)
	if url == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil
	}
	resp, err := pocketProviderClient().Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > maxPocketCover {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPocketCover+1))
	if err != nil || len(data) > maxPocketCover {
		return nil
	}
	return data
}

func (s *shelfController) dailySleeve(b *pocketMusicBrowser, i int, load bool) *ui.Bitmap {
	p := &s.pocket
	var t pocketTrack
	var url string
	if rows := b.daily.discovery.items; len(rows) > 0 {
		url = rows[i].Cover
		if url == "" {
			return nil
		}
	} else {
		t = b.tracks[i]
		if t.ID == p.album.id && p.album.cover != nil {
			return p.album.cover
		}
	}
	if load {
		return s.sleeveImage(b, url, t)
	}
	if b.art == nil {
		return nil
	}
	if url != "" {
		return b.art.images[url]
	}
	return b.art.images[t.ID]
}

func (s *shelfController) saveDiscovery(b *pocketMusicBrowser, kind string, item pocketDiscoveryItem) {
	link := item.link(b.daily.source, kind)
	if link == "" {
		return
	}
	name := item.Title
	if len(name) > shelf.MaxName {
		name = shelf.Preview(name, 110)
	}
	next, _, err := s.book.Items.Add(shelf.Collection{{Kind: shelf.Link, Text: link, Name: name, Pinned: true}})
	if err == nil {
		next[0].Pinned = true
		if s.change(next) {
			// The filled icon is feedback. A notice would move the controls
			// and shrink the cover under the pointer.
			s.pocket.notice = ""
			return
		}
	}
	s.pocket.notice = s.tr("未能收藏，请检查暂存板。", "Couldn't save. Check the shelf.")
}

func (s *shelfController) discoveryList(c *ui.Context, b *pocketMusicBrowser, items []pocketDiscoveryItem) {
	ui.List(c, &b.scroll, len(items), func(i int) {
		it := items[i]
		label := it.Title
		if b.daily == nil {
			label = s.programAction(it) + " " + label
		}
		row := musicRow(c, label).Height(54)
		row.Children(func() {
			pic := pocketPaperSleeve(it.Title)
			if b.art != nil && b.art.images[it.Cover] != nil {
				pic = b.art.images[it.Cover]
			}
			ui.Image(c, pic).Size(36, 36).Fit(ui.Cover).Radius(6)
			musicCaption(c, it.Title, it.Byline)
			if b.daily == nil {
				appText(c, s.programAction(it)).FontSize(12).TextColor(c.Theme().TextMuted)
			} else {
				glyph(c, "chevron-right-outline-regular", 14).TextColor(c.Theme().TextMuted)
			}
		})
		if row.Clicked() {
			if b.daily == nil {
				s.openDailyProgram(it, pocketNetease)
			} else {
				b.daily.flow = dailyFlow{index: i}
				c.Invalidate()
			}
		}
	}).FillWidth().Grow(1).MinHeight(0).Padding(0, 10)
}

func (s *shelfController) discoveryTransport(c *ui.Context, b *pocketMusicBrowser) {
	f, d := &b.daily.flow, &b.daily.discovery
	it := d.items[f.index]
	title := s.tr("查看歌单", "View playlist")
	switch d.kind {
	case "album":
		title = s.tr("查看专辑", "View album")
	case "podcast":
		title = s.programAction(it)
	case "radio":
		title = s.tr("查看节目", "Episodes")
		if b.daily.source == pocketQQ {
			title = s.tr("查看曲目", "Tracks")
		}
	}
	ui.Row(c).FillWidth().Height(72).Shrink(0).Padding(0, 16, 12, 16).AlignItems(ui.Center).Children(func() {
		if link := it.link(b.daily.source, d.kind); link != "" {
			saved := false
			for _, v := range s.book.Items {
				if v.Kind == shelf.Link && v.Pinned && v.Text == link {
					saved = true
					break
				}
			}
			icon, label := "like-outline-regular", s.tr("收藏到 Pocket", "Save to Pocket")
			if saved {
				icon, label = "like-fill-regular", s.tr("已收藏到 Pocket", "Saved to Pocket")
			}
			if shelfIcon(c, icon, label, saved).Size(34, 36).Disabled(saved).Clicked() {
				s.saveDiscovery(b, d.kind, it)
			}
		} else {
			ui.Box(c).Width(34)
		}
		ui.Spacer(c)
		if shelfIcon(c, "chevron-left-outline-regular", s.tr("上一个", "Previous"), false).Size(36, 40).Disabled(len(d.items) < 2).Clicked() {
			s.stepDaily(c, b, -1)
		}
		if pocketButton(c, title, true).Height(40).Radius(20).Padding(0, 16).Disabled(b.cancel != nil || d.kind == "podcast" && it.AudioID == "").Clicked() {
			s.openDiscoveryItem(b, d.kind, it)
		}
		if shelfIcon(c, "chevron-right-outline-regular", s.tr("下一个", "Next"), false).Size(36, 40).Disabled(len(d.items) < 2).Clicked() {
			s.stepDaily(c, b, 1)
		}
		ui.Spacer(c)
		if shelfIcon(c, "flat-list-outline-regular", s.tr("推荐列表", "Track list"), false).Size(34, 36).Clicked() {
			b.cancelDiscoveryDetail()
			f.list = true
			b.scroll = ui.ListState{}
			c.Invalidate()
		}
	})
}
