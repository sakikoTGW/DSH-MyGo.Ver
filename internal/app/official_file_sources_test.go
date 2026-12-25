package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

type fileSourceRoundTrip func(*http.Request) (*http.Response, error)

func (f fileSourceRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func fileSourceResponse(code int, body, mediaType, location string) *http.Response {
	header := http.Header{}
	header.Set("Content-Type", mediaType)
	if location != "" {
		header.Set("Location", location)
	}
	return &http.Response{StatusCode: code, Header: header, Body: io.NopCloser(strings.NewReader(body))}
}

func TestOriginalFileSourcesMenuDownloadsAllRepresentableOrigins(t *testing.T) {
	for _, kind := range []string{"https", "http", "data", "blob", "bytes"} {
		t.Run(kind, func(t *testing.T) {
			payload := []byte{0, 1, 127, 128, 255}
			source := fileActionSource{Name: "original.bin", MediaType: "application/octet-stream"}
			calls := 0
			policy := fileSourcePolicy{Transport: fileSourceRoundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" {
					t.Error("credential or referrer leaked")
				}
				response := fileSourceResponse(200, string(payload), "application/octet-stream", "")
				return response, nil
			})}
			switch kind {
			case "https", "http":
				source.Path = kind + "://fixture.invalid/original.bin"
			case "data":
				source.URL = "data:application/octet-stream;base64,AAF/gP8="
			case "blob":
				source.URL = "blob:https://fixture.invalid/owned"
				source.Blob = func(ctx context.Context, url string) (fileSourceBytes, error) {
					return fileSourceBytes{Bytes: payload, MediaType: source.MediaType}, nil
				}
			case "bytes":
				source.Bytes = payload
			}
			directory := t.TempDir()
			a := &desktop{}
			a.fileActions.sourcePolicy = policy
			a.fileActions.downloadsDir = func() (string, error) { return directory, nil }
			defer a.closeFileSources()
			var frame *ui.Context
			view := ui.NewTester(func(c *ui.Context) { frame = c; c.SetTheme(workbenchTheme) }, 300, 200)
			view.Frame()
			a.runFileAction(frame, source, "download")
			got, err := os.ReadFile(filepath.Join(directory, "original.bin"))
			if err != nil || !bytes.Equal(got, payload) {
				t.Fatalf("actual menu action saved %v, %v; notice=%q", got, err, a.notice)
			}
			if a.notice != "下载完成" {
				t.Fatalf("notice=%q", a.notice)
			}
			if (kind == "https" || kind == "http") && calls != 1 {
				t.Fatalf("HTTP calls=%d", calls)
			}
			if kind != "https" && kind != "http" && calls != 0 {
				t.Fatal("non-HTTP source reached process network client")
			}
		})
	}
}

func TestOriginalFileSourcesDoNotInventBlobAccessOrRewriteURLAsPath(t *testing.T) {
	policy := fileSourcePolicy{Transport: fileSourceRoundTrip(func(*http.Request) (*http.Response, error) { t.Fatal("blob reached HTTP"); return nil, nil })}
	_, err := policy.open(context.Background(), fileActionSource{URL: "blob:https://fixture.invalid/unknown"})
	if !errors.Is(err, errFileBlobUnavailable) {
		t.Fatalf("blob error=%v", err)
	}
	a := &desktop{}
	a.project.Path = t.TempDir()
	for _, raw := range []string{"https://fixture.invalid/file.png", "data:,hello", "blob:https://fixture.invalid/owned", "file:///secret"} {
		if got := a.fileActionAbsolute(fileActionSource{Path: raw}); got != "" {
			t.Errorf("URL converted to local path: %q", got)
		}
	}
}

func TestOriginalClipboardReadChecksEveryRedirectAndLimits(t *testing.T) {
	for _, target := range []string{"http://user:secret@fixture.invalid/image", "file:///private", "http://127.0.0.1:3080/private", "http://localhost:3080/private", "http://[::1]:3080/private"} {
		t.Run(target, func(t *testing.T) {
			calls := 0
			policy := fileSourcePolicy{HostURL: "http://127.0.0.1:3080", Transport: fileSourceRoundTrip(func(*http.Request) (*http.Response, error) {
				calls++
				return fileSourceResponse(302, "", "", target), nil
			})}
			if _, err := policy.readClipboardImage(context.Background(), "https://fixture.invalid/image"); err == nil {
				t.Fatal("unsafe redirect accepted")
			}
			if calls != 1 {
				t.Fatalf("redirect target fetched, calls=%d", calls)
			}
		})
	}
	policy := fileSourcePolicy{ImageMaxBytes: 3, Transport: fileSourceRoundTrip(func(r *http.Request) (*http.Response, error) {
		if r.Context().Err() != nil {
			t.Fatal(r.Context().Err())
		}
		if _, ok := r.Context().Deadline(); !ok {
			t.Fatal("read has no timeout")
		}
		return fileSourceResponse(200, "1234", "image/png", ""), nil
	})}
	if _, err := policy.readClipboardImage(context.Background(), "https://fixture.invalid/image"); err == nil {
		t.Fatal("image size limit bypassed")
	}
	policy.ImageMaxBytes = 4
	original, err := policy.readClipboardImage(context.Background(), "https://fixture.invalid/image")
	if err != nil || string(original.Bytes) != "1234" || original.MediaType != "image/png" {
		t.Fatalf("original image changed: %+v %v", original, err)
	}
}

type fileSourceAbortReader struct {
	ctx    context.Context
	first  bool
	cancel context.CancelFunc
}

func (r *fileSourceAbortReader) Read(p []byte) (int, error) {
	if !r.first {
		r.first = true
		copy(p, "partial")
		r.cancel()
		return 7, nil
	}
	return 0, r.ctx.Err()
}
func (r *fileSourceAbortReader) Close() error { return nil }
func TestOriginalFileSourcesCancellationRemovesPartialAndPreservesSaveAs(t *testing.T) {
	for _, mode := range []string{"download", "saveAs"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			directory := t.TempDir()
			destination := filepath.Join(directory, "original.bin")
			if mode == "saveAs" {
				if err := os.WriteFile(destination, []byte("keep existing"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			policy := fileSourcePolicy{Transport: fileSourceRoundTrip(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: &fileSourceAbortReader{ctx: ctx, cancel: cancel}}, nil
			})}
			source := fileActionSource{URL: "https://fixture.invalid/original.bin", Name: "original.bin"}
			var err error
			if mode == "download" {
				_, err = fileSourceDownload(ctx, policy, source, directory)
			} else {
				err = fileSourceSaveAs(ctx, policy, source, destination)
			}
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error=%v", err)
			}
			entries, readErr := os.ReadDir(directory)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if mode == "download" && len(entries) != 0 {
				t.Fatalf("partial download left %+v", entries)
			}
			if mode == "saveAs" {
				data, _ := os.ReadFile(destination)
				if string(data) != "keep existing" || len(entries) != 1 {
					t.Fatalf("saveAs overwrote or leaked: %q %+v", data, entries)
				}
			}
		})
	}
}

func TestOriginalFileDownloadCollisionAndEmptyBytes(t *testing.T) {
	directory := t.TempDir()
	occupied := filepath.Join(directory, "empty.txt")
	if err := os.WriteFile(occupied, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	saved, err := fileSourceDownload(context.Background(), fileSourcePolicy{}, fileActionSource{Bytes: []byte{}, Name: "empty.txt"}, directory)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(saved) != "empty (1).txt" {
		t.Fatal(saved)
	}
	info, err := os.Stat(saved)
	if err != nil || info.Size() != 0 {
		t.Fatalf("empty original: %v %v", info, err)
	}
	got, _ := os.ReadFile(occupied)
	if string(got) != "existing" {
		t.Fatal("collision overwrote existing")
	}
}

func TestOriginalFileDragBytesResourceIdentityAndOwnership(t *testing.T) {
	root := t.TempDir()
	sourcePath := filepath.Join(root, "original.png")
	payload := []byte("original bytes")
	if err := os.WriteFile(sourcePath, payload, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(payload)
	resource := fileAuthorizedResource{Path: sourcePath, Size: int64(len(payload)), SHA256: hex.EncodeToString(digest[:])}
	authorizedCalls := 0
	policy := fileSourcePolicy{ResolveResource: func(ctx context.Context, address string) (fileAuthorizedResource, error) {
		authorizedCalls++
		if address != "dsh-resource://fixture/private" {
			return fileAuthorizedResource{}, errors.New("unauthorized")
		}
		return resource, nil
	}}
	store := newFileDragSources(context.Background(), root, policy)
	defer store.Close()
	for _, kind := range []string{"bytes", "resource"} {
		source := fileActionSource{Name: "original.png", MediaType: "image/png"}
		if kind == "bytes" {
			source.Bytes = payload
		} else {
			source.ResourceAddress = "dsh-resource://fixture/private"
			source.SHA256 = resource.SHA256
			source.Size = &resource.Size
		}
		handle, err := store.prepare(context.Background(), source)
		if err != nil {
			t.Fatal(err)
		}
		path, err := store.take(context.Background(), handle)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(path)
		if !bytes.Equal(got, payload) {
			t.Fatalf("drag bytes=%q", got)
		}
		if _, err := store.take(context.Background(), handle); err == nil {
			t.Fatal("consumed drag handle reused")
		}
		if err := store.release(handle); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatal("used drag did not retain read grace")
		}
	}
	if authorizedCalls != 1 {
		t.Fatalf("authorization calls=%d", authorizedCalls)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(sourcePath); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("borrowed source removed: %q %v", got, err)
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 1 {
		t.Fatalf("temporary exports leaked: %+v", entries)
	}
}

func TestOriginalFileDragRejectsUntrustedAndChangedResources(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "image.png")
	payload := []byte("version one")
	if err := os.WriteFile(path, payload, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(payload)
	resource := fileAuthorizedResource{Path: path, Size: int64(len(payload)), SHA256: hex.EncodeToString(digest[:])}
	store := newFileDragSources(context.Background(), root, fileSourcePolicy{ResolveResource: func(context.Context, string) (fileAuthorizedResource, error) { return resource, nil }})
	defer store.Close()
	for _, source := range []fileActionSource{
		{ResourceAddress: "private", Name: "wrong.png"},
		{ResourceAddress: "private", Name: "image.png", SHA256: strings.Repeat("0", 64)},
	} {
		if _, err := store.prepare(context.Background(), source); err == nil {
			t.Fatalf("bad identity accepted: %+v", source)
		}
	}
	handle, err := store.prepare(context.Background(), fileActionSource{ResourceAddress: "private", Name: "image.png"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("version two"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.take(context.Background(), handle); err == nil {
		t.Fatal("changed authorized file accepted")
	}
	noResolver := newFileDragSources(context.Background(), root, fileSourcePolicy{})
	defer noResolver.Close()
	if _, err := noResolver.prepare(context.Background(), fileActionSource{ResourceAddress: path, Name: "image.png"}); err == nil {
		t.Fatal("private address treated as path")
	}
}

func TestOriginalFileDragAggregateLimitCancellationAndClose(t *testing.T) {
	root := t.TempDir()
	store := newFileDragSources(context.Background(), root, fileSourcePolicy{})
	handle, err := store.prepare(context.Background(), fileActionSource{Bytes: []byte("kept"), Name: "one.bin"})
	if err != nil {
		t.Fatal(err)
	}
	store.mu.Lock()
	store.staged = fileDragStagedLimit
	store.mu.Unlock()
	if _, err := store.prepare(context.Background(), fileActionSource{Bytes: []byte{1}, Name: "too-big.bin"}); err == nil {
		t.Fatal("aggregate bound bypassed")
	}
	store.mu.Lock()
	store.staged = 4
	store.mu.Unlock()
	if err := store.release(handle); err != nil {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := store.prepare(cancelled, fileActionSource{Bytes: []byte{1}, Name: "cancelled.bin"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled prepare=%v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.prepare(context.Background(), fileActionSource{Bytes: []byte{}, Name: "closed.bin"}); err == nil {
		t.Fatal("closed store accepted prepare")
	}
	entries, _ := os.ReadDir(root)
	if len(entries) != 0 {
		t.Fatalf("unused exports leaked: %+v", entries)
	}
}
