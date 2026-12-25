package app

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// This lifetime is owned by ui.Local: removing/navigating a file surface
// cancels its pending fetch, even while the application window stays open.
type fileOriginalSurface struct {
	key    string
	ctx    context.Context
	cancel context.CancelFunc
}

func (s *fileOriginalSurface) Close() error {
	if s.cancel != nil {
		s.cancel()
	}
	return nil
}
func fileSourceKey(source fileActionSource) string {
	digest := sha256.Sum256(source.Bytes)
	size := "unknown"
	if source.Size != nil {
		size = fmt.Sprint(*source.Size)
	}
	return fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%s\x00%x\x00%t\x00%s\x00%s\x00%s\x00%s\x00%s", source.Path, source.URL, source.ResourceAddress, source.SessionID, source.ProjectPath, digest, source.Bytes != nil, source.Name, source.MediaType, source.OutputExtension, size, source.SHA256)
}
func (a *desktop) fileSourceSurface(target ui.Element, source fileActionSource) fileActionSource {
	if !fileActionHasOriginal(source) {
		return source
	}
	state := ui.Local(target, "original-file-lifetime", func() fileOriginalSurface { return fileOriginalSurface{} })
	key := fileSourceKey(source)
	if state.cancel == nil || state.key != key {
		_ = state.Close()
		state.key = key
		state.ctx, state.cancel = context.WithCancel(a.appContext())
	}
	source.lifetime = state.ctx
	return source
}

type fileOriginalOperations struct {
	ctx     context.Context
	cancel  context.CancelFunc
	policy  fileSourcePolicy
	drags   *fileDragSources
	mu      sync.Mutex
	closed  bool
	pending sync.WaitGroup
}

func (a *desktop) originalFileOperations() *fileOriginalOperations {
	if a.fileActions.originals == nil {
		ctx, cancel := context.WithCancel(a.appContext())
		policy := a.fileActions.sourcePolicy
		if policy.HostURL == "" {
			policy.HostURL = os.Getenv("DSH_MYGO_HOST_URL")
		}
		if policy.ReadResource == nil {
			policy.ReadResource = a.nativeResourcesService().ReadFileResource
		}
		a.fileActions.originals = &fileOriginalOperations{ctx: ctx, cancel: cancel, policy: policy, drags: newFileDragSources(ctx, "", policy)}
	}
	return a.fileActions.originals
}
func (o *fileOriginalOperations) operation(parent context.Context) (context.Context, func(), error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.closed {
		return nil, nil, errors.New("file operations closed")
	}
	ctx, cancel := context.WithTimeout(o.ctx, 5*time.Minute)
	var stop func() bool
	if parent != nil {
		stop = context.AfterFunc(parent, cancel)
	}
	o.pending.Add(1)
	return ctx, func() {
		if stop != nil {
			stop()
		}
		cancel()
		o.pending.Done()
	}, nil
}
func (o *fileOriginalOperations) Close() error {
	o.mu.Lock()
	o.closed = true
	o.cancel()
	o.mu.Unlock()
	o.pending.Wait()
	return o.drags.Close()
}

// closeFileSources is called by the desktop owner before changing Sessions or
// closing the runtime. It does not delete source files or another owner's data.
func (a *desktop) closeFileSources() error {
	operations := a.fileActions.originals
	a.fileActions.originals = nil
	if operations != nil {
		return operations.Close()
	}
	return nil
}

func (a *desktop) runOriginalFileAction(c *ui.Context, source fileActionSource, id string) {
	if source.DirectoryTarget {
		return
	}
	if id != "download" && id != "saveAs" && id != "copyImage" {
		return
	}
	operations := a.originalFileOperations()
	ctx, finish, err := operations.operation(source.lifetime)
	if err != nil {
		return
	}
	failure := fileActionText(c, "无法保存文件，请检查源文件和目标位置后重试")
	success := fileActionText(c, "下载完成")
	destination := ""
	if id == "copyImage" {
		failure = fileActionText(c, "无法复制，请检查内容是否可用后重试")
		success = fileActionText(c, "已复制")
	}
	if id == "saveAs" {
		name := fileActionSourceName(source)
		if directory, dirErr := a.fileActionDownloadsDir(); dirErr == nil {
			name = filepath.Join(directory, name)
		}
		destination, err = a.fileSourceSaveDialog(mygo.SaveDialogOptions{DefaultPath: name})
		if err != nil || destination == "" {
			finish()
			if err != nil {
				a.notice = failure
			}
			return
		}
		success = fileActionText(c, "已保存")
	}
	directory := ""
	if id == "download" {
		directory, err = a.fileActionDownloadsDir()
		if err != nil {
			finish()
			a.notice = failure
			return
		}
	}
	work := func() (string, []byte, error) {
		if id == "copyImage" {
			var data []byte
			raw := fileActionURL(source)
			if strings.HasPrefix(raw, "http:") || strings.HasPrefix(raw, "https:") {
				original, readErr := operations.policy.readClipboardImage(ctx, raw)
				if readErr != nil {
					return "", nil, readErr
				}
				data = original.Bytes
			} else {
				stream, readErr := operations.policy.open(ctx, source)
				if readErr != nil {
					return "", nil, readErr
				}
				data, readErr = io.ReadAll(io.LimitReader(fileSourceContextReader{ctx, stream}, fileSourceImageLimit+1))
				readErr = errors.Join(readErr, stream.Close())
				if readErr != nil {
					return "", nil, readErr
				}
				if int64(len(data)) > fileSourceImageLimit {
					return "", nil, errors.New("image too large")
				}
			}
			png, readErr := fileActionClipboardPNG(data)
			return "", png, readErr
		}
		if id == "saveAs" {
			return destination, nil, fileSourceSaveAs(ctx, operations.policy, source, destination)
		}
		saved, saveErr := fileSourceDownload(ctx, operations.policy, source, directory)
		return saved, nil, saveErr
	}
	complete := func(saved string, data []byte, workErr error, cancelled bool) {
		if cancelled {
			return
		}
		if workErr == nil && id == "copyImage" {
			workErr = mygo.Clipboard.WriteImage(data)
		}
		if workErr != nil {
			a.notice = failure
			return
		}
		a.notice = success
		if saved != "" {
			a.fileActions.saved = &fileActionSavedNotice{path: saved, message: success}
		}
	}
	if a.window == nil {
		saved, data, workErr := work()
		cancelled := ctx.Err() != nil
		finish()
		complete(saved, data, workErr, cancelled)
		return
	}
	window := a.window
	go func() {
		saved, data, workErr := work()
		cancelled := ctx.Err() != nil
		// Signal pure IO completion before scheduling a UI callback: Close can wait
		// for writes without waiting for the main thread that is performing Close.
		finish()
		window.Update(func() { complete(saved, data, workErr, cancelled || operations.ctx.Err() != nil) })
	}()
}
