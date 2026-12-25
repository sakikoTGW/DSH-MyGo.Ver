// Package pluginmanifest parses and validates the `dsh.client` declaration a
// DeepSeek Harness client plugin carries in its package.json.
//
// The declaration is the whole browser-plugin registry contract:
//
//	"dsh": {
//	  "client": {
//	    "platform": "web",
//	    "inject": ["@deepseek-ai/dsh-client-connection"],
//	    "external": ["@deepseek-ai/dsh-api-gateway/client"],
//	    "immediately": true
//	  }
//	}
//
// Field semantics mirror `DshClientManifest` in
// packages/util/package-manifest/src/types.ts, the type the official Host,
// Client and build readers share:
//
//   - platform is required and names the client platform. `web` is the only
//     platform a consumer selects: the registry scan drops every other value
//     (packages/client/modules/src/index.ts, resolveMeta returns no row when
//     decl.platform !== 'web'), and packages/client/AGENTS.md states
//     "platform: 'web' always" for an authored plugin.
//   - inject lists package-name dependency edges. They are informational only
//     (preflight display, HMR diffing); they never sequence entry activation or
//     apply order, which is Cordis fiber service waiting.
//   - external lists exact module-table requests beyond the implicit baseline
//     (PlatformModules). Matching is exact and never normalized, except that a
//     trailing "/client" aliases the package row (StripClientSuffix).
//   - immediately marks the boot phase-one registration tier; absent means the
//     shared application batch.
//
// A declaration requires a "./client" export of the package. The scan throws
// when a package declares dsh.client without one (ClientExport/HasClientExport
// carry what this package read from `exports["./client"]`).
//
// # Unknown members
//
// Members of dsh.client outside the four known names are neither an error nor
// part of the runtime declaration. The official reader rebuilds the object from
// exactly the four fields (parseDshClient, packages/client/modules/src/client/
// manifest.ts), and the source gate reads the same four
// (scripts/verify-client-packages.ts, readDeclaration), so an unknown member is
// silently dropped there. This package mirrors that accept/reject decision and
// keeps the raw members in Client.Unknown for diagnostics only; Check never
// reports them. In particular `provide` is not a field: the official module
// graph has no alias protocol, and a request is answered only by a dynamic
// package row or an exact PlatformModules key.
//
// # Error parity
//
// Parse reproduces the official shape narrowing field by field, including its
// wording ("dsh.client.external must be a string array"). Check adds the
// deployment rules the official source gate enforces for a scanned tree
// (baseline repetition, self-request, missing supplier, duplicate values) and
// the platform/export requirements the runtime enforces at composition.
// CheckSet's duplicate-row diagnostic mirrors the boot wire's
// `duplicate graph entry`.
package pluginmanifest

import (
	"encoding/json"
	"sort"
)

// PlatformWeb is the only client platform the Web consumer selects.
const PlatformWeb = "web"

// PlatformModules lists the module-table specifiers the web shell seeds and
// every dynamic bundle treats as an implicit baseline. It mirrors
// PLATFORM_MODULES in packages/client/web/src/platform.ts; repeating one in
// dsh.client.external is a violation (CodeExternalBaseline). Callers must not
// modify the returned elements.
var PlatformModules = []string{
	"react",
	"react/jsx-runtime",
	"react-dom",
	"react-dom/client",
	"@deepseek-ai/cordis",
	"zod",
	"@tanstack/react-virtual",
	"@deepseek-ai/dsh-client-store",
	"@deepseek-ai/dsh-client-ui-slots",
	"@deepseek-ai/dsh-client-ui-primitives",
	"@deepseek-ai/dsh-client-ui-dockkit",
}

// PreloadedClientExternals lists the client-bundle specifiers whose factories
// the parser preloads before the shell starts. It mirrors
// PRELOADED_CLIENT_EXTERNALS in packages/client/web/src/platform.ts, which is
// empty while no dynamic row needs preloading. Callers must not modify the
// returned elements.
var PreloadedClientExternals = []string{}

// Client is the parsed `dsh.client` object.
//
// A nil Inject or External means the field was absent, which the official
// declaration distinguishes from a declared empty array; validation treats both
// as "no entry". Immediately is normalized the way the official readers
// normalize it (decl.immediately === true), so an absent field and an explicit
// false are the same value.
type Client struct {
	// Platform is the raw dsh.client.platform string. Parse guarantees it is a
	// JSON string; Check requires PlatformWeb.
	Platform string
	// Inject holds the informational package-name edges, in declaration order.
	Inject []string
	// External holds the exact non-baseline module-table requests, in
	// declaration order.
	External []string
	// Immediately reports the phase-one prefetch tier.
	Immediately bool
	// Unknown holds every dsh.client member outside the four known names, keyed
	// by member name. It is diagnostic material only: Check never reads it and
	// never reports its members.
	Unknown map[string]json.RawMessage
}

// Manifest is one package's client declaration together with the identity the
// official client-modules scan keys a row by.
type Manifest struct {
	// Package is package.json "name", the client row id and module-table key.
	Package string
	// Version is package.json "version" when it is a string; it is reported for
	// diagnostics and plays no part in validation.
	Version string
	// Dir is the directory of Path, the package root.
	Dir string
	// Path is the package.json path used in diagnostics. It is not required to
	// exist: Parse accepts any label.
	Path string
	// Declared reports whether package.json carried a non-null object at
	// dsh.client. A package without one is not a client row and Check reports
	// nothing for it.
	Declared bool
	// Client is the parsed declaration. Its fields are zero when Declared is
	// false.
	Client Client
	// ClientExport is the `exports["./client"]` target: the string form, or the
	// string `default` of its conditional form.
	ClientExport string
	// HasClientExport reports whether `exports["./client"]` named a target. A
	// declared client row requires it.
	HasClientExport bool
}

// WebRow reports whether the official registry would compose this manifest as a
// Web client row: a declaration whose platform is PlatformWeb.
func (m *Manifest) WebRow() bool {
	return m != nil && m.Declared && m.Client.Platform == PlatformWeb
}

// UnknownFields lists the unknown dsh.client member names in sorted order.
func (m *Manifest) UnknownFields() []string {
	if m == nil || len(m.Client.Unknown) == 0 {
		return nil
	}
	names := make([]string, 0, len(m.Client.Unknown))
	for name := range m.Client.Unknown {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
