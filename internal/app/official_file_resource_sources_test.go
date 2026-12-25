package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/plugins/nativeplugin"
	"github.com/egoist/mygo/ui"
)

func TestOriginalFileResourceRegisteredProducerReachesMenuAndDrag(t *testing.T) {
	a := &desktop{}
	directory := t.TempDir()
	a.fileActions.downloadsDir = func() (string, error) { return directory, nil }
	service := a.nativeResourcesService()
	payload := []byte{0, 127, 128, 255}
	opens := 0
	dispose, err := service.RegisterFileResource(nativeFileResourceProvider{Protocol: "fixture-file", Open: func(address string, ctx context.Context, emit func(nativeFileResource, error)) error {
		opens++
		if address != "dsh-resource://fixture-file/private" {
			emit(nativeFileResource{}, errors.New("not authorized"))
			return nil
		}
		emit(nativeFileResource{Name: "original.bin", MediaType: "application/octet-stream", Data: payload}, nil)
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer dispose()
	defer a.closeFileSources()
	var frame *ui.Context
	view := ui.NewTester(func(c *ui.Context) { frame = c; c.SetTheme(workbenchTheme) }, 300, 200)
	view.Frame()
	// Existing file-action producers can supply an address in Path; no special
	// test-only resolver is injected into the operation manager.
	source := fileActionSource{Path: "dsh-resource://fixture-file/private"}
	a.runFileAction(frame, source, "download")
	saved, err := os.ReadFile(filepath.Join(directory, "original.bin"))
	if err != nil || !bytes.Equal(saved, payload) {
		t.Fatalf("provider -> menu saved %v, %v; notice=%s", saved, err, a.notice)
	}
	handle, err := a.originalFileOperations().drags.prepare(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	path, err := a.originalFileOperations().drags.take(context.Background(), handle)
	if err != nil {
		t.Fatal(err)
	}
	dragged, err := os.ReadFile(path)
	if err != nil || filepath.Base(path) != "original.bin" || !bytes.Equal(dragged, payload) {
		t.Fatalf("provider -> drag: %q %v %v", path, dragged, err)
	}
	if opens == 0 {
		t.Fatal("registered resource producer was not reached")
	}
}

func TestOriginalFileResourceVMShapeAndAuthorization(t *testing.T) {
	for _, scenario := range []string{"bytes", "empty", "metadata-only", "path-only", "failed", "unknown"} {
		t.Run(scenario, func(t *testing.T) {
			service := newNativeResourceService()
			value := map[string]any{"kind": "file", "name": "owned.bin", "mediaType": "application/octet-stream", "data": []byte{0, 128, 255}}
			if scenario == "empty" {
				value["data"] = []byte{}
			}
			if scenario == "metadata-only" {
				value = map[string]any{"absolutePath": filepath.Join(t.TempDir(), "private.bin"), "size": 3}
			}
			if scenario == "path-only" {
				delete(value, "data")
				value["path"] = "private.bin"
			}
			dispose, err := service.RegisterResource(nativeplugin.ResourceProvider{Protocol: "file-binary", Open: func(address string, ctx context.Context, emit func(nativeplugin.ResourceFrame)) error {
				emit(nativeplugin.ResourceFrame{OK: true, Value: value})
				if scenario == "failed" {
					emit(nativeplugin.ResourceFrame{Failure: "authorization revoked"})
				}
				return nil
			}})
			if err != nil {
				t.Fatal(err)
			}
			defer dispose()
			address := "dsh-resource://file-binary/owned"
			if scenario == "unknown" {
				address = "dsh-resource://unknown/private"
			}
			result, err := service.ReadFileResource(context.Background(), address)
			if scenario == "bytes" || scenario == "empty" {
				if err != nil || result.Name != "owned.bin" || result.Bytes == nil || !bytes.Equal(result.Bytes, value["data"].([]byte)) {
					t.Fatalf("binary producer rejected: %+v %v", result, err)
				}
			} else if err == nil {
				t.Fatalf("unauthorized %s accepted: %+v", scenario, result)
			}
		})
	}
}

func TestOriginalFileResourceCancellationReleasesProvider(t *testing.T) {
	service := newNativeResourceService()
	opened := make(chan context.Context, 1)
	dispose, err := service.RegisterFileResource(nativeFileResourceProvider{Protocol: "pending-file", Open: func(address string, ctx context.Context, emit func(nativeFileResource, error)) error {
		opened <- ctx
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer dispose()
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { _, err := service.ReadFileResource(ctx, "dsh-resource://pending-file/private"); result <- err }()
	provider := <-opened
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel=%v", err)
	}
	if provider.Err() == nil {
		t.Fatal("last resource read did not release provider")
	}
}

func TestOriginalDataSourceFragmentAndEncodedHash(t *testing.T) {
	path, err := fileSourceDownload(context.Background(), fileSourcePolicy{}, fileActionSource{URL: "data:text/plain,original%23bytes#not-file-content", Name: "file.txt"}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "original#bytes" {
		t.Fatalf("data source=%q %v", data, err)
	}
}

func TestOriginalFileDragFailedWriteRemovesTemporaryDirectory(t *testing.T) {
	root := t.TempDir()
	store := newFileDragSources(context.Background(), root, fileSourcePolicy{})
	defer store.Close()
	if _, err := store.prepare(context.Background(), fileActionSource{URL: "blob:https://fixture.invalid/not-owned", Name: "fail.bin"}); err == nil {
		t.Fatal("unowned blob accepted")
	}
	files, err := os.ReadDir(root)
	if err != nil || len(files) != 0 {
		t.Fatalf("failed preparation leaked exports: %v %v", files, err)
	}
	if _, err := store.prepare(context.Background(), fileActionSource{ResourceAddress: filepath.Join(root, "private.bin"), Name: "private.bin"}); err == nil || strings.Contains(err.Error(), "cannot find") {
		t.Fatalf("unregistered private address treated as local path: %v", err)
	}
}
