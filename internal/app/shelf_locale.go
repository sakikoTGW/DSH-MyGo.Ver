package app

import (
	"context"
	"errors"
	"fmt"

	"dsh-mygo/internal/features/shelf"
)

// Workers return typed errors. Resolve copy only on the UI thread so a
// language change while an attachment is being read cannot race a worker.
var (
	errShelfObjectSize  = errors.New("单个附件副本不能超过 32 MB")
	errShelfStorageSize = errors.New("暂存附件已达 256 MB，请先移除一些内容")
	errShelfFormat      = errors.New("这里支持文字、文件和图片")
	errShelfImage       = errors.New("图片内容不完整或尺寸过大")
)

type shelfMissingFile struct{ name string }

func (e *shelfMissingFile) Error() string {
	return fmt.Sprintf("无法读取 %s，请检查文件位置", e.name)
}

func (s *shelfController) errorText(err error) string {
	var missing *shelfMissingFile
	if errors.As(err, &missing) {
		return fmt.Sprintf(s.tr("无法读取 %s，请检查文件位置", "Unable to read %s. Check its location."), missing.name)
	}
	for _, e := range []struct {
		err error
		en  string
	}{
		{shelf.ErrStorage, "Cannot open Shelf data. The original file is unchanged."},
		{shelf.ErrName, "Enter a name up to 512 bytes."},
		{shelf.ErrText, "Text is empty or contains invalid characters."},
		{shelf.ErrPath, "Invalid file path or missing local copy."},
		{shelf.ErrItem, "Invalid item."},
		{shelf.ErrMissing, "Item already removed."},
		{shelf.ErrBatch, "Use up to 32 items at a time."},
		{shelf.ErrFull, "Shelf is full. Remove some items first."},
		{shelf.ErrPrompt, "Use up to 32 KB and at most one {{内容}} slot."},
		{shelf.ErrSelect, "Select or drop an item first."},
		{errShelfObjectSize, "Each attachment can be up to 32 MB."},
		{errShelfStorageSize, "Attachments reached 256 MB. Remove some items first."},
		{errShelfImage, "Invalid, incomplete or oversized image."},
		{errShelfFormat, "Drop text, files or images here."},
	} {
		if errors.Is(err, e.err) {
			return s.tr(e.err.Error(), e.en)
		}
	}
	if errors.Is(err, context.Canceled) {
		return s.tr("操作已取消", "Canceled")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return s.tr("读取超时，请重试", "Read timed out. Try again.")
	}
	return err.Error()
}
