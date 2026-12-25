package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"dsh-mygo/internal/plugins/nativeplugin"
)

// All reads and watches use the captured Host generation and the tab's Session,
// never the currently selected Session or a WebView callback.
type documentHTMLFiles struct {
	Read  func(context.Context, string, string, string) (documentHTMLFile, error)
	Watch func(context.Context, string, documentHTMLResource, func()) error
}

type documentHTMLResource struct {
	Path, Version string
	Absent        bool
}

type documentHTMLRemote interface {
	CallValue(context.Context, string, string, ...any) (any, error)
}

type documentHTMLStreamOpen func(context.Context, map[string]any) (nativeplugin.RemoteStream, error)

func documentHTMLHostFiles(client documentHTMLRemote, open documentHTMLStreamOpen) documentHTMLFiles {
	return documentHTMLFiles{
		Read: func(ctx context.Context, session, path, base string) (documentHTMLFile, error) {
			if err := ctx.Err(); err != nil {
				return documentHTMLFile{}, err
			}
			if client == nil {
				return documentHTMLFile{}, errors.New("HTML file service is unavailable")
			}
			options := map[string]any{}
			if base != "" {
				options["baseFile"] = base
			}
			result, err := client.CallValue(ctx, "remote", "invoke", map[string]any{
				"namespace": "workspaceFiles", "method": "readBytes", "args": []any{session, path, options},
			})
			if err != nil {
				return documentHTMLFile{}, err
			}
			if err := ctx.Err(); err != nil {
				return documentHTMLFile{}, err
			}
			value, ok := result.(map[string]any)
			if !ok {
				return documentHTMLFile{}, errors.New("invalid HTML complete-file response")
			}
			data, dataOK := value["data"].([]byte)
			path, pathOK := value["absolutePath"].(string)
			version, versionOK := value["version"].(string)
			if !dataOK || !pathOK || path == "" || !versionOK || value["eof"] != true || value["offset"] != float64(0) {
				return documentHTMLFile{}, errors.New("invalid or partial HTML complete-file response")
			}
			return documentHTMLFile{Data: data, AbsolutePath: path, Version: version}, nil
		},
		Watch: func(ctx context.Context, session string, resource documentHTMLResource, changed func()) error {
			if open == nil {
				return errors.New("HTML file watch service is unavailable")
			}
			stream, err := open(ctx, map[string]any{"namespace": "workspaceFiles", "method": "changes", "args": []any{session, resource.Path}})
			if err != nil {
				return err
			}
			defer stream.Close()
			for {
				value, done, err := stream.Next(ctx)
				if err != nil || done {
					return err
				}
				frame, ok := value.(map[string]any)
				if !ok {
					return errors.New("invalid HTML watch frame")
				}
				if frame["kind"] == "ready" {
					continue
				}
				change, ok := frame["change"].(map[string]any)
				if frame["kind"] != "change" || !ok {
					return errors.New("invalid HTML file change")
				}
				path, _ := change["absolutePath"].(string)
				if path != resource.Path {
					return errors.New("HTML file watch changed another path")
				}
				version, versionOK := change["version"].(string)
				absent := change["absent"] == true
				if !versionOK && !absent {
					return errors.New("invalid HTML file version")
				}
				if resource.Version != version || resource.Absent != absent {
					resource.Version, resource.Absent = version, absent
					if ctx.Err() == nil {
						changed()
					}
				}
			}
		},
	}
}

func (a *desktop) documentHTMLFileService() documentHTMLFiles {
	client := a.nativePluginAdminClient("remote")
	if client == nil {
		return documentHTMLHostFiles(nil, nil)
	}
	return documentHTMLHostFiles(client, func(ctx context.Context, envelope map[string]any) (nativeplugin.RemoteStream, error) {
		return client.Stream(ctx, envelope)
	})
}

// Failed dependency paths come only from declared Host error details, as in
// read-relative.ts:42-48. No Client-side absolute path is guessed.
func documentHTMLFailedResource(err error) (documentHTMLResource, bool) {
	var failure interface {
		RemoteFailure() (string, string, any)
	}
	if !errors.As(err, &failure) {
		return documentHTMLResource{}, false
	}
	code, _, raw := failure.RemoteFailure()
	details, ok := raw.(map[string]any)
	if !ok {
		return documentHTMLResource{}, false
	}
	path, ok := details["path"].(string)
	if !ok || path == "" {
		return documentHTMLResource{}, false
	}
	return documentHTMLResource{Path: path, Absent: code == "workspace-file/not-found"}, true
}

type documentHTMLPrepared struct {
	Document  string
	Root      documentHTMLResource
	Resources []documentHTMLResource
	Err       error
}

func documentHTMLPrepare(ctx context.Context, files documentHTMLFiles, session, path, tabID string, interactive bool) documentHTMLPrepared {
	result := documentHTMLPrepared{}
	if files.Read == nil {
		result.Err = errors.New("HTML file service is unavailable")
		return result
	}
	root, err := files.Read(ctx, session, path, "")
	if err != nil {
		result.Root, _ = documentHTMLFailedResource(err)
		result.Err = err
		return result
	}
	result.Root = documentHTMLResource{Path: root.AbsolutePath, Version: root.Version}
	if len(root.Data) > documentHTMLTotalLimit {
		result.Err = errors.New("HTML package exceeds its total byte limit")
		return result
	}
	var document string
	if interactive {
		seen := map[string]bool{}
		bundle, failure := documentHTMLPack(ctx, root.Data, func(ctx context.Context, reference string) (documentHTMLFile, error) {
			path, err := documentHTMLRelativePath(reference)
			if err != nil {
				return documentHTMLFile{}, err
			}
			file, err := files.Read(ctx, session, path, root.AbsolutePath)
			resource := documentHTMLResource{Path: file.AbsolutePath, Version: file.Version}
			if err != nil {
				resource, _ = documentHTMLFailedResource(err)
			}
			if ctx.Err() == nil && resource.Path != "" && resource.Path != result.Root.Path && !seen[resource.Path] {
				result.Resources = append(result.Resources, resource)
				seen[resource.Path] = true
			}
			return file, err
		})
		if failure != nil {
			result.Err = failure
			return result
		}
		document, err = documentHTMLInteractive(bundle)
	} else {
		document, err = documentHTMLStatic(root.Data)
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		result.Err = err
		return result
	}
	result.Document = documentHTMLCarrier(document, tabID, interactive)
	return result
}

func documentHTMLFailureText(err error) string {
	if err == nil {
		return ""
	}
	message := strings.TrimSpace(err.Error())
	if len([]rune(message)) > 500 {
		message = string([]rune(message)[:500])
	}
	return fmt.Sprintf("%s", message)
}
