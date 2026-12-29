package app

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

const messageClockLineHeight = float32(24)

// MessageIconActions and TurnUsagePanel use the same type scale. Secondary
// labels follow the body by one step up to 14px, then two. Keep the default
// hit area and metadata legibility when the reader reduces the body size.
type messageActionMetrics struct {
	button, glyph, line, secondary float32
}

func (a *desktop) messageMetrics() messageActionMetrics {
	delta := max(0, a.chatFonts().textSize-14)
	return messageActionMetrics{
		button:    28 + delta,
		glyph:     16 + delta,
		line:      messageClockLineHeight + delta,
		secondary: max(13, 12+delta),
	}
}

// messageTimestamp finds the event time recorded for a durable message row.
// Rows of one assistant message carry the message seq with a block suffix, so
// the id is cut at its first colon. Live blocks have no durable event yet and
// therefore no clock, as MessageIconActions.tsx:50-54 omits time for transient
// messages.
func (a *desktop) messageTimestamp(m transcriptMessage) (int64, bool) {
	if m.Live {
		return 0, false
	}
	id := m.ID
	if i := strings.IndexByte(id, ':'); i >= 0 {
		id = id[:i]
	}
	seq, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return 0, false
	}
	ms, ok := a.sessionMeta.messageTimes[seq]
	if !ok || ms <= 0 {
		return 0, false
	}
	return ms, true
}

// messageClockText is ui-chat's message-chrome.ts:86-99 formatMessageClock:
// today is HH:mm, an earlier day this year adds the localized month/day, and
// another year adds the year. Templates follow the official dictionaries
// (ui-chat/src/client/locale.ts's clock.md/clock.ymd).
func messageClockText(ms int64, now time.Time, english bool) string {
	stamp := time.UnixMilli(ms)
	clock := fmt.Sprintf("%02d:%02d", stamp.Hour(), stamp.Minute())
	sameDay := stamp.Year() == now.Year() && stamp.Month() == now.Month() && stamp.Day() == now.Day()
	if sameDay {
		return clock
	}
	if english {
		if stamp.Year() == now.Year() {
			return fmt.Sprintf("%d/%d %s", int(stamp.Month()), stamp.Day(), clock)
		}
		return fmt.Sprintf("%d-%02d-%02d %s", stamp.Year(), int(stamp.Month()), stamp.Day(), clock)
	}
	if stamp.Year() == now.Year() {
		return fmt.Sprintf("%d月%d日 %s", int(stamp.Month()), stamp.Day(), clock)
	}
	return fmt.Sprintf("%d年%d月%d日 %s", stamp.Year(), int(stamp.Month()), stamp.Day(), clock)
}

// messageClockNow is the reference instant for the date-aware clock; a test
// pins it so a run at midnight cannot turn today's HH:mm into a date label.
var messageClockNow = time.Now

func (a *desktop) messageClock(c *ui.Context, m transcriptMessage) string {
	ms, ok := a.messageTimestamp(m)
	if !ok {
		return ""
	}
	return messageClockText(ms, messageClockNow(), officialLanguageID(c.Locale()) == "en")
}

func (a *desktop) messageClockLabel(c *ui.Context, text string, metrics messageActionMetrics, assistant bool) {
	if text == "" {
		return
	}
	if assistant {
		appText(c, text).FontSize(metrics.secondary - 1).FixedLineHeight(metrics.line).
			TextColor(c.Theme().TextMuted).Shrink(0).SingleLine()
		return
	}
	// With a large reading font, a historical date and the two user
	// actions may not fit side-by-side. Keep the complete time visible.
	shown := text
	if _, clock, dated := strings.Cut(text, " "); dated {
		room := a.chatReadingWidth(c) - 12 - metrics.button - feedbackRowGap
		if a.shelfEnabled() {
			room -= metrics.button + feedbackRowGap
		}
		if room < 240 {
			if w, _ := c.MeasureText(0, ui.Span{Text: text, Size: metrics.secondary}); w > room {
				shown = clock
			}
		}
	}
	label := appText(c, shown).FontSize(metrics.secondary).FixedLineHeight(metrics.line).
		TextColor(c.Theme().TextMuted).SingleLine().Padding(0, 12, 0, 0).MinWidth(0).Shrink(1)
	if shown != text {
		label.Tooltip(text).Label(text)
	}
}
