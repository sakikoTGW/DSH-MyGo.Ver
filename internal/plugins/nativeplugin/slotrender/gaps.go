package slotrender

import (
	"errors"
	"fmt"
	"strings"
)

// Gap feature names reported by GapError. They name the official contract face
// the native IR cannot carry, so a caller can route the report without matching
// on message text.
const (
	// GapComponentValue reports a component value the adapter cannot resolve
	// into an IR subtree (unknown type, nil, or a missing document).
	GapComponentValue = "component-value"
	// GapComponentDocument reports a component value that names only a node or
	// component id while the adapter has no source document to resolve it in.
	GapComponentDocument = "component-document"
	// GapComponentMissing reports a component or node id the source document
	// does not define.
	GapComponentMissing = "component-missing"
	// GapForeignComponent reports a slot occupant registered outside this
	// adapter: slotsapi stores any component value, but the adapter only knows
	// how to render a value it planned itself.
	GapForeignComponent = "foreign-component"
	// GapShellEntry reports a shell registration (declaration-only) asked to
	// render: it has no component body by construction.
	GapShellEntry = "shell-entry"
	// GapOwnerProps reports an owner props value the IR cannot carry: only JSON
	// data is representable, and a single-key {"node": …} or {"expr": …} map is
	// an IR structural marker, not data.
	GapOwnerProps = "owner-props"
	// GapHookContext reports RenderOpts.HookContext: the IR has no per-render
	// occurrence context field.
	GapHookContext = "hook-context"
	// GapInjectHooks reports the reserved "hooks"/"keyedHooks" compartments of
	// an entry inject result. They become use<Name> closures, which the IR
	// cannot hold; only plain inject members travel into props.
	GapInjectHooks = "inject-hooks"
	// GapSlotInject reports a slot-level inject face (SlotSpec.Inject) that is
	// not a plain map, or whose hook members are function-valued.
	GapSlotInject = "slot-inject"
	// GapStoreSeat reports a registration's store declaration: StoreDecl is
	// function-valued and carries no name, so no store selector or baked action
	// can reach IR props.
	GapStoreSeat = "store-seat"
	// GapChainMatched reports a chain election result that is not JSON data.
	GapChainMatched = "chain-matched"
	// GapHocLayers reports a hoc slot with at least one layer. IR v0 has no way
	// to hand the inner content to a wrapper component's `children`, so the
	// nesting cannot be reproduced.
	GapHocLayers = "hoc-layers"
	// GapChainOverlay reports RenderOpts.Overlay: keeping the owner fallback
	// mounted under an elected chain entry is not expressible as one IR tree.
	GapChainOverlay = "chain-overlay"
	// GapMixedLogic reports a composed tree whose fragments come from more than
	// one source document while at least one of them references logic functions.
	// One nativeplugin.Runtime pairs one IR document with one logic.js.
	GapMixedLogic = "mixed-logic"
	// GapMixedPluginData reports document-level data (locale dictionaries or
	// declared Cordis services) that differs between composed source documents.
	GapMixedPluginData = "mixed-plugin-data"
	// GapMixedBreakpoints reports two composed documents declaring the same
	// breakpoint name with different widths.
	GapMixedBreakpoints = "mixed-breakpoints"
	// GapCommandUI reports a command/context-menu closure (a command's Run or
	// popupSelect behavior) that has no IR data form.
	GapCommandUI = "command-ui"
	// GapMenuRun reports one context-menu item's Run closure that has no IR data
	// form.
	GapMenuRun = "menu-run"
)

// Gap is one face the native IR cannot carry. Feature is a stable name from the
// Gap* constants; Detail names the exact member and why it cannot travel.
type Gap struct {
	Feature string
	Detail  string
}

// String renders one gap as "feature: detail".
func (g Gap) String() string {
	if g.Feature == "" {
		return g.Detail
	}
	if g.Detail == "" {
		return g.Feature
	}
	return g.Feature + ": " + g.Detail
}

// GapError reports an operation that cannot be completed faithfully because one
// or more runtime faces have no IR representation. It is returned instead of an
// empty success: the caller either accepts the partial value beside the error or
// stops.
type GapError struct {
	// Op names the operation that hit the gap, e.g. `Bind("app.slot")`.
	Op string
	// Gaps is the ordered list of faces that could not be carried.
	Gaps []Gap
}

// Error implements error.
func (e *GapError) Error() string {
	if e == nil {
		return ""
	}
	details := make([]string, 0, len(e.Gaps))
	for _, gap := range e.Gaps {
		details = append(details, gap.String())
	}
	prefix := "slotrender"
	if e.Op != "" {
		prefix += " " + e.Op
	}
	if len(details) == 0 {
		return prefix + ": no IR representation"
	}
	return fmt.Sprintf("%s: %d gap(s): %s", prefix, len(details), strings.Join(details, "; "))
}

// GapsOf returns the gaps carried by the first *GapError in err's chain.
func GapsOf(err error) ([]Gap, bool) {
	var target *GapError
	if !errors.As(err, &target) || target == nil {
		return nil, false
	}
	return append([]Gap(nil), target.Gaps...), true
}

// IsGap reports whether err is (or wraps) a *GapError.
func IsGap(err error) bool {
	var target *GapError
	return errors.As(err, &target)
}

func newGapError(op string, gaps []Gap) *GapError {
	if len(gaps) == 0 {
		return nil
	}
	return &GapError{Op: op, Gaps: append([]Gap(nil), gaps...)}
}
