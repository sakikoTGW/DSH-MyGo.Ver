package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type pocketQueue struct {
	prepareAfterEdit          bool
	availability              *pocketAvailability
	library                   pocketMusicLibrary
	loaded, readOnly          bool
	tracks                    []pocketTrack
	current                   pocketTrack
	list                      *ui.ListState
	source, prompt, notice    string
	failedID, nextID          string
	shuffleRecent             string
	history                   []string
	warm                      *pocketBuffer
	importing, mixing, custom bool
	revision                  uint64
	cancelTitles              context.CancelFunc
	mode                      pocketOrder
}

func (s *shelfController) loadMusic() {
	p := &s.pocket
	if p.loaded {
		return
	}
	p.loaded = true
	l, err := s.files.loadPocketMusic()
	if err != nil {
		p.readOnly = true
		p.notice = s.tr("曲库读取失败，已保留原文件", "Could not read the library. Original file kept.")
		return
	}
	p.library = l
	p.tracks = l.Tracks
	p.availability = loadPocketAvailability(&s.files)
	s.restoreMusicSession()
}

// The saved catalog is independent of the temporary playback order.
func (s *shelfController) storeMusic(l pocketMusicLibrary) bool {
	l.prunePlaylists()
	p := &s.pocket
	if p.readOnly || s.files.savePocketMusic(l) != nil {
		p.notice = s.tr("无法保存曲库，原文件已保留", "Could not save changes. Original library kept.")
		return false
	}
	before := s.pocketHeight()
	p.library = l
	if p.page == "music" && s.pocketHeight() != before {
		s.later(s.fitPocket)
	}
	return true
}

func (p *pocketQueue) setQueue(tracks []pocketTrack, custom bool) {
	if p.cancelTitles != nil {
		p.cancelTitles()
		p.cancelTitles = nil
	}
	p.discardBuffer()
	p.prepareAfterEdit = true
	p.tracks, p.custom = tracks, custom
	p.revision++
	p.mixing = false
	p.list = nil
	p.nextID = ""
	p.failedID = ""
	p.notice = ""
}

func (p *pocketQueue) index(id string) int {
	return slices.IndexFunc(p.tracks, func(t pocketTrack) bool { return t.ID == id })
}

func (s *shelfController) addMusic(tracks []pocketTrack) bool {
	if len(tracks) == 0 || !s.importMusicBatch(nil, tracks) {
		return false
	}
	s.pocket.setQueue(s.pocket.library.Tracks, false)
	return true
}

func (s *shelfController) toggleMusicFavorite(track pocketTrack) {
	p := &s.pocket
	l := p.library
	l.Favorites = maps.Clone(l.Favorites)
	if l.Favorites[track.ID] {
		delete(l.Favorites, track.ID)
	} else {
		if !slices.ContainsFunc(l.Tracks, func(t pocketTrack) bool { return t.ID == track.ID }) {
			l.Tracks = append(slices.Clone(l.Tracks), track)
		}
		l.Favorites[track.ID] = true
	}
	if s.storeMusic(l) {
		p.notice = ""
	}
}

// Forget the reference without touching the source file or interrupting playback.
func (s *shelfController) forgetMusic(id string) {
	p := &s.pocket
	l := p.library
	match := func(t pocketTrack) bool { return t.ID == id }
	l.Tracks = slices.DeleteFunc(slices.Clone(l.Tracks), match)
	l.Favorites = maps.Clone(l.Favorites)
	delete(l.Favorites, id)
	if !s.storeMusic(l) {
		return
	}
	if p.custom && len(l.Tracks) > 0 {
		p.setQueue(slices.DeleteFunc(slices.Clone(p.tracks), match), true)
	} else {
		p.setQueue(l.Tracks, false)
	}
	if p.current.ID == id && p.path == "" {
		p.releasePlayback()
	}
}

func (s *shelfController) selectMusicFavorites() {
	p := &s.pocket
	var selected []pocketTrack
	for _, t := range p.library.Tracks {
		if p.library.Favorites[t.ID] {
			selected = append(selected, t)
		}
	}
	if len(selected) == 0 {
		p.notice = s.tr("还没有收藏歌曲", "No favorites yet")
		return
	}
	p.setQueue(selected, true)
}

func (s *shelfController) importMusic(inputs []string, play bool) {
	p := &s.pocket
	s.loadMusic()
	if len(inputs) == 0 || p.importing {
		return
	}
	p.importing = true
	p.notice = ""
	w := s.window
	type imports struct {
		lists []pocketPlaylistImport
		songs []pocketTrack
		first pocketTrack
	}
	work := func() (out imports, err error) {
		for _, input := range inputs {
			tracks, name, source, err := importPocketNamedSource(s.ctx, input)
			if err != nil {
				return out, err
			}
			if len(tracks) == 0 {
				return out, errPocketList
			}
			if out.first.ID == "" {
				out.first = tracks[0]
			}
			if name != "" {
				out.lists = append(out.lists, pocketPlaylistImport{Name: name, SourceID: source, Tracks: tracks})
			} else {
				out.songs = append(out.songs, tracks...)
			}
		}
		return out, nil
	}
	finish := func(out imports, err error) {
		if s.closed || s.window != w {
			return
		}
		p.importing = false
		before := len(p.library.Tracks)
		if err != nil {
			p.notice = err.Error()
			if p.page == "home" {
				s.report(p.notice, true)
			}
		} else if s.importMusicBatch(out.lists, out.songs) {
			if !p.custom || play {
				p.setQueue(p.library.Tracks, false)
			}
			p.source = ""
			p.adding = false
			if play {
				s.playTrack(out.first)
			} else if len(out.lists) > 0 {
				p.notice = fmt.Sprintf(s.tr("已保存到我的歌单 · %d 张", "Saved %d playlists"), len(out.lists))
			} else if count := len(p.library.Tracks) - before; count > 0 {
				p.notice = fmt.Sprintf(s.tr("已添加 %d 首", "Added %d tracks"), count)
			} else {
				p.notice = s.tr("这些歌曲已在曲库中", "Already in your library")
			}
		}
		s.refresh()
	}
	if w == nil {
		if s.app.window == nil {
			finish(work())
		} else {
			p.importing = false
		}
		return
	}
	go func() {
		out, err := work()
		w.Update(func() { finish(out, err) })
	}()
}

func (s *shelfController) arrangeMusic() {
	p := &s.pocket
	if p.mixing || p.importing {
		return
	}
	prompt := strings.TrimSpace(p.prompt)
	if prompt == "" || len(p.library.Tracks) == 0 {
		return
	}
	p.mixing = true
	p.notice = ""
	rev := p.revision
	w := s.window
	s.requestPocketMix(prompt, p.library.Tracks, p.tracks, func(result []pocketTrack, err error) {
		if w != s.window || rev != p.revision || s.closed {
			return
		}
		p.mixing = false
		if err != nil {
			p.notice = err.Error()
		} else {
			p.setQueue(result, true)
			if p.editMix {
				p.editMix = false
				if p.deck {
					s.changePocketFace(faceQueue)
				}
			}
			if strings.TrimSpace(p.prompt) == prompt {
				p.prompt = ""
			}
		}
		s.refresh()
	})
}

func (s *shelfController) playPocketMusic(path string) {
	s.loadMusic()
	t := pocketLocalTrack(path)
	if s.pocket.current.ID == t.ID && s.pocket.path != "" {
		s.togglePocketMusic()
		return
	}
	if s.pocket.index(t.ID) < 0 {
		if !s.addMusic([]pocketTrack{t}) {
			return
		}
	}
	s.playTrack(t)
}

// Play-next is a one-shot override, even in shuffle and repeat-one modes.
// Keep the library and saved playlists in their original order.
func (p *pocketQueue) playNext(t pocketTrack) {
	if t.ID == p.current.ID || !t.playable() {
		return
	}
	tracks := slices.DeleteFunc(slices.Clone(p.tracks), func(song pocketTrack) bool { return song.ID == t.ID })
	i := slices.IndexFunc(tracks, func(song pocketTrack) bool { return song.ID == p.current.ID })
	p.setQueue(slices.Insert(tracks, i+1, t), true)
	p.nextID = t.ID
}

// Keep actual listening history separate from the queue's order. A
// successful Back consumes its entry, so repeated Back walks further back.
func (p *pocketQueue) started(t pocketTrack, back bool) {
	if back {
		for i := len(p.history) - 1; i >= 0; i-- {
			if p.history[i] == t.ID {
				p.history = p.history[:i]
				break
			}
		}
	} else if last := p.current.ID; last != "" && last != t.ID {
		p.history = append(p.history, last)
	}
	p.current = t
}

func (p *pocketQueue) previous(tried map[string]bool) (pocketTrack, bool) {
	for i := len(p.history) - 1; i >= 0; i-- {
		id := p.history[i]
		if id == p.current.ID || tried[id] {
			continue
		}
		if j := p.index(id); j >= 0 && !p.missing(p.tracks[j]) {
			return p.tracks[j], true
		}
	}
	return pocketTrack{}, false
}

func (p *pocketQueue) nextSong(step int, automatic bool) (pocketTrack, bool) {
	if automatic && p.failedID != "" {
		return pocketTrack{}, false // the last pass exhausted its candidates
	}
	if step > 0 && p.nextID != "" && p.failedID == "" {
		if j := p.index(p.nextID); j >= 0 && !p.missing(p.tracks[j]) {
			return p.tracks[j], true
		}
	}
	if step > 0 && p.warm != nil && p.warm.mode == p.mode && !p.missing(p.warm.track) {
		return p.warm.track, true
	}
	if step > 0 && p.mode == pocketShuffle && p.shuffleRecent != "" && p.failedID == "" {
		if i := p.index(p.shuffleRecent); i >= 0 && !p.missing(p.tracks[i]) {
			return p.tracks[i], true
		}
	}
	id := p.current.ID
	if p.failedID != "" {
		id = p.failedID
	}
	return p.pickSong(step, automatic, id, nil)
}

func (p *pocketQueue) pickSong(step int, automatic bool, after string, tried map[string]bool) (pocketTrack, bool) {
	n, i := len(p.tracks), p.index(after)
	if automatic && i < 0 {
		return pocketTrack{}, false
	}
	eligible := func(t pocketTrack) bool {
		return t.playable() && !tried[t.ID] && (tried == nil || t.ID != p.current.ID) && !p.missing(t)
	}
	if p.mode == pocketShuffle {
		if step < 0 {
			return p.previous(tried)
		}
		candidate, count := pocketTrack{}, 0
		for _, t := range p.tracks {
			if eligible(t) && t.ID != p.current.ID && t.ID != after {
				count++
				if rand.IntN(count) == 0 {
					candidate = t
				}
			}
		}
		if count > 0 {
			return candidate, true
		}
	}
	if i < 0 && step < 0 {
		i = 0
	}
	for range n {
		if automatic && p.mode == pocketSequence && (i+step >= n || i+step < 0) {
			break
		}
		i = (i + step + n) % n
		if t := p.tracks[i]; eligible(t) {
			return t, true
		}
	}
	return pocketTrack{}, false
}

// Each gesture or automatic change gets one pass over distinct IDs. Never
// requeue a failed title, change the saved order, or retry a service outage
// for every song in a long playlist.
type pocketAdvance struct {
	step            int
	automatic, back bool
	episode         bool
	tried           map[string]bool
}

func (a pocketAdvance) started(p *pocketQueue, t pocketTrack) {
	// Don't discard the previous queue while an episode is still loading.
	if a.episode {
		p.setQueue([]pocketTrack{t}, true)
	}
	p.started(t, a.back)
}

// A manually selected episode must stay selected on error. This also
// covers resumes and songs in a mixed queue, without replacing that queue.
func (a pocketAdvance) manualProgram(id string) bool {
	return a.episode || !a.automatic && strings.HasPrefix(id, "program:")
}

func (a *pocketAdvance) skip(p *pocketQueue, id string, err error) (pocketTrack, bool) {
	if a.manualProgram(id) {
		return pocketTrack{}, false
	}
	if !errors.Is(err, errPocketUnavailable) && !errors.Is(err, errPocketPath) && !errors.Is(err, os.ErrNotExist) {
		return pocketTrack{}, false
	}
	if a.tried == nil {
		a.tried = make(map[string]bool)
	}
	a.tried[id] = true
	if a.back {
		return p.previous(a.tried)
	}
	return p.pickSong(a.step, true, id, a.tried)
}

func (s *shelfController) stepMusic(step int, automatic bool) {
	p := &s.pocket
	if p.switching || automatic && p.loading {
		return
	}
	var t pocketTrack
	var ok bool
	if p.loading && p.pendingID != "" && step > 0 {
		t, ok = p.pickSong(step, false, p.pendingID, nil)
	} else {
		t, ok = p.nextSong(step, automatic)
	}
	if ok {
		s.startPocketTrack(t, pocketAdvance{step: step, automatic: automatic, back: step < 0 && s.pocket.mode == pocketShuffle})
	} else if !automatic && !(step < 0 && s.pocket.mode == pocketShuffle) {
		s.pocket.notice = s.tr("队列中暂无可播放的歌曲", "No playable songs in the queue")
	}
}

// Keep the old device and its file until the replacement is playable.
func (s *shelfController) playTrack(t pocketTrack) {
	s.startPocketTrack(t, pocketAdvance{step: 1})
}

func (s *shelfController) startPocketTrack(t pocketTrack, advance pocketAdvance) {
	p := &s.pocket
	w := s.window
	if p.switching || w == nil || !validPocketTrack(t) {
		return
	}
	s.finishPocketScrub(false)
	// A slow network request (or a run of missing entries) must not
	// lock the controls. A new selection supersedes it until Open starts.
	if p.cancel != nil {
		p.cancel()
	}
	if p.audio == nil {
		device := &pocketPlayback{}
		device.onStreamError = func() {
			// Unlike a synchronous call to the UI thread this cannot block
			// the audio worker while the UI waits for a device command.
			w.Update(func() {
				if s.window == w {
					s.handlePocketStreamError(device)
				}
			})
		}
		p.audio = device
	}
	device := p.audio
	showPlayer := !advance.automatic && !p.mini && !p.deck && (p.page == "music" || p.page == "home")
	sourcePage, revision := p.page, p.revision
	buffer := p.takeBuffer(t.ID)
	recent := p.takeRecent(t.ID)
	resumeAt := p.resumePosition(t)
	index := p.availability
	if !advance.manualProgram(t.ID) {
		p.nextID = ""
	}
	p.pendingID = t.ID
	p.loading = true
	p.notice = ""
	ctx, cancel := context.WithCancel(s.ctx)
	p.cancel = cancel
	go func() {
		defer cancel()
		var file pocketBufferedFile
		if recent != nil {
			file = *recent
			if buffer != nil {
				buffer.cancel()
			}
		} else {
			file = buffer.resolveWith(ctx, t, index)
		}
		path, cleanup, err := file.path, file.cleanup, file.err
		if err == nil {
			mygo.RunOnMain(func() {
				if ctx.Err() == nil && !s.closed && s.window == w && p.audio == device {
					p.switching = true
					s.refresh()
				} else {
					cancel()
				}
			})
		}
		if err == nil && ctx.Err() == nil && !device.retired.Load() {
			err = device.openAt(path, resumeAt, file.prepared)
			if ctx.Err() == nil && index != nil {
				if t.Path != "" {
					if err == nil {
						index.remember(t, t)
					} else if errors.Is(err, os.ErrNotExist) || errors.Is(err, errPocketPath) {
						index.remember(t, pocketTrack{})
					}
				} else if err != nil {
					index.forget(t)
					go index.flush()
				}
			}
		}
		if device.retired.Load() {
			device.Close()
			if cleanup != nil {
				cleanup()
			}
			return
		}
		mygo.RunOnMain(func() {
			if ctx.Err() != nil || s.closed || s.window != w || p.audio != device {
				if cleanup != nil {
					cleanup()
				}
				return
			}
			wasSwitching := p.switching
			p.loading, p.switching = false, false
			p.pendingID = ""
			p.cancel = nil
			if err != nil {
				if cleanup != nil {
					cleanup()
				}
				if p.revision == revision {
					if next, ok := advance.skip(&p.pocketQueue, t.ID, err); ok {
						s.startPocketTrack(next, advance)
						// Failed Open may have kept the old stream or closed
						// it. Check once while the next candidate resolves.
						if wasSwitching {
							s.updateMusic()
							s.refresh()
						}
						return
					}
				}
				// Preserve the current device and avoid cycling back into
				// the exhausted queue if it finished while resolving.
				p.playing = false
				s.updateMusic()
				if advance.manualProgram(t.ID) {
					p.notice = s.tr("这期节目暂时无法播放，请换一期。", "This episode is unavailable. Try another one.")
					if errors.Is(err, errPocketNetwork) || errors.Is(err, errPocketStaleMedia) {
						p.notice = s.tr("节目加载失败，请稍后重试。", "Couldn't load this episode. Try again later.")
					}
				} else if !p.playing {
					p.failedID = t.ID
					p.notice = s.tr("暂时没有可播放的歌曲", "No songs available right now")
					if errors.Is(err, errPocketNetwork) {
						p.notice = err.Error()
					}
				}
			} else {
				p.failedID = ""
				if advance.manualProgram(t.ID) && p.nextID == t.ID {
					p.nextID = ""
				}
				p.retireRecording(t.ID)
				changed := p.media.ID != file.recording.ID
				p.media = file.recording
				advance.started(&p.pocketQueue, t)
				p.path, p.cleanup = path, cleanup
				p.restoreStoppedLyrics()
				if i := p.index(t.ID); i >= 0 {
					p.current = p.tracks[i]
				}
				p.peaks = device.Peaks()
				p.rhythm = device.Rhythm()
				p.scrub = pocketScrub{}
				if changed || p.current.ID != p.album.id {
					if p.cancelAlbum != nil {
						p.cancelAlbum()
						p.cancelAlbum = nil
					}
					p.album = file.album
					p.artOpen = false
				}
				if p.deck || p.mini || p.desktopLyrics != pocketLyricsOff {
					s.loadPocketAlbum()
				}
				if showPlayer && p.browser == nil && p.page == sourcePage && !p.mini && s.pocketVisible() && p.motion.kind != "hide" && p.motion.kind != "close" {
					s.changePocketFace(facePlayer)
				}
				s.updateMusic()
			}
			s.refresh()
		})
	}()
}

func (s *shelfController) handlePocketStreamError(device *pocketPlayback) {
	p := &s.pocket
	if s.closed || device == nil || p.audio != device || device.retired.Load() || p.switching || !p.playing || !device.streamFailed.Load() {
		return
	}
	// An interrupted stream has no valid position. Never treat this as a
	// natural end or advance the queue while the player is hidden.
	s.syncPocketPlayback(false, 0, 0, time.Now())
	s.refresh()
}

func (s *shelfController) updateMusic() {
	p := &s.pocket
	if p.audio == nil || p.path == "" {
		return
	}
	playing, position, duration := p.audio.Status()
	s.syncPocketPlayback(playing, position, duration, time.Now())
}

// A successful pause can report the last few milliseconds, including the
// exact duration. Consume the playing edge before checking for natural EOF.
func (s *shelfController) syncPocketToggle(playing bool, position, duration int) {
	if !playing {
		s.pocket.playing = false
	}
	s.syncPocketPlayback(playing, position, duration, time.Now())
}

// A single end-of-track timer keeps the queue working even when the native
// window is hidden. Paused playback has no timer. Only the visible player
// needs progress updates.
func (s *shelfController) syncPocketPlayback(playing bool, position, duration int, at time.Time) {
	p := &s.pocket
	// A seek, restart or track switch can legitimately move the clock back.
	p.playbackEpoch++
	p.lyricDrawnMS = 0
	defer p.rememberMusic()
	defer s.refreshDesktopLyrics()
	if p.end != nil {
		p.end.Stop()
		p.end = nil
	}
	was := p.playing
	p.playing, p.position, p.duration = playing, position, duration
	p.sampledAt = at
	p.nextSample = p.sampledAt.Add(300 * time.Millisecond)
	if !p.playing {
		if p.audio != nil && p.audio.streamFailed.Load() {
			p.scrub = pocketScrub{}
			p.notice = s.tr("播放中断，请重新选择歌曲。", "Playback stopped. Select the track again.")
			return
		}
		if was && p.duration > 0 && p.position >= p.duration-30 {
			if p.mode == pocketRepeatOne && p.nextID == "" && p.failedID == "" && !p.loading {
				if p.audio.Toggle() == nil {
					s.updateMusic()
				}
			} else {
				s.stepMusic(1, true)
			}
		}
		return
	}
	w, device, epoch := s.window, p.audio, p.playbackEpoch
	if w == nil {
		return
	}
	delay := time.Duration(max(15, p.duration-p.position)) * time.Millisecond
	s.prepareNextMusic()
	p.end = time.AfterFunc(delay, func() {
		w.Update(func() {
			// The old stream remains audible while a replacement is resolving.
			// Refresh its end, but never sample through an actual source swap.
			if s.closed || s.window != w || p.audio != device || p.playbackEpoch != epoch || p.switching {
				return
			}
			s.updateMusic()
			s.refresh()
		})
	})
}

func (s *shelfController) samplePocketMusic(c *ui.Context) {
	p := &s.pocket
	if p.scrub.active && (p.motion.kind == "hide" || p.motion.kind == "close" || s.compact || p.page != "music" || p.artOpen) {
		s.finishPocketScrub(false)
	}
	if p.page != "music" || s.compact || p.audio == nil || !p.playing || p.switching {
		return
	}
	if p.browser != nil && !p.programProgressVisible() && (c.Preferences().ReduceMotion || len(p.rhythm.sections) == 0 ||
		!p.dailyOnAir() && (c.Preferences().HighContrast || !p.mixOnAir())) {
		return
	}
	if !c.Now().Before(p.nextSample) {
		playing, pos, duration := p.audio.Status()
		if !playing {
			s.syncPocketPlayback(false, pos, duration, c.Now())
			s.refresh()
			return
		}
		p.sampledAt = c.Now()
		p.position, p.duration = pos, duration
		delay := 300 * time.Millisecond
		if p.deck && len(p.album.lines) > 0 {
			if i := p.album.currentLine(pos) + 1; i < len(p.album.lines) {
				delay = min(delay, time.Duration(max(16, p.album.lines[i].ms-pos))*time.Millisecond)
			}
		}
		p.nextSample = c.Now().Add(delay)
	}
	c.After(p.nextSample.Sub(c.Now()))
}

func (s *shelfController) togglePocketMusic() {
	p := &s.pocket
	if p.switching {
		return
	}
	s.finishPocketScrub(false)
	if p.loading && p.cancel != nil {
		p.cancel()
		p.cancel, p.loading = nil, false
		p.pendingID = ""
	}
	if p.path == "" || p.audio == nil {
		if p.current.ID != "" {
			s.playTrack(p.current)
			return
		}
		s.stepMusic(1, false)
		return
	}
	if err := p.audio.Toggle(); err != nil {
		p.notice = fmt.Sprint(err)
		s.updateMusic()
	} else {
		s.syncPocketToggle(p.audio.Status())
	}
	s.refresh()
}
