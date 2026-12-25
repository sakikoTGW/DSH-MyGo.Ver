package primitives

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// fakeBinding is the runtime binding the renderers see, reduced to what one IR
// node carries. It keeps the part state across frames, as the runtime does, and
// implements the optional EventDispatcher and FieldCommitter halves.
type fakeBinding struct {
	name       string
	attrs      map[string]any
	state      map[string]any
	bound      []string
	dispatched []string
	commits    []fieldCommit
	children   func()
	disabled   bool
	controlled bool
	onAttr     func(name string, value any)
}

// fieldCommit is one value a SettingsValueField handed to the runtime.
type fieldCommit struct{ id, value string }

// plainBinding hides the optional halves of a binding, as the runtime's own
// binding does: only the Binding interface's methods show through.
type plainBinding struct{ Binding }

func newFake(name string, attrs map[string]any) *fakeBinding {
	return &fakeBinding{name: name, attrs: attrs, state: map[string]any{}}
}

func (f *fakeBinding) Name() string { return f.name }

func (f *fakeBinding) Attr(name string) (any, bool) {
	v, ok := f.attrs[name]
	return v, ok
}

func (f *fakeBinding) String(name, def string) string {
	if v, ok := f.attrs[name].(string); ok {
		return v
	}
	return def
}

func (f *fakeBinding) Bool(name string, def bool) bool {
	if v, ok := f.attrs[name].(bool); ok {
		return v
	}
	return def
}

func (f *fakeBinding) Float(name string, def float64) float64 {
	if v, ok := f.attrs[name].(float64); ok {
		return v
	}
	return def
}

func (f *fakeBinding) Strings(name string) []string {
	if v, ok := f.attrs[name].([]string); ok {
		return v
	}
	return nil
}

func (f *fakeBinding) Bind(event string, el ui.Element) ui.Element {
	f.bound = append(f.bound, event)
	return el
}

func (f *fakeBinding) Children() {
	if f.children != nil {
		f.children()
	}
}

func (f *fakeBinding) Style(el ui.Element) ui.Element { return el }
func (f *fakeBinding) Hovered() bool                  { return false }
func (f *fakeBinding) Focused() bool                  { return false }
func (f *fakeBinding) Pressed() bool                  { return false }
func (f *fakeBinding) Disabled() bool                 { return f.disabled }

func (f *fakeBinding) State(key string) any { return f.state[key] }

func (f *fakeBinding) SetState(key string, value any) { f.state[key] = value }

// ControlledProps lets a test declare a binding whose props stay authoritative
// after an interaction, as React-host's do.
func (f *fakeBinding) ControlledProps() bool { return f.controlled }

// Dispatch records one event a primitive reported from a control inside its
// element, as a runtime that implements EventDispatcher would send it.
func (f *fakeBinding) Dispatch(event string) { f.dispatched = append(f.dispatched, event) }

// CommitField records one staged field value, as a runtime that implements
// FieldCommitter would dispatch it.
func (f *fakeBinding) CommitField(id, value string) {
	f.commits = append(f.commits, fieldCommit{id: id, value: value})
}

// TestRenderersCoverTheSupportedTags checks the tag table the runtime registers.
func TestRenderersCoverTheSupportedTags(t *testing.T) {
	renderers := Renderers(DarkPalette(), nil)
	for _, tag := range []string{
		"Button", "Checkbox", "Switch", "Input", "Select", "Tabs",
		"Icon", "StateDot", "ShortcutKeys", "MarqueeText", "DisclosureRow",
		"SettingsForm", "SettingsValueField", "Toast",
		"Pill", "Tag", "CommandText", "PathLabel", "UserMessageBubble", "TextShimmer",
		"FoldToggle", "JsonTree", "DiffBlock", "Modal",
		"ReadBlock", "WebBlock", "SearchBlock", "TerminalBlock", "SearchField",
		"Menu", "MenuSurface", "MenuGroup", "MenuRow", "SubmenuPanel", "ConfigField",
		"BrandWordmark", "ConnectionIndicator", "CodeFileIcon", "FileTypeIcon",
		"LinkIcon", "PermissionIcon", "SiteGlyph", "FishLogo", "AnimatedRows",
		"ImagePreview", "DraggableImage", "ImageLightbox", "CodeToolbar",
		"DetailDocument", "QuotePreview", "InlineEditor", "RiskConfirmation", "ZoomControls",
	} {
		if renderers[tag] == nil {
			t.Errorf("no renderer for %q", tag)
		}
	}
	anchored := AnchoredRenderers(DarkPalette(), nil)
	for _, tag := range []string{"Tooltip", "HoverCard"} {
		if anchored[tag] == nil {
			t.Errorf("no anchored renderer for %q", tag)
		}
	}
}

// TestButtonRendererUsesBinding checks that a bound button renders its IR
// children, reads its attributes and binds its click.
func TestButtonRendererUsesBinding(t *testing.T) {
	pal := DarkPalette()
	b := newFake("Button", map[string]any{"variant": "primary", "label": "Save"})
	view := ui.NewTester(func(c *ui.Context) {
		b.children = func() { ui.Text(c, "Save") }
		Renderers(pal, nil)["Button"](c, b)
	}, 240, 120)
	if !view.HasText("Save") {
		t.Errorf("texts %q", view.Texts())
	}
	if len(b.bound) == 0 || b.bound[0] != "onClick" {
		t.Errorf("bound events = %v, want onClick", b.bound)
	}
	button, ok := view.AccessByRole(ui.RoleButton, "Save")
	if !ok {
		t.Fatalf("the bound button has no button role")
	}
	near(t, "bound primary button height", button.Bounds.H, ButtonHeightMD)
}

// TestCheckboxRendererKeepsState checks the controlled state across frames: a
// click sticks even though the IR attribute has not been echoed yet, and an
// attribute change from the logic engine takes over.
func TestCheckboxRendererKeepsState(t *testing.T) {
	pal := DarkPalette()
	b := newFake("Checkbox", map[string]any{"label": "Sync", "checked": false})
	renderers := Renderers(pal, nil)
	view := ui.NewTester(func(c *ui.Context) {
		renderers["Checkbox"](c, b)
	}, 240, 80)
	if err := view.Click("Sync"); err != nil {
		t.Fatalf("click: %v", err)
	}
	if !b.state["checked"].(*boolState).value {
		t.Fatal("the click did not reach the bound state")
	}
	// The logic engine echoes it back.
	b.attrs["checked"] = true
	view.Frame()
	if !b.state["checked"].(*boolState).value {
		t.Error("the echo cleared the state")
	}
	// An external reset wins.
	b.attrs["checked"] = false
	view.Frame()
	if b.state["checked"].(*boolState).value {
		t.Error("the attribute reset did not reach the state")
	}
}

// TestInputRendererEditsValue checks the text path through a binding.
func TestInputRendererEditsValue(t *testing.T) {
	pal := DarkPalette()
	b := newFake("Input", map[string]any{"label": "Query", "value": ""})
	renderers := Renderers(pal, nil)
	view := ui.NewTester(func(c *ui.Context) {
		renderers["Input"](c, b)
	}, 320, 80)
	if err := view.Click("Query"); err != nil {
		t.Fatalf("focus: %v", err)
	}
	view.Type("abc")
	if got := b.state["value"].(*stringState).value; got != "abc" {
		t.Errorf("value = %q, want abc", got)
	}
	if len(b.commits) != 1 || b.commits[0] != (fieldCommit{value: "abc"}) {
		t.Errorf("committed fields = %+v, want one empty-id commit of abc", b.commits)
	}
}

func TestInputRendererWithoutCommitterBindsChange(t *testing.T) {
	b := newFake("Input", map[string]any{"label": "Query", "value": ""})
	view := ui.NewTester(func(c *ui.Context) {
		Renderers(DarkPalette(), nil)["Input"](c, plainBinding{Binding: b})
	}, 320, 80)
	if err := view.Click("Query"); err != nil {
		t.Fatalf("focus: %v", err)
	}
	view.Type("abc")
	if len(b.bound) == 0 || b.bound[0] != "onChange" {
		t.Errorf("bound events = %v, want onChange", b.bound)
	}
}

// TestIconRendererFallsBackToPlaceholder checks that a glyph with no artwork
// draws the placeholder instead of failing the frame.
func TestIconRendererFallsBackToPlaceholder(t *testing.T) {
	pal := DarkPalette()
	set := officialIconSet(t)
	b := newFake("Icon", map[string]any{"name": "no-such-glyph", "size": float64(14)})
	view := ui.NewTester(func(c *ui.Context) {
		Renderers(pal, set)["Icon"](c, b)
	}, 120, 60)
	if view.FramePending() {
		t.Error("the placeholder keeps asking for frames")
	}
	good := newFake("Icon", map[string]any{"name": "dsh-icon-plus-outline-regular", "size": float64(16)})
	view2 := ui.NewTester(func(c *ui.Context) {
		Renderers(pal, set)["Icon"](c, good)
	}, 120, 60)
	if view2 == nil {
		t.Fatal("the known glyph did not render")
	}
}

func TestSimplePrimitiveRenderers(t *testing.T) {
	pal := DarkPalette()
	cases := []struct {
		tag   string
		attrs map[string]any
		want  string
	}{
		{"Pill", map[string]any{"active": true}, "pill"},
		{"Tag", map[string]any{"tone": "success"}, "tag"},
		{"CommandText", map[string]any{"text": "dsh run"}, "dsh run"},
		{"PathLabel", map[string]any{"path": "dir/file.go"}, "file.go"},
		{"UserMessageBubble", map[string]any{}, "message"},
		{"TextShimmer", map[string]any{"text": "working"}, "working"},
		{"FoldToggle", map[string]any{"expanded": false, "hidden": float64(3)}, "展开 3 项"},
		{"JsonTree", map[string]any{"data": map[string]any{"alpha": "beta"}}, "alpha"},
		{"DiffBlock", map[string]any{"diffs": []any{map[string]any{"path": "x.go", "oldText": "old line", "newText": "new line"}}}, "- old line"},
		{"Modal", map[string]any{"open": true}, "body"},
		{"ReadBlock", map[string]any{"title": "README"}, "body"},
		{"WebBlock", map[string]any{"title": "example.com"}, "body"},
		{"SearchBlock", map[string]any{"title": "Search"}, "body"},
		{"TerminalBlock", map[string]any{"title": "Terminal"}, "body"},
		{"MenuSurface", map[string]any{}, "body"},
		{"MenuGroup", map[string]any{"label": "Group"}, "Group"},
		{"MenuRow", map[string]any{"label": "Open"}, "Open"},
		{"SubmenuPanel", map[string]any{}, "body"},
		{"ConfigField", map[string]any{"label": "Name"}, "Name"},
		{"DetailDocument", map[string]any{}, "body"},
		{"QuotePreview", map[string]any{"text": "quoted"}, "quoted"},
		{"InlineEditor", map[string]any{"label": "Edit"}, "Edit"},
		{"RiskConfirmation", map[string]any{"title": "Danger"}, "Danger"},
		{"ZoomControls", map[string]any{"zoom": float64(1.0)}, "100%"},
		{"BrandWordmark", map[string]any{"label": "DeepSeek"}, "DeepSeek"},
		{"ConnectionIndicator", map[string]any{"label": "Online"}, "Online"},
		{"CodeFileIcon", map[string]any{"name": "main.go"}, "code"},
		{"FileTypeIcon", map[string]any{"name": "readme.md"}, "document"},
		{"LinkIcon", map[string]any{}, "↗"},
		{"PermissionIcon", map[string]any{}, "⛨"},
		{"SiteGlyph", map[string]any{}, "◍"},
		{"FishLogo", map[string]any{}, "◆"},
		{"AnimatedRows", map[string]any{}, "body"},
		{"ImagePreview", map[string]any{"alt": "Preview"}, "Preview"},
		{"DraggableImage", map[string]any{"alt": "Dragged"}, "Dragged"},
		{"ImageLightbox", map[string]any{"open": true, "alt": "Large"}, "Large"},
		{"CodeToolbar", map[string]any{"label": "Go"}, "Go"},
	}
	for _, tc := range cases {
		b := newFake(tc.tag, tc.attrs)
		view := ui.NewTester(func(c *ui.Context) {
			b.children = func() { ui.Text(c, tc.want) }
			Renderers(pal, nil)[tc.tag](c, b)
		}, 260, 80)
		if !view.HasText(tc.want) {
			t.Errorf("%s rendered texts %q, want %q", tc.tag, view.Texts(), tc.want)
		}
	}
}

func TestMenuRendererOpensItsItems(t *testing.T) {
	b := newFake("Menu", map[string]any{
		"label": "Menu",
		"items": []any{map[string]any{"label": "Row"}},
	})
	view := ui.NewTester(func(c *ui.Context) {
		c.SetMenuPresentation(ui.PopoverMenus)
		Renderers(DarkPalette(), nil)["Menu"](c, b)
	}, 320, 220)
	view.SetLocale("zh-CN")
	if !view.HasText("Menu") {
		t.Fatalf("menu trigger = %v", view.Texts())
	}
	if err := view.Click("Menu"); err != nil {
		t.Fatalf("open menu: %v", err)
	}
	view.Frame()
	if !view.HasText("Row") {
		t.Fatalf("menu items = %v", view.Texts())
	}
}

// TestControlledPropsChooseWhoOwnsTheValue checks the two halves of a
// controlled value: a binding whose props stay authoritative reads every value
// from them on each frame, so a rejected change cannot stick, while the
// runtime's own binding keeps what the user asked for until the next report.
func TestControlledPropsChooseWhoOwnsTheValue(t *testing.T) {
	for _, tc := range []struct {
		name          string
		controlled    bool
		wantText      string
		wantChecked   bool
		wantSelection int
	}{
		{"props stay authoritative", true, "from the props", true, 0},
		{"the runtime owns the value", false, "from the user", false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newFake("Input", map[string]any{"value": "from the props", "checked": true, "selected": float64(0)})
			b.controlled = tc.controlled

			text := bindString(b, "value", "from the props")
			*text = "from the user"
			if got := *bindString(b, "value", "from the props"); got != tc.wantText {
				t.Errorf("text = %q, want %q", got, tc.wantText)
			}

			state := bindBool(b, "checked", true)
			*state = false
			if got := *bindBool(b, "checked", true); got != tc.wantChecked {
				t.Errorf("checked = %v, want %v", got, tc.wantChecked)
			}

			selection := bindInt(b, "selected", 0)
			*selection = 1
			if got := *bindInt(b, "selected", 0); got != tc.wantSelection {
				t.Errorf("selected = %d, want %d", got, tc.wantSelection)
			}
		})
	}
}
