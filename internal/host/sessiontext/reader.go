// Package sessiontext reads the visible conversation from a local DSH v4 log.
// It does not load a runtime or modify a session, even if the tail is torn.
package sessiontext

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// Message is one durable user or assistant message. Time is Unix milliseconds.
type Message struct {
	Seq  int
	Time int64
	Type string
	Text string
}

// Snapshot is immutable once returned. Save the entire value to resume after
// a restart. Size and ModTime describe the on-disk file in bytes and Unix ns.
type Snapshot struct {
	ID, CWD, Origin string
	Size, ModTime   int64
	Messages        []Message
	// Actions contains only current assistant tool names and arguments.
	// Keep these separate so a conversation match can take precedence.
	Actions []Message

	// The append cursor counts all committed events, including skipped rows.
	NextSeq int
	Digest  [sha256.Size]byte
	// Current model-surface order, including non-searchable nodes. A later
	// replacement names the endpoints of a range in this order.
	Surface []int
}

// Read reads one trusted path. A previously returned snapshot is optional.
func Read(ctx context.Context, path string, previous *Snapshot) (*Snapshot, error) {
	var r Reader
	defer r.Close()
	return r.read(ctx, path, previous, os.Open)
}

// ReadFrom confines the relative path to root. Callers should still check the
// returned session identity against their current list before exposing text.
func ReadFrom(ctx context.Context, root *os.Root, path string, previous *Snapshot) (*Snapshot, error) {
	var r Reader
	defer r.Close()
	return r.ReadFrom(ctx, root, path, previous)
}

// Reader belongs to one indexing worker. Its decompression window and input
// buffers live for just the current batch, never for the lifetime of a Host.
type Reader struct {
	input *bufio.Reader
	dec   *zstd.Decoder
	row   []byte
}

func (r *Reader) Close() {
	if r.dec != nil {
		r.dec.Close()
	}
	*r = Reader{}
}

func (r *Reader) ReadFrom(ctx context.Context, root *os.Root, path string, previous *Snapshot) (*Snapshot, error) {
	return r.read(ctx, path, previous, root.Open)
}

const (
	maxRowBytes  = 32 << 20
	maxLogBytes  = 2 << 30
	maxTextBytes = 64 << 20
)

func (r *Reader) read(ctx context.Context, path string, previous *Snapshot, open func(string) (*os.File, error)) (*Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f, err := open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() == 0 {
		return nil, errors.New("invalid session file")
	}

	// An import or recovery can replace a log with a longer one. Verify the
	// compressed prefix before trusting either the old text or frame boundary.
	digest := sha256.New()
	var s Snapshot
	if previous != nil && previous.Size > 0 && previous.Size < st.Size() && previous.visible() {
		prefix := io.NewSectionReader(f, 0, previous.Size)
		if _, err := io.Copy(digest, contextReader{ctx, prefix}); err != nil {
			return nil, err
		}
		if bytes.Equal(digest.Sum(nil), previous.Digest[:]) {
			s = *previous
			s.Messages = slices.Clone(previous.Messages)
			s.Actions = slices.Clone(previous.Actions)
			s.Surface = slices.Clone(previous.Surface)
		} else {
			digest.Reset()
		}
	}
	section := io.NewSectionReader(f, s.Size, st.Size()-s.Size)
	raw := io.TeeReader(contextReader{ctx, section}, digest)
	var source io.Reader = raw
	if strings.HasSuffix(path, ".zstd") {
		// Every commit may start a separate frame. Buffer *before* zstd to
		// avoid a Windows file read per frame header and block.
		if r.input == nil {
			r.input = bufio.NewReaderSize(raw, 64<<10)
		} else {
			r.input.Reset(raw)
		}
		if r.dec == nil {
			r.dec, err = zstd.NewReader(r.input, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxRowBytes))
		} else {
			err = r.dec.Reset(r.input)
		}
		if err != nil {
			return nil, err
		}
		source = r.dec
	}
	if r.row == nil {
		r.row = make([]byte, 64<<10)
	}
	if err := s.scan(ctx, source, r.row); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// A replacement may leave the original handle readable. Reopen through
	// the same root to check that it is still the file named by the catalog.
	current, err := open(path)
	if err != nil {
		return nil, err
	}
	defer current.Close()
	after, err := current.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(st, after) || st.Size() != after.Size() || !st.ModTime().Equal(after.ModTime()) {
		return nil, errors.New("session changed during read")
	}
	s.Size, s.ModTime = st.Size(), st.ModTime().UnixNano()
	if s.visible() {
		digest.Sum(s.Digest[:0])
	}
	return &s, nil
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

func (s *Snapshot) visible() bool {
	return s.CWD != "" && (s.Origin == "" || s.Origin == "rewind")
}

func (s *Snapshot) scan(ctx context.Context, source io.Reader, scratch []byte) error {
	limited := &io.LimitedReader{R: source, N: maxLogBytes + 1}
	rows := bufio.NewScanner(limited)
	rows.Buffer(scratch, maxRowBytes)
	rows.Split(committedRow)
	textBytes := 0
	for _, msg := range s.Messages {
		textBytes += len(msg.Text)
	}
	for _, action := range s.Actions {
		textBytes += len(action.Text)
	}
	var blocks blockReader
	for rows.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.ID == "" {
			if err := s.header(rows.Bytes()); err != nil {
				return err
			}
			if !s.visible() {
				return nil
			}
			continue
		}
		delta, err := s.apply(rows.Bytes(), &blocks)
		if err != nil {
			return fmt.Errorf("invalid session event at seq %d: %w", s.NextSeq, err)
		}
		s.NextSeq++
		textBytes += delta
		if textBytes > maxTextBytes || len(s.Messages)+len(s.Actions) > 1<<20 || len(s.Surface) > 1<<20 {
			return errors.New("session text exceeds indexing limit")
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if limited.N == 0 || s.ID == "" {
		return errors.New("invalid session log length")
	}
	return nil
}

// DSH only commits newline-terminated rows. Never cache a torn tail as a
// successful read, even if its last bytes happen to form a valid JSON object.
func committedRow(data []byte, atEOF bool) (int, []byte, error) {
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		return i + 1, data[:i], nil
	}
	if atEOF && len(data) != 0 {
		return 0, nil, io.ErrUnexpectedEOF
	}
	return 0, nil, nil
}
