package reacthost

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The assets are development inputs: react + react-reconciler from npm, the
// official plugin transpiled with @swc, and the compiler's css table. A machine
// without them skips.
const (
	defaultModules = `E:\mygo-debug-state\react-probe\node_modules`
	expandButton   = "E:/mygo-debug-state/react-probe/plugin/ui-sidebar-right/src/client/shell/ExpandButton.js"
	styleTableFile = "E:/mygo-debug-state/react-probe/styles.json"
)

func testRuntime(t *testing.T) (*Host, *Runtime) {
	t.Helper()
	modules := os.Getenv("REACTHOST_MODULES")
	if modules == "" {
		modules = defaultModules
	}
	if _, err := os.Stat(modules); err != nil {
		t.Skip("react modules are not available")
	}
	if _, err := os.Stat(filepath.FromSlash(expandButton)); err != nil {
		t.Skip("transpiled ExpandButton is not available")
	}
	host := NewHost()
	if table, err := LoadStyleTable(styleTableFile); err == nil {
		host.SetStyles(table)
	}
	rt, err := NewRuntime(modules, host)
	if err != nil {
		t.Fatal(err)
	}
	stubs := `globalThis.__stubs = {
	  'clsx': function(){ var out = []; for (var i = 0; i < arguments.length; i++) { if (arguments[i]) out.push(arguments[i]); } return out.join(' '); }
	};`
	if err := rt.Run(stubs); err != nil {
		t.Fatal(err)
	}
	return host, rt
}

func expandSeat() Seat {
	return Seat{
		SessionID: "s1",
		Locale:    map[string]string{"chrome.expand": "打开右侧边栏", "chrome.expandAria": "打开右侧边栏"},
		Store: map[string]any{
			"bySession": map[string]any{"s1": map[string]any{"layout": map[string]any{"expanded": false}}},
		},
		Hooks: map[string]any{
			"useShortcuts": []any{map[string]any{"id": "sidebar.right.toggle", "keys": "Ctrl+Alt+B", "aria": "Control+Alt+B"}},
			"useMobile":    false,
		},
	}
}

func TestExpandButtonRendersWithNativeControls(t *testing.T) {
	host, rt := testRuntime(t)
	if err := rt.RenderSeat(expandButton, "ExpandButton", expandSeat()); err != nil {
		t.Fatal(err)
	}
	if err := rt.Drain(100); err != nil {
		t.Fatal(err)
	}

	root := host.Root()
	if len(root.Children) != 1 {
		t.Fatalf("root has %d children, want the rendered tree", len(root.Children))
	}
	if root.Children[0].Type != "native:Tooltip" {
		t.Fatalf("root child type = %q, want native:Tooltip", root.Children[0].Type)
	}
	if len(root.Children[0].Children) != 1 || root.Children[0].Children[0].Type != "native:Button" {
		t.Fatalf("tooltip anchor is not a native Button: %s", describe(root, 0))
	}
	button := root.Children[0].Children[0]
	if len(button.Children) != 1 || button.Children[0].Type != "native:Icon" {
		t.Fatalf("button icon is not rendered through the native Icon primitive: %s", describe(root, 0))
	}
	t.Logf("shadow tree:\n%s", describe(root, 0))

	view := ui.NewTester(func(c *ui.Context) { host.View(c) }, 320, 120)
	view.Frame()
	// The seat's locale function supplies the button's accessible name.
	info, ok := view.AccessByRole(ui.RoleButton, "打开右侧边栏")
	if !ok {
		t.Fatalf("materialized tree has no button: %v", view.AccessAll())
	}
	// The CSS module table reaches the control: .button is 28px wide.
	if info.Bounds.W != 28 {
		t.Fatalf("button width = %v, want the CSS module's 28", info.Bounds.W)
	}
}

func TestExpandButtonTooltipUsesNativeDelay(t *testing.T) {
	host, rt := testRuntime(t)
	seat := expandSeat()
	seat.Locale["chrome.expand"] = "提示内容"
	seat.Locale["chrome.expandAria"] = "按钮名称"
	if err := rt.RenderSeat(expandButton, "ExpandButton", seat); err != nil {
		t.Fatal(err)
	}
	if err := rt.Drain(100); err != nil {
		t.Fatal(err)
	}

	view := ui.NewTester(func(c *ui.Context) { host.View(c) }, 320, 120)
	view.Frame()
	button, ok := view.AccessByRole(ui.RoleButton, "按钮名称")
	if !ok {
		t.Fatalf("button not found: %v", view.AccessAll())
	}
	view.Move(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
	view.Frame()
	view.Advance(499 * time.Millisecond)
	if view.HasText("提示内容") {
		t.Fatal("tooltip appeared before the component's 500ms delay")
	}
	view.Advance(time.Millisecond)
	if !view.HasText("提示内容") {
		t.Fatalf("tooltip did not appear after its native delay: %v", view.Texts())
	}
}

func TestExpandButtonClickReachesTheStoreAction(t *testing.T) {
	host, rt := testRuntime(t)
	calls := make(chan string, 4)
	host.Actions = func(name string, argsJSON string) { calls <- name + " " + argsJSON }
	if err := rt.RenderSeat(expandButton, "ExpandButton", expandSeat()); err != nil {
		t.Fatal(err)
	}
	if err := rt.Drain(100); err != nil {
		t.Fatal(err)
	}

	view := ui.NewTester(func(c *ui.Context) { host.View(c) }, 320, 120)
	view.Frame()
	if err := view.Click("打开右侧边栏"); err != nil {
		t.Fatal(err)
	}
	view.Frame()

	select {
	case got := <-calls:
		if got != `setExpanded ["s1",true]` {
			t.Fatalf("action = %q, want setExpanded [\"s1\",true]", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the click never reached the store action")
	}
}

func TestNativeToggleChangeValueReachesReact(t *testing.T) {
	for _, tag := range []string{"Switch", "Checkbox"} {
		t.Run(tag, func(t *testing.T) {
			host, rt := testRuntime(t)
			app := `(function(){
			  var primitives = require('@deepseek-ai/dsh-client-ui-primitives/client');
			  globalThis.__toggleValue = false;
			  __render(primitives.` + tag + `, { label: 'Enable', checked: false, onChange: function(value){ globalThis.__toggleValue = value; } });
			})();`
			if err := rt.Run(app); err != nil {
				t.Fatal(err)
			}
			view := ui.NewTester(func(c *ui.Context) { host.View(c) }, 320, 100)
			view.Frame()
			if err := view.Click("Enable"); err != nil {
				t.Fatalf("toggle: %v", err)
			}
			if err := rt.Run(`if (__toggleValue !== true) throw new Error('React onChange value = ' + __toggleValue);`); err != nil {
				t.Fatalf("checked value did not reach React onChange: %v", err)
			}
		})
	}
}

func TestNativeInputEditsReachReactHandler(t *testing.T) {
	host, rt := testRuntime(t)
	app := `(function(){
	  var primitives = require('@deepseek-ai/dsh-client-ui-primitives/client');
	  globalThis.__inputValue = '';
	  __render(primitives.Input, { label: 'Query', value: '', onChange: function(event){ globalThis.__inputValue = event.target.value; } });
	})();`
	if err := rt.Run(app); err != nil {
		t.Fatal(err)
	}
	view := ui.NewTester(func(c *ui.Context) { host.View(c) }, 320, 100)
	view.Frame()
	if err := view.Click("Query"); err != nil {
		t.Fatalf("focus input: %v", err)
	}
	view.Type("abc")
	if err := rt.Run(`if (__inputValue !== 'abc') throw new Error('React onChange value = ' + __inputValue);`); err != nil {
		t.Fatalf("typed value did not reach React onChange: %v", err)
	}
}

func TestStateUpdateRerendersThroughTheFramePump(t *testing.T) {
	host, rt := testRuntime(t)
	counter := `(function(){
	  var React = __React;
	  function Counter(){
	    var pair = React.useState(0);
	    var n = pair[0], setN = pair[1];
	    return React.createElement('row', null,
	      React.createElement('text', null, 'count ' + n),
	      React.createElement('button', { 'aria-label': 'inc', onClick: function(){ setN(n + 1); } }, 'inc'));
	  }
	  __render(Counter, {});
	})();`
	if err := rt.Run(counter); err != nil {
		t.Fatal(err)
	}
	driver := NewDriver(host, rt)
	view := ui.NewTester(driver.Frame, 320, 120)
	view.Frame()
	if !view.HasText("count 0") {
		t.Fatalf("first frame has no initial state: %v", view.Texts())
	}
	// The click runs outside React's event system, so the update is scheduled:
	// the next frame's pump is what commits it.
	if err := view.Click("inc"); err != nil {
		t.Fatal(err)
	}
	view.Frame()
	if !view.HasText("count 1") {
		t.Fatalf("state update did not reach the tree: %v", view.Texts())
	}
}

func TestStyleTableLaysOutAndHides(t *testing.T) {
	host, rt := testRuntime(t)
	host.SetStyles(StyleTable{
		"T.module.css#row":    {"display": "flex", "flexDirection": "row", "gap": float64(8)},
		"T.module.css#hidden": {"display": "none"},
	})
	app := `(function(){
	  var React = __React;
	  function App(){
	    return React.createElement('container', null,
	      React.createElement('container', { className: 'T.module.css#row' },
	        React.createElement('button', { 'aria-label': 'A' }, 'A'),
	        React.createElement('button', { 'aria-label': 'B' }, 'B')),
	      React.createElement('button', { className: 'T.module.css#hidden', 'aria-label': 'H' }, 'H'));
	  }
	  __render(App, {});
	})();`
	if err := rt.Run(app); err != nil {
		t.Fatal(err)
	}
	view := ui.NewTester(func(c *ui.Context) { host.View(c) }, 320, 200)
	view.Frame()
	a, okA := view.AccessByRole(ui.RoleButton, "A")
	b, okB := view.AccessByRole(ui.RoleButton, "B")
	if !okA || !okB {
		t.Fatalf("row buttons missing: %v", view.AccessAll())
	}
	if a.Bounds.Y != b.Bounds.Y {
		t.Fatalf("row laid out vertically: A=%v B=%v", a.Bounds, b.Bounds)
	}
	if b.Bounds.X <= a.Bounds.X {
		t.Fatalf("row order wrong: A=%v B=%v", a.Bounds, b.Bounds)
	}
	if _, ok := view.AccessByRole(ui.RoleButton, "H"); ok {
		t.Fatal("display:none element is still reachable")
	}
}

// TestTogglesFollowThePropsWhenTheComponentRejects checks the controlled half
// of Switch and Checkbox: a component that records the change without setting
// state keeps drawing its own value, so the control cannot stay flipped.
func TestTogglesFollowThePropsWhenTheComponentRejects(t *testing.T) {
	for _, tc := range []struct {
		tag  string
		role ui.Role
	}{
		{"Switch", ui.RoleSwitch},
		{"Checkbox", ui.RoleCheckBox},
	} {
		t.Run(tc.tag, func(t *testing.T) {
			host, rt := testRuntime(t)
			app := `(function(){
			  var primitives = require('@deepseek-ai/dsh-client-ui-primitives/client');
			  globalThis.__asked = null;
			  __render(primitives.` + tc.tag + `, { label: 'Enable', checked: false, onChange: function(value){ globalThis.__asked = value; } });
			})();`
			if err := rt.Run(app); err != nil {
				t.Fatal(err)
			}
			view := ui.NewTester(func(c *ui.Context) { host.View(c) }, 320, 100)
			view.Frame()
			if err := view.Click("Enable"); err != nil {
				t.Fatalf("toggle: %v", err)
			}
			// The frame that applies the press reports the change to React,
			// which rejects it; the next frame draws the props again.
			view.Frame()
			if err := rt.Run(`if (__asked !== true) throw new Error('React onChange value = ' + __asked);`); err != nil {
				t.Fatalf("the press never reached React: %v", err)
			}
			view.Frame()
			info, ok := view.AccessByRole(tc.role, "Enable")
			if !ok {
				t.Fatalf("%s not found: %v", tc.tag, view.AccessAll())
			}
			if info.Checked {
				t.Fatalf("%s stayed checked after the component rejected the change", tc.tag)
			}
		})
	}
}

// TestSwitchShowsAcceptedChanges checks the other half: a component that keeps
// the change in state gets the control drawn from its new props.
func TestSwitchShowsAcceptedChanges(t *testing.T) {
	host, rt := testRuntime(t)
	app := `(function(){
	  var React = __React;
	  var primitives = require('@deepseek-ai/dsh-client-ui-primitives/client');
	  function App(){
	    var pair = React.useState(false);
	    return React.createElement(primitives.Switch, { label: 'Enable', checked: pair[0], onChange: function(value){ pair[1](value); } });
	  }
	  __render(App, {});
	})();`
	if err := rt.Run(app); err != nil {
		t.Fatal(err)
	}
	driver := NewDriver(host, rt)
	view := ui.NewTester(driver.Frame, 320, 100)
	view.Frame()
	if err := view.Click("Enable"); err != nil {
		t.Fatalf("toggle: %v", err)
	}
	view.Frame()
	view.Frame()
	info, ok := view.AccessByRole(ui.RoleSwitch, "Enable")
	if !ok {
		t.Fatalf("switch not found: %v", view.AccessAll())
	}
	if !info.Checked {
		t.Fatal("switch did not take the state the component accepted")
	}
}

// TestInputRestoresThePropsWhenTheComponentRejects checks a field whose
// component keeps its own text: typing reaches React's onChange, and the field
// then shows the value its props still carry.
func TestInputRestoresThePropsWhenTheComponentRejects(t *testing.T) {
	host, rt := testRuntime(t)
	app := `(function(){
	  var primitives = require('@deepseek-ai/dsh-client-ui-primitives/client');
	  globalThis.__typed = null;
	  __render(primitives.Input, { label: 'Query', value: '', onChange: function(event){ globalThis.__typed = event.target.value; } });
	})();`
	if err := rt.Run(app); err != nil {
		t.Fatal(err)
	}
	view := ui.NewTester(func(c *ui.Context) { host.View(c) }, 320, 100)
	view.Frame()
	if err := view.Click("Query"); err != nil {
		t.Fatalf("focus input: %v", err)
	}
	view.Type("abc")
	view.Frame()
	if err := rt.Run(`if (__typed !== 'abc') throw new Error('React onChange value = ' + __typed);`); err != nil {
		t.Fatalf("typed text did not reach React onChange: %v", err)
	}
	view.Frame()
	info, ok := view.AccessByRole(ui.RoleTextField, "Query")
	if !ok {
		t.Fatalf("field not found: %v", view.AccessAll())
	}
	if info.Value != "" {
		t.Fatalf("field shows %q after the component rejected the edit, want its prop %q", info.Value, "")
	}
}

// TestInputRefFocusesTheNativeField checks that a component's ref reaches the
// control it names: the input inside the field's frame, with focus() and
// select(), as the official Input's forwardRef hands back a DOM input.
func TestInputRefFocusesTheNativeField(t *testing.T) {
	host, rt := testRuntime(t)
	app := `(function(){
	  var React = __React;
	  var primitives = require('@deepseek-ai/dsh-client-ui-primitives/client');
	  globalThis.__ref = 'no ref';
	  function App(){
	    var field = React.useRef(null);
	    React.useLayoutEffect(function(){
	      if (!field.current) return;
	      globalThis.__ref = typeof field.current.focus + ',' + typeof field.current.select;
	      field.current.focus();
	    }, []);
	    return React.createElement(primitives.Input, { ref: field, label: 'Query', value: '' });
	  }
	  __render(App, {});
	})();`
	if err := rt.Run(app); err != nil {
		t.Fatal(err)
	}
	view := ui.NewTester(func(c *ui.Context) { host.View(c) }, 320, 100)
	view.Frame()
	view.Frame()
	if err := rt.Run(`if (__ref !== 'function,function') throw new Error('ref = ' + __ref);`); err != nil {
		t.Fatalf("the ref does not name a control with focus and select: %v", err)
	}
	info, ok := view.AccessByRole(ui.RoleTextField, "Query")
	if !ok {
		t.Fatalf("field not found: %v", view.AccessAll())
	}
	if !info.Focused {
		t.Fatal("the input did not take the focus its ref asked for")
	}
}

// TestPointerAndFocusChangesReachReact checks the events a frame can observe:
// the pointer entering and leaving the control, the focus coming and going, and
// a double click, each reported once when it happens.
func TestPointerAndFocusChangesReachReact(t *testing.T) {
	host, rt := testRuntime(t)
	app := `(function(){
	  var React = __React;
	  globalThis.__events = [];
	  function note(name){ return function(){ __events.push(name); }; }
	  function App(){
	    return React.createElement('container', null,
	      React.createElement('button', {
	        'aria-label': 'Target',
	        onPointerEnter: note('enter'), onPointerLeave: note('leave'),
	        onFocus: note('focus'), onBlur: note('blur'),
	        onDoubleClick: note('double')
	      }, 'Target'),
	      React.createElement('button', { 'aria-label': 'Other' }, 'Other'));
	  }
	  __render(App, {});
	})();`
	if err := rt.Run(app); err != nil {
		t.Fatal(err)
	}
	view := ui.NewTester(func(c *ui.Context) { host.View(c) }, 320, 100)
	view.Frame()
	target, ok := view.AccessByRole(ui.RoleButton, "Target")
	if !ok {
		t.Fatalf("button not found: %v", view.AccessAll())
	}
	other, ok := view.AccessByRole(ui.RoleButton, "Other")
	if !ok {
		t.Fatalf("second button not found: %v", view.AccessAll())
	}
	targetX, targetY := target.Bounds.X+target.Bounds.W/2, target.Bounds.Y+target.Bounds.H/2
	otherX, otherY := other.Bounds.X+other.Bounds.W/2, other.Bounds.Y+other.Bounds.H/2
	events := func() string { return hostEvents(t, rt) }

	// Entering the control, then clicking it, reports both once.
	view.Move(targetX, targetY)
	view.Frame()
	if got := events(); got != "enter" {
		t.Fatalf("pointer entering reported %q, want enter", got)
	}
	view.ClickAt(targetX, targetY)
	view.Frame()
	if got := events(); got != "enter,focus" {
		t.Fatalf("the click reported %q, want a focus after the enter", got)
	}

	// The focus moving to the other control blurs this one; leaving it with the
	// pointer reports the leave.
	view.ClickAt(otherX, otherY)
	view.Frame()
	if got := events(); !strings.Contains(got, "blur") {
		t.Fatalf("focus moving away reported %q, want a blur", got)
	}
	view.Move(300, 90)
	view.Frame()
	if got := events(); !strings.Contains(got, "leave") {
		t.Fatalf("leaving reported %q, want a leave", got)
	}

	// Two clicks on it report a double click.
	view.ClickAt(targetX, targetY)
	view.Frame()
	view.ClickAt(targetX, targetY)
	view.Frame()
	if got := events(); !strings.Contains(got, "double") {
		t.Fatalf("two clicks reported %q, want a double click", got)
	}
}

// hostEvents returns the event names the page recorded.
func hostEvents(t *testing.T, rt *Runtime) string {
	t.Helper()
	value, err := rt.vm.RunString(`__events.join(',')`)
	if err != nil {
		t.Fatal(err)
	}
	return value.String()
}

func describe(node *Node, depth int) string {
	out := ""
	for i := 0; i < depth; i++ {
		out += "  "
	}
	out += node.Type
	if node.Kind == KindText {
		out += "(" + node.Text + ")"
	}
	out += "\n"
	for _, child := range node.Children {
		out += describe(child, depth+1)
	}
	return out
}
