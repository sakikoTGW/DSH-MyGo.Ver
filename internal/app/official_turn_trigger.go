package app

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

// turnTriggerRecord is a non-user input that starts or continues a turn: the
// official message projection keeps it out of the logged-context rows and shows
// the trigger family row instead (conversation-nodes/message.ts:81-159).
type turnTriggerRecord struct {
	Kind string
	Seq  int64
}

// applyTurnTrigger records an empty retry continuation: the compact row that
// says generation continues (message.ts:140-156).
func (t *transcript) applyTurnTrigger(event sessionEvent, msg wireMessage) {
	seq := int64(0)
	if event.Seq != nil {
		seq = *event.Seq
	}
	id := "turn-trigger"
	if seq > 0 {
		id = "turn-trigger:" + strconv.FormatInt(seq, 10)
	}
	record := &turnTriggerRecord{Kind: msg.Source.Kind, Seq: seq}
	t.upsert(transcriptMessage{ID: id, Role: "event", Kind: "turn-trigger", TurnTrigger: record})
}

// turnTriggerView is the compact continuation row: icon, localized trigger
// title, no body (TurnTriggerNodeView.tsx:29-55 shows the compact form for an
// empty retry, and the same row names the waking family).
func (a *desktop) turnTriggerView(c *ui.Context, m transcriptMessage) {
	record := m.TurnTrigger
	if record == nil {
		return
	}
	title, icon := turnTriggerFace(c, record.Kind)
	color := c.Theme().TextMuted
	ui.Row(c).FillWidth().Height(24).Gap(6).AlignItems(ui.Center).Children(func() {
		glyph(c, icon, 14).TextColor(color)
		appText(c, title).FontSize(13).FixedLineHeight(24).TextColor(color)
	})
}

// turnTriggerFace maps a waking source kind to its title and glyph
// (turn-trigger.ts:30-87). Unknown kinds keep the generic request face.
func turnTriggerFace(c *ui.Context, kind string) (string, string) {
	switch kind {
	case "retry":
		return localizedText(c, "继续生成", "Continue generation"), "refresh-outline-regular"
	case "goal":
		return localizedText(c, "目标触发", "Goal"), "queue-outline-regular"
	case "schedule":
		return localizedText(c, "定时任务触发", "Scheduled"), "queue-outline-regular"
	case "agent-message":
		return localizedText(c, "子智能体消息", "Agent message"), "queue-outline-regular"
	case "team-message":
		return localizedText(c, "团队消息", "Team message"), "queue-outline-regular"
	case "subagent-settled":
		return localizedText(c, "子智能体完成", "Subagent finished"), "queue-outline-regular"
	case "webhook":
		return localizedText(c, "Webhook 触发", "Webhook"), "refresh-outline-regular"
	case "tool-jobs":
		return localizedText(c, "后台任务完成", "Background job"), "refresh-outline-regular"
	default:
		return localizedText(c, "触发轮次", "Turn trigger"), "refresh-outline-regular"
	}
}

// turnTriggerCompactText reports whether the message carries no readable text,
// which is what makes an empty retry a compact trigger rather than a card.
func turnTriggerCompactText(msg wireMessage) bool {
	for _, raw := range msg.Content {
		var block struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(raw, &block) != nil {
			continue
		}
		if strings.TrimSpace(block.Text) != "" {
			return false
		}
	}
	return true
}
