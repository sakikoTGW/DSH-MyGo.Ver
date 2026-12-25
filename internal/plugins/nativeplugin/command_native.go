package nativeplugin

import (
	"encoding/json"
	"fmt"

	"dsh-mygo/internal/ui/commandui"
	"github.com/dop251/goja"
)

// CommandPopupState is a presentation snapshot. Business options and callbacks
// stay inside their owning VM; selecting a row passes the original option.
type CommandPopupState struct {
	Open         bool
	Command      string
	Status       string
	Options      []commandui.SelectOption
	Search       string
	SearchLabels *commandui.PopupSearchLabels
	Active       int
	Submitting   bool
	Confirming   *commandui.SelectOption
	Acknowledged bool
	Error        string
}

type nativeCommandPopup struct {
	controller *goja.Object
	reference  *goja.Object
}

func (p *nativeCommandPopup) release() {
	if p.reference != nil {
		if release, ok := goja.AssertFunction(p.reference.Get("release")); ok {
			_, _ = release(p.reference)
		}
		p.reference = nil
	}
}

func (r *Runtime) rememberCommandSpec(vm *goja.Runtime, name string, raw goja.Value) func() {
	host, ok := r.logic.(*gojaHost)
	if !ok {
		return func() {}
	}
	owner := host.commandUI
	if owner.specs == nil {
		owner.specs = map[string]*goja.Object{}
	}
	uiValue := raw.ToObject(vm).Get("ui")
	if uiValue == nil || goja.IsUndefined(uiValue) || goja.IsNull(uiValue) {
		return func() {}
	}
	spec := uiValue.ToObject(vm)
	owner.specs[name] = spec
	return func() {
		if owner.specs[name] == spec {
			delete(owner.specs, name)
		}
	}
}

// ActivateCommand rechecks the live candidate and invokes its official action or
// opens the same VM popup controller exposed through commandUi.popupFor.
func (r *Runtime) ActivateCommand(name, sessionID string, segment map[string]any) error {
	candidates, err := r.commandActivationCandidates(name, sessionID)
	if err != nil {
		return err
	}
	var selected *commandui.Candidate
	for i := range candidates {
		if candidates[i].Name == name {
			selected = &candidates[i]
			break
		}
	}
	if selected == nil {
		return fmt.Errorf("commandUi: command %q is no longer available", name)
	}
	spec := selected.UI
	if selected.Host {
		spec = selected.Decoration
	}
	if spec.Action != nil {
		if r.options.Host.ConsumeCommandToken != nil {
			r.options.Host.ConsumeCommandToken(sessionID, segment)
		}
		spec.Action.Run(BoundCommandSession(sessionID))
		return nil
	}
	if spec.PopupSelect == nil {
		return fmt.Errorf("commandUi: command %q has no client UI", name)
	}
	host, ok := r.logic.(*gojaHost)
	if !ok {
		return fmt.Errorf("commandUi: native VM unavailable")
	}
	return host.flight(func() error {
		owner := host.commandUI
		if owner == nil || owner.specs[name] == nil {
			return fmt.Errorf("commandUi: command %q was withdrawn", name)
		}
		if host.sessions == nil {
			return fmt.Errorf("commandUi: sessions service unavailable")
		}
		for _, popup := range owner.nativePopups {
			dismiss, _ := goja.AssertFunction(popup.controller.Get("dismiss"))
			_, _ = dismiss(popup.controller)
		}
		retain, _ := goja.AssertFunction(host.sessions.face.Get("retain"))
		raw, err := retain(host.sessions.face, host.vm.ToValue(sessionID), host.vm.ToValue(map[string]any{"source": "native-command-popup"}))
		if err != nil {
			return err
		}
		reference := raw.ToObject(host.vm)
		generation := host.sessions.generations[sessionID]
		if generation == nil {
			release, _ := goja.AssertFunction(reference.Get("release"))
			_, _ = release(reference)
			return fmt.Errorf("commandUi: session is not retained")
		}
		controller := r.popupFor(host.vm, generation.scope).ToObject(host.vm)
		popup := &nativeCommandPopup{controller: controller, reference: reference}
		if owner.nativePopups == nil {
			owner.nativePopups = map[string]*nativeCommandPopup{}
		}
		owner.nativePopups[sessionID] = popup
		state := controller.Get("state").ToObject(host.vm)
		subscribe, _ := goja.AssertFunction(state.Get("subscribe"))
		_, err = subscribe(state, host.vm.ToValue(func(goja.FunctionCall) goja.Value {
			get, _ := goja.AssertFunction(state.Get("getSnapshot"))
			value, e := get(state)
			if e == nil && !value.ToObject(host.vm).Get("open").ToBoolean() {
				popup.release()
				if owner.nativePopups[sessionID] == popup {
					delete(owner.nativePopups, sessionID)
				}
			}
			return goja.Undefined()
		}))
		if err != nil {
			popup.release()
			return err
		}
		open, _ := goja.AssertFunction(controller.Get("open"))
		_, err = open(controller, host.vm.ToValue(name), owner.specs[name], host.vm.ToValue(map[string]any{"sessionId": sessionID}), host.vm.ToValue(segment))
		if err != nil {
			popup.release()
			delete(owner.nativePopups, sessionID)
		}
		return err
	})
}

// CommandPopup reads one session's live popup after pumping VM completions.
func (r *Runtime) CommandPopup(sessionID string) (snapshot CommandPopupState, err error) {
	host, ok := r.logic.(*gojaHost)
	if !ok {
		return snapshot, nil
	}
	host.PumpHostCalls()
	err = host.flight(func() error {
		if host.commandUI == nil {
			return nil
		}
		popup := host.commandUI.nativePopups[sessionID]
		if popup == nil {
			return nil
		}
		state := popup.controller.Get("state").ToObject(host.vm)
		get, _ := goja.AssertFunction(state.Get("getSnapshot"))
		value, e := get(state)
		if e != nil {
			return e
		}
		data, _ := exportValue(value).(map[string]any)
		visible, _ := goja.AssertFunction(popup.controller.Get("visibleOptions"))
		rows, e := visible(popup.controller)
		if e != nil {
			return e
		}
		data["options"] = exportValue(rows)
		encoded, e := json.Marshal(data)
		if e != nil {
			return e
		}
		return json.Unmarshal(encoded, &snapshot)
	})
	return snapshot, err
}

// DismissOtherCommandPopups retires UI owned by sessions the shell left.
func (r *Runtime) DismissOtherCommandPopups(sessionID string) error {
	host, ok := r.logic.(*gojaHost)
	if !ok {
		return nil
	}
	return host.flight(func() error {
		if host.commandUI == nil {
			return nil
		}
		for id, popup := range host.commandUI.nativePopups {
			if id != sessionID {
				dismiss, _ := goja.AssertFunction(popup.controller.Get("dismiss"))
				_, _ = dismiss(popup.controller)
			}
		}
		return nil
	})
}

// CommandPopupInput forwards shell gestures to the official controller.
func (r *Runtime) CommandPopupInput(sessionID, method string, args ...any) error {
	switch method {
	case "retry", "setSearch", "move", "highlight", "select", "acknowledge", "cancelConfirmation", "confirm", "dismiss":
	default:
		return fmt.Errorf("commandUi: unsupported popup input %q", method)
	}
	host, ok := r.logic.(*gojaHost)
	if !ok {
		return nil
	}
	return host.flight(func() error {
		if host.commandUI == nil {
			return nil
		}
		popup := host.commandUI.nativePopups[sessionID]
		if popup == nil {
			return nil
		}
		call, _ := goja.AssertFunction(popup.controller.Get(method))
		values := make([]goja.Value, len(args))
		for i, arg := range args {
			values[i] = host.vm.ToValue(arg)
		}
		_, err := call(popup.controller, values...)
		return err
	})
}
