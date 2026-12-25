package app

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func trajectoryAttachmentFixture(t *testing.T) (imageBlock, fileBlock map[string]any, paths map[string]string) {
	t.Helper()
	root := t.TempDir()
	picture := image.NewRGBA(image.Rect(0, 0, 800, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 800; x++ {
			picture.SetRGBA(x, y, color.RGBA{uint8(x / 4), uint8(y / 2), 180, 255})
		}
	}
	path := filepath.Join(root, "diagram.png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, picture); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	filePath := filepath.Join(root, "记录.txt")
	text := "Attachment original bytes: 轨迹文件预览。"
	if err := os.WriteFile(filePath, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return map[string]any{"type": "image", "attachment": map[string]any{
		"attachmentId": "image-one", "name": "diagram.png", "mediaType": "image/png", "width": 800, "height": 400, "bytes": info.Size(),
	}}, map[string]any{"type": "file", "attachment": map[string]any{
		"attachmentId": "file-one", "name": "记录.txt", "bytes": len([]byte(text)),
	}}, map[string]string{"image-one/diagram.png": path, "file-one/记录.txt": filePath}
}

func trajectoryAttachmentDesktop(t *testing.T) *desktop {
	t.Helper()
	a := &desktop{sessionID: "attachment-session", activeTab: "trajectory", stateDir: t.TempDir()}
	a.settings.developerTools = true
	return a
}

func trajectoryApplyAttachmentEvent(t *testing.T, a *desktop, event any) {
	t.Helper()
	raw, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	a.applyTrajectoryEvent(raw)
	a.transcript.applyHistory(dsh.Message{Raw: raw})
}

func trajectoryAttachmentTestView(a *desktop, dark bool) *ui.Tester {
	view := ui.NewTester(func(c *ui.Context) {
		if dark {
			c.SetTheme(workbenchTheme)
		} else {
			c.SetTheme(ui.LightTheme())
		}
		ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).MinHeight(0).Children(func() { a.trajectoryView(c) })
			if tab := a.rightbarCurrentTab(); tab != nil && tab.kind == "text" && tab.resource != "" {
				ui.Column(c).Width(420).MinHeight(0).Children(func() { documentPreviewBody(a, c) })
			}
		})
	}, 1280, 800)
	view.SetLocale("zh-CN")
	view.Frame()
	return view
}

func saveTrajectoryAttachmentEvidence(t *testing.T, view *ui.Tester, name string) {
	t.Helper()
	root := os.Getenv("DSH_MYGO_TRAJECTORY_ATTACHMENT_EVIDENCE")
	if root == "" {
		return
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(root, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, view.Image()); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTrajectoryAttachmentHistoryThumbnailAndLightbox(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) {
			imageBlock, fileBlock, paths := trajectoryAttachmentFixture(t)
			a := trajectoryAttachmentDesktop(t)
			trajectoryApplyAttachmentEvent(t, a, map[string]any{
				"seq": 1, "time": 1700000000000, "type": "user/message", "nativeAttachmentPaths": paths,
				"data": map[string]any{"source": map[string]any{"kind": "user"}, "content": []any{
					map[string]any{"type": "text", "text": "请查看附件"}, imageBlock, fileBlock, imageBlock,
				}},
			})
			view := trajectoryAttachmentTestView(a, dark)
			if _, ok := view.AccessByRole(ui.RoleButton, "查看图片 · diagram.png"); ok {
				t.Fatal("the ledger must keep its text-only summary until an event is selected")
			}
			saveTrajectoryAttachmentEvidence(t, view, name+"-ledger")
			if err := view.Click("请查看附件"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			var thumbnails []ui.Rect
			for _, item := range view.AccessAll() {
				if item.Role == ui.RoleButton && item.Name == "查看图片 · diagram.png" {
					thumbnails = append(thumbnails, item.Bounds)
				}
			}
			if len(thumbnails) != 2 {
				t.Fatalf("duplicate source attachments must remain in order; got %d image buttons: %v", len(thumbnails), view.AccessAll())
			}
			for _, bounds := range thumbnails {
				if bounds.W != 48 || bounds.H != 48 || bounds.X < 0 || bounds.X+bounds.W > 1280 {
					t.Fatalf("message thumbnail = %+v, want a contained 48px frame inside the pane", bounds)
				}
			}
			fileButton, ok := view.AccessByRole(ui.RoleButton, "预览附件 · 记录.txt")
			if !ok || fileButton.Bounds.Y <= thumbnails[0].Y || fileButton.Bounds.Y >= thumbnails[1].Y {
				t.Fatalf("attachment source order was lost: images=%v file=%+v", thumbnails, fileButton)
			}
			if !view.HasText("800 × 400") || !view.HasText("image/png") || !view.HasText("TXT · ") {
				t.Fatalf("recorded metadata is missing: %v", view.Texts())
			}
			saveTrajectoryAttachmentEvidence(t, view, name+"-attachments")
			if err := view.Click("查看图片 · diagram.png"); err != nil {
				t.Fatal(err)
			}
			if !view.HasText("图片预览") || !view.HasText("800x400px") {
				t.Fatalf("thumbnail did not open the original image: %v", view.Texts())
			}
			saveTrajectoryAttachmentEvidence(t, view, name+"-lightbox")
			if err := view.Click("原始尺寸"); err != nil {
				t.Fatal(err)
			}
			if !view.HasText("适应窗口") {
				t.Fatal("actual-size toggle did not change its action")
			}
			view.Key(0, ui.KeyEscape)
			if view.HasText("800x400px") {
				t.Fatal("Escape left the image lightbox open")
			}
		})
	}
}

func TestTrajectoryAttachmentFilePreviewReadsOriginal(t *testing.T) {
	_, fileBlock, paths := trajectoryAttachmentFixture(t)
	a := trajectoryAttachmentDesktop(t)
	a.project.Path = t.TempDir() // Session attachments live outside the workspace.
	trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 1, "type": "user/message", "nativeAttachmentPaths": paths,
		"data": map[string]any{"source": map[string]any{"kind": "user"}, "content": []any{fileBlock}}})
	view := trajectoryAttachmentTestView(a, true)
	if err := view.Click("记录.txt"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if err := view.Click("预览附件 · 记录.txt"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("Attachment original bytes: 轨迹文件预览。") {
		t.Fatalf("file action did not render the original attachment: notice=%q texts=%v", a.notice, view.Texts())
	}
	saveTrajectoryAttachmentEvidence(t, view, "file-preview")
}

func TestTrajectoryAttachmentSearchFindsFileOnlyMessage(t *testing.T) {
	_, fileBlock, paths := trajectoryAttachmentFixture(t)
	a := trajectoryAttachmentDesktop(t)
	trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 1, "type": "user/message", "nativeAttachmentPaths": paths,
		"data": map[string]any{"source": map[string]any{"kind": "user"}, "content": []any{fileBlock}}})
	trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 2, "type": "user/message",
		"data": map[string]any{"source": map[string]any{"kind": "user"}, "content": []any{map[string]any{"type": "text", "text": "另一个消息"}}}})
	view := trajectoryAttachmentTestView(a, true)
	field, ok := view.AccessByRole(ui.RoleTextField, "搜索轨迹")
	if !ok {
		t.Fatal("trajectory search field is missing")
	}
	view.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
	view.Type("记录.TXT")
	if !view.HasText("记录.txt") || view.HasText("另一个消息") || view.HasText("无结果") {
		t.Fatalf("attachment filename search failed: %v", view.Texts())
	}
}

func TestTrajectoryAttachmentStreamAndSnapshotCommit(t *testing.T) {
	for _, snapshot := range []bool{false, true} {
		name := "live"
		if snapshot {
			name = "snapshot"
		}
		t.Run(name, func(t *testing.T) {
			imageBlock, _, paths := trajectoryAttachmentFixture(t)
			a := trajectoryAttachmentDesktop(t)
			chunk := map[string]any{"type": "block-end", "index": 0, "block": imageBlock}
			if snapshot {
				a.transcript.applySnapshot(toolCardJSON(t, map[string]any{"assistantStream": map[string]any{
					"revision": 2, "activeAttempt": map[string]any{"attemptId": "a1", "turn": 1, "step": 1, "nextIndex": 1,
						"stream": []any{map[string]any{"type": "block-end", "chunk": chunk, "nativeAttachmentPaths": paths}}},
				}}))
			} else {
				a.transcript.applyEvent(dsh.Event{Type: "assistant-stream", Raw: toolCardJSON(t, map[string]any{
					"type": "start", "revision": 1, "attemptId": "a1", "turn": 1, "step": 1,
				})})
				a.transcript.applyEvent(dsh.Event{Type: "assistant-stream", Raw: toolCardJSON(t, map[string]any{
					"type": "chunk", "revision": 2, "index": 0, "attemptId": "a1", "chunk": chunk, "nativeAttachmentPaths": paths,
				})})
			}
			view := trajectoryAttachmentTestView(a, true)
			if err := view.Click("diagram.png"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			if _, ok := view.AccessByRole(ui.RoleButton, "查看图片 · diagram.png"); !ok {
				t.Fatalf("%s attachment is absent from the inspector: %v", name, view.Texts())
			}
			saveTrajectoryAttachmentEvidence(t, view, name+"-attachment")
			trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 11, "type": "assistant/message", "nativeAttachmentPaths": paths,
				"data": map[string]any{"turn": 1, "step": 1, "message": map[string]any{"id": "m1", "content": []any{imageBlock}}}})
			view.Frame()
			events := a.trajectorySourceEvents()
			if len(events) != 1 || events[0].message.Live || len(events[0].message.Attachments) != 1 {
				t.Fatalf("%s settlement duplicated/lost the attachment: %+v", name, events)
			}
			if err := view.Click("diagram.png"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			if err := view.Click("查看图片 · diagram.png"); err != nil {
				t.Fatalf("committed attachment no longer opens: %v", err)
			}
			if !view.HasText("800x400px") {
				t.Fatal("committed attachment lost the original bytes")
			}
		})
	}
}

func TestTrajectoryAttachmentToolResultAndNestedDispatch(t *testing.T) {
	for _, nested := range []bool{false, true} {
		name := "tool"
		if nested {
			name = "nested-tool"
		}
		t.Run(name, func(t *testing.T) {
			imageBlock, _, paths := trajectoryAttachmentFixture(t)
			a := trajectoryAttachmentDesktop(t)
			if nested {
				trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 1, "type": "tool/ptc-dispatch-start", "data": map[string]any{
					"rootCallId": "root", "parentCallId": "root", "subCallId": "child", "name": "read_image", "arguments": map[string]any{"file_path": "diagram.png"},
				}})
				trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 2, "type": "tool/ptc-dispatch", "nativeAttachmentPaths": paths,
					"data": map[string]any{"rootCallId": "root", "parentCallId": "root", "subCallId": "child", "name": "read_image", "arguments": map[string]any{"file_path": "diagram.png"}, "content": []any{imageBlock}}})
			} else {
				trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 1, "type": "tool/call", "data": map[string]any{"callId": "c1", "name": "read_image", "arguments": `{"file_path":"diagram.png"}`}})
				trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 2, "type": "tool/result", "nativeAttachmentPaths": paths,
					"data": map[string]any{"message": map[string]any{"toolCallId": "c1", "content": []any{imageBlock}}}})
			}
			events := a.trajectorySourceEvents()
			if len(events) != 1 || events[0].message.Tool == nil || len(events[0].raw) != 2 {
				t.Fatalf("tool events duplicated their attachment result: %+v", events)
			}
			view := trajectoryAttachmentTestView(a, true)
			if err := view.Click("read_image"); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			button, ok := view.AccessByRole(ui.RoleButton, "查看图片 · diagram.png")
			if !ok || button.Bounds.W != 240 || button.Bounds.H != 120 {
				t.Fatalf("tool image should keep the official 240px single-image frame: %+v, texts=%v", button, view.Texts())
			}
			saveTrajectoryAttachmentEvidence(t, view, name+"-attachment")
			if err := view.Click("查看图片 · diagram.png"); err != nil {
				t.Fatal(err)
			}
			if !view.HasText("800x400px") {
				t.Fatal("tool image did not open the original")
			}
		})
	}
}

func TestTrajectoryAttachmentFailureRetryAndUnknownMetadata(t *testing.T) {
	imageBlock, _, paths := trajectoryAttachmentFixture(t)
	a := trajectoryAttachmentDesktop(t)
	path := paths["image-one/diagram.png"]
	// A corrupt original exercises the real decoder and the user retry action.
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 1, "type": "user/message", "nativeAttachmentPaths": paths,
		"data": map[string]any{"source": map[string]any{"kind": "user"}, "content": []any{imageBlock,
			map[string]any{"type": "file", "attachment": map[string]any{"attachmentId": "unknown", "name": "unknown.txt"}},
			map[string]any{"type": "image", "attachment": map[string]any{"attachmentId": "remote", "name": "unavailable.png", "mediaType": "image/png"}},
		}}})
	view := trajectoryAttachmentTestView(a, true)
	if err := view.Click("用户消息"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	retry := "图片未能加载，点击重试 · diagram.png"
	button, ok := view.AccessByRole(ui.RoleButton, retry)
	if !ok || button.Bounds.W != 48 || button.Bounds.H != 48 {
		t.Fatalf("broken image lost its bounded retry: %+v, texts=%v", button, view.Texts())
	}
	for _, text := range view.Texts() {
		if strings.Contains(text, "0B") || strings.Contains(text, "0 × 0") {
			t.Fatalf("unknown attachment metadata was fabricated: %v", view.Texts())
		}
	}
	saveTrajectoryAttachmentEvidence(t, view, "failure-and-unavailable")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := view.Click(retry); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleButton, "查看图片 · diagram.png"); !ok {
		t.Fatalf("retry did not reload the repaired original: %v", view.Texts())
	}
	if err := view.Click("预览附件 · unknown.txt"); err != nil {
		t.Fatal(err)
	}
	if a.notice != "附件尚未在当前会话中解析。" {
		t.Fatalf("unresolved file did not report the missing source: %q", a.notice)
	}
}

func TestTrajectoryAttachmentLoadingStaysBoundedUntilDecoded(t *testing.T) {
	imageBlock, _, paths := trajectoryAttachmentFixture(t)
	a := trajectoryAttachmentDesktop(t)
	path := paths["image-one/diagram.png"]
	// The presentation starts while the existing image loader owns a read.
	a.imagePending = map[string]bool{path: true}
	trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 1, "type": "user/message", "nativeAttachmentPaths": paths,
		"data": map[string]any{"source": map[string]any{"kind": "user"}, "content": []any{imageBlock}}})
	view := trajectoryAttachmentTestView(a, true)
	if err := view.Click("diagram.png"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	loading := "图片加载中 · diagram.png"
	button, ok := view.AccessByRole(ui.RoleButton, loading)
	if !ok || button.Bounds.W != 48 || button.Bounds.H != 48 {
		t.Fatalf("pending thumbnail must stay 48px: %+v", button)
	}
	if err := view.Click(loading); err != nil {
		t.Fatal(err)
	}
	if view.HasText("原始尺寸") {
		t.Fatal("a pending thumbnail opened a lightbox without image bytes")
	}
	saveTrajectoryAttachmentEvidence(t, view, "loading-thumbnail")
	delete(a.imagePending, path)
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleButton, "查看图片 · diagram.png"); !ok {
		t.Fatal("loaded original did not replace its loading frame")
	}
}

func TestTrajectoryAttachmentToolFilePreviewAndErrorText(t *testing.T) {
	_, fileBlock, paths := trajectoryAttachmentFixture(t)
	a := trajectoryAttachmentDesktop(t)
	a.project.Path = t.TempDir()
	trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 1, "type": "tool/call",
		"data": map[string]any{"callId": "file-result", "name": "export_report", "arguments": `{}`}})
	trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 2, "type": "tool/result", "nativeAttachmentPaths": paths,
		"data": map[string]any{"message": map[string]any{"toolCallId": "file-result", "isError": true,
			"content": []any{map[string]any{"type": "text", "text": "导出失败，保留部分记录"}, fileBlock}}}})
	view := trajectoryAttachmentTestView(a, true)
	if err := view.Click("export_report"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleButton, "预览附件 · 记录.txt"); !ok {
		t.Fatalf("tool file result lost its preview action: %v", view.Texts())
	}
	if err := view.Click("预览附件 · 记录.txt"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("Attachment original bytes: 轨迹文件预览。") {
		t.Fatalf("tool file preview did not read original bytes: %v", view.Texts())
	}
	saveTrajectoryAttachmentEvidence(t, view, "tool-file-preview")
}

func TestTrajectoryAttachmentToolTallImageKeepsTopOfCrop(t *testing.T) {
	a := trajectoryAttachmentDesktop(t)
	picture := image.NewRGBA(image.Rect(0, 0, 100, 1000))
	for y := 0; y < 1000; y++ {
		for x := 0; x < 100; x++ {
			pixel := color.RGBA{R: 250, A: 255}
			if y >= 250 {
				pixel = color.RGBA{B: 250, A: 255}
			}
			picture.SetRGBA(x, y, pixel)
		}
	}
	path := filepath.Join(t.TempDir(), "tall.png")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, picture); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	message := transcriptMessage{Tool: &toolRecord{Result: toolCardJSON(t, []any{map[string]any{"type": "image", "attachment": map[string]any{
		"attachmentId": "tall", "name": "tall.png", "mediaType": "image/png", "width": 100, "height": 1000,
	}}})}, Attachments: []attachmentRecord{{ID: "tall", Type: "image", Name: "tall.png", MediaType: "image/png", Path: path}}}
	view := ui.NewTester(func(c *ui.Context) { a.trajectoryToolOutputView(c, message) }, 640, 480)
	button, ok := view.AccessByRole(ui.RoleButton, "查看图片 · tall.png")
	if !ok || button.Bounds.W != 60 || button.Bounds.H != 240 {
		t.Fatalf("tall image frame lost the official clamped aspect ratio: %+v", button)
	}
	pixel := view.Image().RGBAAt(int(button.Bounds.X+30), int(button.Bounds.Y+100))
	if pixel.R < 200 || pixel.B > 10 {
		t.Fatalf("tall image preview did not preserve its top crop: %v", pixel)
	}
	if err := view.Click("查看图片 · tall.png"); err != nil {
		t.Fatal(err)
	}
	if !view.HasText("100x1000px") {
		t.Fatal("the clamped thumbnail lost the full original image")
	}
}

func TestTrajectoryAttachmentHiddenMessageAndToolResultKeepEachAttachment(t *testing.T) {
	for _, toolResult := range []bool{false, true} {
		name := "assistant-with-call"
		if toolResult {
			name = "tool-result"
		}
		t.Run(name, func(t *testing.T) {
			imageBlock, _, paths := trajectoryAttachmentFixture(t)
			a := trajectoryAttachmentDesktop(t)
			if toolResult {
				trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 1, "type": "tool/call", "data": map[string]any{"callId": "hidden-call", "name": "read_image", "arguments": `{}`}})
				trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 2, "type": "tool/result", "surfaceOp": map[string]any{"op": "replace", "startSeq": 1, "endSeq": 1}, "nativeAttachmentPaths": paths,
					"data": map[string]any{"message": map[string]any{"toolCallId": "hidden-call", "content": []any{imageBlock}}}})
			} else {
				trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 1, "type": "assistant/message", "surfaceOp": "replace", "nativeAttachmentPaths": paths,
					"data": map[string]any{"message": map[string]any{"id": "hidden", "content": []any{imageBlock,
						map[string]any{"type": "tool-call", "id": "hidden-call", "name": "read_image", "arguments": `{}`}}}}})
				trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 2, "type": "tool/call", "data": map[string]any{"callId": "hidden-call", "name": "read_image", "arguments": `{}`}})
			}
			count := 0
			for _, event := range a.trajectorySourceEvents() {
				count += len(event.message.Attachments)
			}
			if count != 1 {
				t.Fatalf("hidden attachment must occur once despite raw tool association; got %d", count)
			}
			view := trajectoryAttachmentTestView(a, true)
			label := "助手消息"
			if toolResult {
				label = "read_image"
			}
			if err := view.Click(label); err != nil {
				t.Fatal(err)
			}
			view.Frame()
			if _, ok := view.AccessByRole(ui.RoleButton, "查看图片 · diagram.png"); !ok {
				t.Fatalf("hidden %s attachment not rendered: %v", name, view.Texts())
			}
			events := a.trajectoryDurableEvents()
			target := events[0]
			if toolResult {
				target = events[1]
			}
			if !strings.Contains(string(target.raw), `"surfaceOp"`) {
				t.Fatal("trajectory projection rewrote the retained durable envelope")
			}
		})
	}
}

func TestTrajectoryAttachmentReplacedHistoryIsInspectable(t *testing.T) {
	imageBlock, _, paths := trajectoryAttachmentFixture(t)
	a := trajectoryAttachmentDesktop(t)
	trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 1, "type": "assistant/message", "surfaceOp": "replace", "nativeAttachmentPaths": paths,
		"data": map[string]any{"message": map[string]any{"id": "hidden", "content": []any{imageBlock}}}})
	view := trajectoryAttachmentTestView(a, true)
	if err := view.Click("diagram.png"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if _, ok := view.AccessByRole(ui.RoleButton, "查看图片 · diagram.png"); !ok {
		t.Fatalf("replaced durable message lost its attachment: %v", view.Texts())
	}
}
