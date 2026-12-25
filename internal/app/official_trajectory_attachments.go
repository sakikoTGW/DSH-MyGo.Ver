package app

import (
	"encoding/json"
	"fmt"
	"strings"

	"dsh-mygo/internal/features/conversation/attachmentdrop"
	"github.com/egoist/mygo/ui"
)

// RecordAttachments in ui-trajectory/TrajectoryTable.tsx:1236-1295 uses a
// 48px contained thumbnail beside the recorded name and metadata. Tool output
// instead uses a separate single-image gallery (ToolOutputBlocks:1495-1533).
func trajectoryAttachmentIsImage(att attachmentRecord) bool {
	if att.Type != "" {
		return att.Type == "image"
	}
	return strings.HasPrefix(att.MediaType, "image/")
}

func trajectoryAttachmentName(c *ui.Context, att attachmentRecord, imageIndex int) string {
	if att.Name != "" {
		return att.Name
	}
	if trajectoryAttachmentIsImage(att) {
		return fmt.Sprintf(officialStreamText(c, "图片%d", "Image %d"), imageIndex)
	}
	return officialStreamText(c, "附件", "Attachment")
}

func trajectoryAttachmentMetadata(att attachmentRecord) string {
	parts := []string{}
	if trajectoryAttachmentIsImage(att) {
		if att.MediaType != "" {
			parts = append(parts, att.MediaType)
		}
	} else if extension := attachmentdrop.FileExtension(att.Name); extension != "" {
		parts = append(parts, strings.ToUpper(extension))
	}
	if att.BytesKnown || att.Bytes > 0 {
		parts = append(parts, attachmentdrop.FileSizeText(att.Bytes))
	}
	if trajectoryAttachmentIsImage(att) && att.Width > 0 && att.Height > 0 {
		parts = append(parts, fmt.Sprintf("%d × %d", att.Width, att.Height))
	}
	return strings.Join(parts, " · ")
}

func (a *desktop) trajectoryAttachmentsView(c *ui.Context, attachments []attachmentRecord) {
	if len(attachments) == 0 {
		return
	}
	ui.Column(c).FillWidth().MinWidth(0).Gap(8).Label(officialStreamText(c, "附件", "Attachments")).Children(func() {
		imageIndex := 0
		for index, att := range attachments {
			if trajectoryAttachmentIsImage(att) {
				imageIndex++
			}
			att.Name = trajectoryAttachmentName(c, att, imageIndex)
			ui.Row(c.Key(index)).FillWidth().MinWidth(0).Padding(8).Gap(10).AlignItems(ui.Center).
				Border(.5, officialBorderL2(c.Theme().Dark)).Radius(16).Children(func() {
				if trajectoryAttachmentIsImage(att) {
					a.trajectoryImageThumbnail(c, att)
				} else {
					ui.Box(c).Size(48, 48).Shrink(0).Center().Children(func() { fileTypeIcon(c, att.Name, 24) })
				}
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					if trajectoryAttachmentIsImage(att) {
						appText(c, att.Name).FillWidth().FontSize(12).FixedLineHeight(18).SingleLine().Tooltip(att.Name)
					} else {
						// The desktop file action opens the existing document renderer;
						// the official trajectory's filename itself is display-only.
						open := ui.ButtonBase(c).FillWidth().Height(22).Justify(ui.Start).Padding(0).
							Label(officialStreamText(c, "预览附件 · ", "Preview attachment · ") + att.Name).
							Tooltip(att.Name).Cursor(ui.CursorPointer)
						open.Children(func() {
							appText(c, att.Name).Grow(1).MinWidth(0).FontSize(12).FixedLineHeight(18).SingleLine()
						})
						a.mountFileActionMenu(c, open, fileActionSource{Path: att.Path, MediaType: att.MediaType})
						if open.Clicked() {
							a.previewTrajectoryAttachment(c, att)
						}
					}
					if metadata := trajectoryAttachmentMetadata(att); metadata != "" {
						appText(c, metadata).FillWidth().FontSize(11).FixedLineHeight(16).SingleLine().TextColor(c.Theme().TextMuted).Tooltip(metadata)
					}
				})
			})
		}
	})
}

func (a *desktop) trajectoryImageThumbnail(c *ui.Context, att attachmentRecord) {
	if att.Path != "" {
		a.requestImage(att.Path)
		if image := a.images[att.Path]; image != nil && a.imageErrors[att.Path] == "" {
			a.attachmentImageFrameView(c, att, image, 48, 48, attachmentImageThumbnail)
			return
		}
	}
	failed := att.Path == "" || a.imageErrors[att.Path] != ""
	label := officialStreamText(c, "图片加载中", "Loading image")
	if failed {
		label = officialStreamText(c, "图片未能加载，点击重试", "Image could not be loaded. Click to retry")
	}
	button := ui.ButtonBase(c).Size(48, 48).Shrink(0).Padding(2).Radius(16).
		Border(.5, officialBorderL2(c.Theme().Dark)).Background(c.Theme().SurfaceHover).
		Label(label + " · " + att.Name).Tooltip(label).Cursor(ui.CursorPointer)
	button.Children(func() {
		if failed {
			glyph(c, "refresh-outline-regular", 18).TextColor(c.Theme().TextMuted)
		} else {
			ui.Spinner(c).Size(18, 18)
		}
	})
	if button.Clicked() && failed {
		if att.Path == "" {
			a.notice = officialStreamText(c, "附件尚未在当前会话中解析。", "This attachment is not available in the current Session.")
		} else {
			delete(a.imageErrors, att.Path)
			a.requestImage(att.Path)
		}
		c.Invalidate()
	}
}

func (a *desktop) previewTrajectoryAttachment(c *ui.Context, att attachmentRecord) {
	if att.Path == "" {
		a.notice = officialStreamText(c, "附件尚未在当前会话中解析。", "This attachment is not available in the current Session.")
		return
	}
	if !a.openRightbarFileNoContext(att.Path) {
		a.notice = officialStreamText(c, "当前会话未连接文件预览。", "File preview is not connected for this Session.")
	}
	c.Invalidate()
}

// Keep tool content in block order. Image bytes stay in the shared loader,
// while raw attachment references remain available in the inspector's Raw tab.
func (a *desktop) trajectoryToolOutputView(c *ui.Context, message transcriptMessage) {
	tool := message.Tool
	if tool == nil {
		return
	}
	var blocks []json.RawMessage
	if json.Unmarshal(tool.Result, &blocks) != nil {
		a.trajectoryCodeBlock(c, firstNonempty(trajectoryPrettyJSON(tool.Result), tool.Detail), officialText(c, "未捕获结果"))
		return
	}
	attachments := make(map[string][]attachmentRecord)
	for _, att := range message.Attachments {
		key := att.ID + "/" + att.Name
		attachments[key] = append(attachments[key], att)
	}
	hasText := false
	for _, raw := range blocks {
		var block contentBlock
		if json.Unmarshal(raw, &block) == nil && block.Type == "text" && block.Text != "" {
			hasText = true
			break
		}
	}
	if tool.Status == "error" && !hasText && strings.TrimSpace(tool.Detail) != "" {
		a.trajectoryCodeBlock(c, tool.Detail, "")
	}
	for _, raw := range blocks {
		var block contentBlock
		if json.Unmarshal(raw, &block) != nil {
			a.trajectoryCodeBlock(c, trajectoryPrettyJSON(raw), "")
			continue
		}
		if block.Type == "image" || block.Type == "file" {
			att, valid := block.attachment(nil)
			key := att.ID + "/" + att.Name
			if matches := attachments[key]; len(matches) > 0 {
				att = matches[0]
				attachments[key] = matches[1:]
			}
			if valid {
				if block.Type == "image" {
					a.imageAttachmentView(c, att, false)
				} else {
					a.trajectoryAttachmentsView(c, []attachmentRecord{att})
				}
				continue
			}
		}
		text := block.Text
		if block.Type != "text" && block.Type != "reasoning" {
			text = trajectoryPrettyJSON(raw)
		}
		if text != "" {
			a.trajectoryCodeBlock(c, text, "")
		}
	}
}

// The ledger presents durable messages even when a surface replacement kept
// them out of chat. Only this projection copy drops the surface operation;
// inspectors still address the unchanged envelope retained by the ledger.
func trajectoryProjectionRaw(event trajectoryDurableEvent) json.RawMessage {
	switch event.Type {
	case "user/message", "assistant/message", "tool/result":
	default:
		return event.raw
	}
	if len(event.SurfaceOp) == 0 || string(event.SurfaceOp) == `"append"` {
		return event.raw
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal(event.raw, &envelope) != nil {
		return event.raw
	}
	delete(envelope, "surfaceOp")
	raw, err := json.Marshal(envelope)
	if err != nil {
		return event.raw
	}
	return raw
}

// Hidden/replaced messages stay inspectable in the durable ledger, including
// attachments the chat projection deliberately left off its current surface.
func trajectoryDurableAttachments(event trajectoryDurableEvent) []attachmentRecord {
	var wire sessionEvent
	if json.Unmarshal(event.raw, &wire) != nil {
		return nil
	}
	var message wireMessage
	switch event.Type {
	case "user/message":
		_ = json.Unmarshal(event.Data, &message)
	case "assistant/message", "tool/result":
		var data struct{ Message wireMessage }
		_ = json.Unmarshal(event.Data, &data)
		message = data.Message
	case "tool/ptc-dispatch":
		_ = json.Unmarshal(event.Data, &message)
	default:
		return nil
	}
	_, attachments := combineContent(message.Content, wire.AttachmentPaths)
	return attachments
}
