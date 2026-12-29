package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// Keep the public episode identity separate from its recording. Neither a
// station ID nor a program ID is a valid substitute for a missing audio ID.
func (t pocketTrack) isProgram() bool { return strings.HasPrefix(t.ID, "program:") }

func pocketProgramIDs(id string) (string, string, bool) {
	pair, program := strings.CutPrefix(id, "program:")
	episode, audio, ok := strings.Cut(pair, ":")
	return episode, audio, program && ok && pocketNumber.MatchString(episode) && pocketNumber.MatchString(audio)
}

func (it pocketDiscoveryItem) programID() string {
	if it.AudioID == "" {
		return ""
	}
	return "program:" + it.ID + ":" + it.AudioID
}

func (c pocketSourceClient) programMedia(ctx context.Context, t pocketTrack) (string, int64, error) {
	_, audio, ok := pocketProgramIDs(t.ID)
	if !ok || !validPocketTrack(t) {
		return "", 0, errPocketSource
	}
	// Use only the original provider's full, freely playable recording.
	// No outer URL redirects, guest fallback services or trial clips.
	c.resolveMissing = false
	url, size, err := c.cloudPlayerMedia(ctx, audio)
	if err != nil {
		return "", 0, err
	}
	if size <= 0 || size > 256<<20 {
		return "", 0, errPocketUnavailable
	}
	return url, size, nil
}

func (c pocketSourceClient) resolveProgram(ctx context.Context, t pocketTrack, dir string) (string, func(), error) {
	endpoint, size, err := c.programMedia(ctx, t)
	if err != nil {
		return "", nil, err
	}
	// Long episodes can exceed the player's normal 30s transfer budget.
	// Keep the transport, cancellation and redirect policy of the guest client.
	client := *c.Client
	client.Timeout = 3 * time.Minute
	c.Client = &client
	return c.bufferMedia(ctx, endpoint, dir, size)
}

func (s *shelfController) programAction(it pocketDiscoveryItem) string {
	p, id := &s.pocket, it.programID()
	switch {
	case id == "":
		return s.tr("暂不可播", "Unavailable")
	case p.loading && p.pendingID == id:
		return s.tr("取消加载", "Cancel loading")
	case p.current.ID == id && p.playing:
		return s.tr("暂停节目", "Pause")
	case p.current.ID == id && p.position > 0 && p.position < p.duration:
		return s.tr("继续播放", "Resume")
	}
	return s.tr("播放节目", "Play episode")
}

func (s *shelfController) openDailyProgram(it pocketDiscoveryItem, source string) {
	p := &s.pocket
	if p.switching {
		return
	}
	t := pocketTrack{ID: it.programID(), Title: it.Title, Artist: it.Byline, Source: source, URL: it.link(source, "podcast")}
	if source != pocketNetease || !validPocketTrack(t) {
		p.notice = s.tr("这期节目暂时无法播放，请换一期。", "This episode is unavailable. Try another one.")
		return
	}
	if p.loading && p.pendingID == t.ID {
		s.cancelDailyLoad()
		return
	}
	if p.current.ID == t.ID && p.audio != nil && p.path != "" {
		s.togglePocketMusic()
		return
	}
	s.startDailyTrack(t, pocketAdvance{step: 1, episode: true})
	s.refresh()
}

func (p *pocketPlayerState) programProgressVisible() bool {
	b := p.browser
	return p.current.isProgram() && p.duration > 0 && b != nil &&
		(len(b.programs) > 0 || b.daily != nil && !b.daily.auth)
}

func (b *pocketMusicBrowser) showingProgram(id string) bool {
	if b.daily == nil || b.daily.flow.list || b.daily.discovery.kind != "podcast" {
		return false
	}
	i, items := b.daily.flow.index, b.daily.discovery.items
	return i >= 0 && i < len(items) && items[i].programID() == id
}

// Keep the playhead reachable after the cover has drifted out of the mix.
func (s *shelfController) programProgress(c *ui.Context, b *pocketMusicBrowser) {
	p := &s.pocket
	if !p.programProgressVisible() || p.browser != b {
		return
	}
	ui.Row(c).FillWidth().Shrink(0).Height(36).Padding(0, 14, 4, 14).AlignItems(ui.Center).Gap(7).Children(func() {
		if !b.showingProgram(p.current.ID) {
			icon, label := "play-outline-regular", s.tr("播放节目", "Play episode")
			if p.playing {
				icon, label = "pause-outline-regular", s.tr("暂停节目", "Pause")
			}
			if shelfIcon(c, icon, label+" "+p.current.Title, false).Size(28, 28).Disabled(p.switching).Clicked() {
				s.togglePocketMusic()
			}
		}
		ui.Text(c, pocketTime(p.displayPosition())).FontSize(11).TextColor(c.Theme().TextMuted)
		s.pocketWaveform(c)
		ui.Text(c, pocketTime(p.duration)).FontSize(11).TextColor(c.Theme().TextMuted)
	})
}
