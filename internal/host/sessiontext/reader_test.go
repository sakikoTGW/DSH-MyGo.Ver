package sessiontext

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

const header = `{"type":"session","version":4,"id":"child","cwd":"E:\\project","createdAt":10,"isSeeded":false,"delegationDepth":0}` + "\n"

func prompt(seq int, text string) string {
	return fmt.Sprintf(`{"type":"user/message","seq":%d,"time":100,"surfaceOp":"append","data":{"role":"user","source":{"kind":"user"},"content":[{"type":"text","text":%q}]}}`+"\n", seq, text)
}

func frame(t *testing.T, rows string) []byte {
	t.Helper()
	w, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	return w.EncodeAll([]byte(rows), nil)
}

func writeLog(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestReaderReuseAfterFailure(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	var r Reader
	defer r.Close()
	read := func(data []byte) (*Snapshot, error) {
		const name = "session.v4.jsonl.zstd"
		writeLog(t, filepath.Join(dir, name), data)
		return r.ReadFrom(t.Context(), root, name, nil)
	}
	first, err := read(frame(t, header+prompt(0, "first")))
	if err != nil {
		t.Fatal(err)
	}
	if s, err := read([]byte("broken frame")); err == nil || s != nil {
		t.Fatal("corrupt log accepted")
	}
	parts := strings.Replace(prompt(0, "  第二  "), "\"type\":\"text\"", "\"type\":\"te\\u0078t\",\"text\":\" A\\n \"},{\"type\":\"text\"", 1)
	next, err := read(frame(t, header+parts+prompt(1, "third")))
	if err != nil || len(next.Messages) != 2 || next.Messages[0].Text != "A\n第二" || next.Messages[1].Text != "third" || first.Messages[0].Text != "first" {
		t.Fatalf("unexpected buffer reuse %+v %v", next, err)
	}
}

func TestReadVisibleTranscript(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.v4.jsonl.zstd")
	h := strings.Replace(header, `"isSeeded":false`, `"isSeeded":true,"origin":"rewind","parentSession":"previous"`, 1)
	rows := prompt(0, "继承的问题") +
		`{"type":"session/end-seed","time":100,"seq":1,"data":{"inherited":true}}
{"type":"user/message","time":110,"seq":2,"surfaceOp":"append","data":{"role":"user","source":{"kind":"agent-instructions"},"content":[{"type":"text","text":"private instructions"}]}}
{"type":"tool/result","time":120,"seq":3,"surfaceOp":"append","data":{"message":{"content":[{"type":"text","text":"private result"}]}}}
{"type":"assistant/attempt","time":130,"seq":4,"data":{"message":{"content":[{"type":"text","text":"private failed attempt"}]}}}
{"type":"assistant/message","time":140,"seq":5,"surfaceOp":"append","data":{"stream":[{"text":"private stream"}],"message":{"role":"assistant","source":{"kind":"model"},"content":[{"type":"reasoning","text":"private reasoning"},{"type":"text","text":"  你好 🌱  "},{"type":"tool-call","name":"private tool","arguments":"private arguments"},{"type":"image","text":"private image","data":"` + strings.Repeat("x", 1<<20) + `"},{"type":"text","text":"世界"}]}}}
{"type":"user/message","time":150,"seq":6,"surfaceOp":{"op":"replace","startSeq":0,"endSeq":5},"sourceEventSeqs":[0,2,3,5],"data":{"role":"user","source":{"kind":"compact-checkpoint"},"content":[{"type":"text","text":"private model summary"}]}}
{"data":{"role":"user","content":[{"type":"text","text":"下一条"}],"source":{"kind":"user"}},"surfaceOp":"append","time":160,"seq":7,"type":"user/message"}
{"type":"assistant/message","time":170,"seq":8,"surfaceOp":"append","data":{"message":{"role":"assistant","source":{"kind":"model"},"content":[{"type":"tool-call","name":"private tool"}]}}}
`
	writeLog(t, path, append(frame(t, h), frame(t, rows)...))
	s, err := Read(t.Context(), path, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []Message{
		{0, 100, "user/message", "继承的问题"},
		{5, 140, "assistant/message", "你好 🌱\n世界"},
		{7, 160, "user/message", "下一条"},
	}
	if s.ID != "child" || s.CWD != `E:\project` || s.Origin != "rewind" || s.NextSeq != 9 || !reflect.DeepEqual(s.Messages, want) {
		t.Fatalf("unexpected snapshot %+v", s)
	}
	if !reflect.DeepEqual(s.Actions, []Message{{8, 170, "assistant/message", "private tool"}}) {
		t.Fatalf("expected only the post-compaction tool call, got %+v", s.Actions)
	}
}

func TestCurrentActionsAfterCompactionAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.v4.jsonl.zstd")
	const rows = `{"type":"assistant/message","seq":0,"time":10,"surfaceOp":"append","data":{"message":{"role":"assistant","source":{"kind":"model"},"content":[{"type":"text","text":"shown"},{"type":"tool-call","name":"edit","arguments":"src/main.go"},{"type":"reasoning","text":"internal"},{"type":"tool-call","name":"read","arguments":"doc.md"}]}}}
{"type":"tool/result","seq":1,"time":11,"surfaceOp":"append","data":{"message":{"content":[{"type":"tool-call","name":"ignored","arguments":"nested"}]}}}
{"data":{"message":{"content":[{"arguments":"go test","type":"tool-call","name":"exec"}],"role":"assistant","source":{"kind":"model"}}},"type":"assistant/message","seq":2,"time":12,"surfaceOp":"append"}
{"type":"user/message","seq":3,"time":13,"surfaceOp":"append","data":{"role":"user","source":{"kind":"user"},"content":[{"type":"tool-call","name":"ignored","arguments":"forged"}]}}
{"type":"assistant/message","seq":4,"time":14,"surfaceOp":"append","data":{"message":{"role":"assistant","source":{"kind":"other"},"content":[{"type":"tool-call","name":"ignored","arguments":"injected"}]}}}
`
	data := frame(t, header+rows)
	writeLog(t, path, data)
	initial, err := Read(t.Context(), path, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []Message{{0, 10, "assistant/message", "edit\nsrc/main.go\nread\ndoc.md"}, {2, 12, "assistant/message", "exec\ngo test"}}
	if !reflect.DeepEqual(initial.Actions, want) || len(initial.Messages) != 1 || initial.Messages[0].Text != "shown" {
		t.Fatalf("unexpected initial projection %+v", initial)
	}
	compact := func(seq, first, last int) []byte {
		row := fmt.Sprintf(`{"type":"user/message","seq":%d,"time":20,"surfaceOp":{"op":"replace","startSeq":%d,"endSeq":%d},"sourceEventSeqs":[%d,%d],"data":{"role":"user","source":{"kind":"compact-checkpoint"},"content":[{"type":"text","text":"summary"}]}}`+"\n", seq, first, last, first, last)
		return frame(t, row)
	}
	data = append(data, compact(5, 0, 1)...)
	writeLog(t, path, data)
	updated, err := Read(t.Context(), path, initial)
	if err != nil || !reflect.DeepEqual(updated.Actions, want[1:]) || !reflect.DeepEqual(initial.Actions, want) {
		t.Fatalf("first replacement %+v %v", updated, err)
	}
	encoded, err := json.Marshal(updated)
	if err != nil {
		t.Fatal(err)
	}
	var saved Snapshot
	if err := json.Unmarshal(encoded, &saved); err != nil {
		t.Fatal(err)
	}
	// Surface order is [5,2,3,4]. A numeric seq interval misses the call at 2.
	data = append(data, compact(6, 5, 2)...)
	writeLog(t, path, data)
	next, err := Read(t.Context(), path, &saved)
	if err != nil || len(next.Actions) != 0 || !reflect.DeepEqual(next.Messages, initial.Messages) ||
		!reflect.DeepEqual(next.Surface, []int{6, 3, 4}) {
		t.Fatalf("second replacement %+v %v", next, err)
	}
	writeLog(t, path, append(data, compact(7, 2, 4)...))
	if s, err := Read(t.Context(), path, next); s != nil || err == nil {
		t.Fatal("accepted already shadowed endpoint")
	}
}

func TestSingleNodeReplacementRetainsOtherActions(t *testing.T) {
	s := Snapshot{
		NextSeq: 8, Surface: []int{1, 4, 6, 7},
		Actions: []Message{{Seq: 1, Text: "keep"}, {Seq: 6, Text: "remove"}, {Seq: 7, Text: "later"}},
	}
	for _, seq := range []int{4, 6} {
		op := fmt.Sprintf(`{"op":"replace","startSeq":%d,"endSeq":%d}`, seq, seq)
		if _, err := s.replace([]byte(op)); err != nil {
			t.Fatal(err)
		}
		s.NextSeq++
	}
	if !reflect.DeepEqual(s.Surface, []int{1, 8, 9, 7}) || len(s.Actions) != 2 ||
		s.Actions[0].Seq != 1 || s.Actions[1].Seq != 7 {
		t.Fatalf("unexpected single-node removal %+v", s)
	}
}

func TestHiddenSessionsStopAfterHeader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.v4.jsonl")
	for _, h := range []string{
		strings.Replace(header, `"cwd":"E:\\project",`, "", 1),
		strings.Replace(header, `"type"`, `"origin":"side","type"`, 1),
		strings.Replace(header, `"type"`, `"origin":"subagent","type"`, 1),
	} {
		writeLog(t, path, []byte(h+"invalid body\n"))
		s, err := Read(t.Context(), path, nil)
		if err != nil || s.ID != "child" || s.NextSeq != 0 || len(s.Messages) != 0 {
			t.Fatalf("hidden session: %+v %v", s, err)
		}
	}
}

func TestResumeAndRebuild(t *testing.T) {
	for _, suffix := range []string{".jsonl", ".jsonl.zstd"} {
		t.Run(suffix, func(t *testing.T) {
			dir := t.TempDir()
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			name := "session.v4" + suffix
			path := filepath.Join(dir, name)
			encode := func(rows string) []byte {
				if suffix == ".jsonl.zstd" {
					return frame(t, rows)
				}
				return []byte(rows)
			}
			data := encode(header + prompt(0, "first"))
			writeLog(t, path, data)
			prev, err := ReadFrom(t.Context(), root, name, nil)
			if err != nil {
				t.Fatal(err)
			}
			serialized, err := json.Marshal(prev)
			if err != nil {
				t.Fatal(err)
			}
			var saved Snapshot
			if err := json.Unmarshal(serialized, &saved); err != nil {
				t.Fatal(err)
			}
			data = append(data, encode(prompt(1, "next"))...)
			writeLog(t, path, data)
			now, err := ReadFrom(t.Context(), root, name, &saved)
			if err != nil {
				t.Fatal(err)
			}
			if len(now.Messages) != 2 || now.Messages[1].Text != "next" || now.NextSeq != 2 ||
				now.Size != int64(len(data)) || now.Digest != sha256.Sum256(data) || !reflect.DeepEqual(*prev, saved) {
				t.Fatalf("unexpected resume %+v", now)
			}
			// Recovery replaced the first event without changing the header,
			// then appended more events. Reusing the old cursor would mix logs.
			data = encode(header + prompt(0, "replacement"))
			for i := 1; i < 10; i++ {
				data = append(data, encode(prompt(i, "after recovery"))...)
			}
			writeLog(t, path, data)
			next, err := ReadFrom(t.Context(), root, name, now)
			if err != nil || next.NextSeq != 10 || len(next.Messages) != 10 || next.Messages[0].Text != "replacement" {
				t.Fatalf("replaced prefix: %+v %v", next, err)
			}
			writeLog(t, path, encode(header))
			empty, err := ReadFrom(t.Context(), root, name, next)
			if err != nil || empty.NextSeq != 0 || len(empty.Messages) != 0 {
				t.Fatalf("truncated log: %+v %v", empty, err)
			}
		})
	}
}

func TestInvalidLogNeverReturnsPartialText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.v4.jsonl.zstd")
	good := frame(t, header+prompt(0, "first"))
	writeLog(t, path, good)
	s, err := Read(t.Context(), path, nil)
	if err != nil {
		t.Fatal(err)
	}
	tail := frame(t, prompt(1, "private"))
	for name, data := range map[string][]byte{
		"unsupported generation": frame(t, strings.Replace(header, `"version":4`, `"version":5`, 1)),
		"missing header":         frame(t, prompt(0, "private")),
		"missing frame end":      bytes.Join([][]byte{good, tail[:len(tail)-1]}, nil),
		"torn row":               frame(t, header+prompt(0, "first")+strings.TrimSuffix(prompt(1, "private"), "\n")),
		"malformed data":         frame(t, header+prompt(0, "first")+"{\"private\":\n"),
		"duplicate":              frame(t, header+prompt(0, "first")+prompt(0, "private")),
		"skipped":                frame(t, header+prompt(0, "first")+prompt(2, "private")),
		"conflicting source":     frame(t, header+strings.Replace(prompt(0, "private"), `"kind":"user"`, `"kind":"hidden","kind":"user"`, 1)),
		"invalid surface":        frame(t, header+strings.Replace(prompt(0, "private"), `"append"`, `"bad"`, 1)),
	} {
		t.Run(name, func(t *testing.T) {
			writeLog(t, path, data)
			result, err := Read(t.Context(), path, s)
			if result != nil || err == nil || strings.Contains(err.Error(), "private") {
				t.Fatalf("bad log produced %+v %v", result, err)
			}
		})
	}
	writeLog(t, path, append(good, tail...))
	if result, err := Read(t.Context(), path, s); err != nil || len(result.Messages) != 2 {
		t.Fatalf("failed to retry after writer finished: %+v %v", result, err)
	}
}

func TestReadFromConfinedAndCancellable(t *testing.T) {
	dir := t.TempDir()
	writeLog(t, filepath.Join(dir, "outside.jsonl"), []byte(header+prompt(0, "outside")))
	sub := filepath.Join(dir, "sessions")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(sub)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if s, err := ReadFrom(t.Context(), root, "../outside.jsonl", nil); err == nil || s != nil {
		t.Fatal("read escaped root")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if s, err := ReadFrom(ctx, root, "missing", nil); !errors.Is(err, context.Canceled) || s != nil {
		t.Fatalf("unexpected canceled read: %+v %v", s, err)
	}
}

func TestRejectReplacedFileDuringRead(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.jsonl")
	b := filepath.Join(dir, "b.jsonl")
	writeLog(t, a, []byte(header+prompt(0, "old")))
	writeLog(t, b, []byte(header+prompt(0, "new")))
	path := a
	var r Reader
	defer r.Close()
	s, err := r.read(t.Context(), "session.v4.jsonl", nil, func(string) (*os.File, error) {
		f, err := os.Open(path)
		path = b
		return f, err
	})
	if err == nil || s != nil {
		t.Fatal("published a snapshot from the replaced file")
	}
}
