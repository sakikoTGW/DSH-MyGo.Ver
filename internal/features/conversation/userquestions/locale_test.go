package userquestions

import (
	"reflect"
	"testing"

	"dsh-mygo/internal/plugins/shared/slotsapi"
)

// TestZhDictionary checks the Simplified Chinese copy, which is the key-set
// source of truth (locales.ts:4-36).
func TestZhDictionary(t *testing.T) {
	cases := map[Key]string{
		KeyErrorIncomplete:   "请先完成这道问题。",
		KeyErrorUnanswered:   "请选择一个选项或填写自定义答案。",
		KeyErrorUnavailable:  "当前无法提交，请稍候再试。",
		KeyErrorResubmit:     "回答未送达，工作已继续，请再提交一次。",
		KeyStatusSent:        "回答已发送；面板未能关闭。",
		KeyWaitTakeTime:      "慢慢回答",
		KeyWaitCountdown:     "{seconds} 秒后继续工作",
		KeyWaitHeld:          "会一直等你回答",
		KeyWaitContinued:     "已继续工作，仍可回答",
		KeyReviewStatus:      "已回答",
		KeyReviewSkipped:     "这道问题当时被跳过。",
		KeyReplyLabel:        "问题与回答",
		KeyReplyAnswer:       "回答：",
		KeyReplySkipped:      "已跳过",
		KeyNavPrev:           "上一题",
		KeyNavNext:           "下一题",
		KeyNavMinimize:       "收起问题卡片",
		KeyNavMaximize:       "展开问题卡片",
		KeyNavCancel:         "放弃整组问题",
		KeyNavClose:          "收起问题面板，可从工具调用重新打开",
		KeyTextExpand:        "展开",
		KeyTextCollapse:      "收起",
		KeyOptionRecommended: "推荐",
		KeyCustomPlaceholder: "输入你的答案",
		KeyActionSkip:        "跳过",
		KeyActionNext:        "下一题",
		KeyPlanHeader:        "计划待审",
		KeyPlanApprove:       "同意执行",
		KeyPlanDecline:       "拒绝",
		KeyPlanDiscuss:       "要求修改",
	}
	for key, want := range cases {
		if got := Translate(LangZH, key); got != want {
			t.Errorf("zh %q = %q, want %q", key, got, want)
		}
	}
	// The zh dictionary is the source of truth: 31 keys, no gaps.
	if got := len(Keys()); got != 31 {
		t.Errorf("key count = %d, want 31", got)
	}
	if missing := Missing(LangZH); len(missing) != 0 {
		t.Errorf("zh is missing %v", missing)
	}
}

// TestEveryDictionaryIsComplete checks the completeness the official
// `satisfies Record<QuestionKey, string>` enforces per language.
func TestEveryDictionaryIsComplete(t *testing.T) {
	for _, language := range Languages() {
		if _, ok := DictionaryFor(language); !ok {
			t.Errorf("language %q has no dictionary", language)
			continue
		}
		if missing := Missing(language); len(missing) != 0 {
			t.Errorf("language %q is missing %v", language, missing)
		}
	}
	if len(Languages()) != 8 {
		t.Errorf("language count = %d, want 8", len(Languages()))
	}
}

// TestTranslateFallsBack checks unshipped languages and unknown keys.
func TestTranslateFallsBack(t *testing.T) {
	if got := Translate(Language("nl"), KeyActionSkip); got != "Skip" {
		t.Errorf("fallback = %q, want the English copy", got)
	}
	if got := Translate(LangZH, Key("unknown.key")); got != "unknown.key" {
		t.Errorf("unknown key = %q, want the key itself", got)
	}
}

// TestCountdownText covers the rounded-up seconds and both countdown wordings
// (QuestionComposer.tsx:483-486).
func TestCountdownText(t *testing.T) {
	cases := []struct {
		remaining int64
		running   bool
		language  Language
		want      string
	}{
		{1000, true, LangZH, "1 秒后继续工作"},
		{1500, true, LangZH, "2 秒后继续工作"},
		{30000, false, LangZH, "已暂停 · 剩余 30 秒"},
		{1000, true, LangEN, "Continuing in 1s"},
		{0, false, LangJA, "一時停止中 · 残り0秒"},
	}
	for _, test := range cases {
		if got := CountdownText(test.language, test.remaining, test.running); got != test.want {
			t.Errorf("CountdownText(%v, %d, %v) = %q, want %q",
				test.language, test.remaining, test.running, got, test.want)
		}
	}
}

// TestSharedCopy checks the borrowed submit and copy labels.
func TestSharedCopy(t *testing.T) {
	cases := map[Language]string{
		LangZH: "提交",
		LangEN: "Submit",
		LangJA: "送信",
	}
	for language, want := range cases {
		if got := Shared(language, SharedSubmit); got != want {
			t.Errorf("Shared(%q, submit) = %q, want %q", language, got, want)
		}
	}
	if got := Shared(LangZH, SharedSubmitting); got != "正在提交…" {
		t.Errorf("zh submitting = %q", got)
	}
}

// TestSeatsMatchOfficialContract pins the three registrations against the
// official declarations: the composer chain (client/index.ts:382-393) with its
// plan-review child list (contract/slots.ts:18-23), and the keyed late-reply
// node (client/index.ts:396-400).
func TestSeatsMatchOfficialContract(t *testing.T) {
	composer := ComposerSeat()
	if composer.Name != "conversation.composer" || composer.Kind != slotsapi.KindChain || composer.Scope != slotsapi.ScopeSession {
		t.Errorf("composer seat = %+v", composer)
	}
	if composer.Locale != Namespace || !composer.Select {
		t.Errorf("composer locale/selector = %q/%v", composer.Locale, composer.Select)
	}
	if composer.Store != DraftPersistenceKey {
		t.Errorf("composer store = %q, want %q", composer.Store, DraftPersistenceKey)
	}
	if len(composer.Children) != 1 {
		t.Fatalf("composer children = %+v, want one", composer.Children)
	}
	child := composer.Children[0]
	if child.Name != "conversation.plan-review.actions" || child.Spec.Kind != slotsapi.KindList || child.Spec.Scope != slotsapi.ScopeSession {
		t.Errorf("plan-review child = %+v", child)
	}

	actions := PlanReviewActionsSeat()
	if actions.Name != "conversation.plan-review.actions" || actions.Kind != slotsapi.KindList || actions.Scope != slotsapi.ScopeSession {
		t.Errorf("plan-review actions seat = %+v", actions)
	}

	node := ChatNodeSeat()
	if node.Name != "conversation.chat.node" || node.Kind != slotsapi.KindKeyed ||
		node.Scope != slotsapi.ScopeSession || node.Key != "question-reply" {
		t.Errorf("chat node seat = %+v", node)
	}

	seats := Seats()
	if len(seats) != 3 || seats[0].Name != SlotComposer || seats[1].Name != SlotPlanReviewActions || seats[2].Name != SlotChatNode {
		t.Errorf("seats = %+v", seats)
	}
}

// TestRegistrations checks the ready-to-register options.
func TestRegistrations(t *testing.T) {
	composer := ComposerRegistration()
	if composer.Name != SlotComposer || composer.Select == nil || composer.Locale != Namespace {
		t.Errorf("composer registration = %+v", composer)
	}
	if len(composer.Children) != 1 || composer.Children[0].Name != SlotPlanReviewActions {
		t.Errorf("composer children = %+v", composer.Children)
	}
	node := ChatNodeRegistration()
	if node.Name != SlotChatNode || node.Key == nil || *node.Key != ChatNodeKey {
		t.Errorf("node registration = %+v", node)
	}
}

// carrierProps exposes a pending carrier the way the chain owner props do.
type carrierProps struct{ pending any }

func (c carrierProps) PendingInteraction() any { return c.pending }

// TestSelectPendingQuestion covers the chain selector: the carrier matches, and
// every other pending interaction declines (client/index.ts:385-386).
func TestSelectPendingQuestion(t *testing.T) {
	card, _ := newTestCard(t, "call-1", modeQuestion())
	if matched, ok := SelectPendingQuestion(card); !ok || matched != card {
		t.Errorf("bare card selector = %v, %v", matched, ok)
	}
	if matched, ok := SelectPendingQuestion(carrierProps{pending: card}); !ok || matched != card {
		t.Errorf("carrier selector = %v, %v", matched, ok)
	}
	if _, ok := SelectPendingQuestion(carrierProps{pending: "approval"}); ok {
		t.Error("the selector matched a foreign pending interaction")
	}
	if _, ok := SelectPendingQuestion(nil); ok {
		t.Error("the selector matched nil")
	}
	var typedNil *PendingQuestion
	if _, ok := SelectPendingQuestion(typedNil); ok {
		t.Error("the selector matched a typed-nil card")
	}
}

// TestPriorityForKind covers the pending-interaction ranking.
func TestPriorityForKind(t *testing.T) {
	if got := PriorityForKind(KindPlanReview); got != 2 {
		t.Errorf("plan review priority = %d, want 2", got)
	}
	if got := PriorityForKind(KindQuestion); got != 1 {
		t.Errorf("question priority = %d, want 1", got)
	}
	if !reflect.DeepEqual(Keys(), zhOrder) {
		t.Error("Keys did not return the dictionary order")
	}
}
