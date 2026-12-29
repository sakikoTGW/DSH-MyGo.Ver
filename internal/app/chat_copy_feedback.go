package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

const copyFeedbackDuration = time.Second

type chatCopyFeedback struct {
	key     string
	attempt uint64
	fresh   bool
	failed  bool
	until   time.Time
}

// Resolve the payload only on a click. A recycled row or a newer click must
// never inherit the result of an earlier clipboard request.
func chatCopyControl(c *ui.Context, button ui.Element, key string, text func() string, idle, success string) (label string, copied, failed bool) {
	state := ui.Local(button, "chat-copy", func() chatCopyFeedback { return chatCopyFeedback{} })
	if state == nil {
		return idle, false, false
	}
	clicked := button.Clicked()
	if clicked || state.key != key {
		*state = chatCopyFeedback{key: key, attempt: state.attempt + 1}
	}
	if clicked && text != nil {
		if payload := text(); strings.TrimSpace(payload) != "" {
			attempt := state.attempt
			c.WriteClipboardThen(payload, func(err error) {
				if state.attempt == attempt {
					state.fresh, state.failed = true, err != nil
				}
			})
		}
	}

	// The callback requests a frame. Start the visible interval on that
	// frame, even when the host took a while to complete the write.
	now := c.Now()
	if state.fresh {
		state.fresh = false
		state.until = now.Add(copyFeedbackDuration)
	}
	label = idle
	if now.Before(state.until) {
		c.After(state.until.Sub(now))
		copied, failed = !state.failed, state.failed
		if failed {
			label = localizedText(c, "复制失败，点击重试", "Copy failed. Click to retry")
		} else {
			label = success
		}
	}
	button.Label(label).Tooltip(label)
	return label, copied, failed
}
