package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTrajectoryAttachmentToolMissingPathShowsFailure(t *testing.T) {
	imageBlock, _, _ := trajectoryAttachmentFixture(t)
	a := trajectoryAttachmentDesktop(t)
	trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 1, "type": "tool/call", "data": map[string]any{"callId": "missing-image", "name": "read_image", "arguments": `{}`}})
	trajectoryApplyAttachmentEvent(t, a, map[string]any{"seq": 2, "type": "tool/result",
		"data": map[string]any{"message": map[string]any{"toolCallId": "missing-image", "content": []any{imageBlock}}}})
	view := trajectoryAttachmentTestView(a, true)
	if err := view.Click("read_image"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	button, ok := view.AccessByRole(ui.RoleButton, "图片未能加载，点击重试")
	if !ok || button.Bounds.W != 240 || button.Bounds.H != 120 || view.HasText("加载中") {
		t.Fatalf("missing source must report failure in the tool image frame: button=%+v texts=%v", button, view.Texts())
	}
	if err := view.Click("图片未能加载，点击重试"); err != nil {
		t.Fatal(err)
	}
	if a.notice != "附件尚未在当前会话中解析。" {
		t.Fatalf("retry without an original should identify the missing source: %q", a.notice)
	}
	saveTrajectoryAttachmentEvidence(t, view, "tool-missing-path")
}
