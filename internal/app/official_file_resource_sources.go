package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"dsh-mygo/internal/plugins/nativeplugin"
)

// nativeFileResource is the native client's binary FileResource contract.
// Providers authorize an address by emitting this value (or its VM map form).
// Data is the original Uint8Array/[]byte, including an empty file. Path strings
// and metadata-only workspace-file resources do not grant binary access.
type nativeFileResource struct {
	Name      string
	MediaType string
	Data      []byte
}

type nativeFileResourceProvider struct {
	Protocol string
	Open     func(string, context.Context, func(nativeFileResource, error)) error
}

// RegisterFileResource uses the one shared ResourceRegistry and its ordinary
// provider lifetime; this is also representable through ctx.resources.register
// as {kind:'file',name,mediaType,data:new Uint8Array(...)}. A Blob-owning native
// producer must export its bytes here, rather than send a browser-only blob URL.
func (s *nativeResourceService) RegisterFileResource(provider nativeFileResourceProvider) (func(), error) {
	if provider.Open == nil {
		return nil, errors.New("file resource provider requires open")
	}
	return s.RegisterResource(nativeplugin.ResourceProvider{Protocol: provider.Protocol, Open: func(address string, ctx context.Context, emit func(nativeplugin.ResourceFrame)) error {
		return provider.Open(address, ctx, func(file nativeFileResource, err error) {
			if err != nil {
				emit(nativeplugin.ResourceFrame{Failure: err.Error()})
				return
			}
			data := make([]byte, len(file.Data))
			copy(data, file.Data)
			emit(nativeplugin.ResourceFrame{OK: true, Value: map[string]any{"kind": "file", "name": file.Name, "mediaType": file.MediaType, "data": data}})
		})
	}})
}

func nativeFileResourceBytes(value any) (fileSourceBytes, error) {
	var file nativeFileResource
	switch value := value.(type) {
	case nativeFileResource:
		file = value
	case map[string]any:
		if value["kind"] != "file" {
			return fileSourceBytes{}, errors.New("resource is not a binary FileResource")
		}
		name, nameOK := value["name"].(string)
		mediaType, mediaOK := value["mediaType"].(string)
		data, dataOK := value["data"].([]byte)
		if !nameOK || !mediaOK || !dataOK {
			return fileSourceBytes{}, errors.New("invalid binary FileResource")
		}
		file = nativeFileResource{Name: name, MediaType: mediaType, Data: data}
	default:
		return fileSourceBytes{}, errors.New("resource is not a binary FileResource")
	}
	if file.Name == "" || fileActionExportName(file.Name) != file.Name || strings.ContainsAny(file.Name, "/\\") {
		return fileSourceBytes{}, errors.New("invalid FileResource name")
	}
	data := make([]byte, len(file.Data))
	copy(data, file.Data)
	return fileSourceBytes{Bytes: data, MediaType: file.MediaType, Name: file.Name}, nil
}

// ReadFileResource waits only for the current registered producer. A failed
// snapshot's retained last-good value is not a fresh authorization. Releasing
// this hold cancels the provider when no other consumer owns the resource.
func (s *nativeResourceService) ReadFileResource(ctx context.Context, address string) (fileSourceBytes, error) {
	if !strings.HasPrefix(address, "dsh-resource://") {
		return fileSourceBytes{}, errors.New("expected resource address")
	}
	if err := ctx.Err(); err != nil {
		return fileSourceBytes{}, err
	}
	source := s.Source(address)
	changed := make(chan struct{}, 1)
	release := source.Subscribe(func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	})
	defer release()
	for {
		if err := ctx.Err(); err != nil {
			return fileSourceBytes{}, err
		}
		snapshot := source.Snapshot()
		switch snapshot.Status {
		case "live":
			return nativeFileResourceBytes(snapshot.Value)
		case "none":
			return fileSourceBytes{}, errors.New("file resource provider unavailable")
		case "failed":
			return fileSourceBytes{}, fmt.Errorf("file resource provider failed: %v", snapshot.Failure)
		}
		select {
		case <-ctx.Done():
			return fileSourceBytes{}, ctx.Err()
		case <-changed:
		}
	}
}
