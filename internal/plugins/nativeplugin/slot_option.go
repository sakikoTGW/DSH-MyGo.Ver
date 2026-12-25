package nativeplugin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"dsh-mygo/internal/plugins/shared/slotsapi"
)

// slot_option.go reads the per-slot dispatch options of an IR document.
//
// The typed IR v0 SlotDecl (ir.go:96-106) carries the registration identity the
// runtime has always consumed: name, component, id, title, icon, order. The
// official registration additionally carries the kind-shaped options (keyed
// `key`, list/hoc `id`+`order`, chain `select`, every kind's `priority`) plus
// the shared seats (`children`, `store`, `locale`, `registrant`). Those arrive
// as JSON members of one `slots[]` entry, so the runtime reads them from the
// document bytes rather than from the typed struct: the schema owner can add
// the typed fields without this reader changing, and a hand-written IR (tests,
// the host's own fixtures) uses the same JSON.
//
// Accepted spellings, all optional and all superset-compatible:
//
//	{"name": "...", "component": "...", "key": "text", "priority": 1,
//	 "id": "seat", "order": 10, "label": "Seats",
//	 "select": "e7",                      // or {"expr": "e7"}
//	 "children": ["a.b", "c.d"],          // or {"a.b": {"kind": "list"}}
//	 "store": "handles",                  // or {"id": "handles"}
//	 "locale": "uiConversation",          // or {"namespace": "..."}
//	 "options": {"key": "text", ...}}     // one nested bag, same members
//
// A document member the runtime cannot honour is reported with its
// plugin.ir.json line, never dropped: see slotOptionError.

// SlotOption is the dispatch option set of one ir.slots entry. Zero values mean
// "not declared", so Has… reports presence for the members where 0 is a
// meaningful value (priority 0, empty key means wildcard for hoc).
type SlotOption struct {
	// Index is the entry's position in ir.slots.
	Index int
	// Line is the plugin.ir.json line the entry's `name` sits on, 0 when the
	// document was not available.
	Line int
	// Name and Component are the registration identity, repeated here so an
	// apply-time option (which has no document index) can be matched back to
	// its declaration.
	Name      string
	Component string
	// Where overrides the computed diagnostic location for an apply-time
	// registration ("apply.slots[0] (logic.js)").
	Where string

	Kind    slotsapi.SlotKind
	HasKind bool

	Key    string
	HasKey bool

	ID    string
	HasID bool

	Order    int
	HasOrder bool

	Label    string
	HasLabel bool

	Priority    int
	HasPriority bool

	// Select names the logic function a chain entry routes with.
	Select    string
	HasSelect bool

	// Children declares the child slots this entry owns and may render.
	Children []SlotChild

	// Store names the store seat this entry declares.
	Store string
	// Locale names the dictionary namespace of this entry's copy.
	Locale string
	// Registrant is the diagnostics label of who registered.
	Registrant string
}

// SlotChild is one declared child slot of a registration.
type SlotChild struct {
	Name  string
	Kind  slotsapi.SlotKind
	Scope slotsapi.SlotScope
	// Inline carries the declaring document's `inline: true` for an extension
	// seat (official SlotSpec.inline). An official key keeps its contract flag:
	// the declaration, not the registration, owns that choice.
	Inline bool
}

// DocumentExtensions is everything the runtime reads out of an IR document
// beyond the typed IR struct.
type DocumentExtensions struct {
	// SlotOptions is one entry per ir.slots position, in document order.
	SlotOptions []SlotOption
	// Inject names the Cordis services the plugin declares (the official
	// `export const inject = [...]`). A declared service the host cannot serve
	// is reported as service_missing.
	Inject []string
	// InjectLine is the document line of the inject declaration, 0 when the
	// document names none.
	InjectLine int
	// Commands are static client command contributions (`commands[]`), the IR
	// form of the official ctx.commandUi.register call. A compiled plugin
	// registers through apply instead; both land in the same registry.
	Commands []IRCommand
	// Locales are the plugin's dictionaries, namespace → language → key → text.
	// The official runtime gets them from `ctx.locale.register` in apply; a
	// compiled document cannot carry those calls (apply bodies are dropped), so
	// the dictionaries travel as data. The single-language shorthand
	// `{ns: {key: text}}` is lifted into the active language.
	Locales map[string]map[string]map[string]string
}

// IRCommand is one static command contribution read from the document.
type IRCommand struct {
	Name        string
	Label       string
	Description string
	Icon        string
	Line        int
}

// SlotOptionsFromDocument reads the per-slot dispatch options of one document.
// A document without the extension members yields one zero SlotOption per slot,
// which is the pre-schema behaviour.
func SlotOptionsFromDocument(data []byte) ([]SlotOption, error) {
	extensions, err := DocumentExtensionsOf(data)
	if err != nil {
		return nil, err
	}
	return extensions.SlotOptions, nil
}

// DocumentExtensionsOf reads every extension member of one IR document.
func DocumentExtensionsOf(data []byte) (DocumentExtensions, error) {
	var extensions DocumentExtensions
	if len(bytes.TrimSpace(data)) == 0 {
		return extensions, nil
	}
	var raw struct {
		Slots    []map[string]json.RawMessage `json:"slots"`
		Plugin   map[string]json.RawMessage   `json:"plugin"`
		Commands []struct {
			Name        string `json:"name"`
			Label       string `json:"label"`
			Description string `json:"description"`
			Icon        string `json:"icon"`
		} `json:"commands"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&raw); err != nil {
		return extensions, irError(CodeInvalidJSON, "plugin.ir.json", "%v", err)
	}
	lines := slotNameLines(data)
	for index, entry := range raw.Slots {
		option := SlotOption{Index: index}
		if index < len(lines) {
			option.Line = lines[index]
		}
		merged := entry
		if nested, ok := entry["options"]; ok {
			var bag map[string]json.RawMessage
			if err := json.Unmarshal(nested, &bag); err != nil {
				return extensions, &Error{Code: CodeInvalidProp, Path: slotDocumentPath(option), Detail: "options must be an object: " + err.Error()}
			}
			for name, value := range bag {
				if _, exists := merged[name]; !exists {
					merged[name] = value
				}
			}
		}
		if err := readSlotOption(merged, &option); err != nil {
			return extensions, err
		}
		option.Name = rawString(merged, "name")
		option.Component = rawString(merged, "component")
		extensions.SlotOptions = append(extensions.SlotOptions, option)
	}
	if plugin := raw.Plugin; plugin != nil {
		if inject, ok := plugin["inject"]; ok {
			names, err := serviceNames(inject)
			if err != nil {
				return extensions, &Error{Code: CodeInvalidProp, Path: "plugin.inject", Detail: err.Error()}
			}
			extensions.Inject = names
			extensions.InjectLine = memberLine(data, "inject")
		}
	}
	commandLines := memberLines(data, "commands")
	for index, command := range raw.Commands {
		name := strings.TrimSpace(command.Name)
		if name == "" {
			continue
		}
		entry := IRCommand{Name: name, Label: command.Label, Description: command.Description, Icon: command.Icon}
		if index < len(commandLines) {
			entry.Line = commandLines[index]
		}
		extensions.Commands = append(extensions.Commands, entry)
	}
	locales, err := documentLocales(data)
	if err != nil {
		return extensions, err
	}
	extensions.Locales = locales
	return extensions, nil
}

// documentLocales reads the plugin's dictionaries from the document: a top-level
// `locale` (or `locales`) member, namespace → language → key → text, with the
// single-language shorthand `{ns: {key: text}}` lifted into the active language
// slot.
func documentLocales(data []byte) (map[string]map[string]map[string]string, error) {
	var document map[string]json.RawMessage
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, nil
	}
	var raw json.RawMessage
	for _, name := range []string{"locale", "locales"} {
		if member, ok := document[name]; ok && len(member) > 0 && string(member) != "null" {
			raw = member
			break
		}
	}
	if len(raw) == 0 {
		return nil, nil
	}
	var namespaces map[string]json.RawMessage
	if err := json.Unmarshal(raw, &namespaces); err != nil {
		return nil, &Error{Code: CodeSlotOptionInvalid, Path: "locale", Detail: "locale must be a namespace table: " + err.Error()}
	}
	locales := make(map[string]map[string]map[string]string, len(namespaces))
	for namespace, value := range namespaces {
		namespace = strings.TrimSpace(namespace)
		if namespace == "" {
			continue
		}
		// The single-language shorthand: the namespace value is the dictionary.
		var shorthand map[string]string
		if err := json.Unmarshal(value, &shorthand); err == nil {
			locales[namespace] = map[string]map[string]string{"": shorthand}
			continue
		}
		var languages map[string]map[string]string
		if err := json.Unmarshal(value, &languages); err != nil {
			return nil, &Error{Code: CodeSlotOptionInvalid, Path: "locale." + namespace, Detail: "a namespace must be {language: {key: text}} or {key: text}"}
		}
		locales[namespace] = languages
	}
	return locales, nil
}

// rawString reads one optional string member of a raw JSON object.
func rawString(entry map[string]json.RawMessage, name string) string {
	raw, ok := entry[name]
	if !ok {
		return ""
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return ""
	}
	return strings.TrimSpace(text)
}

// readSlotOption decodes the members one slots[] entry carries.
func readSlotOption(entry map[string]json.RawMessage, option *SlotOption) error {
	readString := func(name string) (string, bool, error) {
		raw, ok := entry[name]
		if !ok {
			return "", false, nil
		}
		var text string
		if err := json.Unmarshal(raw, &text); err == nil {
			return text, true, nil
		}
		// A one-key {"expr": id} / {"id": ...} / {"namespace": ...} object is
		// the compiler's reference form for a value that is not a literal.
		var object map[string]json.RawMessage
		if err := json.Unmarshal(raw, &object); err != nil {
			return "", false, fmt.Errorf("member %q must be a string or a one-key object", name)
		}
		for _, key := range []string{"expr", "id", "name", "namespace", "value"} {
			if nested, ok := object[key]; ok {
				if err := json.Unmarshal(nested, &text); err == nil {
					return text, true, nil
				}
			}
		}
		return "", false, fmt.Errorf("member %q must be a string or a one-key object", name)
	}
	readInt := func(name string) (int, bool, error) {
		raw, ok := entry[name]
		if !ok {
			return 0, false, nil
		}
		var number json.Number
		if err := json.Unmarshal(raw, &number); err != nil {
			return 0, false, fmt.Errorf("member %q must be a number", name)
		}
		parsed, err := number.Int64()
		if err != nil {
			return 0, false, fmt.Errorf("member %q must be an integer", name)
		}
		return int(parsed), true, nil
	}
	where := slotDocumentPath(*option)

	if text, ok, err := readString("kind"); err != nil {
		return &Error{Code: CodeInvalidProp, Path: where, Detail: err.Error()}
	} else if ok {
		kind := slotsapi.SlotKind(strings.TrimSpace(text))
		if !kind.Valid() {
			return &Error{Code: CodeSlotKindUnsupported, Path: where, Detail: fmt.Sprintf("slot kind %q is not one of single, list, keyed, chain, hoc", text)}
		}
		option.Kind, option.HasKind = kind, true
	}
	for _, field := range []struct {
		name  string
		value *string
		has   *bool
	}{
		{"key", &option.Key, &option.HasKey},
		{"id", &option.ID, &option.HasID},
		{"label", &option.Label, &option.HasLabel},
		{"locale", &option.Locale, nil},
	} {
		text, ok, err := readString(field.name)
		if err != nil {
			return &Error{Code: CodeInvalidProp, Path: where, Detail: err.Error()}
		}
		if !ok {
			continue
		}
		*field.value = text
		if field.has != nil {
			*field.has = true
		}
	}
	// `store` is a name (or a one-key {"id": name}); a store value that names
	// nothing is a load error rather than an ignored seat.
	if text, ok, err := readString("store"); err != nil {
		return &Error{Code: CodeInvalidProp, Path: where, Detail: err.Error()}
	} else if ok && strings.TrimSpace(text) != "" {
		option.Store = strings.TrimSpace(text)
	}
	if text, ok, err := readString("select"); err != nil {
		return &Error{Code: CodeInvalidProp, Path: where, Detail: err.Error()}
	} else if ok {
		option.Select, option.HasSelect = strings.TrimSpace(text), true
		if option.Select == "" {
			return &Error{Code: CodeSlotOptionInvalid, Path: where, Detail: "chain select needs a logic function id"}
		}
	}
	if text, ok, err := readString("registrant"); err != nil {
		return &Error{Code: CodeInvalidProp, Path: where, Detail: err.Error()}
	} else if ok {
		option.Registrant = text
	}
	order, hasOrder, err := readInt("order")
	if err != nil {
		return &Error{Code: CodeInvalidProp, Path: where, Detail: err.Error()}
	}
	option.Order, option.HasOrder = order, hasOrder
	priority, hasPriority, err := readInt("priority")
	if err != nil {
		return &Error{Code: CodeInvalidProp, Path: where, Detail: err.Error()}
	}
	option.Priority, option.HasPriority = priority, hasPriority
	if raw, ok := entry["children"]; ok {
		children, err := readSlotChildren(raw)
		if err != nil {
			return &Error{Code: CodeSlotOptionInvalid, Path: where, Detail: err.Error()}
		}
		option.Children = children
	}
	return nil
}

// readSlotChildren decodes a children declaration: a list of slot keys, or the
// official `{key: {kind, scope}}` table.
func readSlotChildren(raw json.RawMessage) ([]SlotChild, error) {
	var names []string
	if err := json.Unmarshal(raw, &names); err == nil {
		children := make([]SlotChild, 0, len(names))
		for _, name := range names {
			name = strings.TrimSpace(name)
			if name == "" {
				return nil, fmt.Errorf("children[] holds an empty slot key")
			}
			spec, ok := slotSpecFor(name)
			if !ok {
				return nil, fmt.Errorf("children declares slot %q, which has no native host", name)
			}
			children = append(children, SlotChild{Name: name, Kind: spec.Kind, Scope: spec.Scope})
		}
		return children, nil
	}
	var table map[string]struct {
		Kind   string `json:"kind"`
		Scope  string `json:"scope"`
		Inline bool   `json:"inline"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		return nil, fmt.Errorf("children must be a list of slot keys or a {key: {kind, scope, inline?}} table")
	}
	children := make([]SlotChild, 0, len(table))
	for name, spec := range table {
		child := SlotChild{Name: strings.TrimSpace(name), Inline: spec.Inline}
		if spec.Kind != "" {
			child.Kind = slotsapi.SlotKind(spec.Kind)
		}
		if spec.Scope != "" {
			child.Scope = slotsapi.SlotScope(spec.Scope)
		}
		if child.Kind == "" || child.Scope == "" {
			declared, ok := slotSpecFor(child.Name)
			if !ok {
				return nil, fmt.Errorf("children declares slot %q, which has no native host", child.Name)
			}
			if child.Kind == "" {
				child.Kind = declared.Kind
			}
			if child.Scope == "" {
				child.Scope = declared.Scope
			}
			child.Inline = child.Inline || declared.Inline
		}
		if child.Kind == FactoryKind {
			return nil, fmt.Errorf("children declares slot %q as a factory; a factory is registered, not rendered as a child", child.Name)
		}
		children = append(children, child)
	}
	return children, nil
}

// serviceNames reads an inject declaration: a list of service names or a single
// name.
func serviceNames(raw json.RawMessage) ([]string, error) {
	var list []string
	if err := json.Unmarshal(raw, &list); err == nil {
		names := make([]string, 0, len(list))
		for _, name := range list {
			if trimmed := strings.TrimSpace(name); trimmed != "" {
				names = append(names, trimmed)
			}
		}
		return names, nil
	}
	var single string
	if err := json.Unmarshal(raw, &single); err != nil {
		return nil, fmt.Errorf("inject must be a list of service names")
	}
	if trimmed := strings.TrimSpace(single); trimmed != "" {
		return []string{trimmed}, nil
	}
	return nil, nil
}

// slotDocumentPath names one slots[] entry for a diagnostic: the document file
// and line, so the plugin panel shows where to look.
func slotDocumentPath(option SlotOption) string {
	return documentLocation(IRFileName, option.Line, fmt.Sprintf("slots[%d]", option.Index))
}

// DocumentLineResult is one line number lookup's result, for tests.
type DocumentLineResult struct{ Line int }

// documentLocation renders "plugin.ir.json:12 (slots[3])" for a diagnostic.
func documentLocation(file string, line int, where string) string {
	if line <= 0 {
		return where
	}
	return fmt.Sprintf("%s:%d (%s)", file, line, where)
}

// slotNameLines returns the document line of each `"name"` member inside the
// `slots` array, in array order. A document whose slots array cannot be located
// returns nil: line numbers are a diagnostic nicety, not a load condition.
func slotNameLines(data []byte) []int {
	region, offset := arrayRegion(data, "slots")
	if region == nil {
		return nil
	}
	lines := make([]int, 0)
	position := 0
	for {
		index := bytes.Index(region[position:], []byte(`"name"`))
		if index < 0 {
			return lines
		}
		start := offset + position + index
		lines = append(lines, lineOfOffset(data, start))
		position += index + len(`"name"`)
	}
}

// memberLine returns the line of the first occurrence of "member" in the
// document, 0 when absent.
func memberLine(data []byte, member string) int {
	index := bytes.Index(data, []byte(`"`+member+`"`))
	if index < 0 {
		return 0
	}
	return lineOfOffset(data, index)
}

// memberLines returns the line of every `"name"` member inside the top-level
// `member` array (e.g. commands), in array order.
func memberLines(data []byte, member string) []int {
	region, offset := arrayRegion(data, member)
	if region == nil {
		return nil
	}
	lines := make([]int, 0)
	position := 0
	for {
		index := bytes.Index(region[position:], []byte(`"name"`))
		if index < 0 {
			return lines
		}
		lines = append(lines, lineOfOffset(data, offset+position+index))
		position += index + len(`"name"`)
	}
}

// arrayRegion finds the bytes of one top-level JSON array member and its byte
// offset in the document. It is a small scanner rather than a full JSON parser
// because it only has to survive the documents the compiler emits.
func arrayRegion(data []byte, member string) ([]byte, int) {
	key := []byte(`"` + member + `"`)
	index := bytes.Index(data, key)
	if index < 0 {
		return nil, 0
	}
	start := index + len(key)
	for start < len(data) && data[start] != '[' {
		if data[start] == '{' || data[start] == '"' {
			return nil, 0
		}
		start++
	}
	if start >= len(data) {
		return nil, 0
	}
	depth := 0
	inString := false
	escaped := false
	for position := start; position < len(data); position++ {
		character := data[position]
		if inString {
			switch {
			case escaped:
				escaped = false
			case character == '\\':
				escaped = true
			case character == '"':
				inString = false
			}
			continue
		}
		switch character {
		case '"':
			inString = true
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return data[start : position+1], start
			}
		}
	}
	return nil, 0
}

// lineOfOffset reports the 1-based line of one byte offset.
func lineOfOffset(data []byte, offset int) int {
	if offset <= 0 {
		return 1
	}
	if offset > len(data) {
		offset = len(data)
	}
	return bytes.Count(data[:offset], []byte("\n")) + 1
}
