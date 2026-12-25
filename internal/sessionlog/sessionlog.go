// Package sessionlog decodes a stored DSH Session log without the runtime.
//
// A Session log is JSON Lines: one header row, then one row per committed
// event. DSH compresses each append as its own zstd frame, so a log is a
// concatenation of frames and opening only the first frame yields the header
// alone. This package exists for the desktop's read-only history fallback: when
// the installed kernel refuses a log written by a newer release, the shell can
// still show what the log contains instead of an empty conversation.
package sessionlog

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/klauspost/compress/zstd"
)

const (
	// MaxLogBytes bounds one decompressed log. The largest observed Session is
	// about 20 MiB; the bound leaves room for growth without letting a hostile
	// file exhaust memory.
	MaxLogBytes = 256 << 20
	// MaxRowBytes bounds one decompressed row. A single tool result can carry a
	// whole file, so the bound is generous but finite.
	MaxRowBytes = 32 << 20
)

// Log is one decoded Session log. Rows keeps the header row out; Header is the
// raw header row as written.
type Log struct {
	// Header is the decoded header row (type "session").
	Header json.RawMessage
	// Rows are the event rows in log order, each still raw JSON.
	Rows []json.RawMessage
}

// Read decodes the log at path. It refuses anything that is not a Session log so
// a wrong path cannot be mistaken for an empty history.
func Read(path string) (Log, error) {
	file, err := os.Open(path)
	if err != nil {
		return Log{}, err
	}
	defer file.Close()

	var reader io.Reader = file
	var decoder *zstd.Decoder
	if strings.HasSuffix(path, ".zstd") {
		decoder, err = zstd.NewReader(file, zstd.WithDecoderConcurrency(1))
		if err != nil {
			return Log{}, fmt.Errorf("open session log: %w", err)
		}
		defer decoder.Close()
		reader = decoder
	}

	// Read every frame for compressed logs: klauspost's decoder continues
	// across concatenated frames, which is what an appended DSH log is. Plain
	// JSONL imports use the same row parser without a decoder.
	limited := &cappedReader{reader: reader, remaining: MaxLogBytes}
	buffered := bufio.NewReaderSize(limited, 256<<10)
	first, err := readRow(buffered)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return Log{}, errors.New("session log is empty")
		}
		return Log{}, err
	}
	var head struct {
		Type    string `json:"type"`
		Version int    `json:"version"`
	}
	if err := json.Unmarshal(first, &head); err != nil {
		return Log{}, fmt.Errorf("decode session header: %w", err)
	}
	if head.Type != "session" {
		return Log{}, fmt.Errorf("session log starts with %q, not a session header", head.Type)
	}
	log := Log{Header: first}
	for {
		row, err := readRow(buffered)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Log{}, err
		}
		log.Rows = append(log.Rows, row)
	}
	return log, nil
}

func readRow(reader *bufio.Reader) (json.RawMessage, error) {
	line, err := readLimitedLine(reader)
	if err != nil {
		return nil, err
	}
	line = trimSpace(line)
	for len(line) == 0 {
		// A blank line is not a row; keep looking unless the log ended.
		line, err = readLimitedLine(reader)
		if err != nil {
			return nil, err
		}
		line = trimSpace(line)
	}
	return line, nil
}

func readLimitedLine(reader *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		part, err := reader.ReadSlice('\n')
		line = append(line, part...)
		if len(line) > MaxRowBytes {
			return nil, fmt.Errorf("session log row exceeds %d bytes", MaxRowBytes)
		}
		if err == nil {
			return line, nil
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if errors.Is(err, io.EOF) && len(line) > 0 {
			return line, nil
		}
		return nil, err
	}
}

func trimSpace(line []byte) []byte {
	return []byte(strings.TrimSpace(string(line)))
}

// cappedReader fails once the decompressed log passes its bound instead of
// silently truncating the history.
type cappedReader struct {
	reader    io.Reader
	remaining int
}

func (r *cappedReader) Read(p []byte) (int, error) {
	if r.remaining <= 0 {
		return 0, fmt.Errorf("session log exceeds %d decompressed bytes", MaxLogBytes)
	}
	if len(p) > r.remaining {
		p = p[:r.remaining]
	}
	n, err := r.reader.Read(p)
	r.remaining -= n
	return n, err
}
