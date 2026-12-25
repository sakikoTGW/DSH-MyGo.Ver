// Package commandui implements the client command surface contract from
// @deepseek-ai/dsh-client-ui-commands (src/client/contract.ts): the
// `ctx.commandUi` registration face that business plugins use to contribute a
// slash command, decorate an existing host command, or dismiss popups.
//
// The shell (menu rows, popup component, keyboard navigation) stays outside this
// package; plugins only ever see this face, exactly as the official contract
// keeps CommandUiContract separate from the rendered shell.
package commandui

import (
	"errors"
	"fmt"
)

// Session is the client session scope a command runs against
// (ClientSessionContext in the official contract).
type Session interface {
	SessionID() string
}

// SelectConfirmation is the copy of an in-page risk gate before OnSelect runs.
type SelectConfirmation struct {
	Title            string
	Description      string
	AcknowledgeLabel string
	CancelLabel      string
	ConfirmLabel     string
}

// SelectOptionGroup names a group of popup options; equal names share one
// sticky heading and groups keep first-occurrence order.
type SelectOptionGroup struct {
	Name  string
	Label string
}

// SelectOption is one row of a popupSelect shell.
type SelectOption struct {
	ID string
	// Label is the row's localized title.
	Label string
	// Badge renders as a superscript beside the label.
	Badge string
	// Detail is optional supporting text.
	Detail string
	// Group shares a sticky heading with equal-name options.
	Group *SelectOptionGroup
	// Active parks the shell's highlight on this row when the panel opens.
	Active bool
	// Confirmation gates OnSelect behind an acknowledgement.
	Confirmation *SelectConfirmation
}

// PopupSearchLabels is command-owned search copy resolved when the popup opens.
type PopupSearchLabels struct {
	Placeholder string
	Empty       string
	NoResults   string
}

// PopupSelectSpec is the popupSelect kind: the business package serves options
// and selection through its own protocol, while ui-commands owns the shell.
type PopupSelectSpec struct {
	// SearchLabels supplies localized search copy; nil uses the shell's generic copy.
	SearchLabels func() PopupSearchLabels
	// Options returns rows for synchronous callers; cancel observes dismissal.
	Options func(session Session, cancel <-chan struct{}) ([]SelectOption, error)
	// OptionsValue preserves the native callback result, including a pending Promise,
	// for hosts that drive the asynchronous popup controller.
	OptionsValue func(session Session, cancel <-chan struct{}) (any, error)
	// OnSelect applies one accepted option for synchronous callers.
	OnSelect func(option SelectOption, session Session) error
	// OnSelectValue preserves a native callback result, including a pending Promise.
	OnSelectValue func(option SelectOption, session Session) (any, error)
}

// ActionSpec is the action kind: a bare invocation consumes the trigger token
// and runs one client callback without submitting a message.
type ActionSpec struct {
	Run func(session Session)
}

// CommandUiSpec is the UI behavior of a contribution or decoration: exactly one
// of PopupSelect or Action is set.
type CommandUiSpec struct {
	PopupSelect *PopupSelectSpec
	Action      *ActionSpec
}

// CommandContribution is one client-owned command contribution. Its row copy is
// read on every candidate pass, so a locale change reaches the next menu open
// without re-registration.
type CommandContribution struct {
	// Name is the command name without the leading slash.
	Name string
	// Label is the localized row title; empty falls back to Name.
	Label func() string
	// Description is the localized row description; empty shows none.
	Description func() string
	// Icon names a glyph from the shared icon set.
	Icon string
	// Available filters the row per candidate pass.
	Available func(session Session) bool
	// UI is the command's behavior.
	UI CommandUiSpec
}

// CommandDecoration is a UI decoration hung on one host command: it never
// manufactures a row and only replaces what a bare invocation does.
type CommandDecoration struct {
	// Name is the host command name without the leading slash.
	Name      string
	Available func(session Session) bool
	UI        CommandUiSpec
}

// HostCommand is the host catalog entry a decoration may attach to. The host
// owns the row, its argument claim and its lifecycle logging.
type HostCommand struct {
	Name        string
	Label       string
	Description string
}

// Candidate is one synthesized menu row: a client contribution or a host
// catalog command (with an optional decoration).
type Candidate struct {
	Name        string
	Label       string
	Description string
	Icon        string
	Host        bool
	UI          CommandUiSpec
	Decoration  CommandUiSpec
}

// ErrDuplicateName is returned when a name is registered or decorated twice.
var ErrDuplicateName = errors.New("commandui: duplicate command name")

// ErrHostCollision is returned when a contribution shadows a host command name.
var ErrHostCollision = errors.New("commandui: contribution collides with a host command")

// Registry is the `ctx.commandUi` service face: registration and dismissal only.
type Registry struct {
	order       []string
	entries     map[string]*entry
	decorations map[string]CommandDecoration
	decorOrder  []string
	dismissSink func(name string)
}

type entry struct {
	contribution CommandContribution
}

// New returns an empty registry.
func New() *Registry {
	return &Registry{entries: map[string]*entry{}, decorations: map[string]CommandDecoration{}}
}

// Register adds one client command contribution and returns its disposer.
// Duplicate names fail loudly, as the official contract requires.
func (r *Registry) Register(contribution CommandContribution) (func(), error) {
	if contribution.Name == "" {
		return nil, errors.New("commandui: contribution needs a name")
	}
	if _, exists := r.entries[contribution.Name]; exists {
		return nil, fmt.Errorf("%w: %s", ErrDuplicateName, contribution.Name)
	}
	if contribution.UI.PopupSelect == nil && contribution.UI.Action == nil {
		return nil, fmt.Errorf("commandui: contribution %s has no UI kind", contribution.Name)
	}
	r.entries[contribution.Name] = &entry{contribution: contribution}
	r.order = append(r.order, contribution.Name)
	disposed := false
	return func() {
		if disposed {
			return
		}
		disposed = true
		delete(r.entries, contribution.Name)
		for i, name := range r.order {
			if name == contribution.Name {
				r.order = append(r.order[:i], r.order[i+1:]...)
				break
			}
		}
	}, nil
}

// Decorate hangs a bare-invocation decoration on one host command and returns
// its disposer. A decoration never manufactures a row: without a matching host
// catalog entry it simply never reaches the menu.
func (r *Registry) Decorate(decoration CommandDecoration) (func(), error) {
	if decoration.Name == "" {
		return nil, errors.New("commandui: decoration needs a host command name")
	}
	if _, exists := r.decorations[decoration.Name]; exists {
		return nil, fmt.Errorf("%w: %s", ErrDuplicateName, decoration.Name)
	}
	r.decorations[decoration.Name] = decoration
	r.decorOrder = append(r.decorOrder, decoration.Name)
	disposed := false
	return func() {
		if disposed {
			return
		}
		disposed = true
		delete(r.decorations, decoration.Name)
		for i, name := range r.decorOrder {
			if name == decoration.Name {
				r.decorOrder = append(r.decorOrder[:i], r.decorOrder[i+1:]...)
				break
			}
		}
	}, nil
}

// Dismiss closes this command's open popups and confirmations. The shell owns
// the popup state; the registry only reports the dismissal.
func (r *Registry) Dismiss(name string) {
	if sink := r.dismissSink; sink != nil {
		sink(name)
	}
}

// OnDismiss wires the shell's dismissal hook.
func (r *Registry) OnDismiss(sink func(name string)) { r.dismissSink = sink }

// Candidates merges contributions with the session's host catalog and applies
// decorations. A contribution that shadows a host command name fails loudly
// instead of shadowing it.
func (r *Registry) Candidates(hosts []HostCommand, session Session) ([]Candidate, error) {
	hostNames := make(map[string]struct{}, len(hosts))
	rows := make([]Candidate, 0, len(hosts)+len(r.order))
	for _, host := range hosts {
		hostNames[host.Name] = struct{}{}
	}
	for _, host := range hosts {
		row := Candidate{Name: host.Name, Label: host.Label, Description: host.Description, Host: true}
		if decoration, ok := r.decorations[host.Name]; ok {
			if decoration.Available == nil || decoration.Available(session) {
				row.Decoration = decoration.UI
			}
		}
		rows = append(rows, row)
	}
	for _, name := range r.order {
		contribution := r.entries[name].contribution
		if contribution.Available != nil && !contribution.Available(session) {
			continue
		}
		if _, collision := hostNames[contribution.Name]; collision {
			return nil, fmt.Errorf("%w: %s", ErrHostCollision, contribution.Name)
		}
		label := contribution.Name
		if contribution.Label != nil {
			if text := contribution.Label(); text != "" {
				label = text
			}
		}
		description := ""
		if contribution.Description != nil {
			description = contribution.Description()
		}
		rows = append(rows, Candidate{
			Name: contribution.Name, Label: label, Description: description,
			Icon: contribution.Icon, UI: contribution.UI,
		})
	}
	return rows, nil
}

// Registered reports a live client contribution or host decoration before callback binding.
func (r *Registry) Registered(name string, decoration bool) bool {
	if decoration {
		_, ok := r.decorations[name]
		return ok
	}
	_, ok := r.entries[name]
	return ok
}
