package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"dsh-mygo/internal/core/workspace"
	"dsh-mygo/internal/features/shelf"
	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/transfer"
)

func shelfStoreFixture(t *testing.T, state string) *shelfController {
	t.Helper()
	s := &shelfController{app: &desktop{stateDir: state}}
	var err error
	s.book, err = s.files.load(state)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func checkShelfObject(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if want == nil {
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected %s to be removed, got %v", path, err)
		}
	} else if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("unexpected contents for %s (%d bytes): %v", path, len(got), err)
	}
}

func TestShelfStorePNGTransferAndHistory(t *testing.T) {
	state := t.TempDir()
	s := shelfStoreFixture(t, state)
	origin := shelf.Origin{Session: "local", Conversation: "图片来源"}
	read := func(raw []byte) (shelf.Collection, error) {
		data := transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, raw)))
		return s.readTransfer(t.Context(), shelfDrag{external: data, origin: origin}, fileSourcePolicy{})
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	for _, raw := range [][]byte{nil, []byte("bad PNG"), buf.Bytes()[:buf.Len()-8]} {
		if got, err := read(raw); err == nil || len(got) != 0 {
			t.Fatalf("accepted malformed PNG (%d bytes): %v, %v", len(raw), got, err)
		}
	}
	batch, err := read(buf.Bytes())
	if err != nil || len(batch) != 1 {
		t.Fatalf("valid PNG: %v, %v", batch, err)
	}
	v := batch[0]
	path := s.files.path(v)
	dir := filepath.Join(state, "shelf", "objects")
	if v.Kind != shelf.Image || v.Origin != origin || v.Path != "" || !shelf.ValidAsset(v.Asset) || path != filepath.Join(dir, v.Asset) {
		t.Fatalf("image ownership: %+v, %s", v, path)
	}
	if list, err := os.ReadDir(dir); err != nil || len(list) != 1 {
		t.Fatalf("bad images left files: %v, %v", list, err)
	}
	// A UI sweep may run after a transfer finishes but before it is accepted.
	s.files.collect(nil, false)
	checkShelfObject(t, path, buf.Bytes())
	s.files.publish(batch)
	items, _, err := s.book.Items.Add(batch)
	if err != nil {
		t.Fatal(err)
	}
	step := func(err error, want []byte) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		s.files.collect(s.book.Assets(false), false)
		checkShelfObject(t, path, want)
	}
	step(s.book.Change(items), buf.Bytes())
	step(s.book.Undo(), buf.Bytes()) // Held only by redo.
	step(s.book.Redo(), buf.Bytes())
	step(s.book.Change(nil), buf.Bytes()) // Held only by undo.
	step(s.book.Undo(), buf.Bytes())
	step(s.book.Undo(), buf.Bytes())
	step(s.book.Change(shelf.Collection{{ID: "new", Kind: shelf.Text, Text: "改写"}}), nil)
	checkShelfObject(t, filepath.Join(state, "shelf", "library.json"), nil)
}

func TestShelfStoreCloseAndReloadOwnsOnlySavedCopies(t *testing.T) {
	state := t.TempDir()
	s := shelfStoreFixture(t, state)
	data := composerClipboardTestPNG(t)
	capture := func(id string, pin bool) shelf.Item {
		t.Helper()
		v, err := s.files.capture(t.Context(), bytes.NewReader(data), "同名 图片.png", "image/png", shelf.Origin{})
		if err != nil {
			t.Fatal(err)
		}
		v.ID, v.Pinned = id, pin
		return v
	}
	pinned, temp := capture("pin", true), capture("temp", false)
	keep, drop := s.files.path(pinned), s.files.path(temp)
	if filepath.Base(keep) != pinned.Name || filepath.Base(drop) != temp.Name {
		t.Fatalf("native file payload lost its name: %q %q", keep, drop)
	}
	if keep == drop || keep == "" || drop == "" {
		t.Fatalf("same names collided: %q, %q", keep, drop)
	}
	// A valid-looking file name in objects alone does not grant ownership.
	untracked := filepath.Join(state, "shelf", "objects", strings.Repeat("0", 32)+".png")
	source := filepath.Join(state, "原始 文件.png")
	for _, path := range []string{untracked, source} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	refs, err := shelfPaths([]string{source, state}, shelf.Origin{})
	if err != nil || len(refs) != 2 || refs[0].Kind != shelf.Image || refs[1].Kind != shelf.Folder || s.files.path(refs[0]) != source {
		t.Fatalf("borrowed paths: %v, %v", refs, err)
	}
	refs[0].ID, refs[1].ID = "original", "folder"
	items := append(shelf.Collection{pinned, temp}, refs...)
	s.files.publish(items)
	if err := s.book.Change(items); err != nil {
		t.Fatal(err)
	}
	s.files.collect(s.book.Assets(true), true)
	checkShelfObject(t, keep, data)
	checkShelfObject(t, drop, nil)
	if _, err := os.Stat(filepath.Dir(drop)); !errors.Is(err, os.ErrNotExist) {
		t.Error("empty temporary directory survived removal", err)
	}
	if _, err := s.files.capture(t.Context(), bytes.NewReader(data), "late.png", "image/png", shelf.Origin{}); err == nil {
		t.Fatal("capture accepted after close")
	}
	reopened := shelfStoreFixture(t, state)
	if !slices.Equal(reopened.book.Items, shelf.Collection{pinned}) || reopened.files.path(pinned) != keep || reopened.book.CanUndo() {
		t.Fatalf("unexpected restored book: %+v", reopened.book.Snapshot)
	}
	if err := reopened.book.Change(nil); err != nil {
		t.Fatal(err)
	}
	reopened.files.collect(reopened.book.Assets(true), true)
	checkShelfObject(t, keep, nil)
	checkShelfObject(t, source, data)
	checkShelfObject(t, untracked, data)
	if latest := shelfStoreFixture(t, state); len(latest.book.Items) != 0 {
		t.Fatalf("removed copy resurfaced: %v", latest.book.Items)
	}
}

func TestShelfStoreUnpinKeepsDraftUntilLastReferenceCleared(t *testing.T) {
	a, state := composerPersistenceFixture(t)
	a.client, a.stateDir = &dsh.Client{}, filepath.Dir(state)
	s := a.localShelf()
	defer s.dispose()
	body := []byte("a captured original")
	src := fileActionSource{Name: "附件.md", MediaType: "text/markdown", Bytes: body}
	s.take(a.shelfFilePayload(src), shelfIntent{favorite: true})
	if len(s.book.Items) != 1 || !s.book.Items[0].Pinned {
		t.Fatal("capture failed", s.status)
	}
	item := s.book.Items[0]
	path := s.files.path(item)
	s.take(shelfDrag{items: shelf.Collection{item}}, shelfIntent{insert: true})
	// A borrowed path next to the capture is not owned, even with a chip.
	other := filepath.Join(filepath.Dir(path), "foreign.md")
	if err := os.WriteFile(other, body, 0600); err != nil {
		t.Fatal(err)
	}
	a.insertComposerReference(composerLocalFileReference(other, false))
	if !a.flushDraft() {
		t.Fatal(a.notice)
	}
	s.pin(item)
	s.dispose()

	store, err := workspace.Open(state)
	if err != nil {
		t.Fatal(err)
	}
	draft := store.Snapshot().Projects[0].ComposerDraft(a.sessionID)
	if len(draft.References) != 2 || draft.References[0].ID != path {
		t.Fatal("missing saved file chip", draft)
	}
	b := &desktop{stateDir: a.stateDir, store: store}
	reopened := b.localShelf()
	defer reopened.dispose()
	if reopened.loadErr != nil || len(reopened.book.Items) != 0 {
		t.Fatal("unpin must remove the library entry", reopened.loadErr, reopened.book.Items)
	}
	reopened.changed()
	checkShelfObject(t, path, body)
	if err := store.SetComposerDraft(a.project.Path, a.sessionID, workspace.DraftSnapshot{}); err != nil {
		t.Fatal(err)
	}
	reopened.dispose()
	checkShelfObject(t, path, nil)
	checkShelfObject(t, other, body)
}

func TestShelfStoreExportAndForeignNeighbor(t *testing.T) {
	s := shelfDesktopFixture(t)
	original := []byte("plain contents")
	v, err := s.files.capture(t.Context(), bytes.NewReader(original), "排版参考.md", "text/markdown", shelf.Origin{})
	if err != nil {
		t.Fatal(err)
	}
	batch := shelf.Collection{v}
	s.files.publish(batch)
	data, err := s.app.shelfData(batch)
	if err != nil {
		t.Fatal(err)
	}
	paths, err := data.Files()
	if err != nil || len(paths) != 1 || filepath.Base(paths[0]) != "排版参考.md" {
		t.Fatal(paths, err)
	}
	checkShelfObject(t, paths[0], original)
	other := filepath.Join(filepath.Dir(paths[0]), "foreign.txt")
	if err := os.WriteFile(other, original, 0600); err != nil {
		t.Fatal(err)
	}
	s.files.collect(nil, false)
	checkShelfObject(t, paths[0], nil)
	checkShelfObject(t, other, original)
	for _, bad := range []string{"", "..", "....", "../outside", "a/b", "a\\b", ":stream", "x.y ", "a|b", "\x00foo", "a\nb"} {
		if shelf.ValidAsset(strings.Repeat("f", 32) + "/" + bad) {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestShelfStoreRejectsInvalidReferences(t *testing.T) {
	state := t.TempDir()
	s := shelfStoreFixture(t, state)
	for _, path := range []string{"relative.txt", filepath.Join(state, "missing"), state + "\n"} {
		if got, err := shelfPaths([]string{state, path}, shelf.Origin{}); err == nil || len(got) != 0 {
			t.Fatalf("partial import for %q: %v, %v", path, got, err)
		}
	}
	if path := s.files.path(shelf.Item{Asset: "../library.json", Path: state}); path != "" {
		t.Fatalf("invalid asset resolved to %q", path)
	}
	path := filepath.Join(state, "shelf", "library.json")
	raw := []byte(`{"version":1,"items":[{"kind":"image","id":"p","asset":"../x.png","name":"x.png","pinned":true}]}`)
	if err := writeStateFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	var broken shelfFiles
	if _, err := broken.load(state); !errors.Is(err, shelf.ErrStorage) {
		t.Fatalf("invalid library: %v", err)
	}
	broken.collect(nil, true)
	checkShelfObject(t, path, raw)
}

type shelfZeroReader struct{}

func (shelfZeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestShelfStoreCaptureFailuresDiscardPartialCopies(t *testing.T) {
	state := t.TempDir()
	s := shelfStoreFixture(t, state)
	reject := func(ctx context.Context, r io.Reader, want error) {
		t.Helper()
		v, err := s.files.capture(ctx, r, "large.bin", "application/octet-stream", shelf.Origin{})
		if err == nil || want != nil && !errors.Is(err, want) || v.Asset != "" {
			t.Fatalf("failed capture: %+v, %v", v, err)
		}
		list, err := os.ReadDir(filepath.Join(state, "shelf", "objects"))
		if err != nil && !errors.Is(err, os.ErrNotExist) || len(list) != 0 || len(s.files.pending) != 0 {
			t.Fatalf("partial copy or reservation: %v, %v, %v", list, s.files.pending, err)
		}
	}
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	reject(cancelled, strings.NewReader("ignored"), context.Canceled)
	reject(t.Context(), io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(io.ErrUnexpectedEOF)), io.ErrUnexpectedEOF)
	reject(t.Context(), io.LimitReader(shelfZeroReader{}, shelfObjectLimit+1), nil)
	// Account for a full library without creating a 256 MiB fixture.
	s.files.owned[strings.Repeat("b", 32)+".bin"] = shelfStorageLimit
	reject(t.Context(), strings.NewReader("x"), nil)
}
