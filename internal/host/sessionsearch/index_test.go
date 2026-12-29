package sessionsearch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"dsh-mygo/internal/host/sessiontext"
	"dsh-mygo/internal/importer"
)

func messageRow(n int, body string) string {
	return fmt.Sprintf(`{"type":"user/message","seq":%d,"time":7,"surfaceOp":"append","data":{"role":"user","source":{"kind":"user"},"content":[{"type":"text","text":%q}]}}`+"\n", n, body)
}

func setupLog(t *testing.T, home string, src Source, body string) string {
	t.Helper()
	dir := filepath.Join(home, "sessions", importer.ProjectKey(src.CWD), importer.EncodeSegment(src.ID))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "session.v4.jsonl")
	header := fmt.Sprintf(`{"type":"session","version":4,"id":%q,"cwd":%q}`+"\n", src.ID, src.CWD)
	if err := os.WriteFile(name, []byte(header+messageRow(0, body)), 0600); err != nil {
		t.Fatal(err)
	}
	return name
}

func expectHits(t *testing.T, idx *Index, scope []Source, query string, n int) {
	t.Helper()
	hits, _, err := idx.Search(t.Context(), scope, query)
	if err != nil || len(hits) != n {
		t.Fatalf("query %q: expected %d, got %d (%v)", query, n, len(hits), err)
	}
}
func TestIncrementalSearch(t *testing.T) {
	home := t.TempDir()
	scope := []Source{{"one", filepath.Join(home, "甲")}, {"two", filepath.Join(home, "乙")}}
	a, b := scope[0], scope[1]
	body := "First 关键词 " + strings.Repeat("MyGo ", 20) + "END"
	p := setupLog(t, home, a, body)
	setupLog(t, home, b, "Second 关键词")
	idx := New(home)
	defer idx.Close()
	expectHits(t, idx, scope, "关键词", 2)
	first, other := idx.entries[a], idx.entries[b]
	expectHits(t, idx, scope, "first", 1)
	if idx.entries[a] != first || idx.entries[b] != other {
		t.Fatal("re-indexed an unchanged session")
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString(messageRow(1, "more text")); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	dirty := func() { idx.changed([]string{importer.ProjectKey(a.CWD) + "/one/session.v4.jsonl"}, false) }
	dirty()
	expectHits(t, idx, scope, "MORE", 1)
	expectHits(t, idx, scope, "first", 1)
	if idx.entries[a] == first || idx.entries[b] != other {
		t.Fatal("dirty update changed unrelated session")
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if got := loadCache(root, a); got == nil || len(got.Messages) != 2 || got.Messages[0].Text != body {
		t.Fatal("invalid persisted checkpoint")
	}
	restart := New(home)
	defer restart.Close()
	expectHits(t, restart, scope, "more", 1)
	if hits, _, err := restart.Search(t.Context(), scope, "first"); err != nil || len(hits) != 1 || hits[0].Snippet != body {
		t.Fatal("case lost on disk or after appending", err)
	}
	expectHits(t, restart, scope[1:], "first", 0)
	setupLog(t, home, a, "new revision")
	dirty()
	expectHits(t, idx, scope, "first", 0)
	expectHits(t, idx, scope, "revision", 1)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	dirty()
	expectHits(t, idx, scope, "revision", 0)
	if loadCache(root, a) != nil {
		t.Fatal("deleted log retained a checkpoint")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := idx.Search(ctx, scope, "new"); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled lookup succeeded")
	}
}

func TestWatchRefreshesVisibleMessages(t *testing.T) {
	home := t.TempDir()
	scope := []Source{{"local", home}}
	setupLog(t, home, scope[0], "initial")
	idx := New(home)
	defer idx.Close()
	expectHits(t, idx, scope, "initial", 1)
	if idx.watch == nil {
		t.Skip("watch not available on this platform")
	}
	updated := make(chan struct{}, 1)
	idx.OnChange(func() {
		select {
		case updated <- struct{}{}:
		default:
		}
	})
	setupLog(t, home, scope[0], "replacement")
	select {
	case <-updated:
	case <-time.After(4 * time.Second):
		t.Fatal("log update not observed")
	}
	expectHits(t, idx, scope, "replacement", 1)
	expectHits(t, idx, scope, "initial", 0)
}

func TestPostingsVerifyTextAndRankAcrossBlocks(t *testing.T) {
	const word = "问答"
	snap := &sessiontext.Snapshot{ID: "test"}
	for i := range 150 {
		text := fmt.Sprintf("value %d", i)
		if i == 63 {
			text = "问答"
		}
		if i == 149 {
			text = strings.Repeat("风", 512) + "问答 问答"
		}
		snap.Messages = append(snap.Messages, sessiontext.Message{Seq: i, Text: text})
	}
	s := build(snap, nil)
	for _, q := range []string{word, "问", "v", "ue", "value 100", "答 问", "missing"} {
		got := s.best(q)
		want := 0
		for _, m := range snap.Messages {
			want = max(want, strings.Count(m.Text, q))
		}
		if got.count != want {
			t.Fatalf("bad postings %q, got %d, want %d", q, got.count, want)
		}
	}
	v := snippet(s.best(word))
	if utf8.RuneCountInString(v) > 240 || !strings.Contains(v, "问答 问答") || !utf8.ValidString(v) {
		t.Fatal("missing or split match")
	}
}

func TestMessageSearchMatchesActionsWithoutBuryingProse(t *testing.T) {
	action := sessiontext.Message{Text: "command package package"}
	docs := []*segment{
		build(&sessiontext.Snapshot{ID: "tool", Actions: []sessiontext.Message{action}}, nil),
		build(&sessiontext.Snapshot{ID: "both", Messages: []sessiontext.Message{{Text: "package documentation"}}, Actions: []sessiontext.Message{action}}, nil),
	}
	hits, more, err := rank(t.Context(), docs, "package")
	if err != nil || more || len(hits) != 2 || hits[0].SessionID != "both" || hits[0].Snippet != "package documentation" || hits[1].SessionID != "tool" {
		t.Fatal("lost action match or showed arguments instead of prose")
	}
}

func TestFastPathRejectsColdDirtyOrUnrelatedScopes(t *testing.T) {
	home := t.TempDir()
	scope := []Source{{"one", home}}
	setupLog(t, home, scope[0], "before")
	idx := New(home)
	defer idx.Close()
	if _, _, ok := idx.TrySearch(t.Context(), scope, "before"); ok {
		t.Fatal("cold query ran inline")
	}
	expectHits(t, idx, scope, "before", 1)
	if idx.watch == nil {
		t.Skip("no change subscription")
	}
	if got, _, ok := idx.TrySearch(t.Context(), scope, "before"); !ok || len(got) != 1 {
		t.Fatal("missed warm index")
	}
	if _, _, ok := idx.TrySearch(t.Context(), []Source{{"two", home}}, "before"); ok {
		t.Fatal("reused an unrelated session")
	}
	idx.changed([]string{"project/one/session.v4.jsonl"}, false)
	if _, _, ok := idx.TrySearch(t.Context(), scope, "before"); ok {
		t.Fatal("reused a dirty snapshot")
	}
	expectHits(t, idx, nil, "before", 0)
	if _, err := os.Stat(filepath.Join(home, cacheKey(scope[0]))); !os.IsNotExist(err) {
		t.Fatal("removed session retained a disk cache")
	}
}

func TestCacheRecoveryAndIdentity(t *testing.T) {
	home := t.TempDir()
	scope := []Source{{"normal", home}}
	setupLog(t, home, scope[0], "正文")
	idx := New(home)
	defer idx.Close()
	expectHits(t, idx, scope, "正文", 1)
	if err := os.WriteFile(filepath.Join(home, cacheKey(scope[0])), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	again := New(home)
	defer again.Close()
	expectHits(t, again, scope, "正文", 1)
	if accept(scope[0], &sessiontext.Snapshot{ID: "normal", CWD: home, Origin: "subagent"}) ||
		accept(scope[0], &sessiontext.Snapshot{ID: "normal", CWD: home + "-other"}) ||
		accept(scope[0], &sessiontext.Snapshot{ID: "wrong", CWD: home}) {
		t.Fatal("accepted wrong owner")
	}
}
