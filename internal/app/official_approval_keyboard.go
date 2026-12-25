package app

import "github.com/egoist/mygo/ui"

type approvalKeyboardState struct {
	focus            bool
	composing        bool
	compositionEnded bool
	keyComposing     bool
}

type approvalKeyboardHandlers struct {
	body         func(ui.InputEvent) bool
	buttonEscape func(ui.InputEvent) bool
}

// approvalKeyboardScope follows ApprovalCard's key and composition guards.
// ObserveInput retains Composing, which MyGo's focused HandleInput event omits.
func approvalKeyboardScope(c *ui.Context, card ui.Element, pending *interaction, decide func(string)) approvalKeyboardHandlers {
	state := ui.Local(card, "approval-keyboard:"+pending.ID, func() approvalKeyboardState {
		return approvalKeyboardState{}
	})
	card.FocusBind(&state.focus, true)
	if !ui.FocusedValue(c, &state.focus) {
		state.composing, state.compositionEnded, state.keyComposing = false, false, false
	}
	card.ObserveInput(func(input ui.InputEvent) {
		switch input.Kind {
		case ui.InputCompose:
			state.composing = input.Text != ""
			state.compositionEnded = !state.composing
		case ui.InputKeyUp:
			state.compositionEnded = false
		case ui.InputKeyDown:
			state.keyComposing = input.Composing
		}
	})
	handle := func(input ui.InputEvent) bool {
		if input.Kind != ui.InputKeyDown || pending.Submitting || input.Mods != 0 {
			return false
		}
		var id string
		switch input.Key {
		case ui.KeyEnter:
			id = decisionChoice(pending, "allowed-once")
		case ui.KeyEscape:
			id = decisionChoice(pending, "rejected")
		default:
			return false
		}
		if input.Repeat || input.Composing || state.keyComposing || state.composing || state.compositionEnded {
			return true
		}
		if id == "" {
			return false
		}
		decide(id)
		return true
	}
	card.HandleInput(handle)
	return approvalKeyboardHandlers{
		body: handle,
		buttonEscape: func(input ui.InputEvent) bool {
			return input.Key == ui.KeyEscape && handle(input)
		},
	}
}
