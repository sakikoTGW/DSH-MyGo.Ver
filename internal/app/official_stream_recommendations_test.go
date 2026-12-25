package app

// 官方：packages/client/ui-action-cards/src/client/mount.ts:42-53 —— 推荐卡片以
// `conversation.chat.turnTail` 列表席位的一项注册；该席位由 ui-chat 的 turn-tail
// 节点在轮次结束后渲染（ui-chat/src/client/chat/TurnTailNodeView.tsx:49）。
// 官方：.../Card.tsx:97-102 —— 只有轮次已结束（turn.end 存在）且 turn-tail 的
// closing 回答非空时才画卡片；.../Card.tsx:88-90 + mount.ts:54-56 —— 回答里的
// action-card 围栏不显示；interaction/action-cards/src/projection.ts:101,113,118 ——
// subagent 会话、被中断的回答不出卡，同一轮只承认第一张。
//
// 本文件守「尾部出现条件」这一层：接线在 official_stream_turn.go 的 turnTailView
// （:306-330，卡片调用在 :324），卡片本身的渲染在 official_action_cards.go /
// official_creation_cards.go / official_plugin_recommendations.go。
//
// internal/recommendations 目前不被任何根层代码引用，这是有意的：Host 的
// actionCards/act、pluginRecommendations/describe 与 action-cards/decision 在本构建的
// 桥接层都不可达（ops/gaps.md P7/P12/P13），接上包也不会多出任何用户可见行为。所以
// 下面的断言只覆盖本构建能证明的部分：出现条件、数量、围栏不外露、点击不写 draft 也
// 不发消息；点击后的失败文案是本构建对不可达 Host 路由的官方失败呈现（unavailable），
// 不是对官方成功路径的替代。

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// recommendationTailAnswer is a closing answer carrying one creation card.
// The brief and slot are the minimum details the card body accepts
// (ui-creation-recommendations/src/client/Card.tsx:18-23).
func recommendationTailAnswer(prose, title string) string {
	return prose + "\n\n```action-card\n" +
		`{"action":"create_personalized_page","title":"` + title +
		`","brief":"把任务看板加到右侧栏","details":{"slot":"sidebar-right"}}` +
		"\n```"
}

// recommendationPluginAnswer is a closing answer carrying one plugin card, the
// other admitted kind. A Turn admits at most one card across both kinds, so it
// competes with a creation card of the same Turn.
func recommendationPluginAnswer(prose, title string) string {
	return prose + "\n\n```action-card\n" +
		`{"action":"enable_official_plugin","title":"` + title +
		`","brief":"需要联网查资料","details":{"name":"dsh-tool-web-search"}}` +
		"\n```"
}

// recommendationTailDesktop builds a Session whose transcript carries rows and
// whose Turn facts live in meta, the state the window draws.
func recommendationTailDesktop(rows []transcriptMessage, meta sessionMeta) *desktop {
	a := &desktop{}
	a.transcript.rows = rows
	a.sessionMeta = meta
	return a
}

// recommendationTailView draws the conversation flow, the way the window does.
func recommendationTailView(a *desktop) *ui.Tester {
	return ui.NewTester(func(c *ui.Context) { c.SetTheme(workbenchTheme); a.timelineView(c) }, 900, 900)
}

// resetRecommendationTailDrafts clears the frame's per-card state before and
// after a test: actionCardDrafts is package state in official_action_cards.go,
// so one test's picker or notice choice would otherwise reach the next.
func resetRecommendationTailDrafts(t *testing.T) {
	t.Helper()
	actionCardDrafts = map[string]*actionCardDraft{}
	t.Cleanup(func() { actionCardDrafts = map[string]*actionCardDraft{} })
}

// recommendationTailCount is how many labels show exactly text.
func recommendationTailCount(view *ui.Tester, text string) int {
	count := 0
	for _, label := range view.Texts() {
		if label == text {
			count++
		}
	}
	return count
}

// TestRecommendationTailRequiresAClosedTurnWithClosingAnswer checks the tail
// activation conditions: no Session draws no card, a running Turn has no tail
// yet, a subagent Session and an interrupted answer offer none (projection.ts:101,
// :113), and a Turn that ended with a closing answer draws the card under that
// answer (Card.tsx:97-102).
func TestRecommendationTailRequiresAClosedTurnWithClosingAnswer(t *testing.T) {
	resetRecommendationTailDrafts(t)
	answer := recommendationTailAnswer("已经整理好。", "新增个性化页面")
	rows := []transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "做一个页面"},
		{ID: "3", Role: "assistant", Kind: "text", Text: answer},
	}
	closed := sessionMeta{
		messageTurns: map[int64]int{1: 1, 3: 1},
		turnStarts:   map[int]int64{1: 1_000},
		turnEnds:     map[int]int64{1: 9_000},
	}

	t.Run("no session", func(t *testing.T) {
		view := recommendationTailView(recommendationTailDesktop(nil, sessionMeta{}))
		view.Frame()
		if view.HasText("个性化页面") || view.HasText("暂不需要") {
			t.Fatalf("an empty conversation drew a recommendation card: %v", view.Texts())
		}
	})

	t.Run("turn still open", func(t *testing.T) {
		open := closed
		open.turnEnds = nil
		view := recommendationTailView(recommendationTailDesktop(rows, open))
		view.Frame()
		if !view.HasText("已经整理好。") {
			t.Fatalf("the answer is missing while the Turn runs: %v", view.Texts())
		}
		if view.HasText("个性化页面") {
			t.Fatalf("a running Turn drew a recommendation card: %v", view.Texts())
		}
	})

	t.Run("subagent session", func(t *testing.T) {
		subagent := closed
		subagent.Origin = "subagent"
		view := recommendationTailView(recommendationTailDesktop(rows, subagent))
		view.Frame()
		if view.HasText("个性化页面") {
			t.Fatalf("a subagent Session drew a recommendation card: %v", view.Texts())
		}
	})

	t.Run("interrupted answer", func(t *testing.T) {
		stopped := closed
		stopped.turnStopped = map[int]bool{1: true}
		interruptedRows := append([]transcriptMessage(nil), rows...)
		interruptedRows[1].Interrupted = true
		view := recommendationTailView(recommendationTailDesktop(interruptedRows, stopped))
		view.Frame()
		if view.HasText("个性化页面") {
			t.Fatalf("an interrupted Turn drew a recommendation card: %v", view.Texts())
		}
	})

	t.Run("closed turn", func(t *testing.T) {
		view := recommendationTailView(recommendationTailDesktop(rows, closed))
		view.Frame()
		for _, want := range []string{"个性化页面", "新增个性化页面", "添加到", "右侧栏", "创建", "暂不需要"} {
			if !view.HasText(want) {
				t.Fatalf("the tail card is missing %q: %v", want, view.Texts())
			}
		}
		// The card sits in the Turn tail: after the closing answer and before the
		// tail's icon actions row (ActionCardTail returns it inside the turn-tail
		// contribution list, TurnTailNodeView.tsx:41-80). The user row has its own
		// copy action, so the tail's row is the last copy label.
		texts := view.Texts()
		answerAt, cardAt, actionsAt := -1, -1, -1
		for i, text := range texts {
			switch {
			case answerAt < 0 && strings.Contains(text, "已经整理好。"):
				answerAt = i
			case cardAt < 0 && text == "个性化页面":
				cardAt = i
			case text == "复制":
				actionsAt = i
			}
		}
		if answerAt < 0 || cardAt < 0 || actionsAt < 0 || answerAt >= cardAt || cardAt >= actionsAt {
			t.Fatalf("card is not between the answer and the actions row: answer=%d card=%d actions=%d %v",
				answerAt, cardAt, actionsAt, texts)
		}
	})
}

// TestRecommendationTailAdmitsOneCardPerTurn checks projection.ts:111-118 on the
// tail itself: the first valid block of a Turn is that Turn's only card, a later
// block of the same Turn draws nothing, and the next Turn draws its own card.
// The two tails are drawn directly, so list virtualization cannot hide the
// second one.
func TestRecommendationTailAdmitsOneCardPerTurn(t *testing.T) {
	resetRecommendationTailDrafts(t)
	rows := []transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "开始"},
		{ID: "2", Role: "assistant", Kind: "text", Text: recommendationTailAnswer("先给一张。", "第一张")},
		{ID: "3", Role: "assistant", Kind: "text", Text: recommendationPluginAnswer("再给一张。", "第二张")},
		{ID: "4", Role: "user", Kind: "text", Text: "继续"},
		{ID: "5", Role: "assistant", Kind: "text", Text: recommendationTailAnswer("下一轮。", "第三张")},
	}
	a := recommendationTailDesktop(rows, sessionMeta{
		messageTurns: map[int64]int{1: 1, 2: 1, 3: 1, 4: 2, 5: 2},
		turnStarts:   map[int]int64{1: 1_000, 2: 5_000},
		turnEnds:     map[int]int64{1: 9_000, 2: 12_000},
	})
	view := ui.NewTester(func(c *ui.Context) {
		c.SetTheme(workbenchTheme)
		a.turnTailView(c, rows[2], 1, true)
		a.turnTailView(c, rows[4], 2, true)
	}, 900, 700)
	view.Frame()
	if !view.HasText("第一张") || !view.HasText("第三张") {
		t.Fatalf("the per-Turn cards are missing: %v", view.Texts())
	}
	if view.HasText("第二张") {
		t.Fatalf("a second card of the same Turn was admitted: %v", view.Texts())
	}
	// A card's title and its buttons each register twice: the control's
	// accessible label plus the text it draws. The body's own header line is
	// plain text, so it counts once per card and is what "one card" means here.
	if got := recommendationTailCount(view, "个性化页面"); got != 2 {
		t.Fatalf("drawn cards = %d; want one per Turn: %v", got, view.Texts())
	}
}

// TestRecommendationTailKeepsTheFencedCardPayloadOutOfView checks
// ui-action-cards' hidden fence (Card.tsx:88-90, mount.ts:54-56): the answer's
// prose stays, the card appears in its place, and the block's JSON and language
// never reach the body. Official lowercases the fence language before dispatch
// (ui-primitives/src/markdown/render.tsx:461); this build's hidden fence and its
// card reader both ignore case, so a lowercase block is the spelled case that
// must never leak.
func TestRecommendationTailKeepsTheFencedCardPayloadOutOfView(t *testing.T) {
	resetRecommendationTailDrafts(t)
	answer := recommendationTailAnswer("这里是建议。", "新增个性化页面")
	view := recommendationTailView(recommendationTailDesktop([]transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "做一个页面"},
		{ID: "3", Role: "assistant", Kind: "text", Text: answer},
	}, sessionMeta{
		messageTurns: map[int64]int{1: 1, 3: 1},
		turnStarts:   map[int]int64{1: 1_000},
		turnEnds:     map[int]int64{1: 9_000},
	}))
	view.Frame()
	if !view.HasText("这里是建议。") || !view.HasText("个性化页面") {
		t.Fatalf("prose or card is missing: %v", view.Texts())
	}
	for _, text := range view.Texts() {
		if strings.Contains(text, "action-card") || strings.Contains(text, `"details"`) ||
			strings.Contains(text, `"create_personalized_page"`) {
			t.Fatalf("the card block leaked into the flow: %q", text)
		}
	}
}

// TestRecommendationTailClickDoesNotWriteTheDraft checks the click path against
// the official body: a card action is a Host call (Card.tsx:109-127 "act"), not
// a composer draft and not a sent message. This build cannot reach the card
// Remote (ops/gaps.md P7), so the frame shows the official failure copy
// (locales.ts "unavailable") and records nothing; what matters here is that the
// draft and the send queue stay untouched.
func TestRecommendationTailClickDoesNotWriteTheDraft(t *testing.T) {
	resetRecommendationTailDrafts(t)
	a := recommendationTailDesktop([]transcriptMessage{
		{ID: "1", Role: "user", Kind: "text", Text: "做一个页面"},
		{ID: "3", Role: "assistant", Kind: "text", Text: recommendationTailAnswer("已经整理好。", "新增个性化页面")},
	}, sessionMeta{
		messageTurns: map[int64]int{1: 1, 3: 1},
		turnStarts:   map[int]int64{1: 1_000},
		turnEnds:     map[int]int64{1: 9_000},
	})
	a.draft = "别动我"
	view := recommendationTailView(a)
	view.Frame()
	if err := view.Click("创建"); err != nil {
		t.Fatalf("click Create: %v", err)
	}
	view.Frame()
	if a.draft != "别动我" {
		t.Fatalf("clicking Create wrote the composer draft: %q", a.draft)
	}
	if len(a.sending) != 0 || a.sendAfterOpen {
		t.Fatalf("clicking Create sent a user message: sending=%v sendAfterOpen=%v", a.sending, a.sendAfterOpen)
	}
	if !view.HasText("暂时无法执行，请到插件页面查看") {
		t.Fatalf("the card reported no outcome for the unreachable Host action: %v", view.Texts())
	}
}
