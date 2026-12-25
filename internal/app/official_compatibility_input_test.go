package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Clipboard intake and the JSON carrier are the boundaries here. The actual
// composer stages the image, decides whether it can send, and serializes it;
// the real-SDK suite separately verifies admission by the child conversation.
func TestComposerSubagentImagesReachMainSendWithoutUploading(t *testing.T) {
	for _, intake := range []string{"clipboard", "clipboard-only", "file"} {
		t.Run(intake, func(t *testing.T) {
			client, logPath := composerWireBridge(t)
			data := composerClipboardTestPNG(t)
			composerClipboardFixture(t, data)
			a := &desktop{sessionID: "child", client: client, sending: map[string]bool{}, ctx: context.Background()}
			a.sessionMeta.ParentSession = "parent"
			a.sessionMeta.Origin = subagentOrigin
			a.project.Path = t.TempDir()
			prompt := "看这张图"
			if intake == "clipboard-only" {
				prompt = ""
			}
			a.setComposerDraftText(prompt)
			if intake != "file" {
				if !a.pasteComposerFiles(nil) {
					t.Fatal("child image paste was not accepted")
				}
			} else {
				path := filepath.Join(a.project.Path, "child.png")
				if err := os.WriteFile(path, data, 0o600); err != nil {
					t.Fatal(err)
				}
				a.addComposerFiles(nil, []string{path})
			}
			if !a.composerSendable() || a.composerUploadsPending() {
				t.Fatalf("inline child image blocks submission: notice=%q rail=%+v", a.notice, a.composerAttachmentList())
			}
			if len(a.readyComposerReceipts()) != 0 {
				t.Fatal("child image was staged as an ordinary upload receipt")
			}
			a.sendWithGesture(false)
			var sent struct {
				SessionID string `json:"sessionId"`
				Prompt    string `json:"prompt"`
			}
			wire := composerWireRequest(t, logPath, "send")
			if err := json.Unmarshal(wire, &sent); err != nil {
				t.Fatal(err)
			}
			var payload struct {
				Attachments []struct {
					Type      string `json:"type"`
					MediaType string `json:"mediaType"`
					Data      string `json:"data"`
					ReceiptID string `json:"receiptId"`
				} `json:"attachments"`
			}
			if err := json.Unmarshal(wire, &payload); err != nil {
				t.Fatal(err)
			}
			if sent.SessionID != "child" || sent.Prompt != prompt || len(payload.Attachments) != 1 {
				t.Fatalf("main composer lost child content: %s", wire)
			}
			picture := payload.Attachments[0]
			decoded, err := base64.StdEncoding.DecodeString(picture.Data)
			if err != nil || picture.Type != "image" || picture.MediaType != "image/png" || picture.ReceiptID != "" || !bytes.Equal(decoded, data) {
				t.Fatalf("main composer did not carry the original inline image: %s (%v)", wire, err)
			}
			log, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(log, []byte(`"service":"fileUploads"`)) {
				t.Fatalf("child image was sent through the forbidden upload service: %s", log)
			}
		})
	}
}
