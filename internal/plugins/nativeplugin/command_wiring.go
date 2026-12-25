package nativeplugin

import (
	"fmt"
	"strings"

	"dsh-mygo/internal/ui/commandui"
	"github.com/dop251/goja"
)

// command_wiring.go wires internal/commandui (the mirror of the official
// ui-commands contract) into the plugin path: ctx.commandUi.register /
// ctx.commandUi.decorate / ctx.commandUi.dismiss, the static `commands[]` form a
// compiled document carries, and the candidate query the shell's command panel
// calls.
//
// Upstream `ctx.commandUi` is a Cordis service (ui-commands/src/client/
// contract.ts:129-141): a business plugin contributes a slash command or hangs a
// decoration on a host command, and ui-commands owns the shell.
//
// Copy resolution: the official contract re-reads `label()`/`description()`/
// `available()` on every candidate pass, so a locale switch reaches the next menu
// open without re-registration (internal/commandui/commandui.go:229-271 does the
// same on its side). The apply replay registers the *functions* with this
// runtime, which keeps them in the engine and re-evaluates them per pass
// (commandCopyBinder / commandCopyValue). Document `commands[]` entries carry
// compile-time strings instead: the compiler cannot lower a locale thunk into
// JSON, so those keep their text and CommandNote() says so.

// commandNote explains the copy-resolution limitation of the document form once,
// for the plugin panel and the coverage report.
const commandNote = "the document's static commands[] carry copy resolved at compile time; a locale switch needs the apply form ctx.commandUi.register with a function label"

// CommandCopyBinder is the engine seat for a live command contribution: the
// apply body hands the function-valued copy members here and the runtime
// re-evaluates them on every candidate pass. The goja engine implements it while
// holding its own lock (inside apply), so an implementation must not take that
// lock again in bind.
type commandCopyBinder interface {
	bindCommandCopy(name, member string, callable goja.Callable)
}

// commandCopyHost is the optional LogicHost capability the runtime calls to
// re-evaluate one copy member. The goja engine implements it.
type commandCopyHost interface {
	commandCopyValue(name, member string, args ...any) (any, bool, error)
}

// liveCommandText re-evaluates one function-valued string member (label or
// description) of one registered command. A member the contribution registered
// as a plain string keeps that string: there is nothing to re-read.
func (r *Runtime) liveCommandText(name, member, static string) string {
	host, ok := r.logic.(commandCopyHost)
	if !ok {
		return static
	}
	value, declared, err := host.commandCopyValue(name, member)
	if err != nil {
		r.report(err)
		return static
	}
	if !declared {
		return static
	}
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

// liveCommandAvailable re-evaluates one function-valued `available(session)`
// member. The native session face is an object with `sessionId`, so a plugin
// written against the official `({sessionId}) => …` shape keeps working.
func (r *Runtime) liveCommandAvailable(name string) func(commandui.Session) bool {
	return func(session commandui.Session) bool {
		host, ok := r.logic.(commandCopyHost)
		if !ok {
			return true
		}
		var argument any
		if session != nil {
			argument = map[string]any{"sessionId": session.SessionID()}
		}
		value, declared, err := host.commandCopyValue(name, "available", argument)
		if err != nil {
			r.report(err)
			return false
		}
		if !declared {
			return true
		}
		allowed, _ := value.(bool)
		return allowed
	}
}

// CommandContributionText registers one client command contribution and returns
// its disposer. The name must be unique; a duplicate is an error, as the
// official registry requires.
func (r *Runtime) CommandContributionText(name, label, description, icon string) (func(), error) {
	contribution := commandui.CommandContribution{
		Name:  strings.TrimSpace(name),
		Icon:  icon,
		Label: func() string { return label },
	}
	if description != "" {
		contribution.Description = func() string { return description }
	}
	contribution.UI.Action = &commandui.ActionSpec{Run: func(commandui.Session) {
		r.report(&Error{Code: CodeCommandInvalid, Path: "commandUi.action", Detail: "this legacy command has no executable client callback"})
	}}
	return r.registerCommand(contribution)
}

// commandFromValue reads one ctx.commandUi.register contribution. A function
// member is bound for live re-evaluation; a string member is static copy, which
// the official shape allows for a constant label.
func (r *Runtime) commandFromValue(vm *goja.Runtime, value goja.Value, binder commandCopyBinder, actions commandActionBinder, bindingName string) (commandui.CommandContribution, error) {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return commandui.CommandContribution{}, &Error{Code: CodeCommandInvalid, Path: "ctx.commandUi.register", Detail: "a command contribution needs an object"}
	}
	object := value.ToObject(vm)
	name := ctxString(object, "name")
	if name == "" {
		return commandui.CommandContribution{}, &Error{Code: CodeCommandInvalid, Path: "ctx.commandUi.register", Detail: "a command contribution needs a name"}
	}
	member := func(field string) goja.Value {
		value := object.Get(field)
		if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
			return nil
		}
		return value
	}
	contribution := commandui.CommandContribution{
		Name: name,
		Icon: strings.TrimSpace(gojaValueString(member("icon"))),
	}
	// label/description: a callable is re-evaluated per candidate pass, a string
	// is the copy itself. Both feed the same getter the registry reads.
	for _, field := range []struct {
		name  string
		apply func(func() string)
	}{
		{"label", func(get func() string) { contribution.Label = get }},
		{"description", func(get func() string) { contribution.Description = get }},
	} {
		raw := member(field.name)
		if raw == nil {
			continue
		}
		if callable, isFunc := goja.AssertFunction(raw); isFunc {
			if binder == nil {
				return contribution, &Error{
					Code:   CodeCommandInvalid,
					Path:   "ctx.commandUi.register." + name + "." + field.name,
					Detail: "a function-valued copy member needs the apply world (ctx.commandUi.register runs there)",
				}
			}
			binder.bindCommandCopy(bindingName, field.name, callable)
			field.apply(func() string { return r.liveCommandText(bindingName, field.name, "") })
			continue
		}
		text := strings.TrimSpace(raw.String())
		field.apply(func() string { return text })
	}
	// available(session): re-read per candidate pass, like label/description.
	if raw := member("available"); raw != nil {
		if callable, isFunc := goja.AssertFunction(raw); isFunc {
			if binder == nil {
				return contribution, &Error{
					Code:   CodeCommandInvalid,
					Path:   "ctx.commandUi.register." + name + ".available",
					Detail: "a function-valued `available` needs the apply world (ctx.commandUi.register runs there)",
				}
			}
			binder.bindCommandCopy(bindingName, "available", callable)
			contribution.Available = r.liveCommandAvailable(bindingName)
		} else {
			allowed := raw.ToBoolean()
			contribution.Available = func(commandui.Session) bool { return allowed }
		}
	}
	uiRaw := object.Get("ui")
	if uiRaw == nil || goja.IsUndefined(uiRaw) || goja.IsNull(uiRaw) {
		// Legacy document-only commands have no client callback.
		contribution.UI.Action = &commandui.ActionSpec{Run: func(commandui.Session) {
			r.report(&Error{Code: CodeCommandInvalid, Path: "commandUi.action", Detail: "this legacy command has no executable client callback"})
		}}
		return contribution, nil
	}
	ui := uiRaw.ToObject(vm)
	kind := strings.TrimSpace(ctxString(ui, "kind"))
	switch kind {
	case "action":
		callable, ok := goja.AssertFunction(ui.Get("run"))
		if !ok || actions == nil {
			return contribution, &Error{Code: CodeCommandInvalid, Path: "ctx.commandUi." + name + ".ui.run", Detail: "action ui.run must be a function in the apply world"}
		}
		actions.bindCommandAction(bindingName, "ui.action.run", callable)
		contribution.UI.Action = &commandui.ActionSpec{Run: func(session commandui.Session) {
			if _, err := actions.InvokeCommandAction(bindingName, "ui.action.run", sessionArgument(session)); err != nil {
				r.report(err)
			}
		}}
	case "popupSelect":
		options, optionsOK := goja.AssertFunction(ui.Get("options"))
		onSelect, selectOK := goja.AssertFunction(ui.Get("onSelect"))
		if !optionsOK || !selectOK || actions == nil {
			return contribution, &Error{Code: CodeCommandInvalid, Path: "ctx.commandUi." + name + ".ui", Detail: "popupSelect ui requires options and onSelect functions in the apply world"}
		}
		actions.bindCommandAction(bindingName, "ui.popupSelect.options", options)
		actions.bindCommandAction(bindingName, "ui.popupSelect.onSelect", onSelect)
		popup := &commandui.PopupSelectSpec{}
		popup.OptionsValue = func(session commandui.Session, cancel <-chan struct{}) (any, error) {
			return actions.InvokeCommandAction(bindingName, "ui.popupSelect.options", sessionArgument(session), cancellationValue(cancel))
		}
		popup.Options = func(session commandui.Session, cancel <-chan struct{}) ([]commandui.SelectOption, error) {
			value, err := popup.OptionsValue(session, cancel)
			if err != nil {
				return nil, err
			}
			return selectOptions(value)
		}
		popup.OnSelectValue = func(option commandui.SelectOption, session commandui.Session) (any, error) {
			return actions.InvokeCommandAction(bindingName, "ui.popupSelect.onSelect", selectOptionValue(option), sessionArgument(session))
		}
		popup.OnSelect = func(option commandui.SelectOption, session commandui.Session) error {
			_, err := popup.OnSelectValue(option, session)
			return err
		}
		contribution.UI.PopupSelect = popup
	default:
		return contribution, &Error{Code: CodeCommandInvalid, Path: "ctx.commandUi." + name + ".ui.kind", Detail: "ui.kind must be action or popupSelect"}
	}
	return contribution, nil
}

func sessionArgument(session commandui.Session) any {
	if session == nil {
		return nil
	}
	return map[string]any{"sessionId": session.SessionID()}
}

func cancellationValue(cancel <-chan struct{}) any {
	return commandCancellation{cancel: cancel}
}

func channelClosed(channel <-chan struct{}) bool {
	if channel == nil {
		return false
	}
	select {
	case <-channel:
		return true
	default:
		return false
	}
}

func selectOptions(value any) ([]commandui.SelectOption, error) {
	rows, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("commandui: popupSelect options returned %T, want an array", value)
	}
	options := make([]commandui.SelectOption, 0, len(rows))
	for index, row := range rows {
		data, ok := row.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("commandui: popupSelect option %d is %T, want an object", index, row)
		}
		option := commandui.SelectOption{ID: strings.TrimSpace(fmt.Sprint(data["id"])), Label: fmt.Sprint(data["label"]), Badge: fmt.Sprint(data["badge"]), Detail: fmt.Sprint(data["detail"])}
		if option.ID == "" {
			return nil, fmt.Errorf("commandui: popupSelect option %d needs an id", index)
		}
		if active, ok := data["active"].(bool); ok {
			option.Active = active
		}
		options = append(options, option)
	}
	return options, nil
}

func selectOptionValue(option commandui.SelectOption) map[string]any {
	value := map[string]any{"id": option.ID, "label": option.Label}
	if option.Badge != "" {
		value["badge"] = option.Badge
	}
	if option.Detail != "" {
		value["detail"] = option.Detail
	}
	if option.Active {
		value["active"] = true
	}
	return value
}

// gojaValueString reads one optional goja value as a trimmed string.
func gojaValueString(value goja.Value) string {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return ""
	}
	return value.String()
}

// registerCommand adds one contribution to this runtime after reserving its name
// in the client's shared contribution namespace.
func (r *Runtime) registerCommand(contribution commandui.CommandContribution) (func(), error) {
	registration, err := r.reserveCommand(contribution.Name, false)
	if err != nil {
		return nil, err
	}
	if err := registration.install(contribution); err != nil {
		registration.dispose()
		return nil, err
	}
	return registration.dispose, nil
}

// decorateCommand reserves a name in the separate decoration namespace.
func (r *Runtime) decorateCommand(decoration commandui.CommandDecoration) (func(), error) {
	registration, err := r.reserveCommand(decoration.Name, true)
	if err != nil {
		return nil, err
	}
	if err := registration.install(commandui.CommandContribution{Name: decoration.Name, Available: decoration.Available, UI: decoration.UI}); err != nil {
		registration.dispose()
		return nil, err
	}
	return registration.dispose, nil
}

// dismissCommand closes the named command's open popups.
func (r *Runtime) dismissCommand(name string) {
	r.mu.Lock()
	registry := r.commands
	r.mu.Unlock()
	if registry != nil {
		registry.Dismiss(name)
	}
}

// Commands runs one candidate pass: the host catalog with the plugin's
// decorations applied, then the plugin's own contributions. It is the query face
// a shell's command panel consumes, and the "register -> query" half of the
// command wiring. Every row's label, description and availability is re-read on
// this pass, so the active locale and the bound session reach the next open.
func (r *Runtime) Commands() ([]commandui.Candidate, error) {
	registry, hosts, session, err := r.commandCatalogSnapshot("")
	if err != nil {
		return nil, err
	}
	return commandCatalogCandidates(registry, hosts, session)
}

// BoundCommandSession adapts one session id to the session a command
// contribution is evaluated against.
type BoundCommandSession string

// SessionID reports the bound client session id.
func (s BoundCommandSession) SessionID() string { return string(s) }

// commandSession is the session one candidate pass evaluates against: the
// runtime's bound session when it has one, else the session the host configured,
// else none.
func (r *Runtime) commandSession() commandui.Session {
	if id, bound := r.SessionBinding(); bound {
		return BoundCommandSession(id)
	}
	return r.options.Session
}

// CommandNames lists the client command names this plugin contributed.
func (r *Runtime) CommandNames() []string {
	r.mu.Lock()
	registry := r.commands
	r.mu.Unlock()
	if registry == nil {
		return nil
	}
	candidates, err := registry.Candidates(nil, nil)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		names = append(names, candidate.Name)
	}
	return names
}

// CommandNote reports the copy-resolution limitation of this seat, or "" when
// no document command froze its copy at compile time. The apply form resolves
// its copy per candidate pass, so a plugin that only registers through
// ctx.commandUi has nothing to report.
func (r *Runtime) CommandNote() string {
	r.mu.Lock()
	frozen := r.staticCommandCopy
	r.mu.Unlock()
	if frozen == 0 {
		return ""
	}
	return commandNote
}

// seatDocumentCommands registers the static `commands[]` entries of a compiled
// document, the IR form of ctx.commandUi.register. An entry that names no
// usable command is reported, never dropped.
func (r *Runtime) seatDocumentCommands(ir *IR, options Options) {
	for _, command := range options.Document.Commands {
		name := strings.TrimSpace(command.Name)
		if name == "" {
			continue
		}
		label := command.Label
		if label == "" {
			label = name
		}
		contribution := commandui.CommandContribution{
			Name:  name,
			Icon:  command.Icon,
			Label: func() string { return label },
		}
		if command.Description != "" {
			description := command.Description
			contribution.Description = func() string { return description }
		}
		contribution.UI.Action = &commandui.ActionSpec{Run: func(commandui.Session) {
			r.report(&Error{Code: CodeCommandInvalid, Path: "commandUi.action", Detail: "this legacy command has no executable client callback"})
		}}
		if _, err := r.registerCommand(contribution); err != nil {
			r.report(err)
			continue
		}
		r.mu.Lock()
		r.staticCommandCopy++
		r.mu.Unlock()
	}
}

// commandSeatNote is the diagnostics line for one contribution, used by tests
// and the coverage report.
func commandSeatNote(contribution commandui.CommandContribution) string {
	return fmt.Sprintf("command %q (%s)", contribution.Name, contribution.Label())
}

func (r *Runtime) commandRegistered(name string, decoration bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.commands != nil && r.commands.Registered(name, decoration)
}

// guardCommand invalidates callbacks captured by a previously rendered candidate.
func guardCommand(value commandui.CommandContribution) (commandui.CommandContribution, func()) {
	live := true
	if action := value.UI.Action; action != nil {
		copy := *action
		copy.Run = func(session commandui.Session) {
			if live && action.Run != nil {
				action.Run(session)
			}
		}
		value.UI.Action = &copy
	}
	if popup := value.UI.PopupSelect; popup != nil {
		copy := *popup
		if popup.Options != nil {
			copy.Options = func(session commandui.Session, cancel <-chan struct{}) ([]commandui.SelectOption, error) {
				if !live {
					return nil, fmt.Errorf("commandui: command was unregistered")
				}
				return popup.Options(session, cancel)
			}
		}
		if popup.OptionsValue != nil {
			copy.OptionsValue = func(session commandui.Session, cancel <-chan struct{}) (any, error) {
				if !live {
					return nil, fmt.Errorf("commandui: command was unregistered")
				}
				return popup.OptionsValue(session, cancel)
			}
		}
		if popup.OnSelect != nil {
			copy.OnSelect = func(option commandui.SelectOption, session commandui.Session) error {
				if !live {
					return fmt.Errorf("commandui: command was unregistered")
				}
				return popup.OnSelect(option, session)
			}
		}
		if popup.OnSelectValue != nil {
			copy.OnSelectValue = func(option commandui.SelectOption, session commandui.Session) (any, error) {
				if !live {
					return nil, fmt.Errorf("commandui: command was unregistered")
				}
				return popup.OnSelectValue(option, session)
			}
		}
		value.UI.PopupSelect = &copy
	}
	return value, func() { live = false }
}

// commandBindingDisposer drops only this registration's VM members. Binding
// identities differ across namespaces and retries, so stale cleanup is harmless.
func (r *Runtime) commandBindingDisposer(bindingName string) func() {
	host, ok := r.logic.(*gojaHost)
	if !ok {
		return func() {}
	}
	if host.commandUI == nil {
		host.commandUI = &commandUIVM{host: host, runtime: r, controllers: map[*sessionGeneration]*goja.Object{}}
	}
	return func() {
		delete(host.commandActions, bindingName)
		delete(host.commandCopy, bindingName)
	}
}
