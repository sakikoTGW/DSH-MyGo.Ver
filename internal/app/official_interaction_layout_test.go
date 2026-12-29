package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestComposerDecisionLayout(t *testing.T) {
	for _, spec := range []struct {
		width, height, font int
		theme               string
		longDraft           bool
	}{
		{520, 600, 14, "light", false},
		{520, 600, 22, "dark", true},
		{360, 600, 14, "light", true},
		{1280, 820, 14, "dark", false},
	} {
		for _, kind := range []string{"question", "approval"} {
			name := fmt.Sprintf("%s-%d-%s", kind, spec.width, spec.theme)
			t.Run(name, func(t *testing.T) {
				a := readingDesktop(t, []dsh.Message{
					{ID: "1", Role: "user", Text: "帮我把这周的改动整理成一份发布说明。"},
					{ID: "2", Role: "assistant", Text: "这周主要改进了会话搜索和文件预览。"},
				})
				a.welcomeDismissed = true
				a.sidebarCollapsed = spec.width < 720
				a.settings.theme = spec.theme
				a.settings.drafts = map[string]map[string]any{"ui-chat": {"performanceUsage": "detailed"}, "ui-theme": {"fontSize": float64(spec.font)}}
				a.sessionMeta.Activity = &sessionActivity{Turns: 5, Steps: 22, DecodeMs: 1000, DecodeTokens: 151}
				a.sessionMeta.Usage = &sessionUsage{UncachedInputTokens: 80000, CacheReadTokens: 920000, OutputTokens: 75000}
				a.running[a.sessionID] = true
				var draft string
				if spec.longDraft {
					draft = strings.Repeat("请把对用户的影响放到前面。\n", 30)
					a.setComposerDraftText(draft)
				}
				p := &interaction{ID: "question", Label: "DSH 等待你的回答"}
				action := "跳过"
				if kind == "question" {
					const questions = `[{"id":"audience","header":"读者","question":"这份发布说明主要写给谁？","options":[
						{"label":"普通用户（推荐）","description":"先讲哪里更方便了，再说怎么用。"},
						{"label":"开发者","description":"保留接口改动和兼容性说明。"},
						{"label":"两者都需要","description":"把技术细节放在最后。"}
					]},{"id":"length","question":"需要简短版吗？"}]`
					if err := json.Unmarshal([]byte(questions), &p.Questions); err != nil {
						t.Fatal(err)
					}
				} else {
					p = &interaction{ID: "call-1", Label: "DSH 请求授权 · pwsh", ToolName: "pwsh",
						Text:    strings.Repeat("需要读取工作区外的上一版发布说明，用于对比这次的改动。", 40),
						Choices: []interactionChoice{{"rejected", "拒绝"}, {"allowed-once", "允许一次"}}}
					action = "允许一次"
				}
				a.pending = map[string]*interaction{a.sessionID: p}
				v := ui.NewTester(a.view, spec.width, spec.height)
				v.SetLocale("zh-CN")
				v.Frame()
				v.Frame()
				v.Frame()
				readingShot(t, v, name)
				button, ok := v.Find(action)
				editor, mounted := v.Find("消息")
				stop, running := v.Find("中断当前会话")
				if !ok || !mounted || !running || button.H < 28 || editor.H < composerDraftMinHeight ||
					button.Y+button.H > editor.Y || editor.Y+editor.H > stop.Y ||
					stop.W < composerControlSize || stop.H < composerControlSize ||
					stop.Y+stop.H > float32(spec.height) || stop.X+stop.W > float32(spec.width) {
					t.Fatalf("decision %v=%+v editor %v=%+v stop %v=%+v", ok, button, mounted, editor, running, stop)
				}
				v.Scroll(editor.X+editor.W/2, button.Y-50, 0, 10000)
				v.Frame()
				if after, ok := v.Find(action); !ok || after != button {
					t.Fatalf("decision moved on scroll: %+v -> %+v", button, after)
				}
				if kind == "question" {
					if custom, ok := v.Find("补充回答"); !ok || custom.H < 52 || custom.Y+custom.H > button.Y {
						t.Fatalf("custom answer unreachable: %+v, button %+v", custom, button)
					}
				}
				delete(a.pending, a.sessionID)
				v.Frame()
				v.Frame()
				if after, ok := v.Find("消息"); !ok || spec.longDraft && after.H <= editor.H {
					t.Fatalf("editor did not recover on close: %+v -> %+v", editor, after)
				}
				if got := a.composerDraftText(); got != draft {
					t.Errorf("draft changed: got %d bytes, want %d", len(got), len(draft))
				}
			})
		}
	}
}
