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

// GoalBar is an input-dock strip, not a disclosure or a document preview.
// Geometry and controls follow pinned ui-goal/GoalBar.module.css and GoalBar.tsx.
func (a *desktop) goalDock(c *ui.Context) {
	goal := a.transcript.goal
	if goal == nil || goal.Objective == "" || goal.Phase == "complete" {
		return
	}
	goal.bindActivationOwner(a.client)
	identity := goalDockIdentity{client: a.client, session: a.sessionID, goal: goal.ID}
	root := ui.Column(c.Key(identity)).FillWidth()
	state := ui.Local(root, "goal-dock", func() goalDockState {
		return newGoalDockState(a.appContext(), c.Services().Invalidate)
	})
	state.drain(goal)
	root.Hidden(state.cleared)
	if state.cleared {
		return
	}
	mutable := identity.client != nil && identity.session != "" && goal.ID != "" && goal.Revision > 0
	call := func(ctx context.Context, method string, args []any) (json.RawMessage, error) {
		return goalRemoteCall(ctx, identity.client, identity.session, method, args)
	}
	if mutable {
		state.refresh(goal, a.running[a.sessionID], call)
	}
	root.Children(func() {
		goalDockBar(c, goal, state, mutable, func(method, objective string) {
			current := a.transcript.goal
			if a.client != identity.client || a.sessionID != identity.session || current == nil || current.ID != identity.goal {
				return
			}
			state.action(current, method, objective, call)
		})
	})
}

type goalReference struct {
	ID       string `json:"id"`
	Revision int64  `json:"revision"`
}

func (g *goalRecord) ref() goalReference { return goalReference{g.ID, g.Revision} }

func (g *goalRecord) bindActivationOwner(client *dsh.Client) {
	if g.activationOwner != client {
		g.activationOwner, g.Activation = client, ""
		g.activationVersion++
	}
}

type goalDockIdentity struct {
	client  *dsh.Client
	session string
	goal    string
}

type goalRPCCall func(context.Context, string, []any) (json.RawMessage, error)

type goalDockReply struct {
	method            string
	ref               goalReference
	epoch             uint64
	activationVersion uint64
	raw               json.RawMessage
	err               error
}

// Worker results enter through a mailbox and are committed while building the
// next frame. Workers retain neither the desktop nor frame-only UI elements.
type goalDockState struct {
	ctx        context.Context
	cancel     context.CancelFunc
	replies    chan goalDockReply
	invalidate func()

	editing, focusEditor                      bool
	draft, actionError                        string
	pending, cleared                          bool
	composing, compositionEnded, keyComposing bool
	readRef                                   goalReference
	running                                   bool
	readEpoch, actionEpoch                    uint64
}

func newGoalDockState(parent context.Context, invalidate func()) goalDockState {
	ctx, cancel := context.WithCancel(parent)
	return goalDockState{ctx: ctx, cancel: cancel, replies: make(chan goalDockReply, 8), invalidate: invalidate}
}

func (s *goalDockState) Close() error {
	if s.cancel != nil {
		s.cancel()
	}
	return nil
}

func (s *goalDockState) launch(reply goalDockReply, args []any, call goalRPCCall) {
	ctx, replies, invalidate := s.ctx, s.replies, s.invalidate
	go func() {
		request, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		reply.raw, reply.err = call(request, reply.method, args)
		select {
		case replies <- reply:
			if invalidate != nil {
				invalidate()
			}
		case <-ctx.Done():
		}
	}()
}

func (s *goalDockState) refresh(goal *goalRecord, running bool, call goalRPCCall) {
	if goal.Phase != "active" || goal.ID == "" || goal.Revision <= 0 {
		return
	}
	ref := goal.ref()
	if s.readRef == ref && s.running == running {
		return
	}
	s.readRef, s.running = ref, running
	s.readEpoch++
	s.launch(goalDockReply{method: "get", ref: ref, epoch: s.readEpoch, activationVersion: goal.activationVersion}, []any{}, call)
}

func (s *goalDockState) action(goal *goalRecord, method, objective string, call goalRPCCall) {
	if s.pending || goal == nil || goal.ID == "" || goal.Revision <= 0 {
		return
	}
	args := []any{goal.ref()}
	switch method {
	case "edit":
		objective = strings.TrimSpace(objective)
		if objective == "" {
			return
		}
		args = append(args, map[string]any{"objective": objective})
	case "pause", "resume", "clear":
	default:
		return
	}
	s.pending, s.actionError = true, ""
	s.actionEpoch++
	s.launch(goalDockReply{method: method, ref: goal.ref(), epoch: s.actionEpoch}, args, call)
}

func (s *goalDockState) drain(goal *goalRecord) {
	for {
		select {
		case reply := <-s.replies:
			if goal == nil || reply.ref.ID != goal.ID {
				continue
			}
			if reply.method == "get" {
				if reply.epoch != s.readEpoch || reply.ref != goal.ref() || reply.activationVersion != goal.activationVersion {
					continue
				}
				raw, err := goalRemoteValue(reply.raw, reply.err)
				if err != nil {
					continue
				}
				var live struct {
					ID         string
					Revision   int64
					Activation string
				}
				if json.Unmarshal(raw, &live) == nil && live.ID == goal.ID && live.Revision == goal.Revision && (live.Activation == "armed" || live.Activation == "disarmed") {
					goal.Activation = live.Activation
				}
				continue
			}
			if reply.epoch != s.actionEpoch {
				continue
			}
			s.pending = false
			value, err := goalRemoteValue(reply.raw, reply.err)
			if err == nil {
				var acknowledged goalReference
				if json.Unmarshal(value, &acknowledged) != nil || acknowledged.ID != reply.ref.ID || acknowledged.Revision != reply.ref.Revision+1 {
					err = errors.New("Invalid goal response (native/invalid-response)")
				}
			}
			if err != nil {
				s.actionError = err.Error()
				continue
			}
			switch reply.method {
			case "edit":
				s.editing = false
			case "clear":
				s.cleared = true
			}
		default:
			return
		}
	}
}

func goalRemoteValue(raw json.RawMessage, err error) (json.RawMessage, error) {
	if err != nil {
		var request *dsh.RequestError
		if errors.As(err, &request) {
			return nil, fmt.Errorf("%s (%s)", request.Message, request.Code)
		}
		return nil, err
	}
	var result struct {
		Failed bool                           `json:"__dshRemoteFailure"`
		OK     *bool                          `json:"ok"`
		Value  json.RawMessage                `json:"value"`
		Error  struct{ Code, Message string } `json:"error"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return nil, errors.New("Invalid goal response (native/invalid-response)")
	}
	if result.Failed || (result.OK != nil && !*result.OK) {
		return nil, fmt.Errorf("%s (%s)", result.Error.Message, result.Error.Code)
	}
	if result.OK != nil {
		return result.Value, nil
	}
	return raw, nil
}

func goalRemoteCall(ctx context.Context, client *dsh.Client, session, method string, args []any) (json.RawMessage, error) {
	if client == nil || session == "" {
		return nil, &dsh.RequestError{Code: "native/not-connected", Message: "DSH is not connected"}
	}
	return client.Call(ctx, "remote", "invoke", map[string]any{
		"namespace": "goals", "method": method,
		"context": map[string]any{"name": "agent", "identity": session},
		"args":    args,
	})
}

func (a *desktop) applyGoalActivation(event dsh.Event) {
	var payload struct {
		SessionID string
		Goal      *struct {
			ID         string
			Revision   int64
			Activation string
		}
	}
	if json.Unmarshal(event.Raw, &payload) != nil || payload.SessionID != a.sessionID || (event.SessionID != "" && event.SessionID != payload.SessionID) {
		return
	}
	goal := a.transcript.goal
	if goal == nil {
		return
	}
	goal.bindActivationOwner(a.client)
	if payload.Goal == nil {
		goal.Activation = ""
		goal.activationVersion++
		return
	}
	next := payload.Goal
	if next.ID != goal.ID || next.Revision != goal.Revision || (next.Activation != "armed" && next.Activation != "disarmed") {
		return
	}
	goal.Activation = next.Activation
	goal.activationVersion++
}

func goalDockLabel(c *ui.Context, goal *goalRecord) string {
	switch goal.Phase {
	case "active":
		if goal.Activation == "disarmed" {
			return localizedText(c, "待继续的目标", "Inactive Goal")
		}
		return localizedText(c, "进行中的目标", "Ongoing Goal")
	case "paused":
		return localizedText(c, "已暂停的目标", "Paused Goal")
	case "blocked":
		return localizedText(c, "受阻的目标", "Blocked Goal")
	}
	return localizedText(c, "目标", "Goal")
}

func goalDockButton(c *ui.Context, icon, label string, disabled bool, action func()) {
	button := ui.ButtonBase(c).Size(28, 28).Shrink(0).Center().Radius(14).
		Label(label).Tooltip(label).TooltipDelay(500 * time.Millisecond).Cursor(ui.CursorPointer).
		TextColor(settingsMenuTertiary(c)).Disabled(disabled).DimDisabled(false)
	if disabled {
		button.Opacity(.4)
	}
	if !disabled && button.Hovered() {
		button.Background(c.Theme().SurfaceHover).TextColor(hostDisplayAliases(c.Theme().Dark).LabelSecondary)
	}
	button.Children(func() { glyph(c, icon, 14) })
	if button.Clicked() && !disabled {
		action()
	}
}

func goalDockError(c *ui.Context, text string) {
	if text != "" {
		appText(c, text).FontSize(12).FixedLineHeight(20).TextColor(c.Theme().Danger).
			Grow(1).MinWidth(0).SingleLine().Role(ui.RoleAlert).Tooltip(text)
	}
}

func goalDockBar(c *ui.Context, goal *goalRecord, state *goalDockState, mutable bool, action func(string, string)) {
	if goal == nil || goal.Phase == "complete" || state.cleared {
		return
	}
	bar := ui.Row(c).Key("goal-bar").FillWidth().MinHeight(36).Padding(4, 5, 4, 12).Gap(10).AlignItems(ui.Center)
	if !state.editing {
		bar.Height(36)
	} else {
		bar.AlignItems(ui.End)
	}
	if goal.Phase == "blocked" && goal.BlockedReason != nil {
		bar.Tooltip(goal.BlockedReason.Message)
	}
	composerContextSurface(c, bar, 12).Children(func() {
		if state.editing {
			field := ui.TextArea(c.Key("goal-editor"), &state.draft).Label(localizedText(c, "目标内容", "Goal objective")).
				Grow(1).MinWidth(0).MinHeight(28).MaxHeight(127).Lines(1, 6).Padding(3, 8).
				FontSize(13).FixedLineHeight(20).Radius(8).Border(.5, c.Theme().Border).
				Background(c.Theme().Background).TextColor(c.Theme().Text).FocusRing(false)
			if state.focusEditor {
				field.Focus()
				state.focusEditor = false
			}
			if field.Focused() {
				field.Border(.5, c.Theme().Accent)
			}
			field.ObserveInput(func(input ui.InputEvent) {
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
			field.OnTextKey(func(key ui.TextKey) bool {
				if key.Key == ui.KeyEscape {
					state.editing = false
					c.Invalidate()
					return true
				}
				if key.Key != ui.KeyEnter || key.Mods&ui.Shift != 0 {
					return false
				}
				if state.composing || state.compositionEnded || state.keyComposing {
					return true
				}
				if !state.pending {
					state.draft = key.Text()
					action("edit", state.draft)
				}
				return true
			})
			goalDockError(c, state.actionError)
			ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
				goalDockButton(c, "check-outline-regular", localizedText(c, "保存目标", "Save goal"), !mutable || state.pending || strings.TrimSpace(state.draft) == "", func() { action("edit", state.draft) })
				goalDockButton(c, "close-outline-regular", localizedText(c, "取消编辑", "Cancel edit"), state.pending, func() { state.editing = false })
			})
			return
		}
		glyph(c, "goal-outline-regular", 14).TextColor(settingsMenuTertiary(c)).Shrink(0)
		appText(c, goalDockLabel(c, goal)).FontSize(13).FixedLineHeight(24).FontWeight(500).TextColor(c.Theme().Text).Shrink(0)
		appText(c, goal.Objective).FontSize(13).FixedLineHeight(20).TextColor(settingsMenuIconColor(c)).SingleLine().Grow(1).MinWidth(0)
		goalDockError(c, state.actionError)
		ui.Row(c).Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
			goalDockButton(c, "edit-outline-regular", localizedText(c, "编辑目标", "Edit goal"), !mutable || state.pending, func() {
				state.draft, state.editing, state.focusEditor = goal.Objective, true, true
			})
			goalDockButton(c, "trash-outline-regular", localizedText(c, "清除目标", "Clear goal"), !mutable || state.pending, func() { action("clear", "") })
			resume := goal.Phase != "active" || goal.Activation == "disarmed"
			if resume {
				goalDockButton(c, "play-outline-regular", localizedText(c, "恢复目标", "Resume goal"), !mutable || state.pending, func() { action("resume", "") })
			} else {
				goalDockButton(c, "pause-outline-regular", localizedText(c, "暂停目标", "Pause goal"), !mutable || state.pending || goal.Activation == "", func() { action("pause", "") })
			}
		})
	})
}
