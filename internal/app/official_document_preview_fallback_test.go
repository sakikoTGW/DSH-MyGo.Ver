package app

import (
	"errors"
	"testing"
)

func TestDocumentPreviewFallbackBinaryFormatsOfferSystemOpen(t *testing.T) {
	for _, path := range []string{"report.pdf", "proposal.docx", "budget.xlsx"} {
		t.Run(path, func(t *testing.T) {
			message, canOpen := documentPreviewFallbackFor(path, nil)
			if message != "该格式文件暂时无法预览" {
				t.Fatalf("fallback message = %q, want the official unsupported-format copy", message)
			}
			if !canOpen {
				t.Fatal("system-open action is not available")
			}
		})
	}
}

func TestDocumentPreviewFallbackSupportedFormatsDoNotOfferSystemOpen(t *testing.T) {
	for _, path := range []string{"image.png", "notes.txt"} {
		t.Run(path, func(t *testing.T) {
			message, canOpen := documentPreviewFallbackFor(path, nil)
			if message != "" {
				t.Fatalf("fallback message = %q, want no fallback", message)
			}
			if canOpen {
				t.Fatal("system-open action should not be available")
			}
		})
	}
}

func TestDocumentPreviewFallbackTooLargeCopy(t *testing.T) {
	message, canOpen := documentPreviewFallbackFor("notes.txt", errNativeWorkspacePreviewTooLarge)
	if message != "单页内容超过 256 KiB 上限，无法读取" {
		t.Fatalf("fallback message = %q, want the official oversize copy", message)
	}
	if !canOpen {
		t.Fatal("oversize fallback should offer the system-open action")
	}
}

func TestDocumentPreviewFallbackNonTextAndReadFailureOfferSystemOpen(t *testing.T) {
	for _, err := range []error{errNativeWorkspacePreviewNotText, errors.New("read failed")} {
		message, canOpen := documentPreviewFallbackFor("notes.txt", err)
		if message == "" {
			t.Fatal("fallback message is empty")
		}
		if !canOpen {
			t.Fatal("fallback should offer the system-open action")
		}
	}
}
