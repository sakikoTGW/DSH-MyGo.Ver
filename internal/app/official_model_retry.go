package app

import (
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// retryAttempt is one scheduled model-request retry (llm/llm-retry/src/types.ts:6-48).
type retryAttempt struct {
	Retry          int
	MaxRetries     int
	DelayMs        int
	FailureCode    string
	FailureMessage string
	// State is scheduled, started or cancelled: the retry waits, the next
	// request started, or the owning step/turn ended before it could run.
	State string
	Seq   int64
}

// retryRecord is one retry chain, keyed by its retryId: every re-schedule of the
// same request updates the chain instead of adding a card (retry.ts:44-87).
type retryRecord struct {
	ID       string
	Turn     int
	Step     int
	Attempts []retryAttempt
	Current  int
}

// retryEvents are the event types this projection consumes.
var retryEvents = []string{"llm/retry", "llm/retry-started"}

// applyModelRetry records one scheduled retry. The first retry of a chain creates
// the row; a later one updates it.
func (t *transcript) applyModelRetry(event sessionEvent) {
	var data struct {
		RetryID    string `json:"retryId"`
		Turn       int    `json:"turn"`
		Step       int    `json:"step"`
		Retry      int    `json:"retry"`
		MaxRetries int    `json:"maxRetries"`
		DelayMs    int    `json:"delayMs"`
		Failure    struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"failure"`
	}
	if json.Unmarshal(event.Data, &data) != nil || data.RetryID == "" || data.Retry <= 0 {
		return
	}
	t.ensureRetries()
	record := t.retries[data.RetryID]
	if record == nil {
		record = &retryRecord{ID: data.RetryID, Turn: data.Turn, Step: data.Step}
		t.retries[data.RetryID] = record
	}
	record.Turn, record.Step = data.Turn, data.Step
	attempt := retryAttempt{
		Retry: data.Retry, MaxRetries: data.MaxRetries, DelayMs: data.DelayMs,
		FailureCode: data.Failure.Code, FailureMessage: data.Failure.Message, State: "scheduled",
	}
	if event.Seq != nil {
		attempt.Seq = *event.Seq
	}
	for i := range record.Attempts {
		if record.Attempts[i].Retry == data.Retry {
			record.Attempts[i] = attempt
			t.setRetryRow(record)
			return
		}
	}
	record.Attempts = append(record.Attempts, attempt)
	record.Current = len(record.Attempts) - 1
	t.setRetryRow(record)
}

// applyRetryStarted marks the attempt whose wait ended and whose request began.
func (t *transcript) applyRetryStarted(event sessionEvent) {
	var data struct {
		RetryID string `json:"retryId"`
		Retry   int    `json:"retry"`
	}
	if json.Unmarshal(event.Data, &data) != nil || data.RetryID == "" {
		return
	}
	record := t.retries[data.RetryID]
	if record == nil {
		return
	}
	for i := range record.Attempts {
		if record.Attempts[i].Retry == data.Retry {
			record.Attempts[i].State = "started"
		}
	}
	t.setRetryRow(record)
}

// cancelRetries marks the scheduled attempts of a step or turn cancelled when
// the owning boundary closes before they run. step<0 closes the whole turn.
func (t *transcript) cancelRetries(turn, step int) {
	for _, record := range t.retries {
		changed := false
		for i := range record.Attempts {
			attempt := &record.Attempts[i]
			if attempt.State != "scheduled" || record.Turn != turn {
				continue
			}
			if step >= 0 && record.Step != step {
				continue
			}
			attempt.State = "cancelled"
			changed = true
		}
		if changed {
			t.setRetryRow(record)
		}
	}
}

func (t *transcript) ensureRetries() {
	if t.retries == nil {
		t.retries = map[string]*retryRecord{}
	}
}

// setRetryRow keeps the chain's row in place: it adds the row the first time and
// updates it afterwards.
func (t *transcript) setRetryRow(record *retryRecord) {
	row := transcriptMessage{ID: "retry:" + record.ID, Role: "event", Kind: "retry", Retry: record}
	t.upsert(row)
	// The retry row must not close the process group before it.
	t.reorderRetryRows()
}

// reorderRetryRows is a no-op today: a retry row is appended where it was first
// seen, which is the turn's process position. It exists so the projection has one
// place to change if the row must move later.
func (t *transcript) reorderRetryRows() {}

// retryStateLabel is the row's status copy (ui-chat/src/client/locale.ts:155-185).
func retryStateLabel(c *ui.Context, attempt retryAttempt) string {
	switch attempt.State {
	case "started":
		return localizedText(c, "已重试模型请求", "Model request retried")
	case "cancelled":
		return localizedText(c, "模型请求重试已取消", "Model retry cancelled")
	default:
		return localizedText(c, "正在重试模型请求", "Retrying the model request")
	}
}

// retryCountdown is the scheduled attempt's remaining seconds, anchored at the
// first local render as the official row does (MessageItem.tsx:68-97).
func retryCountdown(start time.Time, attempt retryAttempt) int {
	if attempt.State != "scheduled" || attempt.DelayMs <= 0 {
		return 0
	}
	remaining := time.Until(start.Add(time.Duration(attempt.DelayMs) * time.Millisecond))
	seconds := int(math.Ceil(remaining.Seconds()))
	if seconds < 1 {
		return 1
	}
	return seconds
}

// modelRetryView is RetryNodeView: a single tertiary line with the status, the
// attempt count and the countdown, whose disclosure opens the delay and the
// failure (MessageItem.tsx:63-127, MessageItem.module.css:192-265).
func (a *desktop) modelRetryView(c *ui.Context, m transcriptMessage) {
	record := m.Retry
	if record == nil || len(record.Attempts) == 0 {
		return
	}
	attempt := record.Attempts[record.Current]
	if attempt.State == "" {
		attempt.State = "scheduled"
	}
	state := ui.Local(c.Root(), "retry-countdown:"+record.ID, func() retryClock {
		return retryClock{start: time.Now()}
	})
	if state.start.IsZero() {
		state.start = time.Now()
	}
	key := "retry:" + record.ID
	open := a.expanded[key]
	color := c.Theme().TextMuted
	label := retryStateLabel(c, attempt)
	text := label
	if attempt.MaxRetries > 0 {
		text = fmt.Sprintf("%s（%d/%d）", label, attempt.Retry, attempt.MaxRetries)
	} else {
		text = fmt.Sprintf("%s（%d/∞）", label, attempt.Retry)
	}
	if seconds := retryCountdown(state.start, attempt); seconds > 0 {
		text = fmt.Sprintf("%s · %ds", text, seconds)
		a.repaintAfter(250 * time.Millisecond)
	}
	row := ui.ButtonBase(c).Row().FillWidth().Justify(ui.Start).Padding(2, 0).Gap(7).
		AlignItems(ui.Start).Cursor(ui.CursorPointer).Label(text).TextColor(color)
	if row.Hovered() {
		row.TextColor(c.Theme().Text)
	}
	row.Children(func() {
		appText(c, text).FontSize(13).FixedLineHeight(20).TextColor(color).
			Grow(1).MinWidth(0)
		chevron := "chevron-down-outline-regular"
		if open {
			chevron = "chevron-up-outline-regular"
		}
		glyph(c, chevron, 12).TextColor(color).Shrink(0).Margin(2, 0, 0, 0)
	})
	if row.Clicked() {
		a.setExpanded(key, !open)
	}
	if !open {
		return
	}
	ui.Column(c).FillWidth().Padding(3, 0, 0, 14).Gap(2).Children(func() {
		ui.Row(c).Gap(4).Children(func() {
			small(c, localizedText(c, "重试延迟：", "Retry delay: ")).FontSize(13).FixedLineHeight(18)
			appText(c, fmt.Sprintf("%d 毫秒", attempt.DelayMs)).FontSize(13).FixedLineHeight(18).
				TextColor(c.Theme().TextMuted)
		})
		if attempt.FailureMessage != "" {
			ui.Row(c).Gap(4).Children(func() {
				small(c, localizedText(c, "失败原因：", "Failure: ")).FontSize(13).FixedLineHeight(18)
				appText(c, attempt.FailureMessage).FontSize(13).FixedLineHeight(18).
					TextColor(c.Theme().TextMuted).Grow(1).MinWidth(0)
			})
		}
	})
}

// retryClock anchors one chain's countdown at its first local render.
type retryClock struct {
	start time.Time
}
