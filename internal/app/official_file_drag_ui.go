package app

import (
	"context"
	"sync"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

type filePreparedDrag struct {
	mu              sync.Mutex
	store           *fileDragSources
	scope           <-chan struct{}
	handle          string
	cancel          context.CancelFunc
	pending, closed bool
	hovered         bool
	err             error
}

func (p *filePreparedDrag) Close() error {
	p.mu.Lock()
	p.closed = true
	if p.cancel != nil {
		p.cancel()
	}
	handle, store := p.handle, p.store
	p.handle = ""
	p.mu.Unlock()
	if store != nil {
		return store.release(handle)
	}
	return nil
}

// fileSourceSurface gives each source key a distinct lifetime. Bind even
// outside hover so a recycled row cannot hand out its previous file.
func (p *filePreparedDrag) hover(ctx context.Context, store *fileDragSources, source fileActionSource, over bool, invalidate func()) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	var old string
	var oldStore *fileDragSources
	if p.scope != ctx.Done() || p.store != store {
		if p.cancel != nil {
			p.cancel()
		}
		old, oldStore = p.handle, p.store
		p.scope, p.store, p.handle = ctx.Done(), store, ""
		p.hovered, p.pending, p.err = false, false, nil
	}
	entered := over && !p.hovered
	p.hovered = over
	p.mu.Unlock()
	if old != "" {
		_ = oldStore.release(old)
	}
	// A failed preparation invalidates the window. That repaint is not a
	// fresh request: wait for another pointer entry or an explicit drag.
	if entered {
		p.prepare(ctx, store, source, invalidate)
	}
}

func (p *filePreparedDrag) currentLocked(ctx context.Context, store *fileDragSources) bool {
	return !p.closed && p.scope == ctx.Done() && p.store == store && ctx.Err() == nil
}

func (p *filePreparedDrag) claim(ctx context.Context, store *fileDragSources) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.currentLocked(ctx, store) {
		return "", context.Canceled
	}
	handle := p.handle
	p.handle = ""
	if handle != "" {
		// The native carrier is single-use. A later hover frame may
		// prepare the next drag even if the pointer stayed on the row.
		p.hovered = false
	}
	return handle, p.err
}

func (p *filePreparedDrag) prepare(ctx context.Context, store *fileDragSources, source fileActionSource, invalidate func()) {
	p.mu.Lock()
	if !p.currentLocked(ctx, store) || p.pending || p.handle != "" {
		p.mu.Unlock()
		return
	}
	if p.cancel != nil {
		p.cancel()
	}
	child, cancel := context.WithCancel(ctx)
	p.cancel, p.pending, p.err = cancel, true, nil
	p.mu.Unlock()
	go func() {
		handle, err := store.prepare(child, source)
		p.mu.Lock()
		if !p.currentLocked(ctx, store) || child.Err() != nil {
			p.mu.Unlock()
			_ = store.release(handle)
			return
		}
		p.handle, p.pending, p.err = handle, false, err
		p.mu.Unlock()
		if invalidate != nil {
			invalidate()
		}
	}()
}

func (a *desktop) mountOriginalFileDrag(c *ui.Context, target ui.Element, source fileActionSource) {
	// A file menu may already own this exact lifetime. Deriving it again
	// after adding MIME metadata can cancel its original on every frame.
	if source.lifetime == nil {
		source = a.fileSourceSurface(target, source)
	}
	if a.shelfEnabled() {
		a.shelfFileSource(target, source)
	}
	operations := a.originalFileOperations()
	prepared := ui.Local(target, "original-file-drag", func() filePreparedDrag { return filePreparedDrag{} })
	ctx := source.lifetime
	if ctx == nil {
		ctx = operations.ctx
	}
	var invalidate func()
	if a.window != nil {
		window := a.window
		invalidate = window.Invalidate
	}
	prepared.hover(ctx, operations.drags, source, target.Hovered(), invalidate)
	target.DragDataFrom(func() transfer.Data {
		handle, prepareErr := prepared.claim(ctx, operations.drags)
		if prepareErr == context.Canceled {
			return transfer.Data{}
		}
		if handle == "" {
			prepared.prepare(ctx, operations.drags, source, invalidate)
			if prepareErr != nil {
				a.notice = fileActionText(c, "无法保存文件，请检查源文件和目标位置后重试")
			}
			if a.shelfEnabled() && prepareErr == nil {
				return shelfMarker()
			}
			return transfer.Data{}
		}
		path, err := operations.drags.take(ctx, handle)
		if err != nil {
			a.notice = fileActionText(c, "无法保存文件，请检查源文件和目标位置后重试")
			return transfer.Data{}
		}
		data, err := transfer.FileData(path)
		if err != nil {
			_ = operations.drags.remove(handle, true)
			a.notice = err.Error()
			return transfer.Data{}
		}
		return data
	}, transfer.DragOptions{Operations: transfer.Copy, Done: func(result transfer.Result) {
		if result.Err != nil {
			a.notice = result.Err.Error()
		}
	}})
}

// mountLocalFileDrag treats an ordinary filesystem path as a native file,
// independent of the optional Pocket shelf. Validate it at gesture time:
// a retained conversation can outlive a moved or deleted output file.
func (a *desktop) mountLocalFileDrag(c *ui.Context, target ui.Element, source fileActionSource) {
	if a.shelfEnabled() {
		if payload := a.shelfFilePayload(source); len(payload.items) > 0 {
			target.Drag(payload)
		}
	}
	if a.window == nil {
		return // headless shelf interactions use the typed value only
	}
	target.DragDataFrom(func() transfer.Data {
		path, ok := a.fileActionPath(source)
		if !ok {
			a.notice = fileActionText(c, "无法保存文件，请检查源文件和目标位置后重试")
			return transfer.Data{}
		}
		data, err := transfer.FileData(path)
		if err != nil {
			a.notice = err.Error()
			return transfer.Data{}
		}
		return data
	}, transfer.DragOptions{Operations: transfer.Copy, Done: func(result transfer.Result) {
		if result.Err != nil {
			a.notice = result.Err.Error()
		}
	}})
}
