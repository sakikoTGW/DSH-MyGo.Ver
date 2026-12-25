package importer

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"
)

// LogHeaders reads session headers in this process: no subprocess, no runtime
// dependency, and testable against a real log. It is the default HeaderReader.
type LogHeaders struct {
	// Concurrency bounds how many logs ReadHeaders decodes at once.
	Concurrency int
	// Limit bounds the compressed bytes one read may consume. A header is the
	// first line of the first frame, so the default is far more than enough.
	Limit int64
	// SkipSubagentTitles stops after the header for children in sidebar previews.
	SkipSubagentTitles bool
}

const (
	defaultHeaderConcurrency = 8
	defaultHeaderLimit       = 256 << 10
)

// ReadHeader implements HeaderReader.
func (l LogHeaders) ReadHeader(_ context.Context, logPath string) (Header, error) {
	return l.read(logPath)
}

// ReadHeaders implements BatchHeaderReader. A log whose header cannot be read
// is left out of the result; the caller treats those as unresolved.
func (l LogHeaders) ReadHeaders(ctx context.Context, logs []string) (map[string]Header, error) {
	headers := make(map[string]Header, len(logs))
	var mu sync.Mutex
	var wait sync.WaitGroup
	concurrency := l.Concurrency
	if concurrency <= 0 {
		concurrency = defaultHeaderConcurrency
	}
	slots := make(chan struct{}, concurrency)
	for _, logPath := range logs {
		wait.Add(1)
		go func(logPath string) {
			defer wait.Done()
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-slots }()
			header, err := l.read(logPath)
			if err != nil {
				return
			}
			mu.Lock()
			headers[logPath] = header
			mu.Unlock()
		}(logPath)
	}
	wait.Wait()
	return headers, nil
}

func (l LogHeaders) read(logPath string) (Header, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return Header{}, err
	}
	defer file.Close()

	limit := l.Limit
	if limit <= 0 {
		limit = defaultHeaderLimit
	}
	var reader io.Reader = io.LimitReader(file, limit)
	if strings.HasSuffix(logPath, ".zstd") {
		decoder, err := zstd.NewReader(reader, zstd.WithDecoderConcurrency(1))
		if err != nil {
			return Header{}, fmt.Errorf("open zstd %s: %w", filepath.Base(logPath), err)
		}
		defer decoder.Close()
		reader = decoder
	}

	buffered := bufio.NewReaderSize(reader, 64<<10)
	line, readErr := buffered.ReadBytes('\n')
	if len(line) == 0 {
		if readErr == nil {
			readErr = io.ErrUnexpectedEOF
		}
		return Header{}, fmt.Errorf("read header %s: %w", filepath.Base(logPath), readErr)
	}
	return decodeHeader(line)
}

// decodeHeader parses one header line. The fields are the record's own names,
// so a log written by another client decodes without a translation table.
func decodeHeader(line []byte) (Header, error) {
	var raw struct {
		Type          string `json:"type"`
		Version       int    `json:"version"`
		ID            string `json:"id"`
		CreatedAt     int64  `json:"createdAt"`
		CWD           string `json:"cwd"`
		Origin        string `json:"origin"`
		ParentSession string `json:"parentSession"`
	}
	if err := json.Unmarshal(line, &raw); err != nil {
		return Header{}, fmt.Errorf("decode header: %w", err)
	}
	if raw.Type != "session" {
		return Header{}, fmt.Errorf("decode header: type %q is not a session header", raw.Type)
	}
	header := Header{ID: raw.ID, CWD: raw.CWD, Version: raw.Version, Origin: raw.Origin, Parent: raw.ParentSession}
	if raw.CreatedAt > 0 {
		header.CreatedAt = time.UnixMilli(raw.CreatedAt)
	}
	return header, nil
}
