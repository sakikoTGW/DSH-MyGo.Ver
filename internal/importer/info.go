package importer

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/klauspost/compress/zstd"
)

// SessionInfo is what one log says about itself: its header and, when the
// session already has one, its latest title found within the read budget.
type SessionInfo struct {
	Header Header
	Title  string
}

// InfoReader returns one session's header and title. The shipped reader decodes
// the log in this process; a plugin may supply another for a different format.
type InfoReader interface {
	ReadSessionInfo(ctx context.Context, log string) (SessionInfo, error)
}

// BatchInfoReader reads many session infos in one round trip.
type BatchInfoReader interface {
	ReadSessionInfos(ctx context.Context, logs []string) (map[string]SessionInfo, error)
}

// titleBudget caps the decompressed bytes scanned for a title. A session titles
// itself after its first turn, so the title is near the head of the log; the cap
// keeps a large log from being read to the end just to label a row.
const titleBudget = 512 << 10

// ReadSessionInfo implements InfoReader.
func (l LogHeaders) ReadSessionInfo(_ context.Context, logPath string) (SessionInfo, error) {
	return l.info(logPath)
}

// ReadSessionInfos implements BatchInfoReader.
func (l LogHeaders) ReadSessionInfos(ctx context.Context, logs []string) (map[string]SessionInfo, error) {
	infos := make(map[string]SessionInfo, len(logs))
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
			info, err := l.info(logPath)
			if err != nil {
				return
			}
			mu.Lock()
			infos[logPath] = info
			mu.Unlock()
		}(logPath)
	}
	wait.Wait()
	return infos, nil
}

func (l LogHeaders) info(logPath string) (SessionInfo, error) {
	file, err := os.Open(logPath)
	if err != nil {
		return SessionInfo{}, err
	}
	defer file.Close()

	var reader io.Reader = file
	if strings.HasSuffix(logPath, ".zstd") {
		decoder, err := zstd.NewReader(reader, zstd.WithDecoderConcurrency(1))
		if err != nil {
			return SessionInfo{}, err
		}
		defer decoder.Close()
		reader = decoder
	}

	info := SessionInfo{}
	sawHeader := false
	scanned := 0
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		scanned += len(line)
		if !sawHeader {
			header, err := decodeHeader(line)
			if err != nil {
				return SessionInfo{}, err
			}
			info.Header = header
			if l.SkipSubagentTitles && header.IsSubagent() {
				return info, nil
			}
			sawHeader = true
			continue
		}
		if title, ok := decodeTitle(line); ok {
			info.Title = title
		}
		if scanned >= titleBudget {
			break
		}
	}
	if !sawHeader {
		return SessionInfo{}, errors.New("session log has no header")
	}
	// A truncated tail after the budget is expected: the caller asked for what
	// is near the head, and a scanner error past the budget is not a failure.
	return info, nil
}

// decodeTitle parses one session/title event. The title is the event's payload
// field, so the check is cheap for every other line in the log.
func decodeTitle(line []byte) (string, bool) {
	if !bytes.Contains(line, []byte(`"session/title"`)) {
		return "", false
	}
	var raw struct {
		Type string `json:"type"`
		Data struct {
			Title string `json:"title"`
		} `json:"data"`
	}
	if err := json.Unmarshal(line, &raw); err != nil {
		return "", false
	}
	if raw.Type != "session/title" || raw.Data.Title == "" {
		return "", false
	}
	return raw.Data.Title, true
}
