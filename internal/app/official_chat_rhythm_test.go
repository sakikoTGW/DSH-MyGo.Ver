package app

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

func TestChatReadingQuestionActions(t *testing.T) {
	for _, spec := range []struct {
		name   string
		width  int
		text   string
		inline bool
	}{
		{"short", 1150, "预览图会被裁剪吗？", true},
		{"long", 360, strings.Repeat("请检查发布材料，", 8), false},
	} {
		t.Run(spec.name, func(t *testing.T) {
			const answer = "会的，群聊里会显示方形缩略图。"
			a := readingDesktop(t, []dsh.Message{
				{ID: "1", Role: "user", Text: spec.text},
				{ID: "2", Role: "assistant", Text: answer},
			})
			v := readingView(a, spec.width, 720)
			q, shown := v.Find(spec.text)
			reply, found := v.Find(answer)
			if !shown || !found {
				t.Fatal("missing question or reply")
			}
			v.Move(q.X+5, q.Y+5)
			v.Frame()
			readingShot(t, v, "actions-"+spec.name)
			copyButton, ok := v.Find("复制")
			if !ok || copyButton.W < 28 || copyButton.Y+copyButton.H > reply.Y {
				t.Fatalf("copy button %+v encroaches on reply %+v", copyButton, reply)
			}
			if spec.inline {
				if copyButton.X+copyButton.W > q.X-16 || copyButton.Y+copyButton.H < q.Y || copyButton.Y > q.Y+q.H {
					t.Fatalf("short question did not keep actions alongside: %+v %+v", q, copyButton)
				}
			} else if copyButton.Y < q.Y+q.H+10 {
				t.Fatalf("long question did not wrap its actions: %+v %+v", q, copyButton)
			}
			if after, _ := v.Find(answer); after != reply {
				t.Fatalf("hover moved the reply: %+v -> %+v", reply, after)
			}
		})
	}
}

// Exercise the complete reply footer. A plain conversation without turn
// events or stable message IDs has no rating buttons, clock or token totals.
func TestChatReadingTurnRhythm(t *testing.T) {
	const title = "预览图的裁切与留白"
	const question = "发到群里，预览会把图标裁掉吗？"
	const reply = "有可能。群聊里常见的是方形缩略图，左右两边会被裁掉。"
	const followup = "那怎么放比较稳妥？"
	const answer = "把图标和标题都放在中间的正方形里，两侧只延展背景。"
	const detail = "例如导出一张 **1200 × 600** 的封面，先框出中央 600 × 600 的区域，再把图标放进去。"
	at := time.Date(2024, 5, 6, 14, 8, 0, 0, time.Local)
	previousNow := messageClockNow
	messageClockNow = func() time.Time { return at.AddDate(1, 0, 0) }
	t.Cleanup(func() { messageClockNow = previousNow })
	for _, test := range []struct {
		width, height, size int
		scale               float32
		theme               string
	}{
		{1180, 860, 14, 1, "dark"},
		{1180, 860, 15, 1, "dark"},
		{1180, 860, 14, 1.5, "dark"},
		{1180, 860, 16, 1, "light"},
		{420, 800, 14, 1, "dark"},
		{360, 720, 18, 1, "light"},
		{360, 720, 22, 1, "light"},
	} {
		name := fmt.Sprintf("turn-%s-%d-%d-%.0f", test.theme, test.width, test.size, 100*test.scale)
		t.Run(name, func(t *testing.T) {
			resetHoverCardRest()
			resetWorkspaceHoverCardRest()
			a := readingDesktop(t, []dsh.Message{
				{ID: "2", Role: "user", Text: question},
				{ID: "3", Role: "assistant", Text: reply},
				{ID: "6", Role: "user", Text: followup},
				{ID: "7", Role: "assistant", Text: answer + "\n\n" + detail},
			})
			a.sidebarCollapsed, a.welcomeDismissed = test.width < 1024, true
			a.sessionTitle = title
			a.sessions = []dsh.Session{{ID: a.sessionID, Title: title}, {ID: "notes", Title: "整理用户反馈"}, {ID: "log", Title: "撰写更新说明"}}
			a.workspaceSessions[a.project.Path] = a.sessions
			a.settings.models, a.settings.modelsClient, a.settings.modelsLoaded = settingsModelCatalog(t, 1), a.client, true
			a.settings.presetsLoaded = true
			a.settings.presets = []agentPresetView{{ID: "standard", IsDefault: true, Name: "标准模式"}}
			a.settings.theme = test.theme
			a.settings.drafts = map[string]map[string]any{"ui-chat": {"performanceUsage": "detailed"}, "ui-theme": {"fontSize": float64(test.size)}}
			for i := 0; i < 2; i++ {
				seq := int64(4*i + 1)
				stamp := at.Add(time.Duration(i) * time.Minute)
				event := func(kind string, offset int64, data string) {
					applyStreamEvent(t, &a.sessionMeta, streamEventFrame(t, kind, seq+offset, stamp.Add(time.Duration(offset)*time.Second).UnixMilli(), data))
				}
				event("turn/start", 0, fmt.Sprintf(`{"turn":%d}`, i+1))
				event("user/message", 1, fmt.Sprintf(`{"source":{"kind":"user"},"content":[{"type":"text","text":%q}]}`, a.transcript.rows[2*i].Text))
				event("assistant/message", 2, fmt.Sprintf(`{"turn":%d,"step":1,"usage":{"inputTokens":9500,"outputTokens":500,"totalTokens":16300,"cacheReadTokens":6300},"message":{"role":"assistant","source":{"provider":"deepseek","model":"flash"},"content":[{"type":"text","text":%q}]}}`, i+1, a.transcript.rows[2*i+1].Text))
				event("turn/end", 3, fmt.Sprintf(`{"turn":%d,"reason":{"kind":"stop"}}`, i+1))
				message := a.transcript.rows[2*i+1]
				message.MessageID = fmt.Sprintf("reply-%d", i)
				a.transcript.upsert(message)
			}
			a.sessionMeta.PermissionPreset = "workspace-write"
			a.sessionMeta.AgentPreset = "standard"
			view := ui.NewTester(a.view, test.width, test.height)
			view.SetLocale("zh-CN")
			view.SetScale(test.scale)
			defer func() { a.settings.theme = "dark"; view.Frame() }()
			view.Frame()
			view.Frame()
			readingShot(t, view, name)
			var rating, usage, clock ui.Rect
			for _, node := range view.AccessAll() {
				switch node.Name {
				case "好的回答":
					rating = node.Bounds
				case "本轮用量":
					usage = node.Bounds
				case "2024年5月6日 14:09":
					clock = node.Bounds
				}
			}
			if rating.W == 0 || usage.W == 0 || clock.W == 0 {
				t.Fatalf("incomplete controls: rating=%+v usage=%+v clock=%+v texts=%v", rating, usage, clock, view.Texts())
			}
			t.Logf("rating=%+v usage=%+v clock=%+v", rating, usage, clock)
			center := func(r ui.Rect) float32 { return r.Y + r.H/2 }
			if clock.X+clock.W > float32(test.width)-chatSideGutter+1 || usage.X+usage.W > clock.X {
				t.Errorf("reply metadata exceeds the viewport")
			}
			if rating.H != float32(test.size+14) || usage.H != rating.H || clock.H != float32(test.size+10) {
				t.Errorf("action row does not follow content size %d", test.size)
			}
			if test.width == 360 && test.size == 18 && !view.HasText("16.3K tok") {
				t.Error("the full token count fits when the prefix is omitted")
			}
			if math.Abs(float64(center(usage)-center(clock))) > 1 || test.width >= 1024 && math.Abs(float64(center(rating)-center(usage))) > 1 {
				t.Errorf("control and text centers disagree")
			}
			if test.width < 540 {
				if usage.Y < rating.Y+rating.H {
					t.Error("narrow metadata must clear the preceding controls")
				}
				view.ClickAt(usage.X+usage.W/2, center(usage))
				view.Frame()
				if !view.HasText("16,300 tok") {
					t.Error("narrow usage control did not open the exact token total")
				}
			}
		})
	}
}
