package app

import (
	"context"
	"errors"
	"slices"
	"time"

	"dsh-mygo/internal/features/shelf"
	"github.com/egoist/mygo/ui"
)

const (
	dailyMixPage   = 12
	dailyMixWindow = 240
)

type dailyMixEntry struct {
	kind  string
	track pocketTrack
	item  pocketDiscoveryItem
}

func (e dailyMixEntry) key() string {
	if e.track.ID != "" {
		return e.track.ID
	}
	return e.kind + ":" + e.item.ID
}

// Daily songs and FM share one lane and identity space. Catalog IDs are
// local to a media type. Episodes never join the automatic song queue.
type dailyMixLane struct {
	kind          string
	next, repeats int
	done, failed  bool
	pending       []dailyMixEntry
}

type pocketDailyMix struct {
	flow           dailyMixMotion
	rows           []dailyMixEntry
	seen           map[string]bool
	lanes          []dailyMixLane
	order          []int
	cursor, target int
	start          time.Time
	waitingSince   time.Time
	cancel         context.CancelFunc
	exhausted      bool
	rotation       int
	base           int
	viewed, recent map[string]string
	visibleSong    string
	firstPin       *shelf.Item
	pins           map[string]bool
}

func newPocketDailyMix(source string, tracks []pocketTrack, prev *pocketDailyMix) *pocketDailyMix {
	m := &pocketDailyMix{
		target: dailyMixPage,
		seen:   make(map[string]bool),
		viewed: make(map[string]string),
		lanes:  []dailyMixLane{{kind: "fm"}, {kind: "playlist"}, {kind: "radio"}},
		order:  []int{0, 1, 0, 2},
	}
	if source != pocketQQ {
		m.lanes = append(m.lanes, dailyMixLane{kind: "album"}, dailyMixLane{kind: "podcast"})
		m.order = []int{0, 1, 3, 4, 0, 2, 1, 0, 4, 3, 2}
	}
	// A manual refresh can return exactly the same daily snapshot.
	// Vary the starting points, leaving the platform's Songs tab intact.
	if prev != nil {
		m.rotation = prev.rotation + 1
		m.recent = prev.viewed
		m.flow.paused = prev.flow.paused
	}
	for _, t := range tracks {
		m.lanes[0].pending = append(m.lanes[0].pending, dailyMixEntry{kind: "song", track: t})
	}
	m.prioritizeNew(m.lanes[0].pending)
	return m
}

func (e dailyMixEntry) title() string {
	if e.track.ID != "" {
		return e.track.Title
	}
	return e.item.Title
}

func (m *pocketDailyMix) prioritizeNew(entries []dailyMixEntry) {
	if len(m.recent) == 0 || len(entries) < 2 {
		return
	}
	slices.SortStableFunc(entries, func(a, b dailyMixEntry) int {
		aSeen, bSeen := m.recent[a.key()] == a.title(), m.recent[b.key()] == b.title()
		if aSeen == bSeen {
			return 0
		}
		if aSeen {
			return 1
		}
		return -1
	})
}

func (m *pocketDailyMix) stop() {
	if m != nil {
		m.flow.rest()
		m.visibleSong = ""
		m.firstPin, m.pins = nil, nil
	}
	if m != nil && m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
}

// The shelf is copy-on-write. Index pinned links at most once per
// snapshot, including after undo or a return from a detail page.
func (m *pocketDailyMix) saved(items shelf.Collection, link string) bool {
	if len(items) == 0 {
		m.firstPin, m.pins = nil, nil
		return false
	}
	if m.firstPin != &items[0] {
		m.firstPin = &items[0]
		m.pins = make(map[string]bool)
		for _, v := range items {
			if v.Kind == shelf.Link && v.Pinned {
				m.pins[v.Text] = true
			}
		}
	}
	return m.pins[link]
}

func (p *pocketPlayerState) mixOnAir() bool {
	b := p.browser
	if b == nil || b.daily == nil || b.daily.discovery.activeKind() != "mix" || p.loading || !p.playing {
		return false
	}
	m := b.daily.discovery.mix
	return m != nil && !m.flow.paused && m.visibleSong != "" && p.current.ID == m.visibleSong
}

// Consume buffered picks in reading order. Only ask the next empty lane
// for more. A stale or unavailable catalog can't block the other lanes.
func (m *pocketDailyMix) advance() *dailyMixLane {
	for len(m.rows) < m.target {
		var lane *dailyMixLane
		for range m.order {
			l := &m.lanes[m.order[m.cursor]]
			if len(l.pending) > 0 || !l.done && !l.failed {
				lane = l
				break
			}
			m.cursor = (m.cursor + 1) % len(m.order)
		}
		if lane == nil {
			m.exhausted = true
			return nil
		}
		if len(lane.pending) == 0 {
			return lane
		}
		row := lane.pending[0]
		lane.pending = lane.pending[1:]
		if !m.seen[row.key()] {
			m.seen[row.key()] = true
			m.rows = append(m.rows, row)
			m.cursor = (m.cursor + 1) % len(m.order)
		}
	}
	return nil
}

func (m *pocketDailyMix) accept(l *dailyMixLane, batch pocketDiscoveryBatch) {
	if l.kind == "fm" {
		for _, t := range batch.tracks {
			if !m.seen[t.ID] {
				l.pending = append(l.pending, dailyMixEntry{kind: "song", track: t})
			}
		}
		l.next++
	} else {
		for i := range batch.items {
			item := batch.items[(i+m.rotation)%len(batch.items)]
			e := dailyMixEntry{kind: l.kind, item: item}
			if !m.seen[e.key()] {
				l.pending = append(l.pending, e)
			}
		}
		l.done = l.next > 0 && batch.offset == 0 || l.next >= 9984
		l.next += 16
	}
	m.prioritizeNew(l.pending)
	// FM can overlap daily songs. Give it one more chance to move on.
	if l.kind == "fm" && len(l.pending) == 0 && l.repeats == 0 {
		l.repeats++
		return
	}
	l.repeats = 0
	// Some feeds ignore the offset or wrap without a flag. Never spin
	// on these, even if their response advertises another page.
	l.done = l.done || len(l.pending) == 0
}

func (s *shelfController) fillDailyMix(c *ui.Context, b *pocketMusicBrowser, m *pocketDailyMix) {
	if len(m.rows)-2*int(m.flow.position) <= 10 && !m.exhausted && m.target <= len(m.rows) {
		m.target += dailyMixPage
	}
	if m.cancel != nil {
		// Don't leave holes while waiting on a slow catalog. Append
		// available covers without rearranging any already under the cursor.
		if len(m.rows)-2*int(m.flow.position) < 5 {
			if delay := 650*time.Millisecond - c.Now().Sub(m.waitingSince); delay > 0 {
				c.After(delay)
			} else {
				for j := range m.order {
					l := &m.lanes[m.order[(m.cursor+j)%len(m.order)]]
					if len(l.pending) == 0 {
						continue
					}
					e := l.pending[0]
					l.pending = l.pending[1:]
					if !m.seen[e.key()] {
						m.rows = append(m.rows, e)
						m.seen[e.key()] = true
						m.waitingSince = c.Now()
						c.After(650 * time.Millisecond)
						break
					}
				}
			}
		}
		return
	}
	if b.cancel != nil || m.exhausted {
		return
	}
	if m.start.IsZero() {
		// Draw the first song immediately. Let a quick tab change or the
		// opening transition finish before starting any catalog worker.
		m.start = c.Now().Add(120 * time.Millisecond)
	}
	// Remove only complete columns well behind the viewport. The energy
	// of a gesture and the two rows' relative positions stay unchanged.
	if n := (len(m.rows) - dailyMixWindow) / 2 * 2; n > 0 {
		if 2*int(m.flow.position) > n+dailyMixPage {
			for _, row := range m.rows[:n] {
				delete(m.seen, row.key())
				delete(m.viewed, row.key())
			}
			m.rows = slices.Delete(m.rows, 0, n)
			m.target -= n
			m.flow.position -= float64(n / 2)
			m.base += n / 2
		}
	}
	for {
		l := m.advance()
		if l == nil {
			return
		}
		if c.Now().Before(m.start) {
			c.After(m.start.Sub(c.Now()))
			return
		}
		client := b.daily.client
		kind, offset := l.kind, l.next
		ctx, cancel := context.WithCancel(s.ctx)
		m.cancel = cancel
		w := s.window
		apply := func(batch pocketDiscoveryBatch, err error) {
			defer cancel()
			if ctx.Err() != nil || s.closed || s.window != w || s.pocket.browser != b || b.daily.discovery.mix != m {
				return
			}
			m.cancel = nil
			switch {
			case errors.Is(err, errPocketDailyAuth):
				s.expireDaily(b)
			case err != nil:
				l.failed = true
			default:
				m.accept(l, batch)
				if kind == "fm" && client.source == pocketQQ && (!batch.more || l.next >= 100) {
					l.done = true
				}
			}
			s.refresh()
		}
		if w == nil {
			apply(client.discover(ctx, kind, "", offset))
			if b.daily.discovery.mix != m || m.cancel != nil || s.closed {
				return
			}
			continue
		}
		m.waitingSince = c.Now()
		if len(m.rows)-2*int(m.flow.position) < 5 {
			c.After(650 * time.Millisecond)
		}
		go func() {
			batch, err := client.discover(ctx, kind, "", offset)
			if ctx.Err() == nil {
				w.Update(func() { apply(batch, err) })
			}
		}()
		return
	}
}

func (s *shelfController) toggleMixTrack(b *pocketMusicBrowser, t pocketTrack) {
	p := &s.pocket
	if p.browser != b || p.switching {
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
	var queue []pocketTrack
	m := b.daily.discovery.mix
	for _, e := range m.rows {
		if e.track.ID != "" {
			queue = append(queue, e.track)
		}
	}
	for _, e := range m.lanes[0].pending {
		queue = append(queue, e.track)
	}
	p.setQueue(queue, true)
	s.startDailyTrack(t, pocketAdvance{step: 1})
	s.refresh()
}
