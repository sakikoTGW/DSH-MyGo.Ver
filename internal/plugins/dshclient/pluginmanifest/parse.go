package pluginmanifest

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
)

// Parse decodes one package.json document and narrows it to the client
// declaration. The path is diagnostic material only; Parse accepts a label for
// a document that is not on disk.
//
// Parse reproduces the official shape narrowing (parseDshClient in
// packages/client/modules/src/client/manifest.ts) and returns its first
// failure as an *Error: invalid JSON, no package name, a non-object
// dsh.client, a non-string platform, a non-string-array inject or external, or
// a non-boolean immediately. A missing dsh.client is not an error; the returned
// Manifest reports Declared=false. Malformed exports["./client"] is an error
// because the registry scan refuses such a package when it declares dsh.client.
func Parse(path string, data []byte) (*Manifest, error) {
	document, err := decodeObject(path, data, "package.json")
	if err != nil {
		return nil, err
	}
	manifest := &Manifest{Path: path}
	if path != "" {
		manifest.Dir = filepath.Dir(path)
	}
	name, ok := jsonString(document["name"])
	if !ok || name == "" {
		return nil, newError(CodeMissingPackage, path, "", FieldName, "package.json name must be a non-empty string")
	}
	manifest.Package = name
	if version, ok := jsonString(document["version"]); ok {
		manifest.Version = version
	}
	// Both export fields are recorded before the declaration is known; a
	// malformed target only fails for a package that declares dsh.client,
	// because the official scan reads exports["./client"] just for those.
	export, declared, exportErr := readClientExport(path, manifest.Package, document["exports"])
	manifest.ClientExport = export
	manifest.HasClientExport = declared

	declaration, present, err := readClientObject(path, manifest.Package, document["dsh"])
	if err != nil {
		return nil, err
	}
	if !present {
		return manifest, nil
	}
	if exportErr != nil {
		return nil, exportErr
	}
	manifest.Declared = true
	manifest.Client = *declaration
	return manifest, nil
}

// Load reads and parses one package.json file.
func Load(path string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, newError(CodeLoadFile, path, "", "", "%s", err)
	}
	return Parse(path, data)
}

// LoadDir reads and parses <dir>/package.json.
func LoadDir(dir string) (*Manifest, error) {
	return Load(filepath.Join(dir, "package.json"))
}

// decodeObject decodes a JSON object document. A syntactically invalid document
// is an invalid-JSON failure; a valid document that is not an object carries no
// members, which the caller reports as the missing field it reads.
func decodeObject(path string, data []byte, subject string) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, newError(CodeInvalidJSON, path, "", "", "%s is empty", subject)
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &document); err != nil {
		if !json.Valid(trimmed) {
			return nil, newError(CodeInvalidJSON, path, "", "", "%s is not valid JSON: %s", subject, err)
		}
		return nil, newError(CodeMissingPackage, path, "", FieldName, "%s is not a JSON object", subject)
	}
	return document, nil
}

// readClientObject narrows the `dsh` member to its `client` declaration. A
// missing or non-object `dsh` member declares no client row, exactly as the
// official ternary reads it.
func readClientObject(path, packageName string, dsh json.RawMessage) (*Client, bool, error) {
	value := bytes.TrimSpace(dsh)
	if len(value) == 0 || value[0] != '{' {
		return nil, false, nil
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(value, &document); err != nil {
		return nil, false, nil
	}
	raw, ok := document["client"]
	if !ok {
		return nil, false, nil
	}
	client, err := parseClient(path, packageName, raw)
	if err != nil {
		return nil, false, err
	}
	return client, true, nil
}

// parseClient narrows one `dsh.client` value. An array passes the official
// object check (`typeof [] === 'object'`) and then fails on the missing platform,
// so it is reported as a platform failure rather than a non-object one.
func parseClient(path, packageName string, raw json.RawMessage) (*Client, error) {
	value := bytes.TrimSpace(raw)
	if len(value) > 0 && value[0] == '[' {
		return nil, newError(CodePlatformNotString, path, packageName, FieldPlatform, "must be a string")
	}
	if len(value) == 0 || value[0] != '{' {
		return nil, newError(CodeClientNotObject, path, packageName, "", "has a non-object dsh.client declaration")
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(value, &document); err != nil {
		return nil, newError(CodeClientNotObject, path, packageName, "", "has a non-object dsh.client declaration")
	}
	client := &Client{}
	platform, ok := jsonString(document["platform"])
	if !ok {
		return nil, newError(CodePlatformNotString, path, packageName, FieldPlatform, "must be a string")
	}
	client.Platform = platform
	inject, err := readStringArray(path, packageName, document, "inject", FieldInject, CodeInjectNotStringArray)
	if err != nil {
		return nil, err
	}
	client.Inject = inject
	external, err := readStringArray(path, packageName, document, "external", FieldExternal, CodeExternalNotStringArray)
	if err != nil {
		return nil, err
	}
	client.External = external
	if immediately, ok := document["immediately"]; ok {
		flag := bytes.TrimSpace(immediately)
		switch {
		case bytes.Equal(flag, []byte("true")):
			client.Immediately = true
		case bytes.Equal(flag, []byte("false")):
		default:
			return nil, newError(CodeImmediatelyNotBoolean, path, packageName, FieldImmediately, "must be a boolean")
		}
	}
	for name, member := range document {
		switch name {
		case "platform", "inject", "external", "immediately":
		default:
			if client.Unknown == nil {
				client.Unknown = make(map[string]json.RawMessage, len(document)-4)
			}
			client.Unknown[name] = append(json.RawMessage(nil), member...)
		}
	}
	return client, nil
}

// readStringArray reads one optional string-array member. A present member that
// is not an array of strings fails with the official field wording; an absent
// member stays nil.
func readStringArray(path, packageName string, document map[string]json.RawMessage, member, field, code string) ([]string, error) {
	raw, ok := document[member]
	if !ok {
		return nil, nil
	}
	values, ok := jsonStringArray(raw)
	if !ok {
		return nil, newError(code, path, packageName, field, "must be a string array")
	}
	return values, nil
}

// readClientExport resolves `exports["./client"]`, accepting the string form and
// the conditional form's string `default` (clientExportOf in
// packages/client/modules/src/index.ts). A non-object exports member declares no
// target; a present target of any other type is malformed.
func readClientExport(path, packageName string, exports json.RawMessage) (string, bool, error) {
	value := bytes.TrimSpace(exports)
	if len(value) == 0 || value[0] != '{' {
		return "", false, nil
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(value, &document); err != nil {
		return "", false, nil
	}
	raw, ok := document["./client"]
	if !ok {
		return "", false, nil
	}
	target := bytes.TrimSpace(raw)
	if len(target) > 0 && target[0] == '"' {
		if export, ok := jsonString(target); ok {
			return export, true, nil
		}
	}
	if len(target) > 0 && target[0] == '{' {
		var conditional map[string]json.RawMessage
		if err := json.Unmarshal(target, &conditional); err == nil {
			if export, ok := jsonString(conditional["default"]); ok {
				return export, true, nil
			}
		}
	}
	return "", false, newError(CodeClientExportMalformed, path, packageName, FieldClientExport,
		"must be a string or an object with a string default")
}

// jsonString decodes a JSON string member. A null, number, object, array or
// absent member is not a string.
func jsonString(raw json.RawMessage) (string, bool) {
	value := bytes.TrimSpace(raw)
	if len(value) == 0 || value[0] != '"' {
		return "", false
	}
	var text string
	if err := json.Unmarshal(value, &text); err != nil {
		return "", false
	}
	return text, true
}

// jsonStringArray decodes a JSON array whose elements are all strings. An empty
// array decodes to an empty non-nil slice, which keeps "declared empty" distinct
// from "absent".
func jsonStringArray(raw json.RawMessage) ([]string, bool) {
	value := bytes.TrimSpace(raw)
	if len(value) == 0 || value[0] != '[' {
		return nil, false
	}
	var items []json.RawMessage
	if err := json.Unmarshal(value, &items); err != nil {
		return nil, false
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := jsonString(item)
		if !ok {
			return nil, false
		}
		values = append(values, text)
	}
	return values, true
}
