package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

type pocketCloudAccess struct {
	accounts func(context.Context) ([]pocketCloudLocalAccount, error)
	public   func(context.Context, string) ([]pocketCloudPublicList, error)
	cached   func(context.Context, pocketCloudPublicList) ([]pocketTrack, error)
	index    func(context.Context, string) ([]pocketTrack, error)
	details  func(context.Context, []string) ([]pocketTrack, error)
	picture  func(context.Context, string) []byte
}

type pocketCloudPicker struct {
	access                    pocketCloudAccess
	accounts                  []pocketCloudLocalAccount
	lists                     []pocketCloudPublicList
	local                     bool
	profile, progress, avatar string
}

func (s *shelfController) cloudImportButton(c *ui.Context, parent *pocketMusicBrowser) {
	label := s.tr("网易云音乐", "NetEase Music")
	button := ui.ButtonBase(c).Label(label).Row().AlignItems(ui.Center).Cursor(ui.CursorPointer).Height(37).Grow(1).MinWidth(0).Padding(0, 11).Gap(9).Radius(11).Disabled(s.pocket.importing).Background(c.Theme().SurfaceHover)
	if button.Hovered() {
		button.Background(c.Theme().SurfacePressed)
	}
	button.Children(func() {
		pocketIcon(c, "netease", 22)
		ui.Text(c, label).FontSize(13).FontWeight(500).Grow(1).SingleLine()
		glyph(c, "chevron-right-outline-regular", 14).TextColor(c.Theme().TextMuted)
	})
	if button.Clicked() {
		s.openDetectedMusic(parent)
	}
}

// Ignore late replies even if the user returns to the same screen and
// starts a new request. Only the UI thread can apply the result.
func runPocketLookup[T any](s *shelfController, b *pocketMusicBrowser, progress string, work func(context.Context) (T, error), apply func(T, error)) {
	if b.cancel != nil || s.pocket.browser != b {
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	b.cancel, b.cloud.progress = cancel, progress
	s.pocket.notice = ""
	w := s.window
	finish := func(result T, err error) {
		defer cancel()
		if ctx.Err() != nil || s.closed || s.window != w || s.pocket.browser != b {
			return
		}
		b.cancel = nil
		apply(result, err)
		s.refresh()
	}
	if w == nil {
		finish(work(ctx))
		return
	}
	go func() {
		result, err := work(ctx)
		if ctx.Err() != nil {
			return
		}
		w.Update(func() { finish(result, err) })
	}()
}

func (s *shelfController) openMusicAccounts(parent *pocketMusicBrowser, access pocketCloudAccess) {
	b := &pocketMusicBrowser{page: musicAccounts, parent: parent, art: &pocketSleeves{fetch: access.picture}, cloud: pocketCloudPicker{access: access}}
	s.browseMusic(b)
	s.readMusicAccounts(b)
}

func (s *shelfController) readMusicAccounts(b *pocketMusicBrowser) {
	runPocketLookup(s, b, s.tr("读取本机记录…", "Reading local profiles…"), b.cloud.access.accounts, func(accounts []pocketCloudLocalAccount, err error) {
		b.cloud.accounts = accounts
		s.pocket.profiles = accounts
		if len(accounts) == 1 {
			s.selectCloudAccount(b, accounts[0])
			return
		}
		s.later(s.fitPocket)
		b.scroll = ui.ListState{}
		if err != nil {
			s.pocket.notice = err.Error()
		}
	})
}

func (s *shelfController) showCloudLists(parent *pocketMusicBrowser, profile, name string, lists []pocketCloudPublicList, local bool) {
	s.browseMusic(&pocketMusicBrowser{page: musicCloudLists, parent: parent, name: name, selected: make(map[string]bool),
		cloud: pocketCloudPicker{access: parent.cloud.access, profile: profile, lists: lists, local: local}})
}

func (s *shelfController) lookupCloudProfile(b *pocketMusicBrowser, input string) {
	id, ok := pocketCloudProfileID(input)
	if !ok {
		s.pocket.notice = s.tr("请输入网易云音乐用户 ID 或个人主页链接", "Enter a NetEase user ID or profile URL.")
		return
	}
	fetch := b.cloud.access.public
	runPocketLookup(s, b, s.tr("查询公开歌单…", "Finding public playlists…"), func(ctx context.Context) ([]pocketCloudPublicList, error) {
		return fetch(ctx, id)
	}, func(lists []pocketCloudPublicList, err error) {
		if len(lists) > 0 {
			s.showCloudLists(b, id, s.tr("公开歌单", "Public playlists")+" · "+id, lists, false)
		}
		if err != nil {
			s.pocket.notice = err.Error()
		}
	})
}

func (s *shelfController) cloudProgress(c *ui.Context, b *pocketMusicBrowser) {
	ui.Box(c).Grow(1).FillWidth().Center().Children(func() {
		ui.Text(c, b.cloud.progress).FontSize(14).TextColor(c.Theme().TextMuted)
	})
	musicFooter(c, func() {
		if pocketButton(c, s.tr("取消", "Cancel"), false).Grow(1).Clicked() {
			s.musicBack(b)
		}
	})
}

func (s *shelfController) musicAccountsView(c *ui.Context, b *pocketMusicBrowser) {
	s.musicHeading(c, b, s.tr("网易云音乐", "NetEase Music"), func() {
		if shelfIcon(c, "refresh-outline-regular", s.tr("重新读取本机记录", "Refresh local profiles"), false).Disabled(b.cancel != nil).Clicked() {
			s.readMusicAccounts(b)
		}
	})
	if b.cancel != nil {
		s.cloudProgress(c, b)
		return
	}
	accounts := b.cloud.accounts
	if len(accounts) > 0 {
		musicHint(c, s.tr("选择本机账号查看歌单", "Choose a saved profile to view playlists."))
		ui.List(c, &b.scroll, len(accounts), func(i int) {
			a := accounts[i]
			name := a.Name
			if name == "" {
				name = s.tr("网易云用户", "NetEase user")
			}
			row := musicRow(c, s.tr("选择账号 ", "Choose profile ")+name+" · "+a.ID).Height(72).Gap(14)
			row.Children(func() {
				pocketAvatar(c, s.sleeveImage(b, a.Avatar, pocketTrack{}), a.Name, 52)
				musicCaption(c, name, fmt.Sprintf(s.tr("ID %s  ·  本机记录 %d 张歌单", "ID %s  ·  %d local playlists"), a.ID, len(a.Lists)))
				glyph(c, "chevron-right-outline-regular", 16).TextColor(c.Theme().TextMuted)
			})
			if row.Clicked() {
				s.selectCloudAccount(b, a)
			}
		}).FillWidth().Grow(1).MinHeight(0).Padding(0, 8)
	} else {
		ui.Box(c).Grow(1).FillWidth().Center().Children(func() {
			ui.Text(c, s.tr("未识别到本机账号", "No local profiles found")).FontSize(bodySize).TextColor(c.Theme().TextMuted)
		})
	}
	horizontalRule(c)
	musicHint(c, s.tr("其他账号 · 联网查询公开歌单", "Another account · public playlists"))
	musicFooter(c, func() {
		hint := s.tr("个人主页链接或用户 ID", "Profile URL or user ID")
		input := pocketInput(c, &b.query).Label(hint).Placeholder(hint).Grow(1).MinWidth(0).Height(32).FontSize(metaSize)
		if pocketButton(c, s.tr("查询", "Look up"), false).Disabled(strings.TrimSpace(b.query) == "").Clicked() || input.Submitted() {
			s.lookupCloudProfile(b, b.query)
		}
	})
}

func (s *shelfController) musicCloudView(c *ui.Context, b *pocketMusicBrowser) {
	cloud := &b.cloud
	s.musicHeading(c, b, b.name, func() {
		if cloud.local && shelfIcon(c, "refresh-outline-regular", s.tr("刷新歌单", "Refresh playlists"), false).Disabled(b.cancel != nil).Clicked() {
			s.extendCloudLists(b)
		}
	})
	if b.cancel != nil {
		s.cloudProgress(c, b)
		return
	}
	q := b.search(c, s.tr("搜索歌单", "Search playlists"))
	lists := cloud.lists
	if q != "" {
		lists = nil
		for _, l := range cloud.lists {
			if strings.Contains(strings.ToLower(l.Name), q) {
				lists = append(lists, l)
			}
		}
	}
	existing := make(map[string]bool)
	for _, l := range s.pocket.library.Playlists {
		existing[l.SourceID] = true
	}
	if len(lists) == 0 {
		if b.stopLists != nil && q == "" {
			musicHint(c, s.tr("正在读取歌单…", "Loading playlists…"))
		} else {
			musicHint(c, s.tr("没有匹配的歌单", "No matches"))
		}
	}
	ui.List(c, &b.scroll, len(lists), func(i int) {
		l := lists[i]
		label := s.tr("选择歌单 ", "Select playlist ") + l.Name
		byline := s.tr("收藏", "Saved")
		if l.Owned {
			byline = s.tr("创建", "Created")
		}
		if existing["netease:"+l.ID] {
			byline += s.tr(" · 已导入，勾选后更新", " · Select to update")
		}
		row := ui.Row(c).FillWidth().Height(55).Padding(0, 6).AlignItems(ui.Center).Gap(9).Radius(9)
		if row.Hovered() {
			row.Background(c.Theme().SurfaceHover)
		}
		row.Children(func() {
			cover := ui.ButtonBase(c).Size(41, 41).Center().Radius(7).Label(s.tr("播放歌单 ", "Play playlist ") + l.Name).Tooltip(s.tr("播放歌单", "Play playlist")).Cursor(ui.CursorPointer).Disabled(s.pocket.switching)
			cover.Children(func() {
				pocketJacket(c, s.sleeveImage(b, l.Cover, pocketTrack{}), l.ID+" · "+l.Name, 41, 0)
				ui.Box(c).Absolute().Fill().Center().Radius(7).Background(ui.Hex("#000000").Alpha(.24)).Children(func() {
					glyph(c, "play-outline-regular", 18).TextColor(ui.Hex("#ffffff"))
				})
			})
			if cover.Clicked() {
				s.openCloudTracks(b, l, true)
			}
			title := ui.ButtonBase(c).Row().Height(51).Grow(1).MinWidth(0).Gap(5).AlignItems(ui.Center).Label(s.tr("打开歌单 ", "Open playlist ") + l.Name).Cursor(ui.CursorPointer)
			title.Children(func() {
				musicCaption(c, l.Name, byline)
				ui.Text(c, fmt.Sprintf(s.tr("%d 首", "%d tracks"), l.Count)).FontSize(12).TextColor(c.Theme().TextMuted)
			})
			if title.Clicked() {
				s.openCloudTracks(b, l, false)
			}
			check := ui.ButtonBase(c).Size(31, 40).Center().Label(label).Tooltip(s.tr("选择要保存的歌单", "Select to save")).Cursor(ui.CursorPointer)
			check.Children(func() { musicCheck(c, b.selected[l.ID]) })
			if check.Clicked() {
				b.toggle(l.ID)
				s.pocket.notice = ""
			}
		})
	}).FillWidth().Grow(1).MinHeight(0).Padding(0, 8)
	horizontalRule(c)
	n := len(b.selected)
	label := fmt.Sprintf(s.tr("导入所选（%d）", "Import selected (%d)"), n)
	musicFooter(c, func() {
		if n > 0 {
			if pocketButton(c, s.tr("清空选择", "Clear"), false).Clicked() {
				clear(b.selected)
				s.pocket.notice = ""
			}
		} else {
			ui.Text(c, fmt.Sprintf(s.tr("共 %d 张歌单", "%d playlists"), len(cloud.lists))).FontSize(12).TextColor(c.Theme().TextMuted)
		}
		ui.Box(c).Grow(1)
		if pocketButton(c, label, true).Disabled(n == 0 || s.pocket.importing).Clicked() {
			s.importSelectedCloud(b)
		}
	})
}

func (cloud pocketCloudPicker) readSelected(ctx context.Context, lists []pocketCloudPublicList) ([]pocketPlaylistImport, error) {
	var out []pocketPlaylistImport
	for _, l := range lists {
		tracks, err := cloud.songIndex(ctx, l)
		if err == nil {
			err = cloud.access.fillTitles(ctx, tracks, nil)
		}
		if err != nil {
			return nil, fmt.Errorf("「%s」%w", l.Name, err)
		}
		out = append(out, pocketPlaylistImport{Name: l.Name, SourceID: "netease:" + l.ID, Cover: l.Cover, Tracks: tracks})
	}
	return out, ctx.Err()
}

func (s *shelfController) importSelectedCloud(b *pocketMusicBrowser) {
	cloud := b.cloud
	var selected []pocketCloudPublicList
	for _, l := range cloud.lists {
		if b.selected[l.ID] {
			selected = append(selected, l)
		}
	}
	if len(selected) == 0 || s.pocket.importing {
		return
	}
	runPocketLookup(s, b, s.tr("正在读取所选歌单…", "Reading selected playlists…"), func(ctx context.Context) ([]pocketPlaylistImport, error) {
		return cloud.readSelected(ctx, selected)
	}, func(batch []pocketPlaylistImport, err error) {
		p := &s.pocket
		if err != nil {
			p.notice = err.Error()
			return
		}
		if !s.importPlaylists(batch) {
			return
		}
		if !p.custom {
			p.setQueue(p.library.Tracks, false)
		}
		library := b.parent
		for library != nil && library.page != musicPlaylists {
			library = library.parent
		}
		if library == nil {
			library = &pocketMusicBrowser{}
		}
		// Reuse the visible covers without keeping the profile or avatar.
		if library.art == nil {
			library.art = &pocketSleeves{}
		}
		for _, l := range selected {
			if img := b.art.images[l.Cover]; img != nil {
				library.art.remember(l.Cover, img)
			}
		}
		s.browseMusic(library)
		p.notice = fmt.Sprintf(s.tr("已导入 %d 张歌单", "Imported %d playlists"), len(batch))
	})
}
