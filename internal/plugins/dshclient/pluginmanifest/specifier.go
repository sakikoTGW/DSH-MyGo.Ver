package pluginmanifest

import "strings"

// This file holds the two entry grammars a declaration is validated against:
// package names (dsh.client.inject) and module specifiers
// (dsh.client.external). Both derive from the official readers so the Go side
// accepts exactly what the TypeScript side can answer.

// StripClientSuffix removes one trailing "/client" from a module specifier.
// A plugin bundle is its package's client half, so `<id>/client` and the bare
// package name name the same row; the official module graph normalizes with
// this same rule (packages/client/modules/src/client/manifest.ts).
func StripClientSuffix(specifier string) string {
	if strings.HasSuffix(specifier, "/client") {
		return specifier[:len(specifier)-len("/client")]
	}
	return specifier
}

// PackageNameOf returns the package name a module specifier reaches, mirroring
// packageNameOf in scripts/source-parse-uses.ts: "@scope/name" for a scoped
// specifier, the first segment for an unscoped one, and "" for a path, a
// builtin-looking scheme, a subpath-only scoped fragment, or a wildcard.
// Node builtin module names without a scheme (for example "fs") are reported as
// package names; only the manifest grammar decides what is legal.
func PackageNameOf(specifier string) string {
	if specifier == "" || isPathSpecifier(specifier) {
		return ""
	}
	if strings.ContainsAny(specifier, ":*") {
		return ""
	}
	parts := strings.Split(specifier, "/")
	if strings.HasPrefix(specifier, "@") {
		if len(parts) >= 2 && parts[0] != "" && parts[1] != "" {
			return parts[0] + "/" + parts[1]
		}
		return ""
	}
	if parts[0] == "" {
		return ""
	}
	return parts[0]
}

// IsPackageName reports whether name is a bare package name: "@scope/name" with
// exactly two non-empty segments, or an unscoped name with no "/" and no ":".
// That is the shape exactPackageSpecifier accepts in
// packages/client/modules/src/client/manifest.ts. The name grammar also rejects
// spellings npm cannot publish (uppercase, a leading "." or "_", path
// traversal), so a declaration cannot smuggle a path through the package-name
// list.
func IsPackageName(name string) bool {
	if name == "" {
		return false
	}
	if strings.HasPrefix(name, "@") {
		parts := strings.Split(name, "/")
		if len(parts) != 2 {
			return false
		}
		return isPackageNameSegment(parts[0][1:]) && isPackageNameSegment(parts[1])
	}
	if strings.ContainsAny(name, "/:") {
		return false
	}
	return isPackageNameSegment(name)
}

// IsModuleSpecifier reports whether specifier is a legal module-table key beyond
// the implicit baseline: a package name plus optional subpath segments. The
// table holds bare package specifiers, so a relative path, an absolute path, a
// URL or builtin scheme, a wildcard, whitespace, a non-ASCII name, or an empty
// segment is not one. Subpath segments allow "." and ".." only as part of a
// file name, never as the whole segment.
func IsModuleSpecifier(specifier string) bool {
	if specifier == "" || isPathSpecifier(specifier) {
		return false
	}
	if strings.ContainsAny(specifier, ":*\\") || strings.ContainsAny(specifier, " \t\r\n") {
		return false
	}
	for _, r := range specifier {
		if r <= 0x20 || r >= 0x7f {
			return false
		}
	}
	parts := strings.Split(specifier, "/")
	own := 1
	if strings.HasPrefix(specifier, "@") {
		if len(parts) < 2 || !isPackageNameSegment(parts[0][1:]) || !isPackageNameSegment(parts[1]) {
			return false
		}
		own = 2
	} else if !isPackageNameSegment(parts[0]) {
		return false
	}
	for _, segment := range parts[own:] {
		if !isSubpathSegment(segment) {
			return false
		}
	}
	return true
}

// IsBaselineModule reports whether specifier is one of the implicit baseline
// module-table keys. The comparison is exact: the baseline is a set of
// specifiers, so "react/jsx-runtime" is a key while "react/anything-else" is a
// new request that needs a supplier.
func IsBaselineModule(specifier string) bool {
	for _, module := range PlatformModules {
		if module == specifier {
			return true
		}
	}
	for _, module := range PreloadedClientExternals {
		if module == specifier {
			return true
		}
	}
	return false
}

// rowPackageOf returns the client row that answers specifier: the exact row name
// or the package a trailing "/client" aliases. It returns "" when no row
// answers, mirroring rowPackageOf in scripts/verify-client-packages.ts.
func rowPackageOf(specifier string, rows map[string]bool) string {
	if rows[specifier] {
		return specifier
	}
	stripped := StripClientSuffix(specifier)
	if rows[stripped] {
		return stripped
	}
	return ""
}

func isPathSpecifier(specifier string) bool {
	return strings.HasPrefix(specifier, ".") || strings.HasPrefix(specifier, "/") || strings.HasPrefix(specifier, "#")
}

// isPackageNameSegment reports whether segment is one segment of a publishable
// npm package name: lowercase letters, digits, ".", "_", "~" or "-", starting
// with a letter or digit. Package names are lowercase because the registry
// rejects uppercase, and the official workspace names follow that rule.
func isPackageNameSegment(segment string) bool {
	if segment == "" || len(segment) > 214 {
		return false
	}
	for index, r := range segment {
		alnum := r >= 'a' && r <= 'z' || r >= '0' && r <= '9'
		if index == 0 {
			if !alnum {
				return false
			}
			continue
		}
		if alnum {
			continue
		}
		switch r {
		case '-', '.', '_', '~':
		default:
			return false
		}
	}
	return true
}

// isSubpathSegment reports whether segment can follow a package name. Subpaths
// are file names in an exports map, so they keep the npm character set but may
// also carry uppercase letters; "." and ".." alone are traversal, not a subpath.
func isSubpathSegment(segment string) bool {
	if segment == "" || segment == "." || segment == ".." {
		return false
	}
	for _, r := range segment {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '.', r == '_', r == '~':
		default:
			return false
		}
	}
	return true
}
