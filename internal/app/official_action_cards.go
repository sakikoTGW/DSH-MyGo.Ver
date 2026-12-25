package app

// 官方：packages/client/ui-action-cards/src/client/Card.tsx:37-157 —— 已完成回答
// 下方的卡片框架：标题、过长时会折叠的说明、种类提供的正文，以及只提供「暂不需要」
// 的后备正文；`action-card` 代码块本身不显示。
// 官方：packages/client/ui-action-cards/src/client/Card.module.css:1-7 —— 尺寸。
// 官方：packages/client/ui-action-cards/src/client/locales.ts:2-28 —— 框架与后备文案。
// 官方：packages/interaction/action-cards/src/fence.ts:1-66 —— 从回答文字里读围栏。
// 官方：packages/interaction/action-cards/src/projection.ts:98-129 —— 每轮第一张卡片、
// 被中断的回答与 subagent 会话都不出卡片。
// 官方：packages/interaction/action-cards/README.zh.md:42 —— 卡片规则。

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"time"
	"unicode"

	"dsh-mygo/internal/host/dsh"

	"github.com/egoist/mygo/ui"
	"github.com/go-text/typesetting/segmenter"
)

const (
	// actionCardFence is ACTION_CARD_FENCE (Card.tsx:82, fence.ts:5).
	actionCardFence = "action-card"
	// actionCardFoldWidth is FOLD_WIDTH (Card.tsx:40).
	actionCardFoldWidth = 260

	// Card.module.css:1-7.
	actionCardMarginY      = float32(16)
	actionCardRadius       = float32(16) // --dsw-radius-lg
	actionCardBodyPadTop   = float32(12)
	actionCardBodyPadX     = float32(20)
	actionCardBodyPadBelow = float32(20)
	actionCardTitleSize    = float32(16)
	actionCardTitleLine    = float32(24) // line-height 1.5
	actionCardTitleWeight  = 500
	actionCardBriefSize    = float32(13)
	actionCardBriefLine    = float32(22) // line-height 1.7
	actionCardBriefTop     = float32(8)
	actionCardToggleHeight = float32(24)
	actionCardToggleFont   = float32(12)
	actionCardStatusSize   = float32(12)
	actionCardStatusLine   = float32(19) // line-height 1.6
	actionCardStatusTop    = float32(12)
	actionCardFooterGap    = float32(12)
	actionCardFooterTop    = float32(12)

	// ui-primitives Button variant size sm (Button.module.css:1-58).
	actionCardSmallHeight = float32(28)
	actionCardSmallPadX   = float32(10)
	actionCardSmallRadius = float32(8) // --dsw-radius-sm
	actionCardSmallFont   = float32(12)
	actionCardSmallLine   = float32(18)
)

// actionCardText resolves one string in the actionCards dictionary
// (locales.ts:2-28).
func actionCardText(c *ui.Context, text string) string {
	return officialTextFrom(c, "@deepseek-ai/dsh-client-ui-action-cards", text)
}

// actionCard is one admitted proposal (types.ts:36-46). Its id is the assistant
// message whose answer holds the block (projection.ts:116).
type actionCard struct {
	ID      string
	Turn    int
	Action  string
	Title   string
	Brief   string
	Details json.RawMessage
}

// actionCardDraft keeps local disclosure and pending state. Decisions and their
// data are read from the Host; card bodies never infer a committed phase.
type actionCardDraft struct {
	BriefOpen   bool
	ContentOpen bool
	InfoClosed  bool
	Feedback    string
	// Decision is the phase the Host recorded for this card
	// (action-cards/decision); set from the durable row on every render.
	Decision string
	// Busy is the in-flight act() request; the official button disables while
	// pending (Card.tsx:135-147).
	Busy            bool
	Pending         string
	DecisionData    json.RawMessage
	HostGeneration  *actionCardHostGeneration
	HostView        *actionCardHostView
	PluginDirectory *pluginCardDirectory
	Location        string
	Custom          string
	CustomEdited    bool
	InfoSet         bool
	NativeFolded    map[string]*bool
}

var actionCardDrafts = map[string]*actionCardDraft{}

// actionCardDraftFor returns the one draft of a card, creating it on first use.
// The scope is the Session the card is shown in: an assistant message id is only
// unique inside its own Session log, so a bare id would share state across
// Sessions that both reach message "3".
func actionCardDraftFor(scope, id string) *actionCardDraft {
	key := scope + "\x00" + id
	draft := actionCardDrafts[key]
	if draft == nil {
		draft = &actionCardDraft{}
		actionCardDrafts[key] = draft
	}
	return draft
}

// actionCardFrame carries what the frame hands a registered body
// (registry.ts:18-39): the rendered summary, the fallback for unreadable
// details, and the frame's width-weighted fold (Card.tsx:115-123).
type actionCardFrame struct {
	Summary  func()
	Fallback func()
	Folded   func(text, expandLabel, collapseLabel string, open *bool)
	// Draft is the card state this frame owns; bodies read it from here so the
	// key (Session scope plus durable message id) is chosen once, in the frame.
	Draft *actionCardDraft
}

// actionCardBody is the browser half of one action kind (registry.ts:42-49).
type actionCardBody struct {
	Action string
	// Locale is the kind's own locale namespace, as the official body declares.
	Locale string
	Render func(a *desktop, c *ui.Context, card actionCard, frame actionCardFrame)
}

// officialActionCardBodies holds only built-in bodies. Plugin contributions
// live in the desktop-owned nativeActionCardsService and dispose with their VM.
var officialActionCardBodies = map[string]actionCardBody{}

// registerOfficialActionCardBody installs a built-in body. The live plugin
// registration API rejects collisions with these built-in action names.
func registerOfficialActionCardBody(body actionCardBody) {
	if _, exists := officialActionCardBodies[body.Action]; exists {
		panic(fmt.Sprintf("action-cards: a body for %q is already registered", body.Action))
	}
	officialActionCardBodies[body.Action] = body
}

// actionCardOpening is fence.ts:8's OPENING: up to three spaces, optionally the
// marker of the list item the fence starts, then the fence and its info string.
var actionCardOpening = regexp.MustCompile("^( {0,3})((?:[-+*]|\\d{1,9}[.)]) {1,4})?(`{3,}|~{3,})(.*)$")

// actionCardLanguage is fence.ts:18-20: the lowercased leading letters, digits,
// underscore and hyphen of an info string's first word.
func actionCardLanguage(info string) string {
	trimmed := strings.TrimSpace(info)
	end := 0
	for end < len(trimmed) {
		r := rune(trimmed[end])
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			end++
			continue
		}
		break
	}
	return strings.ToLower(trimmed[:end])
}

// actionCardFence is one open fence: its closing line, its content indentation
// and, for a card block, the content read so far (fence.ts:11-15).
type actionCardFenceState struct {
	closing *regexp.Regexp
	outdent *regexp.Regexp
	content *[]string
}

// actionCardFences is fence.ts:51-66: the contents of the fenced code blocks
// whose language is action-card, in text order.
func actionCardFences(text string) []string {
	var found []string
	var fence *actionCardFenceState
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if fence == nil {
			fence = actionCardOpened(line)
			continue
		}
		if fence.closing.MatchString(line) {
			if fence.content != nil {
				found = append(found, strings.Join(*fence.content, "\n"))
			}
			fence = nil
			continue
		}
		if fence.content != nil {
			*fence.content = append(*fence.content, fence.outdent.ReplaceAllString(line, ""))
		}
	}
	if fence != nil && fence.content != nil {
		found = append(found, strings.Join(*fence.content, "\n"))
	}
	return found
}

// actionCardOpened is fence.ts:22-39: the fence a line opens, or nil when the
// line opens none.
func actionCardOpened(line string) *actionCardFenceState {
	opening := actionCardOpening.FindStringSubmatch(line)
	if opening == nil {
		return nil
	}
	indent, item, marker, info := opening[1], opening[2], opening[3], opening[4]
	if strings.HasPrefix(marker, "`") && strings.Contains(info, "`") {
		return nil
	}
	// In a list item, content lines and the closing line are indented from the
	// item's content column (fence.ts:31-33).
	width := len(indent) + len(item)
	closingIndent := 3
	if item != "" {
		closingIndent = width + 3
	}
	state := &actionCardFenceState{
		closing: regexp.MustCompile(fmt.Sprintf("^ {0,%d}%s{%d,}[ \\t]*$", closingIndent,
			regexp.QuoteMeta(string(marker[0])), len(marker))),
		outdent: regexp.MustCompile(fmt.Sprintf("^ {0,%d}", width)),
	}
	if actionCardLanguage(info) == actionCardFence {
		content := []string{}
		state.content = &content
	}
	return state
}

// actionCardFields is cardFieldsSchema (projection.ts:14-19): a non-empty
// action, a non-blank title and brief, and an object of details.
type actionCardFields struct {
	Action  string          `json:"action"`
	Title   string          `json:"title"`
	Brief   string          `json:"brief"`
	Details json.RawMessage `json:"details"`
}

// actionCardParse reads the first qualifying block of one answer
// (projection.ts:74-83): malformed JSON and fields that fail the schema create
// no card.
func actionCardParse(text string) (actionCardFields, bool) {
	// The fence reader matches the language case-insensitively
	// (fence.ts:18-19 lowercases the info string), so the early-out has to
	// lowercase the answer too: an ACTION-CARD fence still holds a card.
	if !strings.Contains(strings.ToLower(text), actionCardFence) {
		return actionCardFields{}, false
	}
	for _, block := range actionCardFences(text) {
		var fields actionCardFields
		if json.Unmarshal([]byte(block), &fields) != nil {
			continue
		}
		title, brief := strings.TrimSpace(fields.Title), strings.TrimSpace(fields.Brief)
		details := strings.TrimSpace(string(fields.Details))
		if fields.Action == "" || title == "" || brief == "" || !strings.HasPrefix(details, "{") {
			continue
		}
		fields.Title, fields.Brief = title, brief
		return fields, true
	}
	return actionCardFields{}, false
}

// actionCardOf returns the one card a Turn admitted, read from that Turn's
// assistant answers. 官方：Card.tsx:97-102（轮次结束且有最终回答才出现）+
// projection.ts:111-118（本轮第一条带卡的 assistant 消息成为卡片，同一轮之后
// 的代码块不再出卡）+
// projection.ts:101（subagent 会话不出卡片）+
// projection.ts:113（interrupted 的回答不出卡片）。
func (a *desktop) actionCardOf(message transcriptMessage, turn int) (actionCard, bool) {
	if turn < 0 || strings.TrimSpace(message.Text) == "" {
		return actionCard{}, false
	}
	if a.sessionMeta.Origin == "subagent" || message.Live || message.Role != "assistant" || message.Kind != "text" {
		return actionCard{}, false
	}
	if _, ended := a.sessionMeta.turnEnds[turn]; !ended {
		return actionCard{}, false
	}
	for _, row := range a.transcript.rows {
		if row.Role != "assistant" || row.Kind != "text" || row.Live || row.Interrupted || row.ActionCardInherited || strings.TrimSpace(row.Text) == "" {
			continue
		}
		rowTurn, known := a.sessionMeta.turnOfMessage(row)
		if !known || rowTurn != turn {
			continue
		}
		fields, ok := actionCardParse(row.Text)
		if !ok {
			continue
		}
		id := row.MessageID
		if id == "" {
			id = row.ID // Flat history has no durable AssistantMessage identity.
		}
		return actionCard{ID: id, Turn: turn, Action: fields.Action,
			Title: fields.Title, Brief: fields.Brief, Details: fields.Details}, true
	}
	return actionCard{}, false
}

// actionCardWideRune is Card.tsx:38's WIDE_GRAPHEME: CJK scripts and their
// punctuation and fullwidth forms draw about twice as wide as a Latin letter.
func actionCardWideRune(r rune) bool {
	if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r) {
		return true
	}
	return r >= 0x3000 && r <= 0x303F || r >= 0xFF00 && r <= 0xFF60 || r >= 0xFFE0 && r <= 0xFFE6
}

// actionCardPreview is FoldedText's fold (Card.tsx:51-60): collapsing
// whitespace, counting wide graphemes double, and stopping before the grapheme
// that would pass 260 widths. The full text is never altered.
func actionCardPreview(text string) (string, bool) {
	compact := strings.Join(strings.Fields(text), " ")
	runes := []rune(compact)
	var segments segmenter.Segmenter
	segments.Init(runes)
	graphemes := segments.GraphemeIterator()
	width := 0
	for graphemes.Next() {
		grapheme := graphemes.Grapheme()
		if actionCardWideRune(grapheme.Text[0]) {
			width += 2
		} else {
			width++
		}
		if width > actionCardFoldWidth {
			return strings.TrimRightFunc(string(runes[:grapheme.Offset]), unicode.IsSpace) + "…", true
		}
	}
	return "", false
}

// actionCardBareText is one run of the frame's plain copy at the given size.
func actionCardBareText(c *ui.Context, text string, size, line float32, color ui.Color) ui.Element {
	return appText(c, text).FontSize(size).FixedLineHeight(line).TextColor(color)
}

// actionCardFoldedText is FoldedText (Card.tsx:48-66): the paragraph, then the
// 12px ghost toggle that appears only when text was omitted.
func actionCardFoldedText(c *ui.Context, text, expandLabel, collapseLabel string, open *bool) {
	preview, folded := actionCardPreview(text)
	shown := text
	if folded && !*open {
		shown = preview
	}
	paragraph := actionCardBareText(c, shown, actionCardBriefSize, actionCardBriefLine, labelSecondary).
		Margin(actionCardBriefTop, 0, 0, 0)
	if !folded {
		return
	}
	label := expandLabel
	if *open {
		label = collapseLabel
	}
	toggle := ui.ButtonBase(c).Height(actionCardToggleHeight).Padding(0).
		Margin(actionCardBriefTop, 0, 0, 0).Radius(actionCardSmallRadius).
		AlignSelf(ui.Start).Label(label).Expanded(*open).Controls(paragraph).Cursor(ui.CursorPointer)
	if toggle.Hovered() {
		toggle.Background(c.Theme().SurfaceHover)
	}
	toggle.Children(func() {
		actionCardBareText(c, label, actionCardToggleFont, actionCardSmallLine, labelSecondary)
	})
	if toggle.Clicked() {
		*open = !*open
	}
}

// actionCardSummary renders the frame's title and folded brief (Card.tsx:115-118).
func (a *desktop) actionCardSummary(c *ui.Context, card actionCard, draft *actionCardDraft) {
	appText(c, card.Title).FontSize(actionCardTitleSize).FixedLineHeight(actionCardTitleLine).
		FontWeight(actionCardTitleWeight).TextColor(c.Theme().Text)
	actionCardFoldedText(c, card.Brief, actionCardText(c, "展开"), actionCardText(c, "收起"), &draft.BriefOpen)
}

// actionCardCopy is t(key) for the frame's shared status keys (locales.ts:2-12,
// Card.tsx:151-152): a phase's own copy when the dictionary holds it, else the
// official `unavailable` fallback.
func actionCardCopy(c *ui.Context, key string) string {
	switch key {
	case "dismissed":
		return officialTextFrom(c, "@deepseek-ai/dsh-client-ui-action-cards", "已忽略")
	case "transport":
		return officialTextFrom(c, "@deepseek-ai/dsh-client-ui-action-cards", "暂时无法确认结果，请重新连接并查看卡片状态后再重试")
	case "unavailable":
		return officialTextFrom(c, "@deepseek-ai/dsh-client-ui-action-cards", "暂时无法执行，请到插件页面查看")
	}
	return officialTextFrom(c, "@deepseek-ai/dsh-client-ui-action-cards", "暂时无法执行，请到插件页面查看")
}

// actionCardStatus is the frame's status/alert line (Card.module.css:6).
func actionCardStatus(c *ui.Context, text string) ui.Element {
	return actionCardBareText(c, text, actionCardStatusSize, actionCardStatusLine, labelSecondary).
		Margin(actionCardStatusTop, 0, 0, 0)
}

// actionCardGhostButton is ui-primitives Button variant ghost size sm
// (Button.module.css:1-27, :44-58): 28px tall, 8px corners, 12px/18px label.
func actionCardGhostButton(c *ui.Context, label string, disabled bool) ui.Element {
	button := ui.ButtonBase(c).Height(actionCardSmallHeight).Padding(0, actionCardSmallPadX).
		Radius(actionCardSmallRadius).Label(label).Cursor(ui.CursorPointer)
	if disabled {
		button.Disabled(true).Opacity(0.4)
	} else if button.Hovered() {
		button.Background(c.Theme().SurfaceHover)
	}
	button.Children(func() {
		actionCardBareText(c, label, actionCardSmallFont, actionCardSmallLine, c.Theme().Text)
	})
	return button
}

// actionCardPrimaryButton is Button variant primary size sm
// (Button.module.css:6-27, :30-42, :55-58).
func actionCardPrimaryButton(c *ui.Context, label string, disabled bool) ui.Element {
	dark := c.Theme().Dark
	button := ui.ButtonBase(c).Height(actionCardSmallHeight).Padding(0, actionCardSmallPadX).
		Radius(actionCardSmallRadius).Label(label).Cursor(ui.CursorPointer).
		Background(feedbackPrimaryFill(dark))
	if disabled {
		button.Disabled(true).Opacity(0.4)
	} else if button.Hovered() {
		button.Background(feedbackPrimaryHover(dark))
	}
	button.Children(func() {
		actionCardBareText(c, label, actionCardSmallFont, actionCardSmallLine, feedbackPrimaryInk(dark))
	})
	return button
}

// actionCardOutlineButton is Button variant outline size sm (Button.module.css:1-27,
// :62-74): the transparent border keeps the inset hairline complete.
func actionCardOutlineButton(c *ui.Context, label string, disabled bool) ui.Element {
	dark := c.Theme().Dark
	button := ui.ButtonBase(c).Height(actionCardSmallHeight).Padding(0, actionCardSmallPadX).
		Radius(actionCardSmallRadius).Label(label).Cursor(ui.CursorPointer).
		Border(0.5, officialBorderL3(dark)).Gap(8)
	if disabled {
		button.Disabled(true).Opacity(0.4)
	} else if button.Hovered() {
		button.Background(c.Theme().SurfaceHover)
	}
	button.Children(func() {
		actionCardBareText(c, label, actionCardSmallFont+1, actionCardSmallLine, c.Theme().Text)
	})
	return button
}

// actionCardDecision is the Host's recorded outcome, including kind-owned data.
type actionCardDecision struct {
	CardID string          `json:"cardId"`
	Action string          `json:"action"`
	Phase  string          `json:"phase"`
	Data   json.RawMessage `json:"data"`
}

// A Session slot is remounted for a replacement binding.ctx in the official
// renderer (scoped-slots.tsx:387-396,1068-1100). Keep disclosure state locally,
// but give Host-owned state and callbacks a separate Client generation.
type actionCardHostGeneration struct {
	Client *dsh.Client
}

func (a *desktop) bindActionCardHost(draft *actionCardDraft) {
	if draft.HostGeneration == nil {
		draft.HostGeneration = &actionCardHostGeneration{Client: a.client}
		return
	}
	if draft.HostGeneration.Client == a.client {
		return
	}
	draft.HostGeneration = &actionCardHostGeneration{Client: a.client}
	draft.Busy, draft.Pending, draft.Feedback = false, "", ""
	draft.Decision, draft.DecisionData = "", nil
	draft.HostView = nil
}

type actionCardHostView struct {
	Client        *dsh.Client
	Session       string
	Proposal      actionCard
	ObservedPhase string
	// ObservedDecision is the whole decision record the view was loaded for:
	// the official client replaces the record, so a same-phase data change must
	// reload too (projection.ts:85-90).
	ObservedDecision string
	Loading          bool
	Problem          string
}

// callActionCardHost always uses the displayed workspace's runtime. Its live
// Agent owns these Session operations; the administration runtime does not.
func (a *desktop) callActionCardHost(service, method string, args []any, done func(json.RawMessage, error)) {
	if a.plugins.call != nil {
		a.plugins.call(service, method, args, done)
		return
	}
	client := a.client
	if client == nil {
		done(nil, fmt.Errorf("action card runtime is disconnected"))
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 20*time.Second)
		defer cancel()
		raw, err := client.Call(ctx, service, method, args...)
		apply := func() { done(raw, err) }
		if a.window == nil {
			apply()
			return
		}
		a.window.Update(apply)
	}()
}

func (a *desktop) actionCardRecordedPhase(card actionCard) string {
	phase, _ := a.transcript.cardDecision(card.ID)
	return phase
}

// actionCardDecisionKey identifies the whole decision record, so a same-phase
// data update reloads the Host view.
func (a *desktop) actionCardDecisionKey(card actionCard) string {
	_, raw := a.transcript.cardDecision(card.ID)
	return string(raw)
}

func (a *desktop) actionCardRecordedDecision(card actionCard) (actionCardDecision, bool) {
	_, raw := a.transcript.cardDecision(card.ID)
	var decision actionCardDecision
	if len(raw) == 0 || json.Unmarshal(raw, &decision) != nil ||
		decision.CardID != card.ID || decision.Action != card.Action || decision.Phase == "" {
		return actionCardDecision{}, false
	}
	return decision, true
}

func actionCardJSONEqual(left, right json.RawMessage) bool {
	var leftValue, rightValue any
	return json.Unmarshal(left, &leftValue) == nil && json.Unmarshal(right, &rightValue) == nil && reflect.DeepEqual(leftValue, rightValue)
}

func (view *actionCardHostView) matches(client *dsh.Client, session string, card actionCard) bool {
	return view != nil && view.Client == client && view.Session == session &&
		view.Proposal.ID == card.ID && view.Proposal.Turn == card.Turn && view.Proposal.Action == card.Action &&
		view.Proposal.Title == card.Title && view.Proposal.Brief == card.Brief && actionCardJSONEqual(view.Proposal.Details, card.Details)
}

func (a *desktop) refreshActionCardDecision(card actionCard, draft *actionCardDraft) {
	a.bindActionCardHost(draft)
	phase := a.actionCardRecordedPhase(card)
	key := a.actionCardDecisionKey(card)
	if a.client == nil && a.plugins.call == nil {
		draft.Decision = phase
		return
	}
	if !draft.HostView.matches(a.client, a.sessionID, card) || draft.HostView.ObservedDecision != key {
		// A streamed record replaces the full decision, including same-phase data.
		if previous := draft.HostView; previous != nil && previous.matches(a.client, a.sessionID, card) && previous.ObservedDecision != key {
			if decision, ok := a.actionCardRecordedDecision(card); ok {
				draft.Decision, draft.DecisionData = decision.Phase, decision.Data
			}
		}
		a.loadActionCardDecision(card, draft)
	}
}

// loadActionCardDecision reads full decision data on mount and on a streamed
// phase change. Replaced requests cannot overwrite a newer action or lookup.
func (a *desktop) loadActionCardDecision(card actionCard, draft *actionCardDraft) {
	a.bindActionCardHost(draft)
	lookup := &actionCardHostView{Client: a.client, Session: a.sessionID, Proposal: card, ObservedPhase: a.actionCardRecordedPhase(card), ObservedDecision: a.actionCardDecisionKey(card), Loading: true}
	draft.HostView = lookup
	session := a.sessionID
	a.callActionCardHost("actionCards", "view", []any{session}, func(raw json.RawMessage, err error) {
		if draft.HostView != lookup || a.client != lookup.Client {
			return
		}
		if a.sessionID != session {
			draft.HostView = nil
			return
		}
		if a.actionCardDecisionKey(card) != lookup.ObservedDecision {
			a.refreshActionCardDecision(card, draft)
			return
		}
		lookup.Loading = false
		var view struct {
			Proposals map[string]struct {
				CardID  string
				Turn    *int
				Action  string
				Title   string
				Brief   string
				Details json.RawMessage
			}
			Decisions map[string]actionCardDecision
		}
		if err != nil || json.Unmarshal(raw, &view) != nil || view.Proposals == nil || view.Decisions == nil {
			lookup.Problem = "transport"
			return
		}
		proposal, found := view.Proposals[card.ID]
		if !found || proposal.CardID != card.ID || proposal.Turn == nil || *proposal.Turn != card.Turn || proposal.Action != card.Action ||
			proposal.Title != card.Title || proposal.Brief != card.Brief || !actionCardJSONEqual(proposal.Details, card.Details) {
			lookup.Problem = "unknown"
			return
		}
		if decision, found := view.Decisions[card.ID]; found {
			if decision.CardID != card.ID || decision.Action != card.Action || decision.Phase == "" {
				lookup.Problem = "transport"
				return
			}
			draft.Decision, draft.DecisionData = decision.Phase, decision.Data
		} else {
			draft.Decision, draft.DecisionData = "", nil
		}
	})
}

// runActionCardVerb keeps refusals and unknown outcomes separate from durable
// decisions. Accepted background work is read back through view and the stream.
func (a *desktop) runActionCardVerb(card actionCard, draft *actionCardDraft, verb string, payload map[string]any) {
	a.bindActionCardHost(draft)
	if draft.Busy {
		return
	}
	if a.client == nil && a.plugins.call == nil || a.sessionID == "" {
		draft.Feedback = "unavailable"
		return
	}
	draft.Busy, draft.Pending, draft.Feedback = true, verb, ""
	// Card.tsx:137-154 keeps the admitted offer after an uncertain reply.
	// Discard a lookup that can still complete with the pre-action projection.
	if view := draft.HostView; !view.matches(a.client, a.sessionID, card) || view.Loading || view.Problem != "" {
		draft.HostView = nil
	}
	session := a.sessionID
	generation := draft.HostGeneration
	observed := a.actionCardDecisionKey(card)
	a.callActionCardHost("actionCards", "act", []any{session, card.ID, verb, payload}, func(raw json.RawMessage, err error) {
		if draft.HostGeneration != generation || a.client != generation.Client {
			return
		}
		draft.Busy, draft.Pending = false, ""
		var result struct {
			Status   string
			Reason   string
			Decision actionCardDecision
		}
		if err != nil || json.Unmarshal(raw, &result) != nil {
			draft.Feedback = "transport"
			return
		}
		switch result.Status {
		case "refused", "unconfirmed":
			draft.Feedback = result.Reason
			if draft.Feedback == "" {
				draft.Feedback = "unavailable"
			}
		case "settled":
			if result.Decision.CardID != card.ID || result.Decision.Action != card.Action || result.Decision.Phase == "" {
				draft.Feedback = "transport"
				return
			}
		case "accepted":
			// No phase is inferred from acceptance.
		default:
			draft.Feedback = "transport"
			return
		}
		if a.sessionID == session {
			if a.actionCardDecisionKey(card) != observed {
				if decision, ok := a.actionCardRecordedDecision(card); ok {
					draft.Decision, draft.DecisionData = decision.Phase, decision.Data
				}
			}
			draft.PluginDirectory = nil
			a.loadActionCardDecision(card, draft)
		}
	})
}

// actionCardView is ActionCardTail: the Turn's admitted card after its final
// answer, once the Turn has ended (Card.tsx:97-102). 官方接线：Card.tsx:124-127
// 的 section（aria-label 为卡片标题）与 mount.ts:42-53 的 turnTail 条目。
func (a *desktop) actionCardView(c *ui.Context, message transcriptMessage, turn int) {
	card, ok := a.actionCardOf(message, turn)
	if !ok {
		return
	}
	dark := c.Theme().Dark
	draft := actionCardDraftFor(a.sessionID, card.ID)
	a.refreshActionCardDecision(card, draft)
	frame := actionCardFrame{
		Draft:    draft,
		Summary:  func() { a.actionCardSummary(c, card, draft) },
		Fallback: func() { a.actionCardFallbackBody(c, card, draft) },
		Folded: func(text, expandLabel, collapseLabel string, open *bool) {
			actionCardFoldedText(c, text, expandLabel, collapseLabel, open)
		},
	}
	section := ui.Column(c).FillWidth().Clip().
		Margin(actionCardMarginY, 0, actionCardMarginY, 0).
		Border(0.5, officialBorderL2(dark)).Radius(actionCardRadius).
		Background(officialCardLayer1(dark)).TextColor(c.Theme().Text).Label(card.Title)
	section.Children(func() {
		if a.renderNativeActionCard(c, card, frame) {
			return
		}
		if body, ok := officialActionCardBodies[card.Action]; ok {
			body.Render(a, c, card, frame)
			return
		}
		frame.Fallback()
	})
}

// actionCardFallbackBody is FallbackBody (Card.tsx:130-157): title, folded
// brief, the recorded phase copy or the refusal, and Not now while the card is
// unstarted.
func (a *desktop) actionCardFallbackBody(c *ui.Context, card actionCard, draft *actionCardDraft) {
	// Card.tsx:69-101 admits controls from the Host projection, not a local
	// fence. Keep an already dispatched dismiss visible but disabled while pending.
	admitted := (a.client != nil || a.plugins.call != nil) && draft.HostView.matches(a.client, a.sessionID, card) &&
		!draft.HostView.Loading && draft.HostView.Problem == ""
	ui.Column(c).FillWidth().Padding(actionCardBodyPadTop, actionCardBodyPadX, actionCardBodyPadBelow, actionCardBodyPadX).
		Children(func() {
			a.actionCardSummary(c, card, draft)
			if draft.Decision == "dismissed" {
				actionCardStatus(c, actionCardCopy(c, "dismissed")).Role(ui.RoleStatus)
			}
			if draft.Feedback != "" {
				actionCardStatus(c, actionCardCopy(c, draft.Feedback)).Role(ui.RoleAlert)
			}
			if draft.Decision == "" && (admitted || draft.Busy) {
				ui.Row(c).FillWidth().Justify(ui.End).Gap(actionCardFooterGap).
					Margin(actionCardFooterTop, 0, 0, 0).Children(func() {
					if actionCardGhostButton(c, actionCardText(c, "暂不需要"), draft.Busy).Clicked() {
						a.runActionCardVerb(card, draft, "dismiss", nil)
					}
				})
			}
		})
}

// actionCardSectionBody is the body wrapper every kind uses for the frame's
// `.body` box (Card.module.css:2).
func actionCardSectionBody(c *ui.Context, dark bool) ui.Element {
	return ui.Column(c).FillWidth().Padding(actionCardBodyPadTop, actionCardBodyPadX, actionCardBodyPadBelow, actionCardBodyPadX)
}

// actionCardModulePlatform is --dsw-alias-bg-module-platform: neutral-bluish-60
// in light and neutral-bluish-800 in dark (design-platform.css:189, :341 with
// :68, :72).
func actionCardModulePlatform(dark bool) ui.Color {
	if dark {
		return ui.Hex("#353638")
	}
	return ui.Hex("#f5f6f7")
}

// actionCardSkeleton is --dsw-alias-bg-skeleton (design-platform.css:192, :344).
func actionCardSkeleton(dark bool) ui.Color {
	if dark {
		return ui.RGBA(255, 255, 255, 0.08)
	}
	return ui.RGBA(0, 0, 0, 0.04)
}
