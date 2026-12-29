package app

import (
	"fmt"
	"sort"
	"strings"

	"dsh-mygo/internal/features/conversation/secretmask"
	"github.com/egoist/mygo/ui"
)

// The rail scrolls separately from the transcript. Only reveal the active mark
// when the visible turn or geometry changes, so a reader can browse other marks.
type turnRailState struct {
	scroll        ui.ScrollState
	active, count int
	height        float32
}

func chatTurnMarks(rows []flowRow) []int {
	var marks []int
	for i, row := range rows {
		if row.messages[0].Role == "user" {
			marks = append(marks, i)
		}
	}
	if len(marks) == 0 {
		// Triggered sessions can have replies without human messages.
		for i, row := range rows {
			if row.response && row.messages[0].Kind == "text" {
				marks = append(marks, i)
			}
		}
	}
	return marks
}

// Keep the full scroll extent using two spacers, with overscan on both sides.
func turnMarkWindow(count int, offset, height float32) (int, int) {
	first := min(count, max(0, int(offset/turnMarkPitch)-2))
	return first, min(count, first+int(height/turnMarkPitch)+6)
}

const turnMarkPitch = 16

func (a *desktop) turnNavigator(c *ui.Context, rows []flowRow, marks []int, bounds ui.Rect) {
	if bounds.W < 360 || bounds.H < 104 || len(marks) < 2 {
		return
	}
	// A jump places the question at the top. Keep that mark selected even
	// when several shorter questions fit below it. At the tail select the latest.
	reading, last := a.timeline.Visible()
	if last < 0 || a.timeline.AtEnd() {
		reading = len(rows) - 1
	}
	active := max(0, sort.SearchInts(marks, reading+1)-1)
	const pitch, inset = turnMarkPitch, 6
	content := float32(len(marks)*pitch + 2*inset)
	// Keep the rail still when the return control appears below its last tick.
	const bottomClearance = chatBottomOffset + chatBottomSize + 6
	height := min(content, 420, bounds.H-bottomClearance-16)
	top := min((bounds.H-height)/2, bounds.H-bottomClearance-height)
	rail := ui.Scroll(c.Key("turns/"+a.sessionID)).Absolute().Right(chatEdgeInset).Top(top).
		Width(28).Height(height).Scrollbars(false).Padding(inset, 0).AlignItems(ui.End).
		Label(officialText(c, "对话轮次"))
	state := ui.Local(rail, "position", func() turnRailState { return turnRailState{} })
	if state.active != active || state.count != len(marks) || state.height != height {
		state.active, state.count, state.height = active, len(marks), height
		y := float32(active*pitch + inset + pitch/2)
		if y-state.scroll.Y < inset+pitch/2 || y-state.scroll.Y > height-inset-pitch/2 {
			state.scroll = ui.ScrollState{Y: min(max(0, y-height/2), content-height)}
		}
	}
	rail.TrackScroll(&state.scroll)
	if content > height {
		fade := min(float32(.4), 24/height)
		opaque := ui.RGBA(0, 0, 0, 1)
		top, bottom := opaque, opaque
		if state.scroll.Y > 1 {
			top = ui.Transparent
		}
		if state.scroll.Y < content-height-1 {
			bottom = ui.Transparent
		}
		rail.MaskLinearGradient(ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
			{Color: top, At: 0}, {Color: opaque, At: fade}, {Color: opaque, At: 1 - fade}, {Color: bottom, At: 1},
		}})
	}
	format := officialStreamText(c, "第 %d 轮", "Turn %d")
	rail.Children(func() {
		first, end := turnMarkWindow(len(marks), state.scroll.Y, height)
		if first > 0 {
			ui.Box(c).Height(float32(first * pitch)).Shrink(0)
		}
		for i := first; i < end; i++ {
			index := marks[i]
			mark := ui.ButtonBase(c.Key(rows[index].key)).Size(24, pitch).Shrink(0).Center().
				Label(fmt.Sprintf(format, i+1)).Checked(i == active).Cursor(ui.CursorPointer)
			hovered := mark.Hovered()
			mark.Children(func() {
				tick := ui.Box(c).Height(2).Radius(2)
				switch {
				case i == active:
					tick.Width(20).Background(c.Theme().Text)
				case hovered:
					tick.Width(18).Background(labelCaption)
				default:
					tick.Width(12).Background(c.Theme().Border)
				}
			})
			if hovered {
				prompt, reply := turnPreviewTexts(rows, index)
				if prompt != "" || reply != "" {
					ui.Overlay(c, func() {
						ui.Column(c).AttachTo(mark, ui.AnchorLeft, ui.AnchorRight).Margin(0, 10, 0, 0).
							IgnoreInput(true).Width(min(float32(300), bounds.W-24)).Padding(10, 12).Gap(4).Radius(16).
							Background(a.adaptiveSurface(c, "#28282b")).Border(.5, c.Theme().Border).Children(func() {
							if prompt != "" {
								appText(c, prompt).FontSize(13).FontWeight(500).FixedLineHeight(20).SingleLine()
							}
							if reply != "" {
								appText(c, reply).FontSize(12).FixedLineHeight(18).TextColor(labelCaption)
							}
						})
					})
				}
			}
			if mark.Clicked() {
				a.timeline.ScrollTo(index, ui.Start)
			}
		}
		if end < len(marks) {
			ui.Box(c).Height(float32((len(marks) - end) * pitch)).Shrink(0)
		}
	})
}

// Mask before truncating so a preview never exposes part of a masked value.
func turnPreviewText(text string) string {
	text = strings.TrimSpace(secretmask.Mask(text))
	if index := strings.IndexByte(text, '\n'); index >= 0 {
		text = strings.TrimSpace(text[:index])
	}
	runes := []rune(text)
	if len(runes) > 60 {
		return string(runes[:60]) + "…"
	}
	return text
}

// An attachment-only input is still a boundary. Reasoning, tool output and
// error notices are not answers, even when the assistant produced them.
func turnPreviewTexts(rows []flowRow, index int) (prompt, response string) {
	if index < 0 || index >= len(rows) {
		return "", ""
	}
	for i := index; i < len(rows); i++ {
		for _, message := range rows[i].messages {
			if message.Role == "user" {
				if i != index {
					return prompt, ""
				}
				prompt = turnPreviewText(message.Text)
			}
			if message.Role == "assistant" && message.Kind == "text" && strings.TrimSpace(message.Text) != "" {
				return prompt, turnPreviewText(message.Text)
			}
		}
	}
	return prompt, ""
}
