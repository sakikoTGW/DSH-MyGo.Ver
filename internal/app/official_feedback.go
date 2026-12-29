package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"dsh-mygo/internal/host/dsh"
	"github.com/egoist/mygo/ui"
)

// Message feedback reproduces ui-message-feedback's two surfaces over the
// official `messageFeedback` / `sessionFeedback` Remotes:
//
//   - MessageFeedbackActions.tsx:59-119 + MessageFeedbackActions.module.css:1-48:
//     two 28x28 buttons with 8px corners, 6px padding and a 16px glyph, in the
//     assistant message's icon row after copy. A recorded rating shows the
//     filled glyph and a click retracts it; an unrecorded rating opens the
//     dialog and only records after submission.
//   - FeedbackDialog.tsx:86-125 + FeedbackDialog.module.css:1-105: one dialog
//     for the Session and for a message. A 488px card with the 28px radius,
//     24px gap, 7 category chips (28px high, 12px side padding, 8px radius,
//     13px/18px), a 116-280px detail field (18px top margin, 12/14 padding,
//     16px radius, 14px/22px), and a full-width 44px submit button.
//
// The dialog is shared with `/feedback` (dialog.ts:1-15): the Session target
// records through `sessionFeedback/record`, a message target through
// `messageFeedback/put`. The dialog draft and the one list read live in the
// Session record (session_meta.go) so every control in a Session shares them.
// A message target is the assistant message UUID its transcript row carries
// (presentation.go transcriptMessage.MessageID), never the row's event seq: the
// Host accepts only `deriveEventMessage(event)?.id` of an append-origin
// assistant/message event (packages/feedback/message-feedback/src/index.ts:
// 172-175, types.ts:20-22).
//
// Runtime probe: the native bridge mounts the official
// `@deepseek-ai/dsh-message-feedback` package when the installed runtime ships
// it (internal/dsh/bridge.mjs mountMessageFeedback), which serves this file's
// `messageFeedback/list`, `messageFeedback/put`, and `messageFeedback/delete`
// calls for real. A runtime without the package keeps the access gate closed:
// messageFeedbackActions renders no pair and the shared dialog reports the
// missing service and methods instead of pretending to record a rating. A row
// without a durable UUID keeps the same gate: no pair, rather than a target the
// Host would reject as `target-not-found` (MessageFeedbackActions.tsx:26-27).
const (
	// feedbackRowGap is MessageIconActions.module.css:5-10.
	feedbackRowGap = float32(8)

	// feedbackChipHeight / feedbackChipPadX / feedbackChipGap / feedbackChipFont
	// / feedbackChipLine are FeedbackDialog.module.css:9-27.
	feedbackChipHeight = float32(28)
	feedbackChipPadX   = float32(12)
	feedbackChipGap    = float32(8)
	feedbackChipFont   = float32(13)
	feedbackChipLine   = float32(18)

	// feedbackDialogWidth / feedbackDialogGap / feedbackDialogRadius are
	// FeedbackDialog.module.css:1-13 (--dsw-radius-panel = 28).
	feedbackDialogWidth  = float32(488)
	feedbackDialogGap    = float32(24)
	feedbackDialogRadius = float32(28)

	// feedbackDetail* are FeedbackDialog.module.css:60-90.
	feedbackDetailMinHeight = float32(116)
	feedbackDetailMaxHeight = float32(280)
	feedbackDetailPadX      = float32(14)
	feedbackDetailPadY      = float32(12)
	feedbackDetailRadius    = float32(16) // --dsw-radius-lg
	feedbackDetailFont      = float32(14)
	feedbackDetailLine      = float32(22)

	// feedbackSubmitHeight / feedbackSubmitFont are FeedbackDialog.module.css:92-98.
	feedbackSubmitHeight = float32(44)
	feedbackSubmitFont   = float32(14)

	// feedbackToastHold and feedbackToastFailureHold are Toast.tsx:8-10
	// (hold 3000 + fade 1000) and FeedbackDialog.tsx:82 (failed submission
	// holds 6000).
	feedbackToastHold        = 4 * time.Second
	feedbackToastFailureHold = 7 * time.Second
)

// feedbackItem is one durable MessageFeedbackItem
// (packages/feedback/message-feedback/src/types.ts, the put/list result item).
type feedbackItem struct {
	MessageID string `json:"messageId"`
	Rating    string `json:"rating"`
	Note      string `json:"note,omitempty"`
	Category  string `json:"category,omitempty"`
	Version   string `json:"version"`
	CreatedAt int64  `json:"createdAt"`
	UpdatedAt int64  `json:"updatedAt"`
}

// feedbackDialogState is the one open dialog's draft plus the acknowledgement
// or failure toast (dialog.ts:21-32). Target is empty for the Session target.
type feedbackDialogState struct {
	Open       bool
	Target     string
	Rating     string
	Category   string
	Text       string
	Submitting bool
	Failure    string
	Toast      string
	ToastError bool
	ToastUntil time.Time
}

// feedbackCategories is FeedbackDialog.tsx:23-32 in presentation order.
var feedbackCategories = []string{
	"task-result",
	"instruction-following",
	"product-interaction",
	"service-stability",
	"resource-cost",
	"security-privacy-permission",
	"other",
}

// feedbackCategoryLabel is `category.<id>` from ui-message-feedback's zh/en
// dictionaries (locales.ts:13-19, :47-53).
func feedbackCategoryLabel(c *ui.Context, category string) string {
	switch category {
	case "task-result":
		return officialText(c, "任务结果")
	case "instruction-following":
		return officialText(c, "指令理解与遵循")
	case "product-interaction":
		return officialText(c, "产品功能与交互")
	case "service-stability":
		return officialText(c, "稳定性和速度")
	case "resource-cost":
		return officialText(c, "资源使用与费用")
	case "security-privacy-permission":
		return officialText(c, "安全隐私与权限")
	case "other":
		return officialText(c, "其他")
	}
	return category
}

// feedbackMessageID is the assistant message identity one feedback item
// addresses: the durable AssistantMessage.id (a UUID created by
// packages/llm/llm/src/message.ts:246-252), which the transcript row carries as
// its MessageID. `messageFeedback/put` accepts only an id equal to
// `deriveEventMessage(event)?.id` of an append-origin assistant/message event
// (packages/feedback/message-feedback/src/index.ts:172-175), so the row's event
// seq — the ID the row is keyed by — is never a valid target. A row with no
// durable UUID (a live stream row, or a flat fallback) reports "" and gets no
// controls.
func feedbackMessageID(message transcriptMessage) string {
	return message.MessageID
}

// ensureSessionFeedback performs the Session's one `messageFeedback/list` read
// (controller.ts:41-46,114-121: every per-message control mounts, the read runs
// once). The assistant icon row calls it; later calls are no-ops.
func (a *desktop) ensureSessionFeedback() {
	sessionID, client := a.sessionID, a.client
	if sessionID == "" || client == nil || a.window == nil {
		return
	}
	meta := a.sessionState()
	if meta.FeedbackLoaded || meta.FeedbackLoading || meta.FeedbackUnsupported {
		return
	}
	meta.FeedbackLoading = true
	a.syncSessionState(meta)
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 15*time.Second)
		defer cancel()
		raw, err := client.Call(ctx, "messageFeedback", "list", map[string]any{"sessionId": sessionID})
		a.window.Update(func() {
			m := a.sessionMetas[sessionID]
			if m == nil {
				return
			}
			m.FeedbackLoading = false
			if err != nil {
				if feedbackCapabilityMissing(err) {
					m.FeedbackUnsupported = true
				} else {
					m.FeedbackError = feedbackFailureText(err)
				}
			} else if code, ok := feedbackBusinessCode(raw, &m.MessageFeedback); !ok {
				m.FeedbackError = officialFeedbackCodeText(code)
			} else {
				m.FeedbackLoaded = true
				m.FeedbackError = ""
			}
			if a.sessionID == sessionID {
				a.sessionMeta = *m
			}
		})
	}()
}

// feedbackBusinessCode decodes one `{ok, value}` business result and, on
// success, stores the items keyed by their assistant message UUID
// (MessageFeedbackItem.messageId, types.ts:20-22). It returns the failure code
// and whether the result succeeded.
func feedbackBusinessCode(raw json.RawMessage, items *map[string]feedbackItem) (string, bool) {
	var result struct {
		OK    bool `json:"ok"`
		Value struct {
			Items []feedbackItem `json:"items"`
		} `json:"value"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return "invalid-response", false
	}
	if !result.OK {
		code := result.Error.Code
		if code == "" {
			code = "invalid-response"
		}
		return code, false
	}
	if items != nil {
		next := map[string]feedbackItem{}
		for _, item := range result.Value.Items {
			next[item.MessageID] = item
		}
		*items = next
	}
	return "", true
}

// officialFeedbackCodeText is ui-message-feedback's error copy
// (locales.ts:21-24): a conflict says the latest state was reconciled, every
// other rejection reads the generic save failure.
func officialFeedbackCodeText(code string) string {
	if code == "version-conflict" {
		return "这条反馈已在别处改动，已显示最新状态"
	}
	if code == "note-too-large" {
		return "描述太长，请缩短后再提交"
	}
	return "反馈保存失败"
}

// feedbackFailureText turns one transport failure into the dialogue's failure
// line. Capability absence is encoded as FeedbackUnsupported instead.
func feedbackFailureText(err error) string {
	var requestError *dsh.RequestError
	if errors.As(err, &requestError) {
		if feedbackCapabilityMissing(err) {
			return ""
		}
		return officialFeedbackCodeText(requestError.Code)
	}
	return "反馈保存失败"
}

// feedbackCapabilityMissing reports the bridge refusals that mean the Host
// runtime does not serve message feedback at all. The shell then renders no
// per-message controls rather than a permanent error, like the official access
// gate (MessageFeedbackActions.tsx:27).
func feedbackCapabilityMissing(err error) bool {
	var requestError *dsh.RequestError
	if !errors.As(err, &requestError) {
		return false
	}
	switch requestError.Code {
	case "native/method-not-allowed", "native/wrong-runtime", "message-not-found":
		return true
	}
	return strings.HasPrefix(requestError.Code, "gateway/")
}

// feedbackRecord is the transcript-friendly alias used by the plan/deliverables
// surfaces for their own bridge calls.
type feedbackCallResult struct {
	OK    bool            `json:"ok"`
	Value json.RawMessage `json:"value"`
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

// feedbackRating is one message's recorded judgment, read by the icon row.
func (a *desktop) feedbackRating(message transcriptMessage) (rating, version string) {
	messageID := feedbackMessageID(message)
	if messageID == "" {
		return "", ""
	}
	if a.sessionMeta.MessageFeedback == nil {
		return "", ""
	}
	item, ok := a.sessionMeta.feedbackFor(messageID)
	if !ok {
		return "", ""
	}
	return item.Rating, item.Version
}

// messageFeedbackActions is the Like/Dislike pair that rides the assistant icon
// row between copy and the extra actions (MessageFeedbackActions.tsx:1-8,
// MessageIconActions.tsx:65). The pair stays absent while the Host does not
// serve message feedback, and a failed load renders the official failure line.
func (a *desktop) messageFeedbackActions(c *ui.Context, message transcriptMessage, metrics messageActionMetrics) {
	if message.Role != "assistant" || message.Kind != "text" || message.Live {
		return
	}
	// MessageFeedbackActions.tsx:26-27 renders nothing without Host access to
	// `messageFeedback/put`. A row that carries no durable assistant message
	// UUID has no target the Host would accept (index.ts:172-175), so the pair
	// stays absent instead of recording against the event seq.
	if feedbackMessageID(message) == "" {
		return
	}
	a.ensureSessionFeedback()
	if a.sessionMeta.FeedbackUnsupported {
		return
	}
	rating, _ := a.feedbackRating(message)
	likeLabel := officialText(c, "好的回答")
	if rating == "positive" {
		likeLabel = officialText(c, "取消标记")
	}
	dislikeLabel := officialText(c, "有问题的回答")
	if rating == "negative" {
		dislikeLabel = officialText(c, "取消标记")
	}
	a.feedbackActionButton(c, metrics, "like", rating == "positive", likeLabel, func() {
		a.chooseMessageFeedback(message, "positive")
	})
	a.feedbackActionButton(c, metrics, "dislike", rating == "negative", dislikeLabel, func() {
		a.chooseMessageFeedback(message, "negative")
	})
	if a.sessionMeta.FeedbackError != "" {
		appText(c, officialText(c, a.sessionMeta.FeedbackError)).FontSize(13).FixedLineHeight(20).
			TextColor(c.Theme().TextMuted).Margin(0, 0, 0, 0).Padding(0, 0, 0, 4).SingleLine()
	}
}

// feedbackActionButton is one rating control: tertiary ink at rest,
// secondary ink and the interactive hover fill while hovered, the filled glyph
// for a recorded rating (MessageFeedbackActions.module.css:1-48).
func (a *desktop) feedbackActionButton(c *ui.Context, metrics messageActionMetrics, kind string, active bool, label string, click func()) {
	button := ui.ButtonBase(c).Size(metrics.button, metrics.button).Center().Shrink(0).Radius(8).
		Padding(6).Label(label).Tooltip(label).Cursor(ui.CursorPointer).TextColor(c.Theme().TextMuted)
	if button.Hovered() {
		button.Background(c.Theme().SurfaceHover).TextColor(labelSecondary)
	}
	button.Children(func() {
		icon := kind + "-outline-regular"
		if active {
			icon = kind + "-fill-regular"
		}
		glyph(c, icon, metrics.glyph)
	})
	if button.Clicked() && click != nil {
		click()
	}
}

// chooseMessageFeedback mirrors MessageFeedbackActions.tsx:58-74: a recorded
// rating retracts; any other click opens the dialog, which records only after
// submission.
func (a *desktop) chooseMessageFeedback(message transcriptMessage, rating string) {
	messageID := feedbackMessageID(message)
	if messageID == "" {
		return
	}
	meta := a.sessionState()
	item, recorded := meta.feedbackFor(messageID)
	if recorded && item.Rating == rating {
		a.retractMessageFeedback(message, item)
		return
	}
	a.openFeedbackDialog(messageID, rating)
}

// openSessionFeedback opens the Session-level target of the shared dialog, the
// same one `/feedback` records through (dialog.ts:15-18).
func (a *desktop) openSessionFeedback() {
	a.openFeedbackDialog("", "")
}

// openFeedbackDialog replaces any open draft (dialog.ts:62-65).
func (a *desktop) openFeedbackDialog(target, rating string) {
	if a.sessionID == "" {
		return
	}
	meta := a.sessionState()
	state := meta.feedbackDialog()
	toast, toastUntil := state.Toast, state.ToastUntil
	// An earlier submission may still complete after this dialog replaces it.
	meta.FeedbackDialog = &feedbackDialogState{Open: true, Target: target, Rating: rating, Toast: toast, ToastUntil: toastUntil}
	a.syncSessionState(meta)
}

// dismissFeedbackDialog discards the draft and keeps a toast on screen
// (dialog.ts:68-71).
func (a *desktop) dismissFeedbackDialog() {
	if a.sessionID == "" {
		return
	}
	meta := a.sessionState()
	state := meta.feedbackDialog()
	toast, toastUntil := state.Toast, state.ToastUntil
	meta.FeedbackDialog = &feedbackDialogState{Toast: toast, ToastUntil: toastUntil}
	a.syncSessionState(meta)
}

// feedbackDialogOpen reports whether the shared dialog owns the overlay.
func (a *desktop) feedbackDialogOpen() bool {
	return a.sessionID != "" && a.sessionMeta.FeedbackDialog != nil && a.sessionMeta.FeedbackDialog.Open
}

// submitFeedbackDraft records the open draft (dialog.ts:83-108). Success closes
// the dialog and raises the acknowledgement toast; a failure keeps the dialog
// open with its code.
func (a *desktop) submitFeedbackDraft() {
	if a.sessionID == "" || a.client == nil {
		return
	}
	sessionID, client := a.sessionID, a.client
	meta := a.sessionState()
	state := meta.feedbackDialog()
	if !state.Open || state.Submitting {
		return
	}
	state.Submitting = true
	state.Failure = ""
	a.syncSessionState(meta)
	target, rating := state.Target, state.Rating
	text := strings.TrimSpace(state.Text)
	category := state.Category
	previous, hasPrevious := meta.feedbackFor(target)
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 20*time.Second)
		defer cancel()
		var err error
		if target == "" {
			request := map[string]any{"sessionId": sessionID}
			if text != "" {
				request["text"] = text
			}
			if category != "" {
				request["category"] = category
			}
			var raw json.RawMessage
			raw, err = client.Call(ctx, "sessionFeedback", "record", request)
			if err == nil {
				var result feedbackCallResult
				if json.Unmarshal(raw, &result) != nil || !result.OK {
					code := result.Error.Code
					if code == "" {
						code = "invalid-response"
					}
					err = &dsh.RequestError{Code: code}
				}
			}
		} else {
			request := map[string]any{"sessionId": sessionID, "messageId": target, "rating": rating}
			if text != "" {
				request["note"] = text
			}
			if category != "" {
				request["category"] = category
			}
			if hasPrevious {
				request["ifVersion"] = previous.Version
			} else {
				request["ifVersion"] = nil
			}
			var raw json.RawMessage
			raw, err = client.Call(ctx, "messageFeedback", "put", request)
			if err == nil {
				var result struct {
					OK    bool         `json:"ok"`
					Value feedbackItem `json:"value"`
					Error struct {
						Code    string        `json:"code"`
						Current *feedbackItem `json:"current"`
					} `json:"error"`
				}
				if json.Unmarshal(raw, &result) != nil {
					err = fmt.Errorf("invalid feedback response")
				} else if result.OK {
					a.rememberFeedbackAfterCall(sessionID, target, &result.Value)
				} else {
					if result.Error.Code == "version-conflict" {
						a.rememberFeedbackAfterCall(sessionID, target, result.Error.Current)
					}
					if result.Error.Code == "" {
						result.Error.Code = "invalid-response"
					}
					err = &dsh.RequestError{Code: result.Error.Code}
				}
			}
		}
		a.window.Update(func() {
			m := a.sessionMetas[sessionID]
			if m == nil || m.FeedbackDialog != state {
				return
			}
			state.Submitting = false
			if err != nil {
				state.Failure = officialFeedbackCodeText(feedbackCodeOf(err))
				if feedbackCapabilityMissing(err) {
					state.Failure = "反馈保存失败"
					a.notice = "消息反馈服务未接入：当前 Host 运行时没有 messageFeedback 服务（缺失方法：messageFeedback/list、messageFeedback/put、messageFeedback/delete）。"
				}
				if a.sessionID == sessionID {
					a.sessionMeta = *m
				}
				return
			}
			state.Open = false
			state.Target, state.Rating, state.Category, state.Text, state.Failure = "", "", "", "", ""
			state.Toast = officialTextForLocale("感谢你的反馈")
			state.ToastError = false
			state.ToastUntil = time.Now().Add(feedbackToastHold)
			if a.sessionID == sessionID {
				a.sessionMeta = *m
			}
			a.repaintAfter(feedbackToastHold)
		})
	}()
}

// rememberFeedbackAfterCall applies a put/delete reply's item to the Session
// record, so the icon row's filled state is the Host's committed value.
func (a *desktop) rememberFeedbackAfterCall(sessionID, messageID string, item *feedbackItem) {
	m := a.sessionMetas[sessionID]
	if m == nil {
		return
	}
	m.rememberFeedback(messageID, item)
	if a.sessionID == sessionID {
		a.sessionMeta = *m
	}
}

// retractMessageFeedback removes one matching committed rating (retract,
// controller.ts:172-187): a stale retraction is a no-op.
func (a *desktop) retractMessageFeedback(message transcriptMessage, item feedbackItem) {
	sessionID, client := a.sessionID, a.client
	messageID := feedbackMessageID(message)
	if sessionID == "" || client == nil || messageID == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(a.appContext(), 20*time.Second)
		defer cancel()
		raw, err := client.Call(ctx, "messageFeedback", "delete", map[string]any{
			"sessionId": sessionID, "messageId": messageID, "ifVersion": item.Version,
		})
		var failureCode string
		if err == nil {
			var result struct {
				OK    bool `json:"ok"`
				Error struct {
					Code    string        `json:"code"`
					Current *feedbackItem `json:"current"`
				} `json:"error"`
			}
			if json.Unmarshal(raw, &result) != nil {
				failureCode = "invalid-response"
			} else if !result.OK {
				failureCode = result.Error.Code
				if failureCode == "version-conflict" {
					a.rememberFeedbackAfterCall(sessionID, messageID, result.Error.Current)
				}
				if failureCode == "" {
					failureCode = "invalid-response"
				}
			}
		} else if !feedbackCapabilityMissing(err) {
			failureCode = feedbackCodeOf(err)
		}
		a.window.Update(func() {
			m := a.sessionMetas[sessionID]
			if m == nil {
				return
			}
			if err == nil && failureCode == "" {
				m.rememberFeedback(messageID, nil)
			}
			state := m.feedbackDialog()
			state.Failure = ""
			if failureCode != "" {
				state.Failure = officialFeedbackCodeText(failureCode)
				state.Toast = state.Failure
				state.ToastError = true
				state.ToastUntil = time.Now().Add(feedbackToastFailureHold)
			} else {
				state.Toast = officialTextForLocale("已取消标记")
				state.ToastError = false
				state.ToastUntil = time.Now().Add(feedbackToastHold)
			}
			if a.sessionID == sessionID {
				a.sessionMeta = *m
			}
			a.repaintAfter(state.ToastUntil.Sub(time.Now()))
		})
	}()
}

// feedbackCodeOf reads the business code of one transport failure.
func feedbackCodeOf(err error) string {
	var requestError *dsh.RequestError
	if errors.As(err, &requestError) && requestError.Code != "" {
		return requestError.Code
	}
	return "invalid-response"
}

// feedbackOverlay draws the shared dialog and its transient toast. The composer
// calls it because the official seat is `conversation.input.overlay`
// (FeedbackDialog.tsx:1-8), which lives inside the composer card's entry.
func (a *desktop) feedbackOverlay(c *ui.Context) {
	if a.sessionID == "" {
		return
	}
	meta := a.sessionState()
	a.feedbackToastView(c, meta)
	state := meta.FeedbackDialog
	if state == nil || !state.Open {
		return
	}
	dark := c.Theme().Dark
	viewportWidth, viewportHeight := c.Size()
	// Reserve room for the category rows, log disclosure and failure text.
	detailHeight := clampFloat(feedbackDetailMinHeight, viewportHeight-420, feedbackDetailMaxHeight)
	open := true
	pageDialogBase(c.Key("official-feedback-dialog"), &open, func(backdrop, panel ui.Element) {
		backdrop.Background(ui.RGBA(0, 0, 0, .4))
		panel.Column().Width(min(feedbackDialogWidth, viewportWidth-32)).MaxWidthPercent(96).
			Padding(24).Gap(feedbackDialogGap).Radius(feedbackDialogRadius).
			Background(c.Theme().Surface).Border(0.5, officialBorderL1(dark)).
			Label(officialText(c, "提交反馈")).Children(func() {
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				appText(c, officialText(c, "提交反馈")).FontSize(16).FontWeight(600).Grow(1).MinWidth(0)
				if iconButton(c, "close-outline-regular", officialText(c, "关闭")).Clicked() {
					open = false
				}
			})
			ui.Row(c).Wrap().FillWidth().Gap(feedbackChipGap).Children(func() {
				for _, category := range feedbackCategories {
					selected := state.Category == category
					chip := ui.ButtonBase(c).Height(feedbackChipHeight).Padding(0, feedbackChipPadX).
						Radius(8).Label(feedbackCategoryLabel(c, category)).Cursor(ui.CursorPointer).
						Border(0.5, feedbackBorderL4(dark)).TextColor(c.Theme().Text)
					textColor := c.Theme().Text
					if selected {
						chip.Background(feedbackPrimaryFill(dark)).TextColor(feedbackPrimaryInk(dark)).
							BorderColor(feedbackPrimaryFill(dark))
						textColor = feedbackPrimaryInk(dark)
					} else if chip.Hovered() {
						chip.Background(c.Theme().SurfaceHover)
					}
					if state.Submitting {
						chip.Opacity(.4).Disabled(true)
					}
					chip.Children(func() {
						appText(c, feedbackCategoryLabel(c, category)).FontSize(feedbackChipFont).
							FixedLineHeight(feedbackChipLine).TextColor(textColor)
					})
					if chip.Clicked() && !state.Submitting {
						if selected {
							state.Category = ""
						} else {
							state.Category = category
						}
					}
				}
			})
			maxLines := int((detailHeight - 2*feedbackDetailPadY) / feedbackDetailLine)
			ui.Column(c).FillWidth().Padding(feedbackDetailPadY, feedbackDetailPadX).Radius(feedbackDetailRadius).
				Border(0.5, feedbackBorderL4(dark)).Background(officialCardLayer1(dark)).Children(func() {
				area := ui.TextAreaBase(c, &state.Text).Lines(4, maxLines).FillWidth().Padding(0).
					MinHeight(feedbackDetailMinHeight - 2*feedbackDetailPadY).MaxHeight(float32(maxLines) * feedbackDetailLine).
					FontSize(feedbackDetailFont).FixedLineHeight(feedbackDetailLine).
					Label(officialText(c, "反馈详情")).Placeholder(officialStreamText(c, "请描述你遇到的问题或建议", "Describe the issue or share a suggestion"))
				area.TextColor(c.Theme().Text).Disabled(state.Submitting)
			})
			appText(c, officialStreamText(c, "提交时会附带当前对话的日志。", "Your feedback will include logs from this conversation.")).
				FontSize(13).FixedLineHeight(20).TextColor(c.Theme().TextMuted).FillWidth().Wrap()
			submit := ui.ButtonBase(c).FillWidth().Height(feedbackSubmitHeight).Center().
				Radius(feedbackDetailRadius).Background(feedbackPrimaryFill(dark)).
				Label(officialText(c, "提交")).Cursor(ui.CursorPointer)
			submit.TextColor(feedbackPrimaryInk(dark))
			if state.Submitting {
				submit.Disabled(true).Opacity(.4)
			} else if submit.Hovered() {
				submit.Background(feedbackPrimaryHover(dark))
			}
			submit.Children(func() {
				label := officialText(c, "提交")
				if state.Submitting {
					label = officialStreamText(c, "提交中…", "Submitting…")
				}
				appText(c, label).FontSize(feedbackSubmitFont).FontWeight(500).TextColor(feedbackPrimaryInk(dark))
			})
			if submit.Clicked() && !state.Submitting {
				a.submitFeedbackDraft()
			}
			if state.Failure != "" {
				appText(c, officialText(c, state.Failure)).FontSize(12).FixedLineHeight(18).
					TextColor(c.Theme().Danger).FillWidth().MaxLines(3)
			}
		})
	})
	if !open {
		a.dismissFeedbackDialog()
	}
}

// feedbackToastView is the acknowledgement/failure toast anchored over the
// composer card: a 1-line pill above the card that retires after its hold
// (FeedbackDialog.tsx:67-85: the acknowledgement holds 3000ms, a failure 6000).
func (a *desktop) feedbackToastView(c *ui.Context, meta *sessionMeta) {
	state := meta.FeedbackDialog
	if state == nil || state.Toast == "" {
		return
	}
	if !time.Now().Before(state.ToastUntil) {
		state.Toast = ""
		return
	}
	dark := c.Theme().Dark
	color := c.Theme().Text
	icon := "check-circle-outline-regular"
	if state.ToastError {
		color = c.Theme().Danger
		icon = "warning-outline-regular"
	}
	ui.Row(c).AlignSelf(ui.Center).Padding(8, 14).Radius(12).Gap(8).AlignItems(ui.Center).
		Background(surfaceMenu(dark)).Border(0.5, officialBorderL1(dark)).Children(func() {
		glyph(c, icon, 14).TextColor(color)
		appText(c, state.Toast).FontSize(13).FixedLineHeight(20).TextColor(color).SingleLine()
	})
}

// feedbackDialogView is the standalone entry point for a caller that renders
// overlays at the root. It is the same overlay feedbackOverlay draws.
func (a *desktop) feedbackDialogView(c *ui.Context) { a.feedbackOverlay(c) }

// feedbackBorderL4 is --dsw-alias-border-l4 (design-platform.css:199, :351).
func feedbackBorderL4(dark bool) ui.Color {
	if dark {
		return ui.RGBA(255, 255, 255, 0.2)
	}
	return ui.RGBA(0, 0, 0, 0.16)
}

// feedbackPrimaryFill is --dsw-alias-button-primary-fill =
// --dsw-alias-brand-primary: neutral-bluish-1000 in light, neutral-bluish-50 in
// dark (design-platform.css:203, :355; FeedbackDialog.module.css:46-50).
func feedbackPrimaryFill(dark bool) ui.Color {
	if dark {
		return ui.Hex("#f9fafb")
	}
	return ui.Hex("#0f1115")
}

// feedbackPrimaryHover darkens the filled submit control on hover; the
// primitive Button has no separate token for it, so the neighbouring palette
// step stands in.
func feedbackPrimaryHover(dark bool) ui.Color {
	if dark {
		return ui.Hex("#e4edfd")
	}
	return ui.Hex("#2c2c2e")
}

// feedbackPrimaryInk is --dsw-alias-label-primary-foreground: neutral-bluish-00
// in light, neutral-bluish-1000 in dark (design-platform.css:257, :409).
func feedbackPrimaryInk(dark bool) ui.Color {
	if dark {
		return ui.Hex("#0f1115")
	}
	return ui.Hex("#ffffff")
}
