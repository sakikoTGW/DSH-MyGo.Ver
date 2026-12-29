package app

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// A catalog entry may lack a playback URL. Keep the user's ID as the
// queue/favorite key, even when a different provider supplies the recording.
func (t pocketTrack) playable() bool {
	// Records are validated both on load and before playback. Scanning a
	// shuffled playlist shouldn't rehash the full library for each step.
	return t.Path != "" || t.URL != "" || strings.HasPrefix(t.ID, "metadata:") && t.Title != ""
}

func (p *pocketPlayerState) recording() pocketTrack {
	if p.media.ID != "" {
		return p.media
	}
	return p.current
}

func pocketSongName(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(norm.NFKC.String(s)), " "))
}

// Do not strip parenthesized version names, "live", remixes, or cover
// credits. Only performer ordering and typographic differences may vary.
func pocketCredits(s string) string {
	s = pocketSongName(s)
	names := strings.FieldsFunc(s, func(r rune) bool { return r == '/' || r == '、' || r == ';' })
	for i := range names {
		names[i] = strings.TrimSpace(names[i])
	}
	slices.Sort(names)
	return strings.Join(names, " / ")
}

func pocketSameVersion(title, artist string, other pocketTrack) bool {
	if pocketSongName(other.Title) != title {
		return false
	}
	credits := pocketCredits(other.Artist)
	return credits != "" && (artist == "" || credits == artist)
}

func pocketMatches(t pocketTrack, list []pocketTrack) []pocketTrack {
	title, artist := pocketSongName(t.Title), pocketCredits(t.Artist)
	var first string
	out := list[:0]
	for _, other := range list {
		if other.ID == t.ID || other.URL == "" || !pocketSameVersion(title, artist, other) {
			continue
		}
		if artist == "" {
			credits := pocketCredits(other.Artist)
			if first != "" && first != credits {
				// A title shared by different artists isn't enough to choose.
				return nil
			}
			first = credits
		}
		out = append(out, other)
	}
	return out
}

func pocketPublicQuery(t pocketTrack) string {
	for _, field := range []string{t.Title, t.Artist} {
		field = strings.TrimSpace(field)
		if strings.ContainsAny(field, "\\") || strings.Contains(field, "://") || strings.HasPrefix(field, "/") ||
			strings.Contains(field, ":/") || strings.IndexFunc(field, unicode.IsControl) >= 0 ||
			strings.Contains(field, "./") || strings.Contains(field, "/") && path.Ext(field) != "" && !strings.Contains(field, " / ") {
			return ""
		}
	}
	return strings.TrimSpace(t.Title + " " + t.Artist)
}

// The normal route is a single lookup. Like Listen 1's provider fallback,
// search by title and performers only if the original has no usable URL.
// Audio, access tokens, account info and filesystem paths are never queries.
func (c pocketSourceClient) findRecording(ctx context.Context, t pocketTrack, dir string) pocketBufferedFile {
	return c.cachedRecording(ctx, t, dir, nil)
}

func (c pocketSourceClient) cachedRecording(ctx context.Context, t pocketTrack, dir string, a *pocketAvailability) pocketBufferedFile {
	if ctx.Err() != nil {
		return pocketBufferedFile{err: ctx.Err()}
	}
	if !validPocketTrack(t) {
		return pocketBufferedFile{err: errPocketSource}
	}
	resolve := func(song pocketTrack) pocketBufferedFile {
		file, cleanup, e := c.resolveTrack(ctx, &song, dir, song.ID != t.ID)
		return pocketBufferedFile{recording: song, path: file, cleanup: cleanup, err: e}
	}
	// Episodes have exactly one recording. Never reuse a catalog match or
	// search for a song by a similar name, even when the episode is unavailable.
	if t.isProgram() {
		return resolve(t)
	}
	// A hit is a stable catalog identity, not a signed media address.
	// A changed or rejected recording gets one fresh search.
	recording, known := a.checked(t)
	if known && recording.ID == "" {
		return pocketBufferedFile{err: errPocketUnavailable}
	}
	var retryLater bool
	if known && recording.ID != t.ID {
		f := resolve(recording)
		if f.err == nil || ctx.Err() != nil {
			return f
		}
		if errors.Is(f.err, errPocketUnavailable) {
			a.forget(t)
		} else {
			retryLater = true
		}
	}
	primary := resolve(t)
	f := c.matchRecording(ctx, primary.recording, primary, resolve)
	if ctx.Err() == nil && t.Path == "" && a != nil {
		if f.err == nil {
			a.remember(t, f.recording)
		} else if errors.Is(f.err, errPocketUnavailable) && !f.uncertain && !retryLater {
			a.remember(t, pocketTrack{})
		}
		go a.flush()
	}
	return f
}

// Playback downloads only the selected recording. A playlist inspection
// runs the exact same matching rules with a short range probe instead.
func (c pocketSourceClient) matchRecording(ctx context.Context, t pocketTrack, file pocketBufferedFile, try func(pocketTrack) pocketBufferedFile) pocketBufferedFile {
	err := file.err
	if err == nil || t.Path != "" || ctx.Err() != nil || !validPocketTrack(t) ||
		!errors.Is(err, errPocketUnavailable) && !errors.Is(err, errPocketNetwork) && !errors.Is(err, errPocketList) {
		return file
	}
	if errors.Is(err, errPocketList) {
		file.uncertain = true
	}
	if t.URL != "" && (t.Artist == "" || needsCloudTitle(t)) {
		_, id, _ := strings.Cut(t.ID, ":")
		if t.Source == pocketNetease {
			if songs, e := c.cloudSongDetails(ctx, []string{id}); e == nil && len(songs) == 1 && songs[0].ID == t.ID {
				t = songs[0]
			}
		}
		if t.Artist == "" {
			file.uncertain = true
			if ctx.Err() != nil {
				file.err = ctx.Err()
			} else if needsCloudTitle(t) {
				file.err = errPocketList
			}
			return file
		}
	}
	keyword := pocketPublicQuery(t)
	if keyword == "" {
		return file
	}
	providers := [2]string{pocketNetease, pocketQQ}
	if t.Source == pocketQQ {
		providers[0], providers[1] = providers[1], providers[0]
	}
	// With no artist, check for ambiguous titles across both catalogs
	// before resolving anything. Otherwise keep the common path lazy.
	var byTitle []pocketTrack
	for i, provider := range providers {
		if ctx.Err() != nil {
			return pocketBufferedFile{err: ctx.Err()}
		}
		candidates, searchErr := c.searchTracks(ctx, provider, keyword)
		if searchErr != nil {
			file.uncertain = true
			if errors.Is(searchErr, errPocketNetwork) {
				file.err = errPocketNetwork
			}
			candidates = nil
		}
		if t.Artist == "" {
			byTitle = append(byTitle, candidates...)
			if i+1 < len(providers) {
				continue
			}
			candidates = byTitle
		}
		for _, candidate := range pocketMatches(t, candidates) {
			next := try(candidate)
			if next.err == nil {
				return next
			}
			if !errors.Is(next.err, errPocketUnavailable) {
				file.uncertain = true
			}
			if ctx.Err() != nil {
				return pocketBufferedFile{err: ctx.Err()}
			}
			if errors.Is(next.err, errPocketNetwork) {
				file.err = next.err
				break
			}
		}
	}
	if ctx.Err() != nil {
		return pocketBufferedFile{err: ctx.Err()}
	}
	if !errors.Is(file.err, errPocketNetwork) {
		file.err = errPocketUnavailable
	}
	return file
}
