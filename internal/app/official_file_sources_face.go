package app

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/dop251/goja"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

type nativeFileActionsService struct{ desktop *desktop }

func (a *desktop) nativeFileActionsFace() *nativeFileActionsService {
	return &nativeFileActionsService{a}
}
func (a *desktop) fileSourceSaveDialog(options mygo.SaveDialogOptions) (string, error) {
	if a.fileActions.saveDialog != nil {
		return a.fileActions.saveDialog(options)
	}
	return mygo.Dialog.Save(options)
}

// The VM accepts URL, producer bytes or a registered resource address. A plain
// filesystem path from script is not an authorization to read a local file.
func nativeFileActionSource(input goja.Value) (fileActionSource, error) {
	source := fileActionSource{}
	object, ok := input.(*goja.Object)
	if !ok {
		return source, errors.New("file source must be an object")
	}
	for key, destination := range map[string]*string{"url": &source.URL, "name": &source.Name, "mediaType": &source.MediaType, "outputExtension": &source.OutputExtension, "address": &source.ResourceAddress} {
		if value := object.Get(key); value != nil {
			if _, boxed := value.(*goja.Object); boxed {
				return source, fmt.Errorf("%s must be a string", key)
			}
			*destination, ok = value.Export().(string)
			if !ok {
				return source, fmt.Errorf("%s must be a string", key)
			}
		}
	}
	// Inspect raw VM values before Export: boxed numbers/strings export as their
	// primitives, but are not valid JavaScript number/string identity fields.
	if value := object.Get("size"); value != nil {
		if _, boxed := value.(*goja.Object); boxed {
			return source, errors.New("size must be a nonnegative safe integer")
		}
		var number float64
		switch value := value.Export().(type) {
		case int64:
			number = float64(value)
		case float64:
			number = value
		default:
			return source, errors.New("size must be a nonnegative safe integer")
		}
		if math.IsNaN(number) || number < 0 || number > 9007199254740991 || math.Trunc(number) != number {
			return source, errors.New("size must be a nonnegative safe integer")
		}
		size := int64(number)
		source.Size = &size // An explicit zero is an identity constraint, not absence.
	}
	if value := object.Get("sha256"); value != nil {
		if _, boxed := value.(*goja.Object); boxed {
			return source, errors.New("sha256 must be 64 lowercase hexadecimal characters")
		}
		digest, valid := value.Export().(string)
		if !valid || len(digest) != 64 || strings.ToLower(digest) != digest {
			return source, errors.New("sha256 must be 64 lowercase hexadecimal characters")
		}
		if _, err := hex.DecodeString(digest); err != nil {
			return source, errors.New("sha256 must be 64 lowercase hexadecimal characters")
		}
		source.SHA256 = digest
	}
	if value := object.Get("data"); value != nil {
		data, ok := value.Export().([]byte)
		if !ok {
			return source, errors.New("data must be a Uint8Array")
		}
		source.Bytes = make([]byte, len(data))
		copy(source.Bytes, data)
	}
	if source.ResourceAddress != "" && !strings.HasPrefix(source.ResourceAddress, "dsh-resource://") {
		return source, errors.New("expected resource address")
	}
	if !fileActionHasOriginal(source) {
		return source, errors.New("file source requires url, data or address")
	}
	if source.URL != "" {
		if strings.HasPrefix(source.URL, "blob:") {
			return source, errFileBlobUnavailable
		}
		if !strings.HasPrefix(source.URL, "data:") && !strings.HasPrefix(source.URL, "dsh-resource://") {
			if _, err := fileSourceCheckedHTTP(source.URL, "", false); err != nil {
				return source, err
			}
		}
	}
	return source, nil
}

func (f *nativeFileActionsService) BindNativeService(binding *nativeplugin.ServiceBinding) any {
	a := f.desktop
	var mu sync.Mutex
	owned := map[string]*fileDragSources{}
	closed := false
	binding.OnDispose(func() {
		mu.Lock()
		closed = true
		handles := owned
		owned = map[string]*fileDragSources{}
		mu.Unlock()
		for handle, store := range handles {
			_ = store.release(handle)
		}
	})
	perform := func(work func(context.Context, *fileOriginalOperations) (any, error)) *goja.Promise {
		operations := a.originalFileOperations()
		return binding.Async(func(parent context.Context) (any, error) {
			ctx, finish, err := operations.operation(parent)
			if err != nil {
				return nil, err
			}
			defer finish()
			return work(ctx, operations)
		})
	}
	rejected := func(err error) *goja.Promise {
		return perform(func(context.Context, *fileOriginalOperations) (any, error) { return nil, err })
	}
	return map[string]any{
		"canSaveAs": true,
		"download": func(input goja.Value) *goja.Promise {
			source, err := nativeFileActionSource(input)
			if err != nil {
				return rejected(err)
			}
			directory, err := a.fileActionDownloadsDir()
			if err != nil {
				return rejected(err)
			}
			return perform(func(ctx context.Context, operations *fileOriginalOperations) (any, error) {
				path, err := fileSourceDownload(ctx, operations.policy, source, directory)
				if err != nil {
					return nil, err
				}
				return map[string]any{"path": path}, nil
			})
		},
		"saveAs": func(input goja.Value) *goja.Promise {
			source, err := nativeFileActionSource(input)
			if err != nil {
				return rejected(err)
			}
			name := fileActionSourceName(source)
			if directory, err := a.fileActionDownloadsDir(); err == nil {
				name = filepath.Join(directory, name)
			}
			destination, err := a.fileSourceSaveDialog(mygo.SaveDialogOptions{DefaultPath: name})
			if err != nil {
				return rejected(err)
			}
			if destination == "" {
				return perform(func(context.Context, *fileOriginalOperations) (any, error) { return nil, nil })
			}
			return perform(func(ctx context.Context, operations *fileOriginalOperations) (any, error) {
				if err := fileSourceSaveAs(ctx, operations.policy, source, destination); err != nil {
					return nil, err
				}
				return map[string]any{"path": destination}, nil
			})
		},
		"readClipboardImage": func(raw string) *goja.Promise {
			return perform(func(ctx context.Context, operations *fileOriginalOperations) (any, error) {
				original, err := operations.policy.readClipboardImage(ctx, raw)
				if err != nil {
					return nil, err
				}
				return map[string]any{"bytes": original.Bytes, "mediaType": original.MediaType}, nil
			})
		},
		"prepareDrag": func(input goja.Value) *goja.Promise {
			source, err := nativeFileActionSource(input)
			if err != nil {
				return rejected(err)
			}
			return perform(func(ctx context.Context, operations *fileOriginalOperations) (any, error) {
				handle, err := operations.drags.prepare(ctx, source)
				if err != nil {
					return nil, err
				}
				mu.Lock()
				if closed {
					mu.Unlock()
					_ = operations.drags.release(handle)
					return nil, errors.New("file action owner closed")
				}
				owned[handle] = operations.drags
				mu.Unlock()
				// The path never crosses into Goja. Only the native transfer carrier can
				// redeem this random, single-use token in the same desktop operation owner.
				return map[string]any{"handle": handle}, nil
			})
		},
		"releaseDrag": func(handle string) error {
			mu.Lock()
			store := owned[handle]
			delete(owned, handle)
			mu.Unlock()
			if store == nil {
				return errors.New("unknown file drag handle")
			}
			return store.release(handle)
		},
	}
}

// takeNativeFileDrag is the sole native-carrier redemption path. It does not
// expose the staged filesystem path to the VM, and still rechecks its identity.
func (a *desktop) takeNativeFileDrag(ctx context.Context, handle string) (transfer.Data, error) {
	operations := a.fileActions.originals
	if operations == nil {
		return transfer.Data{}, errors.New("file drag owner closed")
	}
	path, err := operations.drags.take(ctx, handle)
	if err != nil {
		return transfer.Data{}, err
	}
	data, err := transfer.FileData(path)
	if err != nil {
		_ = operations.drags.remove(handle, true)
	}
	return data, err
}
