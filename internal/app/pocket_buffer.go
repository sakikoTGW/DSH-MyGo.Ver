package app

import (
	"context"
	"time"

	"github.com/egoist/mygo"
)

// Prepare just the next remote file, without opening a second decoder.
// The unbuffered handoff gives exactly one owner the temporary file, even
// if Stop or a change of playlist races the last network read.
type pocketBuffer struct {
	track  pocketTrack
	mode   pocketOrder
	cancel context.CancelFunc
	ready  chan pocketBufferedFile
}

type pocketBufferedFile struct {
	prepared  *pocketPrepared
	album     pocketAlbum
	art       <-chan pocketAlbum
	uncertain bool
	recording pocketTrack
	path      string
	cleanup   func()
	err       error
}

func bufferPocketTrack(parent context.Context, t pocketTrack, mode pocketOrder, resolve func(context.Context, pocketTrack, string) pocketBufferedFile) *pocketBuffer {
	ctx, cancel := context.WithCancel(parent)
	b := &pocketBuffer{track: t, mode: mode, cancel: cancel, ready: make(chan pocketBufferedFile)}
	go func() {
		defer close(b.ready)
		file := resolve(ctx, t, "")
		select {
		case b.ready <- file:
		case <-ctx.Done():
			if file.cleanup != nil {
				file.cleanup()
			}
		}
	}()
	return b
}

func (p *pocketQueue) discardBuffer() {
	p.shuffleRecent = ""
	if p.warm != nil {
		p.warm.cancel()
		p.warm = nil
	}
}

func (p *pocketQueue) takeBuffer(id string) *pocketBuffer {
	if p.warm == nil || p.warm.track.ID != id {
		p.discardBuffer()
		return nil
	}
	b := p.warm
	p.warm = nil
	return b
}

func (b *pocketBuffer) resolve(ctx context.Context, t pocketTrack) pocketBufferedFile {
	return b.resolveWith(ctx, t, nil)
}

func (b *pocketBuffer) resolveWith(ctx context.Context, t pocketTrack, index *pocketAvailability) pocketBufferedFile {
	if b == nil {
		return pocketPlaybackClient().cachedRecording(ctx, t, "", index)
	}
	defer b.cancel()
	select {
	case <-ctx.Done():
		return pocketBufferedFile{err: ctx.Err()}
	case file, ok := <-b.ready:
		if !ok {
			return pocketBufferedFile{err: context.Canceled}
		}
		if file.err == errPocketNetwork && ctx.Err() == nil {
			return pocketPlaybackClient().cachedRecording(ctx, t, "", index)
		}
		// Artwork must never delay playback. If it is still in flight,
		// cancellation releases it and the normal display path takes over.
		select {
		case file.album = <-file.art:
		default:
		}
		file.art = nil
		return file
	}
}

// Hold on to the previous remote file for Back. Ownership passes to the
// next request or ends on the next successful change, Stop, or shutdown.
func (p *pocketPlayerState) dropRecent() {
	if p.recent != nil && p.recent.cleanup != nil {
		p.recent.cleanup()
	}
	p.recent, p.recentID = nil, ""
}

func (p *pocketPlayerState) takeRecent(id string) *pocketBufferedFile {
	if p.recentID != id {
		return nil
	}
	f := p.recent
	p.recent, p.recentID = nil, ""
	return f
}

func (p *pocketPlayerState) retireRecording(next string) {
	p.dropRecent()
	if p.cleanup == nil {
		return
	}
	if p.current.Path == "" && p.path != "" && p.current.ID != next {
		p.recentID = p.current.ID
		p.recent = &pocketBufferedFile{recording: p.recording(), path: p.path, cleanup: p.cleanup}
		if p.cancelAlbum == nil && p.album.id == p.current.ID {
			p.recent.album = p.album
		}
	} else {
		p.cleanup()
	}
	p.cleanup = nil
}

func (q *pocketQueue) missing(t pocketTrack) bool {
	if q.availability == nil || t.Path != "" {
		return false
	}
	a := q.availability
	a.mu.RLock()
	missing := a.catalog[t.ID] == pocketNoRecording
	a.mu.RUnlock()
	return missing
}

func (s *shelfController) prepareNextMusic() {
	p := &s.pocket
	p.prepareAfterEdit = false
	if !p.playing || p.audio == nil || s.window == nil || p.loading || s.ctx == nil || p.warm != nil || (p.mode == pocketRepeatOne && p.nextID == "") {
		return
	}
	next, ok := p.nextSong(1, true)
	if !ok || next.ID == p.current.ID {
		return
	}
	if next.ID == p.recentID {
		// Only an explicit Play Next survives mode changes and restarts.
		// The previous file already belongs to the player, not the buffer.
		if p.mode == pocketShuffle && p.nextID == "" {
			p.shuffleRecent = next.ID
		}
		return
	}
	index := p.availability
	withArt := p.deck || p.mini || p.desktopLyrics != pocketLyricsOff
	p.warm = bufferPocketTrack(s.ctx, next, p.mode, func(ctx context.Context, t pocketTrack, dir string) pocketBufferedFile {
		file := pocketPlaybackClient().cachedRecording(ctx, t, dir, index)
		if file.err == nil && ctx.Err() == nil {
			file.prepared = preparePocketAudio(file.path)
			if withArt && ctx.Err() == nil && t.Path == "" && file.prepared != nil {
				art := make(chan pocketAlbum, 1)
				file.art = art
				go func(media pocketTrack) {
					ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
					defer cancel()
					a := pocketAlbum{id: t.ID}
					a.online(ctx, pocketProviderClient(), media, nil)
					if ctx.Err() == nil && (a.cover != nil || len(a.lines) != 0) {
						art <- a
					}
				}(file.recording)
			}
		} else if index != nil && ctx.Err() == nil && file.err == errPocketUnavailable && !file.uncertain && t.Path == "" {
			// A warm miss isn't a reason to leave the next playable song cold.
			mygo.RunOnMain(func() {
				if ctx.Err() == nil && !s.closed && p.warm != nil && p.warm.track.ID == t.ID && p.missing(t) {
					p.discardBuffer()
					s.prepareNextMusic()
				}
			})
		}
		return file
	})
}
