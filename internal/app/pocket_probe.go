package app

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// A probe checks just this recording. Only an explicit denial or a
// confirmed absence may be cached as unavailable. A timeout, malformed
// response or stale media URL leaves availability unknown.
func (c pocketSourceClient) probeRecording(ctx context.Context, t pocketTrack) error {
	return c.probeTrack(ctx, &t, false)
}

func (c pocketSourceClient) probeTrack(ctx context.Context, t *pocketTrack, alternate bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if t.Path != "" {
		if !validPocketTrack(*t) {
			return errPocketSource
		}
		return pocketProbeLocal(t.Path)
	}
	if pocketTrackURL(*t) == "" {
		return errPocketSource
	}
	source, id, _ := strings.Cut(t.ID, ":")
	if source == "program" {
		endpoint, size, err := c.programMedia(ctx, *t)
		if err != nil {
			return err
		}
		return c.probeMedia(ctx, endpoint, size)
	}
	if source == "netease" {
		return c.probeCloudRecordings(ctx, []string{id})[id]
	}
	endpoint, err := c.qqMedia(ctx, t, alternate)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, errPocketUnavailable) {
			return err
		}
		return errPocketNetwork
	}
	return c.probeMedia(ctx, endpoint, 0)
}

func pocketProbeLocal(path string) error {
	f, err := pocketLocalFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return errPocketUnavailable
		}
		return errPocketSource
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return errPocketSource
	}
	if strings.EqualFold(filepath.Ext(path), ".wav") {
		var format pocketWaveFormat
		start, end, err := format.waveData(f, info.Size())
		if err != nil && !errors.Is(err, errPocketPath) && !errors.Is(err, io.EOF) {
			return errPocketSource
		}
		if err != nil || (end-start)*1000 < int64(format.avg) {
			return errPocketUnavailable
		}
		return nil
	}
	err = pocketProbeMP3(info.Size(), f.ReadAt)
	if errors.Is(err, errPocketPath) {
		return errPocketUnavailable
	}
	if err != nil {
		return errPocketSource
	}
	return nil
}

// NetEase's player endpoint takes a list of decimal IDs. Keep its media
// URLs transient and verify each usable candidate with a small audio range.
// Every requested key has a result, including invalid and canceled rows.
func (c pocketSourceClient) probeCloudRecordings(ctx context.Context, ids []string) map[string]error {
	results := make(map[string]error, len(ids))
	unique := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, ok := results[id]; ok {
			continue
		}
		if !pocketNumber.MatchString(id) {
			results[id] = errPocketSource
			continue
		}
		results[id] = errPocketNetwork
		unique = append(unique, id)
	}
	for len(unique) > 0 {
		batch := unique[:min(50, len(unique))]
		unique = unique[len(batch):]
		if err := ctx.Err(); err != nil {
			for _, id := range batch {
				results[id] = err
			}
			continue
		}
		rows, err := c.cloudPlayerRows(ctx, batch)
		byID := make(map[string]*pocketCloudMedia, len(rows))
		for i := range rows {
			id := strconv.FormatInt(rows[i].ID, 10)
			if _, dup := byID[id]; dup {
				byID[id] = nil
				continue
			}
			byID[id] = &rows[i]
		}
		for _, id := range batch {
			switch {
			case ctx.Err() != nil:
				results[id] = ctx.Err()
			case err != nil:
				results[id] = errPocketNetwork
			default:
				row := byID[id]
				result := c.probeCloudRow(ctx, id, row)
				if result == errPocketUnavailable && row != nil && c.canResolveMissing(*row) {
					var endpoint string
					var size int64
					endpoint, size, result = c.resolveCloudMP3(ctx, id)
					if result == nil {
						result = c.probeMedia(ctx, endpoint, size)
					}
				}
				results[id] = result
			}
		}
	}
	return results
}

func (c pocketSourceClient) probeCloudRow(ctx context.Context, id string, song *pocketCloudMedia) error {
	if song != nil {
		if song.Code == http.StatusForbidden || song.Code == 200 && song.restricted() {
			return errPocketUnavailable
		}
		if endpoint := song.endpoint(); endpoint != "" {
			if err := c.probeMedia(ctx, endpoint, song.Size); err == nil || ctx.Err() != nil {
				return err
			}
		}
	}
	// The regular public player may still serve a song omitted from a
	// batch. Missing rows, by themselves, never establish a denial.
	endpoint, err := c.cloudOuterMedia(ctx, id)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, errPocketMissingOuter) && song != nil &&
			(song.Code == http.StatusNotFound || song.URL == "" && (song.Code == 200 || song.Code == -110 && song.Fee == 1)) {
			return errPocketUnavailable
		}
		return errPocketNetwork
	}
	return c.probeMedia(ctx, endpoint, 0)
}

// One range holds a full Layer III frame at the largest supported bitrate
// and the next header. Large ID3 cover art is skipped with a second range.
const pocketProbeBytes = 1536

func pocketProbeMP3(size int64, readAt func([]byte, int64) (int, error)) error {
	var b [pocketProbeBytes]byte
	n, err := readAt(b[:], 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	start, err := pocketMP3Start(b[:n])
	if err != nil || size > 0 && start >= size {
		return errPocketPath
	}
	offset := int(start)
	if start > 0 {
		frame, _, _, _, _ := pocketMP3Frame(b[min(offset, n):n])
		if offset+frame+4 > n {
			n, err = readAt(b[:], start)
			if err != nil && !errors.Is(err, io.EOF) {
				return err
			}
			offset = 0
		}
	}
	first, rate, _, channels, _ := pocketMP3Frame(b[offset:n])
	if first == 0 || offset+first+4 > n {
		return errPocketPath
	}
	second, rate2, _, channels2, _ := pocketMP3Frame(b[offset+first : n])
	if second == 0 || rate != rate2 || channels != channels2 || size > 0 && start+int64(first+second) > size {
		return errPocketPath
	}
	return nil
}

func (c pocketSourceClient) probeMedia(ctx context.Context, endpoint string, expected int64) error {
	err := pocketProbeMP3(expected, func(dst []byte, off int64) (int, error) {
		start := strconv.FormatInt(off, 10)
		interval := "bytes=" + start + "-" + strconv.FormatInt(off+int64(len(dst))-1, 10)
		r, err := c.getRange(ctx, endpoint, interval)
		if err != nil {
			return 0, err
		}
		defer r.Body.Close()
		switch r.StatusCode {
		case http.StatusPartialContent:
			span, total, ok := strings.Cut(r.Header.Get("Content-Range"), "/")
			last, matched := strings.CutPrefix(span, "bytes "+start+"-")
			end, parseEnd := strconv.ParseInt(last, 10, 64)
			length, parseLength := strconv.ParseInt(total, 10, 64)
			if !ok || !matched || parseEnd != nil || parseLength != nil || end < off || end >= length ||
				end-off >= int64(len(dst)) || expected > 0 && length != expected ||
				r.ContentLength > 0 && r.ContentLength != end-off+1 {
				return 0, errPocketNetwork
			}
		case http.StatusOK:
			// Some CDNs ignore Range. Never discard an entire cover or
			// stream through the rest of such a response.
			if off != 0 || expected > 0 && r.ContentLength > 0 && r.ContentLength != expected {
				return 0, errPocketNetwork
			}
		default:
			return 0, errPocketNetwork
		}
		if mime := strings.ToLower(r.Header.Get("Content-Type")); strings.HasPrefix(mime, "text/") || strings.HasPrefix(mime, "application/json") {
			return 0, errPocketNetwork
		}
		n, err := io.ReadFull(r.Body, dst)
		if errors.Is(err, io.ErrUnexpectedEOF) && r.ContentLength == int64(n) {
			err = io.EOF
		}
		return n, err
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return errPocketNetwork
	}
	return nil
}
