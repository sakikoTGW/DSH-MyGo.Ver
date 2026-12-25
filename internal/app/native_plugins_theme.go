package app

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"reflect"
	"strconv"
	"strings"
	"sync"

	"dsh-mygo/internal/plugins/nativeplugin"
	"dsh-mygo/internal/plugins/shared/primitives"
	"github.com/dop251/goja"
)

type nativeThemeLayer struct {
	key    string
	tokens map[string]string
}

// nativeThemeService owns the registry and accepted ui-theme settings. Token
// snapshots retain the complete native design-token table underneath overrides.
type nativeThemeService struct {
	mu                 sync.Mutex
	dark               func() bool
	systemDark         bool
	events             nativeplugin.EventPublisher
	overrides          []nativeThemeLayer
	nextSource         int
	revision           int
	themes             []map[string]any
	preference         string
	registryPreference bool
	fontSizes          map[string]any
	fontFamilies       map[string]any
	forms              *nativeConfigFormsService
	form               *nativeConfigForm
	formVersion        uint64
	changed            func()
	listeners          map[uint64]func()
	nextListener       uint64
}

func newNativeThemeService(dark func() bool) *nativeThemeService {
	systemDark := dark != nil && dark()
	return &nativeThemeService{dark: dark, systemDark: systemDark, fontSizes: map[string]any{"text": 14, "code": 11, "terminal": 13, "title": 16}, fontFamilies: map[string]any{"text": "", "code": "", "terminal": ""}, listeners: map[uint64]func(){}, themes: []map[string]any{
		{"id": "light", "colorScheme": "light", "tokens": map[string]any{}},
		{"id": "dark", "colorScheme": "dark", "tokens": map[string]any{}},
	}}
}

func (s *nativeThemeService) configure(forms *nativeConfigFormsService, changed func()) {
	s.mu.Lock()
	if s.forms != nil {
		s.mu.Unlock()
		return
	}
	s.forms, s.changed = forms, changed
	s.mu.Unlock()
	form := forms.form("ui-theme")
	s.mu.Lock()
	s.form = form
	s.mu.Unlock()
	forms.subscribe(s.adopt)
	s.adopt()
}

func (s *nativeThemeService) face() map[string]any {
	return map[string]any{"getTheme": s.snapshot, "exportInspectTokens": s.inspectTokens, "overrideTokens": s.overrideTokens,
		"setTheme": s.setTheme, "setFontSize": s.setFontSize, "setFontFamily": s.setFontFamily, "register": s.register}
}

// BindNativeService scopes contributions and change delivery to one plugin VM.
func (s *nativeThemeService) BindNativeService(binding *nativeplugin.ServiceBinding) any {
	face := s.face()
	vm := binding.VM()
	stringArg := func(call goja.FunctionCall, index int) string {
		value, ok := call.Argument(index).Export().(string)
		if !ok {
			panic(vm.NewTypeError("theme argument %d must be a string", index+1))
		}
		return value
	}
	complete := func(err error) goja.Value {
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return goja.Undefined()
	}
	face["setTheme"] = func(call goja.FunctionCall) goja.Value { return complete(s.setTheme(stringArg(call, 0))) }
	face["setFontSize"] = func(call goja.FunctionCall) goja.Value {
		role := stringArg(call, 0)
		switch call.Argument(1).Export().(type) {
		case int64, float64:
		default:
			panic(vm.NewTypeError("font size must be a number"))
		}
		return complete(s.setFontSize(role, call.Argument(1).ToFloat()))
	}
	face["setFontFamily"] = func(call goja.FunctionCall) goja.Value {
		return complete(s.setFontFamily(stringArg(call, 0), stringArg(call, 1)))
	}
	face["register"] = func(call goja.FunctionCall) goja.Value {
		definition, ok := call.Argument(0).Export().(map[string]any)
		if !ok {
			panic(vm.NewTypeError("theme definition must be an object"))
		}
		dispose, err := s.register(definition)
		if err != nil {
			var iconError *nativeThemeIconError
			if errors.As(err, &iconError) {
				panic(vm.NewTypeError(err.Error()))
			}
			panic(vm.NewGoError(err))
		}
		binding.OnDispose(dispose)
		return vm.ToValue(dispose)
	}
	face["overrideTokens"] = func(source string, tokens map[string]any) func() {
		dispose := s.overrideTokens(source, tokens)
		binding.OnDispose(dispose)
		return dispose
	}
	binding.Observe(s.subscribe, func() {})
	return face
}

func (s *nativeThemeService) subscribe(listener func()) func() {
	s.mu.Lock()
	s.nextListener++
	id := s.nextListener
	s.listeners[id] = listener
	s.mu.Unlock()
	var once sync.Once
	return func() { once.Do(func() { s.mu.Lock(); delete(s.listeners, id); s.mu.Unlock() }) }
}

func (s *nativeThemeService) notify() {
	s.mu.Lock()
	changed := s.changed
	events := s.events
	listeners := make([]func(), 0, len(s.listeners))
	for _, listener := range s.listeners {
		listeners = append(listeners, listener)
	}
	s.mu.Unlock()
	if changed != nil {
		changed()
	}
	if events != nil {
		events.Emit("theme/change", s.snapshot())
	}
	nativeConfigNotify(listeners)
}

// systemChanged publishes only a real OS palette change while the accepted
// preference follows the system. Explicit light/dark and registered themes do
// not observe the OS palette.
func (s *nativeThemeService) systemChanged() {
	dark := s.isDark()
	s.mu.Lock()
	if s.systemDark == dark {
		s.mu.Unlock()
		return
	}
	s.systemDark = dark
	followsSystem := s.preference == "" || s.preference == "system"
	if followsSystem {
		s.revision++
	}
	s.mu.Unlock()
	if followsSystem {
		s.notify()
	}
}

func (s *nativeThemeService) adopt() {
	s.mu.Lock()
	form := s.form
	s.mu.Unlock()
	if form == nil {
		return
	}
	form.service.mu.Lock()
	section, _ := form.snapshot["value"].(map[string]any)
	section = nativeConfigClone(section)
	version := form.version
	form.service.mu.Unlock()
	if section == nil {
		return
	}
	s.mu.Lock()
	if version <= s.formVersion {
		s.mu.Unlock()
		return
	}
	s.formVersion = version
	s.registryPreference = false
	changed := false
	if preference, ok := section["preference"].(string); ok && (preference == "light" || preference == "dark" || preference == "system") && s.preference != preference {
		s.preference = preference
		changed = true
	}
	for role, spec := range nativeThemeFontSpecs {
		if value, ok := section[spec.size].(float64); ok && nativeThemeValidSize(spec, value) && s.fontSizes[role] != value {
			s.fontSizes[role] = value
			changed = true
		}
		value, _ := section[spec.family].(string)
		value = settingsNormalizeFontFamily(value)
		if s.fontFamilies[role] != value {
			s.fontFamilies[role] = value
			changed = true
		}
	}
	if changed {
		s.revision++
	}
	s.mu.Unlock()
	if changed {
		s.notify()
	}
}

type nativeThemeFontSpec struct {
	size, family string
	min, max     float64
}

var nativeThemeFontSpecs = map[string]nativeThemeFontSpec{
	"text": {"fontSize", "textFontFamily", 10, 22}, "code": {"codeFontSize", "codeFontFamily", 10, 16}, "terminal": {"terminalFontSize", "terminalFontFamily", 10, 20},
}

func nativeThemeValidSize(spec nativeThemeFontSpec, px float64) bool {
	return !math.IsNaN(px) && !math.IsInf(px, 0) && math.Trunc(px) == px && px >= spec.min && px <= spec.max
}

func (s *nativeThemeService) write(field string, value any) error {
	s.mu.Lock()
	form := s.form
	s.mu.Unlock()
	if form == nil {
		return errors.New("theme settings Host is unavailable")
	}
	form.service.mu.Lock()
	current, _ := form.snapshot["value"].(map[string]any)
	idle := false
	select {
	case <-form.tail:
		idle = true
	default:
	}
	same := idle && current != nil && reflect.DeepEqual(current[field], value)
	form.service.mu.Unlock()
	if same {
		if field == "preference" {
			s.mu.Lock()
			changed := s.preference != value
			s.preference = value.(string)
			s.registryPreference = false
			if changed {
				s.revision++
			}
			s.mu.Unlock()
			if changed {
				s.notify()
			}
		}
		return nil
	}
	work := form.enqueue([]settingsPathOp{{Op: "set", Path: []string{field}, Value: value}}, nil)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), nativePluginHostCallLimit)
		defer cancel()
		_ = form.service.load(ctx, false)
		if _, err := work(ctx); err != nil {
			_ = form.service.load(ctx, true)
		}
	}()
	return nil
}

func (s *nativeThemeService) setTheme(id string) error {
	if id == "light" || id == "dark" || id == "system" {
		return s.write("preference", id)
	}
	s.mu.Lock()
	found := false
	for _, theme := range s.themes {
		if theme["id"] == id {
			found = true
			break
		}
	}
	if !found {
		s.mu.Unlock()
		return fmt.Errorf("theme %q is not registered", id)
	}
	if s.preference == id {
		s.mu.Unlock()
		return nil
	}
	s.preference = id
	s.registryPreference = true
	s.revision++
	s.mu.Unlock()
	s.notify()
	return nil
}
func (s *nativeThemeService) setFontSize(role string, px float64) error {
	spec, ok := nativeThemeFontSpecs[role]
	if !ok {
		return fmt.Errorf("unknown public font role %q", role)
	}
	if !nativeThemeValidSize(spec, px) {
		return fmt.Errorf("%s font size %v is outside %g..%g (integer px required)", role, px, spec.min, spec.max)
	}
	return s.write(spec.size, px)
}
func (s *nativeThemeService) setFontFamily(role, value string) error {
	spec, ok := nativeThemeFontSpecs[role]
	if !ok {
		return fmt.Errorf("unknown public font role %q", role)
	}
	return s.write(spec.family, settingsNormalizeFontFamily(value))
}

func (s *nativeThemeService) register(definition map[string]any) (func(), error) {
	id, _ := definition["id"].(string)
	scheme, _ := definition["colorScheme"].(string)
	if id == "system" {
		return nil, errors.New("system is a preference, not a registrable theme id")
	}
	if id == "" || !(scheme == "light" || scheme == "dark") {
		return nil, errors.New("theme needs an id and light/dark colorScheme")
	}
	rawTokens, ok := definition["tokens"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("theme %q tokens must be an object", id)
	}
	tokens := make(map[string]any, len(rawTokens))
	for name, value := range rawTokens {
		text, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("theme %q token %q must be a string", id, name)
		}
		tokens[name] = text
	}
	icons, err := nativeThemeIcons(id, definition["icons"])
	if err != nil {
		return nil, err
	}
	theme := map[string]any{"id": id, "colorScheme": scheme, "tokens": tokens}
	if icons != nil {
		theme["icons"] = icons
	}
	s.mu.Lock()
	for _, existing := range s.themes {
		if existing["id"] == id {
			s.mu.Unlock()
			return nil, fmt.Errorf("theme %q is already registered", id)
		}
	}
	s.themes = append(s.themes, theme)
	s.revision++
	s.mu.Unlock()
	s.notify()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			for i, candidate := range s.themes {
				if candidate == nil {
					continue
				}
				if candidate["id"] == id {
					s.themes = append(s.themes[:i], s.themes[i+1:]...)
					break
				}
			}
			if s.preference == id {
				s.preference = "system"
			}
			s.revision++
			s.mu.Unlock()
			s.notify()
		})
	}, nil
}

type nativeThemeIconError struct{ message string }

func (e *nativeThemeIconError) Error() string { return e.message }

func nativeThemeIcons(id string, value any) (map[string]any, error) {
	if value == nil {
		return nil, nil
	}
	raw, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("theme %q icons must be an object", id)
	}
	icons := make(map[string]any, len(raw))
	for name, value := range raw {
		fail := func(problem string) error {
			return &nativeThemeIconError{message: fmt.Sprintf("theme %q icon %q %s", id, name, problem)}
		}
		glyph, known := strings.CutPrefix(name, "dsw-icon-")
		if !known || officialIcon(glyph) == nil {
			return nil, fail("is not an ICON_SYMBOLS id")
		}
		markup, ok := value.(string)
		if !ok {
			return nil, fail("must be an SVG document string")
		}
		decoder := xml.NewDecoder(strings.NewReader(markup))
		depth := 0
		root := false
		for {
			token, err := decoder.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, fail("is not a well-formed SVG document")
			}
			switch element := token.(type) {
			case xml.StartElement:
				if depth == 0 {
					if root || element.Name.Local != "svg" || element.Name.Space != "http://www.w3.org/2000/svg" {
						return nil, fail("needs an SVG-namespace svg root")
					}
					root = true
					hasViewBox := false
					for _, attr := range element.Attr {
						if attr.Name.Local == "viewBox" {
							hasViewBox = true
						}
					}
					if !hasViewBox {
						return nil, fail("needs a viewBox")
					}
				}
				if element.Name.Local == "style" || element.Name.Local == "script" {
					return nil, fail("must not contain style or script")
				}
				if depth > 0 {
					for _, attr := range element.Attr {
						if attr.Name.Local == "id" && !strings.HasPrefix(attr.Value, name+"-") {
							return nil, fail("element ids must start with the icon id")
						}
					}
				}
				depth++
			case xml.EndElement:
				depth--
			}
		}
		if !root || depth != 0 {
			return nil, fail("is not a well-formed SVG document")
		}
		icons[name] = markup
	}
	return icons, nil
}

// customColorScheme projects registry-only preferences into the native shell.
// Built-in durable preferences continue through the existing settings owner.
func (s *nativeThemeService) customColorScheme() (string, bool) {
	s.mu.Lock()
	if !s.registryPreference {
		s.mu.Unlock()
		return "", false
	}
	if s.preference == "system" {
		dark := s.dark
		s.mu.Unlock()
		if dark != nil && dark() {
			return "dark", true
		}
		return "light", true
	}
	for _, theme := range s.themes {
		if theme["id"] == s.preference {
			scheme := theme["colorScheme"].(string)
			s.mu.Unlock()
			return scheme, true
		}
	}
	s.mu.Unlock()
	return "", false
}

func (s *nativeThemeService) isDark() bool { return s.dark != nil && s.dark() }
func (s *nativeThemeService) snapshot() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	preference := s.preference
	if preference == "" {
		preference = "light"
		if s.isDark() {
			preference = "dark"
		}
	}
	activeID := preference
	if activeID == "system" {
		activeID = "light"
		if s.isDark() {
			activeID = "dark"
		}
	}
	var definition map[string]any
	for _, theme := range s.themes {
		if theme["id"] == activeID {
			definition = theme
			break
		}
	}
	if definition == nil {
		definition = s.themes[0]
	}
	scheme := definition["colorScheme"].(string)
	source := primitives.LightDesignTokens
	if scheme == "dark" {
		source = primitives.DarkDesignTokens
	}
	tokens := make(map[string]any, len(source))
	for name, value := range source {
		tokens[name] = value
	}
	for name, value := range definition["tokens"].(map[string]any) {
		tokens[name] = value
	}
	for _, layer := range s.overrides {
		for name, value := range layer.tokens {
			tokens[name] = value
		}
	}
	active := map[string]any{"id": definition["id"], "colorScheme": scheme, "tokens": tokens}
	if icons := definition["icons"]; icons != nil {
		active["icons"] = nativeConfigClone(icons)
	}
	return map[string]any{"preference": preference, "fontSizes": nativeConfigClone(s.fontSizes), "fontFamilies": nativeConfigClone(s.fontFamilies), "active": active, "themes": nativeConfigClone(s.themes), "revision": s.revision}
}

func (s *nativeThemeService) inspectTokens() []any {
	names := primitives.DesignTokenNames
	out := make([]any, 0, len(names))
	for _, name := range names {
		out = append(out, map[string]any{"name": name, "description": name, "valueType": "CSS custom property", "requiresLightAndDark": true, "cssVariable": name})
	}
	return out
}
func (s *nativeThemeService) overrideTokens(source string, tokens map[string]any) func() {
	s.mu.Lock()
	key := source
	if key == "" {
		s.nextSource++
		key = "plugin-" + strconv.Itoa(s.nextSource)
	}
	layer := make(map[string]string, len(tokens))
	for name, value := range tokens {
		if text, ok := value.(string); ok {
			layer[name] = text
		}
	}
	s.overrides = append(s.overrides, nativeThemeLayer{key: key, tokens: layer})
	s.revision++
	s.mu.Unlock()
	s.notify()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			for i, candidate := range s.overrides {
				if candidate.key == key {
					s.overrides = append(s.overrides[:i], s.overrides[i+1:]...)
					break
				}
			}
			s.revision++
			s.mu.Unlock()
			s.notify()
		})
	}
}
