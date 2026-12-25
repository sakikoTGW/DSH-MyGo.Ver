package app

import (
	"image/png"
	"os"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestNewNodePreview renders the nodes this batch added into one PNG for visual
// inspection. It skips unless MYGO_NODE_PREVIEW names the output.
func TestNewNodePreview(t *testing.T) {
	out := os.Getenv("MYGO_NODE_PREVIEW")
	if out == "" {
		t.Skip("set MYGO_NODE_PREVIEW to write a preview PNG")
	}
	a := &desktop{}
	count, tokens := 3, 900
	img := ui.Render(func(c *ui.Context) {
		ui.Column(c).FillWidth().Padding(16).Gap(10).Children(func() {
			a.compactionView(c, transcriptMessage{ID: "compaction:c1", Compaction: &compactionRecord{
				ID: "c1", Summary: "## 摘要\n\n用户在做前端对齐。", ShadowedCount: &count, ShadowedTokens: &tokens,
			}})
			a.modelRetryView(c, transcriptMessage{ID: "retry:r1", Retry: &retryRecord{
				ID: "r1", Turn: 1, Step: 1, Current: 0,
				Attempts: []retryAttempt{{Retry: 1, MaxRetries: 3, DelayMs: 5000, FailureMessage: "上游 502", FailureCode: "AUTH", State: "scheduled"}},
			}})
			a.systemPromptView(c, transcriptMessage{ID: "system:5", System: &systemPromptRecord{
				Turn: 1, Step: 1, Text: "你是 DSH 的助手，先读 AGENTS.md。",
			}})
			a.contextInjectionView(c, transcriptMessage{ID: "context:6", Context: &contextMessageRecord{
				Kind: "agent-instructions", Text: "工作区规则：先跑测试再交付。",
			}})
			a.contextInjectionView(c, transcriptMessage{ID: "context:7", Context: &contextMessageRecord{
				Kind: "session-reference", Text: "上一轮会话要点……",
			}})
		})
	}, 640, 400, 2)
	file, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
}
