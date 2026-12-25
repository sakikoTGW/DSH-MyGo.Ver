package slotsapi

import (
	"errors"
	"fmt"
)

// ErrorCode classifies one slots contract violation.
type ErrorCode string

const (
	// CodeSlotUndeclared reports a registration into a slot that no parent
	// entry declared (or into a slot whose declaration already collapsed).
	CodeSlotUndeclared ErrorCode = "slot-undeclared"
	// CodeSlotAlreadyDeclared reports a children declaration for a key another
	// entry or factory already declared.
	CodeSlotAlreadyDeclared ErrorCode = "slot-already-declared"
	// CodeCellConflict reports a second registration at an occupied cell and
	// priority (single slot, keyed key, list id, hoc key/id).
	CodeCellConflict ErrorCode = "slot-cell-conflict"
	// CodeMissingDispatchField reports a registration missing the dispatch
	// field its cardinality requires (keyed key, list/hoc id, chain select).
	CodeMissingDispatchField ErrorCode = "slot-missing-dispatch-field"
	// CodeInvalidDeclaration reports a malformed children table, factory scope,
	// or factory local-slot declaration.
	CodeInvalidDeclaration ErrorCode = "slot-invalid-declaration"
	// CodeStoreScopeConflict reports one shared store handle mounted under two
	// different scopes.
	CodeStoreScopeConflict ErrorCode = "slot-store-scope-conflict"
	// CodeFactoryAlreadyDefined reports a second definition for one factory
	// name.
	CodeFactoryAlreadyDefined ErrorCode = "slot-factory-already-defined"
	// CodeStaleAuthorization reports a render face used after its owning
	// registration or factory definition was disposed.
	CodeStaleAuthorization ErrorCode = "slot-stale-authorization"
	// CodeSlotOwnership reports a render of a key outside the caller's children
	// declaration, or a chain/ordinary dispatch mismatch.
	CodeSlotOwnership ErrorCode = "slot-ownership"
	// CodeInjectFace reports an inject result whose reserved hooks compartment
	// has an unsupported value.
	CodeInjectFace ErrorCode = "slot-inject-face"
	// CodeRootNotRegistered reports a root render before any entry registered
	// into the a-priori root slot.
	CodeRootNotRegistered ErrorCode = "slot-root-not-registered"
)

// Error is one structured slots contract violation. Slot is the offending slot
// or factory key; Message is the complete human-readable report.
type Error struct {
	Code    ErrorCode
	Slot    string
	Message string
}

// Error implements error.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// ErrorCodeOf reports the code of the first *Error in err's chain.
func ErrorCodeOf(err error) (ErrorCode, bool) {
	var target *Error
	if !errors.As(err, &target) {
		return "", false
	}
	return target.Code, true
}

func newErrorf(code ErrorCode, slot, format string, args ...any) *Error {
	return &Error{Code: code, Slot: slot, Message: fmt.Sprintf(format, args...)}
}
