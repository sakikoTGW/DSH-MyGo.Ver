package app

import (
	"fmt"
	"slices"
	"testing"
)

func TestPocketPlayerDailyShortcut(t *testing.T) {
	for _, tc := range []struct {
		width          int
		locale, source string
	}{
		{shelfWidth, "zh-CN", ""},
		{320, "zh-CN", pocketQQ},
		{320, "en", pocketQQ},
		{shelfWidth, "en", ""},
	} {
		t.Run(fmt.Sprintf("%s-%d", tc.locale, tc.width), func(t *testing.T) {
			s, v, tracks := pocketLibraryTester(t)
			netease, qq := stubPocketDaily(t, s)
			s.app.settings.locale = tc.locale
			p := &s.pocket
			p.daily.source = tc.source
			p.setQueue(tracks[2:6], true)
			p.current = tracks[3]
			before, revision := slices.Clone(p.tracks), p.revision
			v.SetSize(tc.width, s.pocketHeight())
			v.Frame()
			label := s.tr("每日推荐", "Daily picks")
			if _, ok := v.Find(s.tr("日推", "Daily")); !ok {
				t.Fatal("daily shortcut has no visible text", v.Texts())
			}
			var right float32
			for _, name := range []string{
				s.tr("收起音乐", "Close music"), s.tr("歌单", "Playlists"), label,
				s.tr("网易云音乐", "NetEase Music"), s.tr("用 AI 调整歌单", "Edit mix with AI"),
				s.tr("查看我的收藏", "Show favorites"), s.tr("导入歌单链接", "Import playlist link"),
				s.tr("打开音频", "Open audio"),
			} {
				r, ok := v.Find(name)
				if !ok || r.X < right || r.X+r.W > float32(tc.width) || r.Y < 0 || r.Y+r.H > 46 || r.W <= 0 || r.H <= 0 {
					t.Fatalf("player header overlaps or clips %q: %+v after %v", name, r, right)
				}
				right = r.X + r.W
			}
			if netease.codes+qq.codes+netease.lists+qq.lists != 0 {
				t.Fatal("showing the player started a daily request")
			}
			shelfClick(t, v, label)
			b := p.browser
			if b == nil || b.parent != nil || b.daily == nil {
				t.Fatal("shortcut did not open daily picks directly")
			}
			want, active, other := pocketNetease, netease, qq
			if tc.source == pocketQQ {
				want, active, other = pocketQQ, qq, netease
			}
			if b.daily.source != want || active.codes != 1 || other.codes != 0 || active.lists != 0 || b.daily.qr == nil {
				t.Fatal("wrong source or premature recommendation request", v.Texts())
			}
			shelfClick(t, v, s.tr("返回上一级", "Go back"))
			if p.browser != nil || b.daily.qr != nil || b.daily.key != "" || active.checks != 0 || !v.HasText(label) {
				t.Fatal("back did not stop sign-in and return to the player", v.Texts())
			}
			if !p.custom || !slices.Equal(before, p.tracks) || revision != p.revision || p.current != tracks[3] || p.playing {
				t.Fatal("browsing daily picks changed playback or the temporary queue")
			}
		})
	}
}
