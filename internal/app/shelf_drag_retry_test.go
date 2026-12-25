package app

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func shelfDragRetryFixture(t *testing.T) (*filePreparedDrag, *fileDragSources, func(), func()) {
	t.Helper()
	p := new(filePreparedDrag)
	store := newFileDragSources(t.Context(), t.TempDir(), fileSourcePolicy{})
	t.Cleanup(func() {
		if err := errors.Join(p.Close(), store.Close()); err != nil {
			t.Error(err)
		}
	})
	ready := make(chan struct{}, 8)
	return p, store, func() { ready <- struct{}{} }, func() {
		t.Helper()
		select {
		case <-ready:
		case <-time.After(3 * time.Second):
			t.Fatal("drag preparation did not finish")
		}
	}
}

func TestShelfDragRetryHover(t *testing.T) {
	p, store, invalidate, wait := shelfDragRetryFixture(t)
	var calls atomic.Int32
	unavailable := errors.New("not ready")
	source := fileActionSource{URL: "blob:local", Name: "sample.txt", Blob: func(context.Context, string) (fileSourceBytes, error) {
		if calls.Add(1) <= 2 {
			return fileSourceBytes{}, unavailable
		}
		return fileSourceBytes{Bytes: []byte("ready")}, nil
	}}
	ctx := t.Context()
	for attempt := int32(1); attempt <= 2; attempt++ {
		p.hover(ctx, store, source, true, invalidate)
		wait()
		for range 20 {
			p.hover(ctx, store, source, true, invalidate)
		}
		if handle, err := p.claim(ctx, store); handle != "" || !errors.Is(err, unavailable) || calls.Load() != attempt {
			t.Fatalf("repaint retried the failed source: handle %q, err %v, calls %d", handle, err, calls.Load())
		}
		if attempt == 1 {
			p.hover(ctx, store, source, false, invalidate)
		}
	}
	// A new drag can retry without waiting for a pointer leave.
	p.prepare(ctx, store, source, invalidate)
	wait()
	handle, err := p.claim(ctx, store)
	if err != nil || handle == "" || calls.Load() != 3 {
		t.Fatalf("explicit retry failed: %q, %v, %d calls", handle, err, calls.Load())
	}
}

func TestShelfDragRetryRecycledRow(t *testing.T) {
	p, store, invalidate, wait := shelfDragRetryFixture(t)
	a := &desktop{ctx: t.Context()}
	over := true
	src := fileActionSource{Name: "same.txt", Bytes: []byte("first")}
	var scope context.Context
	v := ui.NewTester(func(c *ui.Context) {
		source := a.fileSourceSurface(ui.Box(c).Key("row").Size(40, 20), src)
		scope = source.lifetime
		p.hover(scope, store, source, over, invalidate)
	}, 120, 80)
	v.Frame()
	wait()
	first := scope
	p.mu.Lock()
	old := p.handle
	p.mu.Unlock()
	if old == "" {
		t.Fatal("missing first file")
	}
	over = false
	src.Bytes = []byte("second")
	v.Frame()
	if _, err := p.claim(first, store); !errors.Is(err, context.Canceled) {
		t.Fatalf("previous surface still active: %v", err)
	}
	if handle, err := p.claim(scope, store); handle != "" || err != nil {
		t.Fatalf("new surface reused an old file: %q, %v", handle, err)
	}
	if _, err := store.take(t.Context(), old); err == nil {
		t.Fatal("unclaimed old handle still redeemable")
	}
	over = true
	v.Frame()
	wait()
	handle, err := p.claim(scope, store)
	if err != nil {
		t.Fatal(err)
	}
	path, err := store.take(scope, handle)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "second" {
		t.Fatalf("wrong native drag payload: %q, %v", data, err)
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if _, err := p.claim(scope, store); !errors.Is(err, context.Canceled) {
		t.Fatal("closed row accepted a drag")
	}
}
