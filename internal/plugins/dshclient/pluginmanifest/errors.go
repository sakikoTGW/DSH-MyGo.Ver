package pluginmanifest

import (
	"errors"
	"fmt"
	"strings"
)

// Field names an Error can carry. They are the package.json member names the
// official readers print, so a diagnostic reads the same in Go and in the
// TypeScript gate.
const (
	FieldName         = "name"
	FieldPlatform     = "dsh.client.platform"
	FieldInject       = "dsh.client.inject"
	FieldExternal     = "dsh.client.external"
	FieldImmediately  = "dsh.client.immediately"
	FieldClientExport = `exports["./client"]`
)

// Error codes reported by this package. Each code names one failure the
// official readers raise or report:
//
//   - manifest_invalid_json, manifest_load_file: package.json could not be read
//     or parsed.
//   - manifest_missing_package: package.json carries no usable "name".
//   - manifest_client_not_object: `dsh.client` is present but is not an object.
//   - manifest_platform_not_string, manifest_immediately_not_boolean,
//     manifest_inject_not_string_array, manifest_external_not_string_array:
//     the narrowing parseDshClient performs.
//   - manifest_no_client_export, manifest_client_export_malformed: the
//     `exports["./client"]` requirement the registry scan enforces.
//   - manifest_platform_not_web: the authored contract (platform is always web).
//   - manifest_empty_value, manifest_duplicate_value: empty or repeated
//     `inject`/`external` entries.
//   - manifest_inject_not_package_name, manifest_external_invalid_specifier:
//     the entry grammars ("a package-name list", "a module specifier").
//   - manifest_external_baseline, manifest_external_self,
//     manifest_external_no_supplier: the module-request rules of
//     verify-client-packages.ts.
//   - manifest_duplicate_package: two manifests declare the same package name,
//     the filesystem counterpart of the boot wire's duplicate entry id.
const (
	CodeInvalidJSON            = "manifest_invalid_json"
	CodeLoadFile               = "manifest_load_file"
	CodeMissingPackage         = "manifest_missing_package"
	CodeClientNotObject        = "manifest_client_not_object"
	CodePlatformNotString      = "manifest_platform_not_string"
	CodePlatformNotWeb         = "manifest_platform_not_web"
	CodeInjectNotStringArray   = "manifest_inject_not_string_array"
	CodeInjectNotPackage       = "manifest_inject_not_package_name"
	CodeExternalNotStringArray = "manifest_external_not_string_array"
	CodeImmediatelyNotBoolean  = "manifest_immediately_not_boolean"
	CodeNoClientExport         = "manifest_no_client_export"
	CodeClientExportMalformed  = "manifest_client_export_malformed"
	CodeEmptyValue             = "manifest_empty_value"
	CodeDuplicateValue         = "manifest_duplicate_value"
	CodeExternalInvalid        = "manifest_external_invalid_specifier"
	CodeExternalBaseline       = "manifest_external_baseline"
	CodeExternalSelf           = "manifest_external_self"
	CodeExternalNoSupplier     = "manifest_external_no_supplier"
	CodeDuplicatePackage       = "manifest_duplicate_package"
)

// Sentinel errors, one per code. Each sentinel's message is its code, so
// errors.Is matches an *Error by code and callers can also compare codes
// directly. Check and CheckSet return *Error values; Load, Parse and Validate
// wrap them.
var (
	ErrInvalidJSON            = errors.New(CodeInvalidJSON)
	ErrLoadFile               = errors.New(CodeLoadFile)
	ErrMissingPackage         = errors.New(CodeMissingPackage)
	ErrClientNotObject        = errors.New(CodeClientNotObject)
	ErrPlatformNotString      = errors.New(CodePlatformNotString)
	ErrPlatformNotWeb         = errors.New(CodePlatformNotWeb)
	ErrInjectNotStringArray   = errors.New(CodeInjectNotStringArray)
	ErrInjectNotPackage       = errors.New(CodeInjectNotPackage)
	ErrExternalNotStringArray = errors.New(CodeExternalNotStringArray)
	ErrImmediatelyNotBoolean  = errors.New(CodeImmediatelyNotBoolean)
	ErrNoClientExport         = errors.New(CodeNoClientExport)
	ErrClientExportMalformed  = errors.New(CodeClientExportMalformed)
	ErrEmptyValue             = errors.New(CodeEmptyValue)
	ErrDuplicateValue         = errors.New(CodeDuplicateValue)
	ErrExternalInvalid        = errors.New(CodeExternalInvalid)
	ErrExternalBaseline       = errors.New(CodeExternalBaseline)
	ErrExternalSelf           = errors.New(CodeExternalSelf)
	ErrExternalNoSupplier     = errors.New(CodeExternalNoSupplier)
	ErrDuplicatePackage       = errors.New(CodeDuplicatePackage)
)

// Error is one manifest diagnostic. It names the code, the package.json path
// and the package when known, and the declaration field the failure belongs to,
// so a plugin panel can show what to fix without re-reading the document.
type Error struct {
	// Code is one of the Code* constants.
	Code string
	// Path is the package.json path the diagnostic is about, when known.
	Path string
	// Package is the package name, when known.
	Package string
	// Field is the package.json member at fault, when the failure belongs to
	// one; empty for whole-document failures.
	Field string
	// Detail is the human-readable sentence, prefixed with the package and field
	// when both are known.
	Detail string
}

// Error renders the diagnostic as "<code> at <path>: <detail>".
func (e *Error) Error() string {
	if e == nil {
		return "<nil>"
	}
	if e.Path == "" {
		return e.Code + ": " + e.Detail
	}
	return e.Code + " at " + e.Path + ": " + e.Detail
}

// Is reports whether target names this Error's code, which lets errors.Is match
// the exported sentinels without wrapping.
func (e *Error) Is(target error) bool {
	if e == nil || target == nil || e.Code == "" {
		return false
	}
	return e.Code == target.Error()
}

func newError(code, path, packageName, field, format string, args ...any) *Error {
	text := fmt.Sprintf(format, args...)
	if subject := strings.TrimSpace(packageName + " " + field); subject != "" {
		text = subject + " " + text
	}
	return &Error{Code: code, Path: path, Package: packageName, Field: field, Detail: text}
}
