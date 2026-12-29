package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"dsh-mygo/internal/host/dsh"
)

// composerUpload is one staged file upload's answer: the receipt a prompt binds
// and the durable file reference the Host stored.
type composerUpload struct {
	ReceiptID string `json:"receiptId"`
	File      struct {
		Path string `json:"path"`
		Name string `json:"name"`
	} `json:"file"`
}

// uploadFilePath stages one local file for the open Session.
func (a *desktop) uploadFilePath(path string) (composerUpload, error) {
	return a.uploadPathFor(a.sessionID, path)
}

// uploadPathFor stages one local file for an exact Session through the native
// file-uploads adapter (internal/dsh/native_profile.mjs), which mirrors the
// official Host plugin.
func (a *desktop) uploadPathFor(sessionID, path string) (composerUpload, error) {
	return uploadPathForClient(a.appContext(), a.client, sessionID, path)
}

// uploadPathForClient binds a staged upload to the project Host that owned the
// intake. A workspace switch while the worker is queued must not redirect the
// receipt to the newly selected project runtime.
func uploadPathForClient(ctx context.Context, client *dsh.Client, sessionID, path string) (composerUpload, error) {
	if client == nil || sessionID == "" {
		return composerUpload{}, fmt.Errorf("请先打开会话，等待 DSH 连接完成")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	data, err := os.ReadFile(path)
	if err != nil {
		return composerUpload{}, err
	}
	return uploadFileBytesForClient(ctx, client, sessionID, data, filepath.Base(path))
}

func uploadFileBytesForClient(ctx context.Context, client *dsh.Client, sessionID string, data []byte, name string) (composerUpload, error) {
	encoded := base64.StdEncoding.EncodeToString(data)
	raw, err := client.Call(ctx, "fileUploads", "upload", sessionID, encoded, name)
	if err != nil {
		return composerUpload{}, err
	}
	var answer composerUpload
	if err := json.Unmarshal(raw, &answer); err != nil {
		return composerUpload{}, err
	}
	return answer, nil
}
