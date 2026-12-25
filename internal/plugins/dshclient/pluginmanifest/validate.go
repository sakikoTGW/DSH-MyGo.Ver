package pluginmanifest

import "errors"

// Check validates one manifest against the declaration rules and returns every
// violation in declaration order. A package without a dsh.client member is not a
// client row and reports nothing beyond its missing name.
//
// The rules and their official sources:
//
//   - platform must be PlatformWeb. packages/client/AGENTS.md states
//     "platform: 'web' always"; the registry scan composes only that value.
//   - a declaration requires exports["./client"]; the scan throws without it.
//   - inject entries are package names, non-empty and unique.
//   - external entries are module specifiers, non-empty and unique, never a
//     baseline module (the baseline is implicit), and never the declaring
//     package's own row (a row cannot answer its own request).
//
// The duplicate-value and baseline wordings follow
// scripts/verify-client-packages.ts; the platform/export rules follow the
// runtime composition in packages/client/modules/src/index.ts.
func Check(m *Manifest) []*Error {
	if m == nil {
		return nil
	}
	problems := make([]*Error, 0, 4)
	add := func(code, field, format string, args ...any) {
		problems = append(problems, newError(code, m.Path, m.Package, field, format, args...))
	}
	if m.Package == "" {
		add(CodeMissingPackage, FieldName, "package.json name must be a non-empty string")
		return problems
	}
	if !m.Declared {
		return problems
	}
	if m.Client.Platform != PlatformWeb {
		add(CodePlatformNotWeb, FieldPlatform, "must be %q, got %q", PlatformWeb, m.Client.Platform)
	}
	if !m.HasClientExport {
		add(CodeNoClientExport, FieldClientExport, "declares dsh.client but exports no \"./client\" bundle")
	}

	seenInject := make(map[string]bool, len(m.Client.Inject))
	for _, name := range m.Client.Inject {
		switch {
		case name == "":
			add(CodeEmptyValue, FieldInject, "contains an empty value")
		case seenInject[name]:
			add(CodeDuplicateValue, FieldInject, "lists %q twice", name)
		case !IsPackageName(name):
			add(CodeInjectNotPackage, FieldInject, "%q is not a package name", name)
		}
		seenInject[name] = true
	}

	seenExternal := make(map[string]bool, len(m.Client.External))
	for _, specifier := range m.Client.External {
		switch {
		case specifier == "":
			add(CodeEmptyValue, FieldExternal, "contains an empty value")
		case seenExternal[specifier]:
			add(CodeDuplicateValue, FieldExternal, "lists %q twice", specifier)
		case !IsModuleSpecifier(specifier):
			add(CodeExternalInvalid, FieldExternal, "%q is not a module specifier", specifier)
		case IsBaselineModule(specifier):
			add(CodeExternalBaseline, FieldExternal,
				"repeats baseline module %q; remove the explicit declaration", specifier)
		case StripClientSuffix(specifier) == m.Package:
			add(CodeExternalSelf, FieldExternal, "names its own row %q", specifier)
		}
		seenExternal[specifier] = true
	}
	return problems
}

// CheckSet validates a scanned set of manifests: Check for every manifest, plus
// the rules that only a set can answer.
//
//   - Two manifests may not declare the same package name. The boot wire rejects
//     a duplicate entry id ("client-modules: duplicate graph entry") and the
//     registry keys rows by package name, so a tree with two claimants has no
//     unambiguous row.
//   - Every external request of a Web row needs a supplier: a baseline module,
//     or the row whose package it names (a trailing "/client" aliases the
//     package row).
//
// Diagnostics keep the input order: manifest checks in input order, then the
// supplier pass over the Web rows in input order.
//
// A request that Check already rejected (empty, malformed, baseline, own row) is
// not reported a second time as supplier-less.
func CheckSet(manifests []*Manifest) []*Error {
	problems := make([]*Error, 0, len(manifests))
	firstByPackage := make(map[string]*Manifest, len(manifests))
	rows := make(map[string]bool, len(manifests))
	webRows := make([]*Manifest, 0, len(manifests))
	for _, m := range manifests {
		if m == nil {
			continue
		}
		problems = append(problems, Check(m)...)
		if m.Package == "" {
			continue
		}
		if earlier, ok := firstByPackage[m.Package]; ok {
			problems = append(problems, newError(CodeDuplicatePackage, m.Path, m.Package, FieldName,
				"duplicate client declaration for package %q; the first declaration is at %s",
				m.Package, earlier.Path))
			continue
		}
		firstByPackage[m.Package] = m
		if m.WebRow() {
			rows[m.Package] = true
			webRows = append(webRows, m)
		}
	}
	for _, m := range webRows {
		for _, specifier := range m.Client.External {
			if specifier == "" || !IsModuleSpecifier(specifier) || IsBaselineModule(specifier) ||
				StripClientSuffix(specifier) == m.Package {
				continue
			}
			if rowPackageOf(specifier, rows) != "" {
				continue
			}
			problems = append(problems, newError(CodeExternalNoSupplier, m.Path, m.Package, FieldExternal,
				"%q has no supplier; no dynamic dsh.client row or PLATFORM_MODULES entry answers it", specifier))
		}
	}
	return problems
}

// Validate returns nil or the joined problems Check reports for one manifest.
func Validate(m *Manifest) error {
	return joinProblems(Check(m))
}

// ValidateSet returns nil or the joined problems CheckSet reports for a scanned
// set. The result matches every sentinel whose code occurred through errors.Is,
// and errors.As reaches the first *Error.
func ValidateSet(manifests []*Manifest) error {
	return joinProblems(CheckSet(manifests))
}

func joinProblems(problems []*Error) error {
	switch len(problems) {
	case 0:
		return nil
	case 1:
		return problems[0]
	default:
		errs := make([]error, len(problems))
		for index, problem := range problems {
			errs[index] = problem
		}
		return errors.Join(errs...)
	}
}
