package pluginmanifest

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// fixturePath is the diagnostic path every inline document is parsed under.
const fixturePath = "fixture/package.json"

// officialRoot finds the read-only official DSH checkout and skips the test when
// the research tree is not present, so this package still tests on a checkout
// without it.
func officialRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	for {
		candidate := filepath.Join(dir, ".research", "upstream", "dsh-full")
		marker := filepath.Join(candidate, "packages", "client", "web", "src", "platform.ts")
		if info, err := os.Stat(marker); err == nil && !info.IsDir() {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Skip("official DSH checkout not found under .research/upstream/dsh-full; real-manifest assertions skipped")
		}
		dir = parent
	}
}

// stringArrayLiteral reads one `export const <name> = [...]` string array from a
// TypeScript source, the way the official platform.ts declares its lists.
func stringArrayLiteral(t *testing.T, source, name string) []string {
	t.Helper()
	pattern := regexp.MustCompile(`(?s)export const ` + name + ` = \[(.*?)\]`)
	match := pattern.FindStringSubmatch(source)
	if match == nil {
		t.Fatalf("no `export const %s = [...]` literal in official platform source", name)
	}
	items := regexp.MustCompile(`'([^']*)'`).FindAllStringSubmatch(match[1], -1)
	values := make([]string, 0, len(items))
	for _, item := range items {
		values = append(values, item[1])
	}
	return values
}

func parseAt(t *testing.T, path, body string) (*Manifest, error) {
	t.Helper()
	return Parse(path, []byte(body))
}

func mustParseAt(t *testing.T, path, body string) *Manifest {
	t.Helper()
	manifest, err := parseAt(t, path, body)
	if err != nil {
		t.Fatalf("Parse(%s): %v", path, err)
	}
	return manifest
}

func mustParse(t *testing.T, body string) *Manifest {
	t.Helper()
	return mustParseAt(t, fixturePath, body)
}

// webDocument wraps one dsh.client object in an otherwise valid package.json.
func webDocument(client string) string {
	return `{"name":"@t/alpha","version":"1.2.3","exports":{"./client":"./lib/client.js"},"dsh":{"client":` + client + `}}`
}

// problemsWithCode filters the diagnostics of one code.
func problemsWithCode(problems []*Error, code string) []*Error {
	matched := make([]*Error, 0, len(problems))
	for _, problem := range problems {
		if problem.Code == code {
			matched = append(matched, problem)
		}
	}
	return matched
}

// TestPlatformModulesMirrorOfficialSource pins the Go baseline to
// packages/client/web/src/platform.ts, so a change on the TypeScript side fails
// here instead of drifting silently.
func TestPlatformModulesMirrorOfficialSource(t *testing.T) {
	root := officialRoot(t)
	path := filepath.Join(root, "packages", "client", "web", "src", "platform.ts")
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	official := stringArrayLiteral(t, string(source), "PLATFORM_MODULES")
	if !reflect.DeepEqual(official, PlatformModules) {
		t.Fatalf("PLATFORM_MODULES drifted:\n official: %q\n go:       %q", official, PlatformModules)
	}
	preloaded := stringArrayLiteral(t, string(source), "PRELOADED_CLIENT_EXTERNALS")
	if len(preloaded) != 0 || len(PreloadedClientExternals) != 0 {
		t.Fatalf("PRELOADED_CLIENT_EXTERNALS drifted: official %q, go %q", preloaded, PreloadedClientExternals)
	}
}

// TestLoadOfficialManifests parses real official package.json files read-only and
// asserts every declaration field, including the two conditional export forms and
// a statically linked package that declares no client row.
func TestLoadOfficialManifests(t *testing.T) {
	root := officialRoot(t)
	cases := []struct {
		manifest        string
		wantPackage     string
		wantInject      []string
		wantExternal    []string
		wantImmediately bool
		wantDeclared    bool
		wantExport      string
	}{
		{
			manifest:     "packages/api/job-controller/package.json",
			wantPackage:  "@deepseek-ai/dsh-api-job-controller",
			wantInject:   []string{"@deepseek-ai/dsh-api-gateway", "@deepseek-ai/dsh-client-connection"},
			wantExternal: []string{"@deepseek-ai/dsh-api-gateway/client"},
			wantDeclared: true,
			wantExport:   "./lib/client.js",
		},
		{
			manifest:        "packages/client/ui-theme/package.json",
			wantPackage:     "@deepseek-ai/dsh-client-ui-theme",
			wantInject:      []string{"@deepseek-ai/dsh-client-connection", "@deepseek-ai/dsh-client-locale", "@deepseek-ai/dsh-client-shortcuts", "@deepseek-ai/dsh-client-ui-renderer", "@deepseek-ai/dsh-client-ui-settings", "@deepseek-ai/dsh-api-remotes"},
			wantImmediately: true,
			wantDeclared:    true,
			wantExport:      "./lib/client.js",
		},
		{
			manifest:     "packages/client/script-realm-iframe/package.json",
			wantPackage:  "@deepseek-ai/dsh-client-script-realm-iframe",
			wantExternal: []string{"@deepseek-ai/dsh-client-script-realm/client"},
			wantDeclared: true,
			wantExport:   "./lib/client.js",
		},
		{
			// The conditional export form carries a browser/node pair; the
			// declaration reads its string default.
			manifest:        "packages/api/gateway/package.json",
			wantPackage:     "@deepseek-ai/dsh-api-gateway",
			wantInject:      []string{"@deepseek-ai/dsh-typert-registry", "@deepseek-ai/dsh-client-connection"},
			wantImmediately: true,
			wantDeclared:    true,
			wantExport:      "./lib/client.browser.js",
		},
		{
			// Statically linked client package: it exports no ./client bundle and
			// declares no dsh.client row.
			manifest:    "packages/client/ui-primitives/package.json",
			wantPackage: "@deepseek-ai/dsh-client-ui-primitives",
		},
	}
	for _, testCase := range cases {
		t.Run(filepath.Base(filepath.Dir(testCase.manifest)), func(t *testing.T) {
			path := filepath.Join(root, filepath.FromSlash(testCase.manifest))
			manifest, err := Load(path)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if manifest.Path != path {
				t.Errorf("Path = %q, want %q", manifest.Path, path)
			}
			if manifest.Dir != filepath.Dir(path) {
				t.Errorf("Dir = %q, want %q", manifest.Dir, filepath.Dir(path))
			}
			if manifest.Package != testCase.wantPackage {
				t.Errorf("Package = %q, want %q", manifest.Package, testCase.wantPackage)
			}
			if manifest.Version == "" {
				t.Error("Version is empty for a published package")
			}
			t.Logf("parsed %s: platform=%q inject=%v external=%v immediately=%v export=%q",
				manifest.Package, manifest.Client.Platform, manifest.Client.Inject,
				manifest.Client.External, manifest.Client.Immediately, manifest.ClientExport)
			if manifest.Declared != testCase.wantDeclared {
				t.Errorf("Declared = %v, want %v", manifest.Declared, testCase.wantDeclared)
			}
			if manifest.Client.Immediately != testCase.wantImmediately {
				t.Errorf("Immediately = %v, want %v", manifest.Client.Immediately, testCase.wantImmediately)
			}
			if !reflect.DeepEqual(manifest.Client.Inject, testCase.wantInject) {
				t.Errorf("Inject = %q, want %q", manifest.Client.Inject, testCase.wantInject)
			}
			if !reflect.DeepEqual(manifest.Client.External, testCase.wantExternal) {
				t.Errorf("External = %q, want %q", manifest.Client.External, testCase.wantExternal)
			}
			if manifest.ClientExport != testCase.wantExport || manifest.HasClientExport != (testCase.wantExport != "") {
				t.Errorf("client export = %q (has %v), want %q", manifest.ClientExport, manifest.HasClientExport, testCase.wantExport)
			}
			if testCase.wantDeclared {
				if manifest.Client.Platform != PlatformWeb {
					t.Errorf("Platform = %q, want %q", manifest.Client.Platform, PlatformWeb)
				}
				if !manifest.WebRow() {
					t.Error("WebRow() = false for an official Web client row")
				}
				if err := Validate(manifest); err != nil {
					t.Errorf("official row fails Check: %v", err)
				}
			} else if manifest.WebRow() {
				t.Error("WebRow() = true for a package with no dsh.client declaration")
			}
		})
	}
}

// TestOfficialRosterChecksClean runs the whole workspace manifest corpus through
// Parse and CheckSet: the official tree must parse field by field and satisfy the
// module-request rules, including every external supplier.
func TestOfficialRosterChecksClean(t *testing.T) {
	root := officialRoot(t)
	paths, err := filepath.Glob(filepath.Join(root, "packages", "*", "*", "package.json"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	if len(paths) == 0 {
		t.Fatal("no workspace manifests found under packages/*/*/package.json")
	}
	sort.Strings(paths)
	manifests := make([]*Manifest, 0, len(paths))
	declared, requests := 0, 0
	for _, path := range paths {
		manifest, err := Load(path)
		if err != nil {
			t.Fatalf("Load(%s): %v", path, err)
		}
		if !manifest.Declared && manifest.HasClientExport {
			// A Host package may publish a ./client export without declaring a
			// client row; only a declaration requires the export, never the
			// reverse.
			t.Logf("%s exports ./client without declaring dsh.client", path)
		}
		if manifest.Declared {
			declared++
		}
		requests += len(manifest.Client.External)
		manifests = append(manifests, manifest)
	}
	if len(manifests) < 300 {
		t.Fatalf("parsed only %d manifests; the corpus read is suspiciously narrow", len(manifests))
	}
	if declared < 80 {
		t.Fatalf("found only %d client declarations; the corpus read is suspiciously narrow", declared)
	}
	if requests < 5 {
		t.Fatalf("found only %d external requests; the supplier check would prove nothing", requests)
	}
	t.Logf("parsed %d workspace manifests, %d client declarations, %d external requests",
		len(manifests), declared, requests)
	for _, problem := range CheckSet(manifests) {
		t.Errorf("official manifest rejected: %v", problem)
	}
}

// TestOfficialRosterSupplierIsLoadBearing proves the corpus run above is not
// vacuous: dropping one real row from the set must surface every request that
// only that row answered. It reads the official checkout read-only and mutates
// only the in-memory slice.
func TestOfficialRosterSupplierIsLoadBearing(t *testing.T) {
	root := officialRoot(t)
	paths, err := filepath.Glob(filepath.Join(root, "packages", "*", "*", "package.json"))
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	sort.Strings(paths)
	kept := make([]*Manifest, 0, len(paths))
	const dropped = "@deepseek-ai/dsh-api-gateway"
	removed := false
	for _, path := range paths {
		manifest, err := Load(path)
		if err != nil {
			t.Fatalf("Load(%s): %v", path, err)
		}
		if manifest.Package == dropped {
			removed = true
			continue
		}
		kept = append(kept, manifest)
	}
	if !removed {
		t.Fatalf("the official corpus no longer carries the %s row", dropped)
	}
	orphans := 0
	for _, problem := range CheckSet(kept) {
		if problem.Code != CodeExternalNoSupplier {
			t.Fatalf("unexpected diagnostic %v", problem)
		}
		if !strings.Contains(problem.Detail, `"`+dropped+`/client"`) {
			t.Fatalf("unexpected supplier-less request %v", problem)
		}
		orphans++
	}
	if orphans < 3 {
		t.Fatalf("dropping %s orphaned only %d requests; the supplier rule is not reading the corpus", dropped, orphans)
	}
	t.Logf("dropping %s orphaned %d real external requests", dropped, orphans)
}

// TestParseErrors covers the shape narrowing, including the official wording and
// the array nuance the TypeScript object check lets through.
func TestParseErrors(t *testing.T) {
	cases := []struct {
		name      string
		body      string
		wantCode  string
		wantField string
		wantErr   error
	}{
		{
			name:     "empty document",
			body:     "",
			wantCode: CodeInvalidJSON,
			wantErr:  ErrInvalidJSON,
		},
		{
			name:     "truncated json",
			body:     `{"name":"@t/alpha",`,
			wantCode: CodeInvalidJSON,
			wantErr:  ErrInvalidJSON,
		},
		{
			name:      "array document",
			body:      `[]`,
			wantCode:  CodeMissingPackage,
			wantField: FieldName,
			wantErr:   ErrMissingPackage,
		},
		{
			name:      "missing name",
			body:      `{"dsh":{"client":{"platform":"web"}}}`,
			wantCode:  CodeMissingPackage,
			wantField: FieldName,
			wantErr:   ErrMissingPackage,
		},
		{
			name:      "numeric name",
			body:      `{"name":42}`,
			wantCode:  CodeMissingPackage,
			wantField: FieldName,
			wantErr:   ErrMissingPackage,
		},
		{
			name:      "empty name",
			body:      `{"name":""}`,
			wantCode:  CodeMissingPackage,
			wantField: FieldName,
			wantErr:   ErrMissingPackage,
		},
		{
			name:      "null client",
			body:      `{"name":"@t/alpha","dsh":{"client":null}}`,
			wantCode:  CodeClientNotObject,
			wantField: "",
			wantErr:   ErrClientNotObject,
		},
		{
			name:     "string client",
			body:     `{"name":"@t/alpha","dsh":{"client":"web"}}`,
			wantCode: CodeClientNotObject,
			wantErr:  ErrClientNotObject,
		},
		{
			// typeof [] === 'object' passes the official check, so the failure is
			// the missing platform rather than a non-object declaration.
			name:      "array client",
			body:      `{"name":"@t/alpha","dsh":{"client":[]}}`,
			wantCode:  CodePlatformNotString,
			wantField: FieldPlatform,
			wantErr:   ErrPlatformNotString,
		},
		{
			name:      "missing platform",
			body:      `{"name":"@t/alpha","dsh":{"client":{}}}`,
			wantCode:  CodePlatformNotString,
			wantField: FieldPlatform,
			wantErr:   ErrPlatformNotString,
		},
		{
			name:      "numeric platform",
			body:      `{"name":"@t/alpha","dsh":{"client":{"platform":1}}}`,
			wantCode:  CodePlatformNotString,
			wantField: FieldPlatform,
			wantErr:   ErrPlatformNotString,
		},
		{
			name:      "null platform",
			body:      `{"name":"@t/alpha","dsh":{"client":{"platform":null}}}`,
			wantCode:  CodePlatformNotString,
			wantField: FieldPlatform,
			wantErr:   ErrPlatformNotString,
		},
		{
			name:      "inject string",
			body:      `{"name":"@t/alpha","dsh":{"client":{"platform":"web","inject":"@t/beta"}}}`,
			wantCode:  CodeInjectNotStringArray,
			wantField: FieldInject,
			wantErr:   ErrInjectNotStringArray,
		},
		{
			name:      "inject numeric item",
			body:      `{"name":"@t/alpha","dsh":{"client":{"platform":"web","inject":["@t/beta",7]}}}`,
			wantCode:  CodeInjectNotStringArray,
			wantField: FieldInject,
			wantErr:   ErrInjectNotStringArray,
		},
		{
			name:      "null inject",
			body:      `{"name":"@t/alpha","dsh":{"client":{"platform":"web","inject":null}}}`,
			wantCode:  CodeInjectNotStringArray,
			wantField: FieldInject,
			wantErr:   ErrInjectNotStringArray,
		},
		{
			name:      "external string",
			body:      `{"name":"@t/alpha","dsh":{"client":{"platform":"web","external":"react"}}}`,
			wantCode:  CodeExternalNotStringArray,
			wantField: FieldExternal,
			wantErr:   ErrExternalNotStringArray,
		},
		{
			name:      "immediately string",
			body:      `{"name":"@t/alpha","dsh":{"client":{"platform":"web","immediately":"true"}}}`,
			wantCode:  CodeImmediatelyNotBoolean,
			wantField: FieldImmediately,
			wantErr:   ErrImmediatelyNotBoolean,
		},
		{
			name:      "null immediately",
			body:      `{"name":"@t/alpha","dsh":{"client":{"platform":"web","immediately":null}}}`,
			wantCode:  CodeImmediatelyNotBoolean,
			wantField: FieldImmediately,
			wantErr:   ErrImmediatelyNotBoolean,
		},
		{
			name:      "numeric client export",
			body:      `{"name":"@t/alpha","exports":{"./client":42},"dsh":{"client":{"platform":"web"}}}`,
			wantCode:  CodeClientExportMalformed,
			wantField: FieldClientExport,
			wantErr:   ErrClientExportMalformed,
		},
		{
			name:      "null client export",
			body:      `{"name":"@t/alpha","exports":{"./client":null},"dsh":{"client":{"platform":"web"}}}`,
			wantCode:  CodeClientExportMalformed,
			wantField: FieldClientExport,
			wantErr:   ErrClientExportMalformed,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			manifest, err := Parse(fixturePath, []byte(testCase.body))
			if err == nil {
				t.Fatalf("Parse succeeded with %+v, want an error", manifest)
			}
			if manifest != nil {
				t.Fatalf("Parse returned a manifest beside the error: %+v", manifest)
			}
			var problem *Error
			if !errors.As(err, &problem) {
				t.Fatalf("error is %T (%v), want *Error", err, err)
			}
			if problem.Code != testCase.wantCode {
				t.Errorf("Code = %q, want %q (%v)", problem.Code, testCase.wantCode, err)
			}
			if problem.Field != testCase.wantField {
				t.Errorf("Field = %q, want %q (%v)", problem.Field, testCase.wantField, err)
			}
			if problem.Path != fixturePath {
				t.Errorf("Path = %q, want %q", problem.Path, fixturePath)
			}
			if problem.Detail == "" {
				t.Error("Detail is empty")
			}
			if !errors.Is(err, testCase.wantErr) {
				t.Errorf("errors.Is(%v) = false", testCase.wantErr)
			}
		})
	}
}

// TestParseAcceptsValidDeclaration pins the accepted shape, including a
// conditional export whose default is the target.
func TestParseAcceptsValidDeclaration(t *testing.T) {
	manifest := mustParse(t, `{
		"name": "@t/alpha",
		"version": "0.1.0",
		"exports": {"./client": {"types": "./lib/types.d.ts", "default": "./lib/client.js"}},
		"dsh": {"client": {"platform": "web", "inject": ["@t/beta"], "external": ["@t/beta/client"], "immediately": true}}
	}`)
	if !manifest.Declared || !manifest.WebRow() {
		t.Fatalf("Declared = %v, WebRow = %v, want true/true", manifest.Declared, manifest.WebRow())
	}
	if manifest.ClientExport != "./lib/client.js" {
		t.Errorf("ClientExport = %q, want ./lib/client.js", manifest.ClientExport)
	}
	if manifest.Client.Platform != PlatformWeb || !manifest.Client.Immediately {
		t.Errorf("declaration = %+v", manifest.Client)
	}
	if problems := Check(manifest); len(problems) != 0 {
		t.Fatalf("Check = %v, want none", problems)
	}
}

// TestParseKeepsUnknownMembers records the unknown-member policy: kept for
// diagnostics, never reported.
func TestParseKeepsUnknownMembers(t *testing.T) {
	manifest := mustParse(t, `{"name":"@t/alpha","exports":{"./client":"./lib/client.js"},
		"dsh":{"client":{"platform":"web","future":{"x":1},"provide":"legacy"}}}`)
	if got, want := manifest.UnknownFields(), []string{"future", "provide"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("UnknownFields() = %q, want %q", got, want)
	}
	if got := string(manifest.Client.Unknown["future"]); got != `{"x":1}` {
		t.Errorf("unknown member bytes = %q, want the raw JSON", got)
	}
	if problems := Check(manifest); len(problems) != 0 {
		t.Fatalf("unknown members were reported: %v", problems)
	}
}

// TestDeclaredEmptyArrayStaysDistinct keeps the absent/empty distinction the
// declaration carries, the way the official reader omits an absent field.
func TestDeclaredEmptyArrayStaysDistinct(t *testing.T) {
	empty := mustParse(t, webDocument(`{"platform":"web","inject":[],"external":[]}`))
	if empty.Client.Inject == nil || len(empty.Client.Inject) != 0 {
		t.Fatalf("Inject = %#v, want a declared empty slice", empty.Client.Inject)
	}
	if empty.Client.External == nil || len(empty.Client.External) != 0 {
		t.Fatalf("External = %#v, want a declared empty slice", empty.Client.External)
	}
	absent := mustParse(t, webDocument(`{"platform":"web"}`))
	if absent.Client.Inject != nil || absent.Client.External != nil {
		t.Fatalf("Inject/External = %#v/%#v, want nil for absent fields", absent.Client.Inject, absent.Client.External)
	}
}

// TestCheckRejectsDeclaration covers the deployment rules Check owns.
func TestCheckRejectsDeclaration(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		wantCode string
		wantErr  error
	}{
		{
			name:     "platform is not web",
			body:     `{"name":"@t/alpha","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"node"}}}`,
			wantCode: CodePlatformNotWeb,
			wantErr:  ErrPlatformNotWeb,
		},
		{
			name:     "declares client without the client export",
			body:     `{"name":"@t/alpha","dsh":{"client":{"platform":"web"}}}`,
			wantCode: CodeNoClientExport,
			wantErr:  ErrNoClientExport,
		},
		{
			name:     "duplicate inject entry",
			body:     `{"name":"@t/alpha","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"web","inject":["@t/beta","@t/beta"]}}}`,
			wantCode: CodeDuplicateValue,
			wantErr:  ErrDuplicateValue,
		},
		{
			name:     "empty inject entry",
			body:     `{"name":"@t/alpha","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"web","inject":[""]}}}`,
			wantCode: CodeEmptyValue,
			wantErr:  ErrEmptyValue,
		},
		{
			name:     "inject subpath is not a package name",
			body:     `{"name":"@t/alpha","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"web","inject":["@t/beta/client"]}}}`,
			wantCode: CodeInjectNotPackage,
			wantErr:  ErrInjectNotPackage,
		},
		{
			name:     "external repeats a baseline module",
			body:     `{"name":"@t/alpha","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"web","external":["react"]}}}`,
			wantCode: CodeExternalBaseline,
			wantErr:  ErrExternalBaseline,
		},
		{
			name:     "external repeats a baseline subpath",
			body:     `{"name":"@t/alpha","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"web","external":["react/jsx-runtime"]}}}`,
			wantCode: CodeExternalBaseline,
			wantErr:  ErrExternalBaseline,
		},
		{
			name:     "external is a relative path",
			body:     `{"name":"@t/alpha","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"web","external":["./local.js"]}}}`,
			wantCode: CodeExternalInvalid,
			wantErr:  ErrExternalInvalid,
		},
		{
			name:     "external is a builtin scheme",
			body:     `{"name":"@t/alpha","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"web","external":["node:fs"]}}}`,
			wantCode: CodeExternalInvalid,
			wantErr:  ErrExternalInvalid,
		},
		{
			name:     "external names its own row",
			body:     `{"name":"@t/alpha","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"web","external":["@t/alpha"]}}}`,
			wantCode: CodeExternalSelf,
			wantErr:  ErrExternalSelf,
		},
		{
			name:     "external names its own client alias",
			body:     `{"name":"@t/alpha","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"web","external":["@t/alpha/client"]}}}`,
			wantCode: CodeExternalSelf,
			wantErr:  ErrExternalSelf,
		},
		{
			name:     "duplicate external entry",
			body:     `{"name":"@t/alpha","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"web","external":["@t/beta","@t/beta"]}}}`,
			wantCode: CodeDuplicateValue,
			wantErr:  ErrDuplicateValue,
		},
		{
			name:     "empty external entry",
			body:     `{"name":"@t/alpha","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"web","external":[""]}}}`,
			wantCode: CodeEmptyValue,
			wantErr:  ErrEmptyValue,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			manifest := mustParse(t, testCase.body)
			problems := Check(manifest)
			matched := problemsWithCode(problems, testCase.wantCode)
			if len(matched) != 1 {
				t.Fatalf("Check = %v, want exactly one %s", problems, testCase.wantCode)
			}
			if err := Validate(manifest); !errors.Is(err, testCase.wantErr) {
				t.Errorf("Validate = %v, want %v", err, testCase.wantErr)
			}
			if matched[0].Field == "" {
				t.Error("Field is empty")
			}
			if !strings.Contains(matched[0].Detail, manifest.Package+" "+matched[0].Field) {
				t.Errorf("Detail %q does not name the package and field", matched[0].Detail)
			}
		})
	}
}

// TestCheckSetDuplicatePackage covers the same-name declaration failure: two
// package.json files claiming one row id.
func TestCheckSetDuplicatePackage(t *testing.T) {
	first := mustParseAt(t, "a/package.json", webDocument(`{"platform":"web"}`))
	second := mustParseAt(t, "b/package.json", webDocument(`{"platform":"web"}`))
	problems := CheckSet([]*Manifest{first, second})
	duplicates := problemsWithCode(problems, CodeDuplicatePackage)
	if len(duplicates) != 1 {
		t.Fatalf("CheckSet = %v, want exactly one %s", problems, CodeDuplicatePackage)
	}
	detail := duplicates[0].Detail
	if !strings.Contains(detail, "@t/alpha") || !strings.Contains(detail, "a/package.json") {
		t.Errorf("Detail %q does not name the package and the first declaration", detail)
	}
	if duplicates[0].Path != "b/package.json" {
		t.Errorf("Path = %q, want the duplicate's path", duplicates[0].Path)
	}
	if err := ValidateSet([]*Manifest{first, second}); !errors.Is(err, ErrDuplicatePackage) {
		t.Errorf("ValidateSet = %v, want ErrDuplicatePackage", err)
	}
}

// TestCheckSetSupplier covers the module-request supplier rule, including the
// /client alias and the stricter treatment of a declared row that is not a Web
// row (the runtime cannot answer with it).
func TestCheckSetSupplier(t *testing.T) {
	beta := mustParseAt(t, "beta/package.json",
		`{"name":"@t/beta","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"web"}}}`)
	alpha := mustParseAt(t, "alpha/package.json",
		`{"name":"@t/alpha","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"web","external":["@t/beta/client"]}}}`)
	if problems := CheckSet([]*Manifest{alpha, beta}); len(problems) != 0 {
		t.Fatalf("CheckSet = %v, want none: the /client alias names the beta row", problems)
	}

	missing := mustParseAt(t, "missing/package.json",
		`{"name":"@t/missing","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"web","external":["@t/gamma"]}}}`)
	problems := CheckSet([]*Manifest{missing, beta})
	noSupplier := problemsWithCode(problems, CodeExternalNoSupplier)
	if len(noSupplier) != 1 {
		t.Fatalf("CheckSet = %v, want one %s", problems, CodeExternalNoSupplier)
	}
	if !strings.Contains(noSupplier[0].Detail, `"@t/gamma"`) {
		t.Errorf("Detail %q does not name the request", noSupplier[0].Detail)
	}
	if err := ValidateSet([]*Manifest{missing, beta}); !errors.Is(err, ErrExternalNoSupplier) {
		t.Errorf("ValidateSet = %v, want ErrExternalNoSupplier", err)
	}

	node := mustParseAt(t, "node/package.json",
		`{"name":"@t/gamma","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"node"}}}`)
	problems = CheckSet([]*Manifest{missing, beta, node})
	if len(problemsWithCode(problems, CodeExternalNoSupplier)) != 1 {
		t.Fatalf("CheckSet = %v: a non-Web declared row must not supply a module", problems)
	}
	if len(problemsWithCode(problems, CodePlatformNotWeb)) != 1 {
		t.Fatalf("CheckSet = %v: the non-Web declaration must be reported", problems)
	}
}

// TestLoadFiles covers the file entry points.
func TestLoadFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "package.json")
	document := `{"name":"@t/alpha","version":"0.1.0","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"web","immediately":true}}}`
	if err := os.WriteFile(path, []byte(document), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	manifest, err := LoadDir(dir)
	if err != nil {
		t.Fatalf("LoadDir: %v", err)
	}
	if manifest.Path != path || manifest.Dir != dir {
		t.Errorf("Path/Dir = %q/%q, want %q/%q", manifest.Path, manifest.Dir, path, dir)
	}
	if !manifest.Declared || !manifest.Client.Immediately {
		t.Errorf("declaration = %+v, want immediately", manifest.Client)
	}

	if _, err := Load(filepath.Join(dir, "missing", "package.json")); !errors.Is(err, ErrLoadFile) {
		t.Errorf("Load(missing) = %v, want ErrLoadFile", err)
	}
	broken := filepath.Join(dir, "broken.json")
	if err := os.WriteFile(broken, []byte(`{"name":`), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := Load(broken); !errors.Is(err, ErrInvalidJSON) {
		t.Errorf("Load(broken) = %v, want ErrInvalidJSON", err)
	}
}

// TestSpecifierGrammar pins the two entry grammars.
func TestSpecifierGrammar(t *testing.T) {
	specifiers := []struct {
		specifier string
		want      bool
	}{
		{"react", true},
		{"react/jsx-runtime", true},
		{"@tanstack/react-virtual", true},
		{"@deepseek-ai/dsh-api-gateway/client", true},
		{"@deepseek-ai/dsh-client-store", true},
		{"zod", true},
		{"pkg/some-file.js", true},
		{"pkg/Some-File.js", true},
		{"@scope/pkg/a/b", true},
		{"", false},
		{".", false},
		{"./x", false},
		{"../x", false},
		{"/abs", false},
		{"#internal", false},
		{"node:fs", false},
		{"cordis:include", false},
		{"http://example.com/x", false},
		{"@scope", false},
		{"@scope/", false},
		{"a//b", false},
		{"a/", false},
		{"A/pkg", false},
		{"_pkg", false},
		{"pkg/../x", false},
		{"pk g", false},
		{"pkg/*", false},
	}
	for _, testCase := range specifiers {
		if got := IsModuleSpecifier(testCase.specifier); got != testCase.want {
			t.Errorf("IsModuleSpecifier(%q) = %v, want %v", testCase.specifier, got, testCase.want)
		}
	}

	packages := []struct {
		name string
		want bool
	}{
		{"react", true},
		{"zod", true},
		{"@scope/name", true},
		{"@deepseek-ai/dsh-client-ui-chat", true},
		{"", false},
		{"@scope", false},
		{"@scope/", false},
		{"@scope/name/client", false},
		{"a/b", false},
		{"@scope/name/", false},
		{"node:fs", false},
		{"A", false},
		{"_x", false},
		{"../x", false},
	}
	for _, testCase := range packages {
		if got := IsPackageName(testCase.name); got != testCase.want {
			t.Errorf("IsPackageName(%q) = %v, want %v", testCase.name, got, testCase.want)
		}
	}

	names := map[string]string{
		"@scope/name/client": "@scope/name",
		"@scope/name":        "@scope/name",
		"react/jsx-runtime":  "react",
		"react":              "react",
		"@scope":             "",
		"node:fs":            "",
		"./x":                "",
		"../x":               "",
		"/abs":               "",
		"#x":                 "",
		"":                   "",
	}
	for specifier, want := range names {
		if got := PackageNameOf(specifier); got != want {
			t.Errorf("PackageNameOf(%q) = %q, want %q", specifier, got, want)
		}
	}

	suffixes := map[string]string{
		"a/client":          "a",
		"a/client/client":   "a/client",
		"a":                 "a",
		"a/clientX":         "a/clientX",
		"@scope/pkg/client": "@scope/pkg",
	}
	for specifier, want := range suffixes {
		if got := StripClientSuffix(specifier); got != want {
			t.Errorf("StripClientSuffix(%q) = %q, want %q", specifier, got, want)
		}
	}
}

// TestValidateJoinsEveryProblem proves the joined error matches each sentinel and
// still exposes an *Error through errors.As.
func TestValidateJoinsEveryProblem(t *testing.T) {
	manifest := mustParse(t, `{"name":"@t/alpha","exports":{"./client":"./lib/client.js"},
		"dsh":{"client":{"platform":"node","inject":["bad name"],"external":["react","../x"]}}}`)
	err := Validate(manifest)
	if err == nil {
		t.Fatal("Validate = nil, want joined problems")
	}
	for _, sentinel := range []error{ErrPlatformNotWeb, ErrInjectNotPackage, ErrExternalBaseline, ErrExternalInvalid} {
		if !errors.Is(err, sentinel) {
			t.Errorf("errors.Is(%v) = false; error = %v", sentinel, err)
		}
	}
	var problem *Error
	if !errors.As(err, &problem) {
		t.Fatalf("errors.As(*Error) failed on %v", err)
	}
	if problem.Code != CodePlatformNotWeb {
		t.Errorf("first problem = %q, want %q", problem.Code, CodePlatformNotWeb)
	}
	if count := len(Check(manifest)); count != 4 {
		t.Errorf("Check reported %d problems, want 4: %v", count, Check(manifest))
	}
}

// TestErrorRendering pins the diagnostic text a plugin panel shows.
func TestErrorRendering(t *testing.T) {
	manifest := mustParse(t, `{"name":"@t/alpha","exports":{"./client":"./lib/client.js"},"dsh":{"client":{"platform":"node"}}}`)
	err := Validate(manifest)
	if err == nil {
		t.Fatal("Validate = nil")
	}
	text := err.Error()
	for _, want := range []string{CodePlatformNotWeb, fixturePath, "@t/alpha", FieldPlatform, `"node"`} {
		if !strings.Contains(text, want) {
			t.Errorf("Error() = %q, missing %q", text, want)
		}
	}
	var problem *Error
	if !errors.As(err, &problem) {
		t.Fatalf("errors.As(*Error) failed on %v", err)
	}
	if problem.Is(nil) {
		t.Error("Is(nil) = true")
	}
	var nilError *Error
	if nilError.Error() != "<nil>" {
		t.Errorf("nil Error() = %q", nilError.Error())
	}
}
