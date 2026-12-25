package nativeplugin

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"dsh-mygo/internal/plugins/shared/slotsapi"
	"github.com/egoist/mygo/ui"
)

// materialize.go builds native controls from IR nodes. One call to node adds
// exactly one child to the current build scope, mirroring how the ui package
// nests children through Children callbacks.
//
// Text goes through ui.Text(c, s).Cache(), the same font and cache path the
// application's own text uses (appText); a host can decorate it with
// Options.TextStyle. Icons go through icons.go.

// maxDepth bounds nesting so a deep document fails instead of overflowing the
// build stack.
const maxDepth = 256

func (f *renderFrame) node(id string) {
	if f.err != nil {
		return
	}
	node := f.rt.ir.Nodes[id]
	if node == nil {
		f.fail(&Error{Code: CodeUnknownNode, Path: id, Detail: "node is not in the document"})
		return
	}
	if f.built >= f.rt.options.MaxNodes {
		f.fail(&Error{Code: CodeLayout, Path: id, Detail: fmt.Sprintf("a frame built more than %d controls", f.rt.options.MaxNodes)})
		return
	}
	if f.depth >= maxDepth {
		f.fail(&Error{Code: CodeLayout, Path: id, Detail: "node nesting is too deep"})
		return
	}
	f.built++
	f.depth++
	defer func() { f.depth-- }()

	key := f.key(id)
	f.seen[key] = true
	switch node.Kind {
	case KindElement:
		f.element(id, node, key)
	case KindText:
		f.text(id, node, key)
	case KindComponent:
		f.componentNode(id, node, key)
	case KindSVGUse:
		f.icon(id, node, key, node.Icon)
	case KindSessionArea:
		f.sessionArea(id, node, key)
	case KindConditional:
		f.conditional(id, node)
	case KindList:
		f.list(id, node)
	case KindSlot:
		f.slotNode(id, node, key)
	case KindPortal:
		ui.Overlay(f.c, func() { f.children(node) })
	case KindFragment:
		f.fragment(node)
	case KindChildren:
		// The compiled form of `props.children`: the owner's content in place.
		// It has no box of its own, exactly like a fragment.
		f.fragment(node)
	default:
		f.fail(&Error{Code: CodeUnknownKind, Path: id, Detail: fmt.Sprintf("unknown node kind %q", node.Kind)})
	}
}

// style reads the node's resolved style for the states a control reports.
func (f *renderFrame) style(id string, el ui.Element, disabled bool) *Style {
	node := f.rt.ir.Nodes[id]
	interactive := node != nil && (node.Tag == "button" || node.Kind == KindComponent && node.Ref == "Button")
	if node != nil {
		for event := range node.Events {
			if event == EventClick || strings.HasPrefix(event, "onPointer") {
				interactive = true
			}
		}
		if style := f.rt.ir.Styles[node.Style]; style != nil && style.States["active"] != nil {
			interactive = true
		}
	}
	states := visualState{hover: el.Hovered(), focus: el.Focused(), disabled: disabled}
	// Pressed opts a native box into primary input. Decorative children must
	// leave that input with the containing button.
	if interactive {
		states.active = el.Pressed()
	}
	style, err := f.rt.styleFor(id, states)
	if err != nil {
		f.fail(err)
		return nil
	}
	return f.anchorStyle(id, style)
}

// apply maps a style onto a control and records the failure when a property
// cannot be expressed.
func (f *renderFrame) apply(el ui.Element, style *Style) ui.Element {
	styled, err := applyStyle(f.c, el, style)
	if err != nil {
		f.fail(err)
		return el
	}
	return f.applyAnchors(styled, style)
}

// element builds one HTML-whitelisted tag or a registered primitive by tag.
// The resolved base style decides the structural cases first: display:none
// drops the node, display:contents flattens its children into the parent, and
// position:fixed builds it in the window overlay. Everything else builds in
// the parent's layout as usual.
func (f *renderFrame) element(id string, node *Node, key string) {
	base, err := f.rt.styleFor(id, visualState{})
	if err != nil {
		f.fail(err)
		return
	}
	if hidden(base) {
		// An element that draws no box is still mounted: its ref stays, so a
		// later frame that shows it mounts nothing new and fires no callback.
		f.refPlaceholder(id, node, key)
		return
	}
	if contents(base) {
		if primitiveRender(node.Tag) != nil {
			f.fail(&Error{Code: CodeLayout, Path: "nodes." + id + ".style", Detail: fmt.Sprintf("display:contents cannot be applied to primitive %q, which draws its own box", node.Tag)})
			return
		}
		// No box of this node exists, so its children take its place in the
		// parent's layout. Its own box styles are not applied: there is no box
		// to pad, move or paint. A ref on it names no control for the same
		// reason, and stays mounted without one.
		f.refPlaceholder(id, node, key)
		f.children(node)
		return
	}
	if fixed(base) {
		// CSS fixed places the element in the window, not beside its IR
		// parent. ui.Overlay is that window-level scope; the element's
		// position then resolves absolute inside it (applyPosition).
		var el ui.Element
		ui.Overlay(f.c, func() { el = f.elementBody(id, node, key, base) })
		f.refControl(id, node, key, el)
		return
	}
	f.refControl(id, node, key, f.elementBody(id, node, key, base))
}

// elementBody builds one element with its base style already resolved, and
// returns the control it built so the caller can bind the node's ref to it.
func (f *renderFrame) elementBody(id string, node *Node, key string, base *Style) ui.Element {
	if render := primitiveRender(node.Tag); render != nil {
		return f.primitive(id, node, node.Tag, key, base, false)
	}
	props, err := f.resolveProps(id, node)
	if err != nil {
		f.fail(err)
		return ui.Element{}
	}
	disabled := boolProp(props, "disabled")
	switch node.Tag {
	case "button":
		el := ui.ButtonBase(f.c).Key(key).Cursor(ui.CursorPointer)
		label := stringProp(props, "aria-label", stringProp(props, "label", ""))
		if label == "" {
			label = f.textLabel(node)
		}
		if label != "" {
			el = el.Label(label)
		}
		if disabled {
			el = el.Disabled(true)
		}
		style := f.style(id, el, disabled)
		el = f.apply(el, style)
		el = el.Children(func() { f.children(node) })
		el = f.bind(key, id, node, el, disabled)
		f.click(id, node, el, disabled)
		return el
	case "input":
		return f.input(id, node, key, props, disabled, base)
	case "img":
		return f.image(id, node, key, props, disabled)
	case "svg", "path", "use":
		name := stringProp(props, "icon", "")
		if name == "" {
			name = stringProp(props, "href", "")
		}
		if name == "" {
			name = node.Icon
		}
		if name != "" {
			return f.icon(id, node, key, name)
		}
		if node.Tag == "use" {
			f.fail(&Error{Code: CodeLayout, Path: id, Detail: "<use> needs an icon name or an href"})
			return ui.Element{}
		}
		el := ui.Box(f.c).Key(key)
		style := f.style(id, el, disabled)
		el = f.apply(el, style)
		el = el.Children(func() { f.children(node) })
		el = f.bind(key, id, node, el, disabled)
		f.click(id, node, el, disabled)
		return el
	}
	el, kind, err := newContainer(f.c, base)
	if err != nil {
		f.fail(err)
		return ui.Element{}
	}
	el = el.Key(key)
	if disabled {
		el = el.Disabled(true)
	}
	style := f.style(id, el, disabled)
	el = f.apply(el, style)
	if reversed(base) {
		el = el.Reverse()
	}
	if kind == containerRow || kind == containerColumn || kind == containerScrollVertical || kind == containerScrollHorizontal {
		el = el.Children(func() { f.children(node) })
	}
	el = f.bind(key, id, node, el, disabled)
	if node.Tag == "a" {
		if href := stringProp(props, "href", ""); href != "" {
			el = el.Cursor(ui.CursorPointer)
			if el.Clicked() {
				_ = f.rt.OpenURL(href)
			}
		}
	}
	f.click(id, node, el, disabled)
	return el
}

// input builds a text field. Check boxes, radios, selects and other typed
// inputs need a primitive: rendering them as a text field would silently change
// the plugin's meaning.
func (f *renderFrame) input(id string, node *Node, key string, props map[string]any, disabled bool, base *Style) ui.Element {
	inputType := stringProp(props, "type", "text")
	if inputType != "text" && inputType != "search" && inputType != "number" && inputType != "" {
		f.fail(&Error{Code: CodeLayout, Path: id, Detail: fmt.Sprintf("input type %q needs a registered primitive", inputType)})
		return ui.Element{}
	}
	value := f.rt.inputValue(key)
	// A text input owns its state, so its key must be set before construction.
	f.c.Key(key)
	el := ui.TextInput(f.c, &value)
	if placeholder := stringProp(props, "placeholder", ""); placeholder != "" {
		el = el.Placeholder(placeholder)
	}
	if label := stringProp(props, "aria-label", stringProp(props, "label", "")); label != "" {
		el = el.Label(label)
	}
	if disabled {
		el = el.Disabled(true)
	}
	style := f.style(id, el, disabled)
	if style == nil {
		style = base
	}
	el = f.apply(el, style)
	changed := el.Changed()
	el = f.bind(key, id, node, el, disabled)
	f.click(id, node, el, disabled)
	if changed {
		f.rt.setInputValue(key, value)
		if _, ok := node.Events[EventChange]; ok {
			f.dispatch(id, node, Event{Type: EventChange, Value: value})
		}
	}
	return el
}

// text builds one text run, static or evaluated.
func (f *renderFrame) text(id string, node *Node, key string) {
	value := node.Value
	if node.Expr != "" {
		evaluated, err := f.evaluate(id, node.Expr)
		if err != nil {
			f.fail(err)
			return
		}
		value = textOf(evaluated)
	}
	base, err := f.rt.styleFor(id, visualState{})
	if err != nil {
		f.fail(err)
		return
	}
	if hidden(base) {
		return
	}
	el := ui.Text(f.c, value).Key(key).IgnoreInput(true)
	if f.rt.options.TextStyle != nil {
		el = f.rt.options.TextStyle(f.c, el)
	} else {
		el = el.Cache()
	}
	style := f.style(id, el, false)
	el = f.apply(el, style)
}

// componentNode renders another component's entry, or a primitive named directly
// by the reference.
func (f *renderFrame) componentNode(id string, node *Node, key string) {
	definition, ok := f.rt.ir.Components[node.Ref]
	if !ok {
		f.primitive(id, node, node.Ref, key, nil, true)
		return
	}
	props, err := f.resolveProps(id, node)
	if err != nil {
		f.fail(err)
		return
	}
	// Inject-face hook snapshots are owner data for the whole plugin, so a
	// child component that reads ctx.props.__hooks sees the map the render site
	// supplied. An explicit child prop of the same name wins.
	if _, ok := props["__hooks"]; !ok {
		if hooks, ok := f.props["__hooks"]; ok {
			props["__hooks"] = hooks
		}
	}
	if f.area != nil {
		props[sessionAreaProp] = f.area
	}
	// The occurrence is named by this render site: the parent instance plus the
	// node's key (render-site prefix, list key, explicit JSX key). Two <Comp/>
	// sites, or two rows of a keyed list, therefore own separate hook state.
	instance := f.key(id)
	f.rt.initialized(instance, node.Ref, props)
	f.markSeen(instance)
	savedComponent, savedDefinition, savedInstance := f.component, f.definition, f.instance
	savedProps, savedPath, savedScope := f.props, f.path, f.anchorScope
	childScope := callScope{instance: instance, definition: node.Ref, props: props}
	if f.binding != nil {
		childScope.item, childScope.index, childScope.hasItem = f.binding.itemValue(), f.binding.indexValue(), true
	}
	f.component, f.definition, f.instance, f.props = node.Ref, node.Ref, instance, props
	f.path, f.anchorScope = nil, savedScope+"/"+key
	f.node(definition.Render)
	f.component, f.definition, f.instance = savedComponent, savedDefinition, savedInstance
	f.props, f.path, f.anchorScope = savedProps, savedPath, savedScope
	// Effects are queued only after the body materialized: compiler-generated
	// depsExpr reads hook cells, including callback refs, that the body
	// initializes. The call scope keeps the child's props, not the parent's.
	f.rt.queueEffects(f, childScope)
}

// fragment expands its children into the current build scope, in order. The
// fragment has no box, so it adds no control between the parent and its
// children; keys keep the parent's path, exactly as if the children were listed
// there directly. The compiler folds a single-child fragment into that child.
func (f *renderFrame) fragment(node *Node) {
	f.children(node)
}

// conditional renders the first child when the expression is truthy, else the
// second when the document has one.
func (f *renderFrame) conditional(id string, node *Node) {
	value, err := f.evaluate(id, node.Expr)
	if err != nil {
		f.fail(err)
		return
	}
	if truthy(value) {
		f.node(node.Children[0])
		return
	}
	if len(node.Children) > 1 {
		f.node(node.Children[1])
	}
}

// list renders its only child once per item the expression returns.
func (f *renderFrame) list(id string, node *Node) {
	value, err := f.evaluate(id, node.Expr)
	if err != nil {
		f.fail(err)
		return
	}
	items, ok := asItems(value)
	if !ok {
		f.fail(&Error{Code: CodeLogicCall, Path: id, Detail: fmt.Sprintf("list expression returned %T, not an array", value)})
		return
	}
	saved := f.binding
	defer func() { f.binding = saved }()
	template := f.rt.ir.Nodes[node.Children[0]]
	for index, item := range items {
		f.binding = &listBinding{parent: saved, item: item, index: index}
		// A keyed row is named by its explicit key, evaluated in the item scope,
		// before any index prefix. Without one the index is the fallback, which
		// is React's unkeyed behaviour and keeps old documents rendering as
		// before.
		segment := fmt.Sprintf("%s#%d", id, index)
		if template != nil {
			if template.Key != "" {
				segment = id + "#" + template.Key
			} else if template.KeyExpr != "" {
				explicit, ok, err := f.nodeKey(template)
				if err != nil {
					f.fail(err)
					return
				}
				if ok {
					segment = id + "#" + explicit
				}
			}
		}
		restore := f.push(segment)
		f.node(node.Children[0])
		restore()
		if f.err != nil {
			return
		}
	}
}

// slotNode renders the content registered for a named slot, the native half of
// the official props.renderSlot(name, props) contract. The declared kind of the
// name (slot_contract.go) decides which contributions render and how
// (slot_dispatch.go): a single seat renders its priority winner, a keyed seat the
// entry for the owner's entryKey, a list every row in order, a chain the first
// elected entry (with its selector result as `matched`), and a hoc seat its
// layers wrapped around the owner content.
//
// The node's props are resolved in the render site's scope and handed to each
// body as its owner props, together with what the entry declared: the store seat
// (`useStore`/`actions`) and the locale seat (`t`). A slot whose dispatch falls
// back renders the owner's own child content; a slot with no content at all
// renders an empty placeholder and reports a diagnostic instead of failing the
// tree, so one missing seat never hides the rest of the plugin.
func (f *renderFrame) slotNode(id string, node *Node, key string) {
	name := strings.TrimSpace(node.Name)
	inline := f.slotAnchorInline(name)
	// A strict session seat needs a bound session before anything else happens:
	// the official renderer throws SlotAssemblyError here, and this runtime
	// reports the same composition error and draws the seat's empty face rather
	// than rendering session content as if it were root-scoped (slot_scope.go).
	if note, missing := f.rt.sessionScopeMissing(name); missing {
		f.rt.report(&Error{Code: CodeSlotScopeMissing, Path: "slots." + name, Detail: note})
		f.slotAnchorPlaceholder(id, node, key, inline)
		return
	}
	props, err := f.resolveProps(id, node)
	if err != nil {
		f.fail(err)
		return
	}
	if f.area != nil {
		props[sessionAreaProp] = f.area
	}
	// A node carrying props.factory renders one Component Factory occurrence
	// instead of a slot seat (renderFactorySlot). A missing definition renders
	// the owner's fallback children, the official `{fallback}` option.
	if factory, ok := factoryNameOf(props); ok {
		if !f.rt.renderFactoryAt(f.c, factory, props, factoryLocals(props), key) {
			if len(node.Children) > 0 {
				f.slotChildren(node)
				return
			}
			f.slotAnchorPlaceholder(id, node, key, inline)
		}
		return
	}
	// A node naming a local Component position (`factory:<local>`, or
	// props.renderLocal/useFactorySlot) renders the Component its enclosing
	// Factory occurrence selected for that position.
	if local, ok := localComponentRequest(name, props); ok {
		f.renderFactoryLocal(id, name, key, local)
		return
	}
	options := slotRenderOptionsFromProps(props)
	options.HasFallback = len(node.Children) > 0
	dispatch := f.rt.resolveSlot(name, props, options)
	switch {
	case dispatch.Empty:
		// A slot with no contribution at all is the owner's empty seat: the
		// official renderSlot renders the caller's fallback content when there
		// is one. Only a seat with neither content nor fallback is reported, so
		// a plugin that renders an unfilled extension point does not look broken.
		if options.HasFallback {
			f.slotChildren(node)
			return
		}
		// A naturally empty single seat is valid optional content. The official
		// renderer returns fallback ?? null (scoped-slots.tsx:1438-1441).
		if dispatch.Kind != slotsapi.KindSingle {
			f.rt.report(&Error{
				Code:   CodeSlotContent,
				Path:   "nodes." + id,
				Detail: fmt.Sprintf("slot %q has no content registered on this host (kind %s); rendered an empty placeholder", name, slotKindName(dispatch.Kind)),
			})
		}
		f.slotAnchorPlaceholder(id, node, key, inline)
		return
	case len(dispatch.Entries) == 0:
		// The dispatch declined (a chain where every selector passed, a keyed
		// seat without an entry for this key, an empty list filter): the owner's
		// fallback content is the official answer. Without one, keep the seat's
		// box and report why.
		if options.HasFallback {
			f.slotChildren(node)
			return
		}
		if dispatch.Note != "" {
			f.rt.report(&Error{Code: CodeSlotContent, Path: "nodes." + id, Detail: dispatch.Note})
		}
		f.slotAnchorPlaceholder(id, node, key, inline)
		return
	}
	if dispatch.Kind == slotsapi.KindHoc {
		f.slotHocLayers(id, node, key, dispatch, props)
		return
	}
	for index, contribution := range dispatch.Entries {
		// Each contribution is independent content: its own recursion guard,
		// its own frame-key prefix when the name seats more than one body, and,
		// for host-built content, its own keyed wrapper.
		contentKey := slotContentKey(key, index, len(dispatch.Entries))
		guard := contributionSeatKey(contribution)
		if detail := enterSlotContent(f.c, guard, name); detail != "" {
			f.rt.report(&Error{Code: CodeSlotCycle, Path: "nodes." + id, Detail: detail})
			f.slotAnchorPlaceholder(id, node, contentKey, inline)
			continue
		}
		func(contribution SlotContribution, index int, contentKey string) {
			defer leaveSlotContent(f.c, guard)
			entryProps := f.rt.slotSeatProps(contribution, dispatch.entryProps(index, props))
			if contribution.renderAt != nil {
				// Content this runtime draws takes the render site's frame key
				// as its prefix, so two renderings of one name never share
				// element keys.
				contribution.renderAt(f.c, entryProps, contentKey)
				return
			}
			// Host-built content cannot take the prefix; the anchor gives each
			// rendering a parent of its own instead (a block seat's box, or the
			// render site's own frame for an inline seat).
			f.slotAnchorBody(inline, contentKey, func() { contribution.Render(f.c, entryProps) })
		}(contribution, index, contentKey)
	}
}

// slotHocLayers renders the wrapper layers of one hoc dispatch: each layer is a
// box of its own, outermost first, with the next layer — and finally the owner's
// content — inside it. A hoc seat with no layer renders the owner content
// unwrapped, which is the official behaviour for an empty layer set.
func (f *renderFrame) slotHocLayers(id string, node *Node, key string, dispatch slotDispatch, props map[string]any) {
	var renderLayer func(index int)
	renderLayer = func(index int) {
		if index >= len(dispatch.Entries) {
			f.slotChildren(node)
			return
		}
		contribution := dispatch.Entries[index]
		contentKey := key + "/hoc/" + strconv.Itoa(index)
		guard := contributionSeatKey(contribution)
		if detail := enterSlotContent(f.c, guard, dispatch.Name); detail != "" {
			f.rt.report(&Error{Code: CodeSlotCycle, Path: "nodes." + id, Detail: detail})
			return
		}
		defer leaveSlotContent(f.c, guard)
		entryProps := f.rt.slotSeatProps(contribution, dispatch.entryProps(index, props))
		ui.Box(f.c).Key(contentKey).Children(func() {
			if contribution.renderAt != nil {
				contribution.renderAt(f.c, entryProps, contentKey+"/body")
			} else {
				contribution.Render(f.c, entryProps)
			}
			renderLayer(index + 1)
		})
	}
	renderLayer(0)
}

// slotChildren renders the owner's fallback content of one slot node.
func (f *renderFrame) slotChildren(node *Node) {
	for _, child := range node.Children {
		f.node(child)
		if f.err != nil {
			return
		}
	}
}

// slotRenderOptionsFromProps reads the dispatch options a render site passes:
// the keyed/hoc entryKey and the list `only` filter.
func slotRenderOptionsFromProps(props map[string]any) SlotRenderOptions {
	options := SlotRenderOptions{}
	for _, name := range []string{"entryKey", "key", "__entryKey"} {
		value, ok := props[name]
		if !ok {
			continue
		}
		text, ok := value.(string)
		if !ok {
			continue
		}
		options.EntryKey, options.HasEntryKey = text, true
		break
	}
	if value, ok := props["only"]; ok {
		if text, ok := value.(string); ok && text != "" {
			options.Only, options.HasOnly = text, true
		}
	}
	return options
}

// factoryLocals reads the caller-selected local components of one factory
// occurrence: props.slots maps a declared local name to a component id.
func factoryLocals(props map[string]any) map[string]string {
	locals := map[string]string{}
	raw, ok := props["slots"].(map[string]any)
	if !ok {
		return locals
	}
	for name, value := range raw {
		if text, ok := value.(string); ok && text != "" {
			locals[name] = text
		}
	}
	return locals
}

// slotContentKey gives each contribution of one slot node its own prefix, so
// two bodies under one name never share element keys. A single contribution
// keeps the node's own key, as before.
func slotContentKey(key string, index, total int) string {
	if total <= 1 {
		return key
	}
	return key + "/slot/" + strconv.Itoa(index)
}

// slotPlaceholder draws the empty box a slot with no content occupies, so the
// surrounding layout keeps its shape. Its style, when the document gives one,
// still applies: the placeholder is a box like the content would have been.
func (f *renderFrame) slotPlaceholder(id string, node *Node, key string) {
	el := ui.Box(f.c).Key(key).IgnoreInput(true)
	if node.Style == "" {
		return
	}
	style, err := f.rt.styleFor(id, visualState{})
	if err != nil {
		f.fail(err)
		return
	}
	if style != nil {
		_ = f.apply(el, style)
	}
}

// materializeNodeProp builds the node one `{node}` prop names and returns the
// element wrapping it, which is what a primitive reads as the prop value. It
// builds in the scope open at the read, so the wrapper lands inside whatever
// the primitive is building when it asks for the prop; a prop nobody reads
// builds nothing.
//
// noteIgnoredNodeProps records the node props a primitive left unread: the
// runtime built nothing for them, and the plugin panel can name the prop. It is
// a coverage note, not a frame failure. A component prop may carry markers at
// any depth, so every remaining {node} marker is named by its path.
func (f *renderFrame) noteIgnoredNodeProps(binding *PrimitiveBinding) {
	paths := make([]string, 0, len(binding.props))
	for _, name := range sortedPropNames(binding.props) {
		value := binding.props[name]
		if _, ok := value.(nodeProp); ok {
			paths = append(paths, name)
			continue
		}
		if !binding.structural[name] {
			continue
		}
		_ = walkNodePropRefs(value, name, func(path string, _ nodeProp) error {
			paths = append(paths, path)
			return nil
		})
	}
	for _, path := range sortedStrings(paths) {
		f.rt.report(&Error{
			Code:   CodePropIgnored,
			Path:   "nodes." + binding.id + ".props." + path,
			Detail: fmt.Sprintf("primitive %q does not read node prop %q; the value was not materialized", binding.name, path),
		})
	}
}

// icon renders official artwork, or a placeholder sized like it when the
// resolver does not serve the name.
func (f *renderFrame) icon(id string, node *Node, key string, name string) ui.Element {
	base, err := f.rt.styleFor(id, visualState{})
	if err != nil {
		f.fail(err)
		return ui.Element{}
	}
	// The compiler emits an official icon component as svgUse with the icon's
	// size prop, so that prop sizes the artwork unless a compiled style does.
	props, err := f.resolveProps(id, node)
	if err != nil {
		f.fail(err)
		return ui.Element{}
	}
	size := defaultIconSize
	if value, ok := numericProp(props, "size"); ok && value > 0 {
		size = float32(value)
	}
	if base != nil && base.Width != nil && base.Width.Unit == DimPx {
		size = base.Width.Value
	}
	if base != nil && base.Height != nil && base.Height.Unit == DimPx {
		size = base.Height.Value
	}
	var el ui.Element
	if svg := resolveIcon(name); svg != nil {
		el = ui.Image(f.c, svg).Key(key).Fit(ui.Contain).Size(size, size).Shrink(0)
	} else {
		f.rt.noteMissingIcon(name)
		el = ui.Box(f.c).Key(key).Size(size, size).Shrink(0)
	}
	if stringProp(props, "aria-hidden", "") == "true" {
		el = el.AccessHidden(true)
	}
	style := f.style(id, el, false)
	el = f.apply(el, style)
	el = f.bind(key, id, node, el, false)
	f.click(id, node, el, false)
	return el
}

// numericProp reads a numeric prop, accepting the number types both engines and
// the JSON decoder produce.
func numericProp(props map[string]any, name string) (float64, bool) {
	switch typed := props[name].(type) {
	case float64:
		return typed, true
	case int64:
		return float64(typed), true
	case int:
		return float64(typed), true
	}
	return 0, false
}

// primitive hands one node to a registered primitive implementation. The
// runtime's own table wins (a host can override a component); the official
// primitives package renders the rest, with anchored renderers wrapping the
// element the node's children built. base is the element's resolved style, or
// nil when the caller has not resolved it (a component reference rendered as a
// primitive). componentProps enables the recursive prop grammar: it is set when
// the node is a component reference, the only position where a nested {node}
// has a native element to become (see node_props.go).
func (f *renderFrame) primitive(id string, node *Node, name, key string, base *Style, componentProps bool) ui.Element {
	if base == nil {
		var styleErr error
		base, styleErr = f.rt.styleFor(id, visualState{})
		if styleErr != nil {
			f.fail(styleErr)
			return ui.Element{}
		}
		if hidden(base) {
			f.refPlaceholder(id, node, key)
			return ui.Element{}
		}
	}
	if contents(base) {
		f.fail(&Error{Code: CodeLayout, Path: "nodes." + id + ".style", Detail: fmt.Sprintf("display:contents cannot be applied to %q, which draws its own box", name)})
		return ui.Element{}
	}
	base = f.anchorStyle(id, base)
	anchored := builtinAnchored(f.c.Theme().Dark, name)
	render := primitiveRender(name)
	if render == nil && anchored == nil {
		if builtin := builtinRenderer(f.c.Theme().Dark, name); builtin != nil {
			render = func(binding *PrimitiveBinding) ui.Element {
				return builtin(binding.Context(), binding)
			}
		}
	}
	if render == nil && anchored == nil {
		if fallback := passthroughPrimitive(name); fallback != nil {
			render = fallback
			f.rt.notePartial(name)
		}
	}
	if render == nil && anchored == nil {
		f.fail(&Error{Code: CodePrimitive, Path: id, Detail: fmt.Sprintf("no primitive registered for %q", name)})
		return ui.Element{}
	}
	props, structural, err := f.resolvePropsScanned(id, node, componentProps)
	if err != nil {
		f.fail(err)
		return ui.Element{}
	}
	binding := &PrimitiveBinding{
		frame: f, scope: f.callScope(), node: node, id: id, name: name, key: key,
		props: props, structural: structural, style: base,
	}
	var el ui.Element
	if anchored != nil {
		anchor := ui.Box(f.c).Key(key)
		anchor = anchor.Children(func() { f.children(node) })
		binding.element = anchor
		el = anchored(f.c, binding, anchor)
	} else {
		f.c.Key(key)
		el = render(binding)
		if binding.element.Valid() {
			el = binding.element
		}
	}
	// The node's IR style is applied by the runtime after the primitive's own
	// component styling, so a plugin's class names win over the primitive face.
	if style := f.style(id, el, binding.Disabled()); style != nil {
		el = f.apply(el, style)
	}
	if name == "Button" {
		label := stringProp(props, "aria-label", stringProp(props, "label", ""))
		if label == "" {
			label = f.controlTextLabel(node)
		}
		if label != "" {
			el = el.Label(label)
		}
	}
	f.refControl(id, node, key, el)
	el = f.bind(key, id, node, el, binding.Disabled())
	f.click(id, node, el, binding.Disabled())
	f.noteIgnoredNodeProps(binding)
	return el
}

// refControl registers the node's ref against the control the frame built for
// it, and applies what a pending ref call asked for: a scrollIntoView request
// schedules the reveal in this frame's layout, and the desired-focus field gives
// blur() a lever whose zero value is "no focus of mine".
//
// A ref makes a control focusable: the ui package's Handle.Focus and its focus
// bindings both take a control into the focus system. An element that is not a
// Tab stop on its own is therefore taken out of the Tab order again, so a ref
// does not change where Tab goes (refKeepsTabStop).
func (f *renderFrame) refControl(id string, node *Node, key string, el ui.Element) {
	slot := f.refSlot(id, node, key)
	if slot == nil {
		return
	}
	if !el.Valid() {
		// The build failed before a control existed: the ref is mounted for the
		// frame all the same, with nothing to focus, scroll or measure.
		slot.bound = false
		slot.focusBound = false
		return
	}
	el = el.Bind(&slot.handle)
	if stop, known := refKeepsTabStop(node.Tag); known {
		el = el.TabStop(stop)
	}
	el = el.FocusBind(&slot.focus, 1)
	slot.focusBound = true
	slot.window = f.c
	slot.bound = true
	if slot.scroll != nil {
		el = el.ScrollIntoView(*slot.scroll)
		slot.scroll = nil
	}
}

// refPlaceholder registers a ref whose node drew no control this frame:
// display:none keeps the element mounted without a box, and display:contents
// hands the box to its children. The handle answers the ref callback and
// ctx.ref, and reports every call that needs a control as missing one.
func (f *renderFrame) refPlaceholder(id string, node *Node, key string) {
	slot := f.refSlot(id, node, key)
	if slot == nil {
		return
	}
	slot.bound = false
	slot.focusBound = false
	slot.scroll = nil
}

// refSlot records one ref in this frame's table and reports a ref id that two
// controls claim: a handle names one control, so a second claim is a bug in the
// document (a list item template with a ref, for one) rather than a winner.
func (f *renderFrame) refSlot(id string, node *Node, key string) *refSlot {
	refID, callback := refIdentity(id, node)
	if refID == "" {
		return nil
	}
	if f.refs == nil {
		f.refs = make(map[string]*refSlot)
	}
	tableKey := occurrenceRefKey(f.instance, refID)
	if existing, taken := f.refs[tableKey]; taken {
		f.fail(&Error{
			Code:   CodeDuplicateRef,
			Path:   "nodes." + id + ".ref",
			Detail: fmt.Sprintf("ref %q is already used by node %q in this frame", refID, existing.node),
		})
		return nil
	}
	slot := f.rt.refSlotFor(tableKey, refID, callback, f.instance, f.definition, f.props, f.binding, f.root)
	if slot.build == f.rt.build {
		// The same mounted slot was already bound in this build, by another
		// frame it opened (slot content that renders the same ref again). The
		// ui package would panic on the second Bind, so the second claim is the
		// duplicate the document owns.
		f.fail(&Error{
			Code:   CodeDuplicateRef,
			Path:   "nodes." + id + ".ref",
			Detail: fmt.Sprintf("ref %q is already used by node %q in this build", refID, slot.node),
		})
		return nil
	}
	slot.build = f.rt.build
	slot.key = key
	slot.node = id
	f.refs[tableKey] = slot
	f.refOrder = append(f.refOrder, tableKey)
	return slot
}

// children renders the node's IR children in the current build scope.
func (f *renderFrame) children(node *Node) {
	for _, child := range node.Children {
		f.node(child)
		if f.err != nil {
			return
		}
	}
}

// resolveProps resolves the node's static props and the dynamic ones: an
// expression reference per value, a JSX-value reference per `{node}` prop, and
// spread objects merged in order. It is the flat form every prop position has;
// scan is false, so nested markers stay data.
func (f *renderFrame) resolveProps(id string, node *Node) (map[string]any, error) {
	resolved, _, err := f.resolvePropsScanned(id, node, false)
	return resolved, err
}

// resolvePropsScanned is resolveProps with the recursive component-prop grammar
// optionally enabled. When scan is true, the names whose values came from the IR
// (rather than from a spread) are returned too: PrimitiveBinding.Attr resolves
// their nested {expr}/{node} markers on read, while data a spread evaluated is
// handed over as it is (an evaluated value is never reinterpreted as a
// structural marker).
func (f *renderFrame) resolvePropsScanned(id string, node *Node, scan bool) (map[string]any, map[string]bool, error) {
	resolved := make(map[string]any, len(node.Props)+len(node.Spreads))
	var structural map[string]bool
	if scan {
		structural = make(map[string]bool, len(node.Props))
	}
	for name, value := range node.Props {
		if expr, ok := exprReference(value); ok {
			evaluated, err := f.evaluate(id, expr)
			if err != nil {
				return nil, nil, err
			}
			resolved[name] = evaluated
			continue
		}
		// A direct `{node}` prop stays unresolved: the primitive materializes
		// it through Attr, and a prop nobody reads builds nothing.
		if reference, ok := nodePropReference(value); ok {
			resolved[name] = reference
			if scan {
				structural[name] = true
			}
			continue
		}
		resolved[name] = value
		if scan {
			structural[name] = true
		}
	}
	for _, expr := range node.Spreads {
		evaluated, err := f.evaluate(id, expr)
		if err != nil {
			return nil, nil, err
		}
		// JSX spreading undefined or null contributes nothing, so a compiled
		// `{...props.missing}` is an empty merge rather than a failure.
		if evaluated == nil {
			continue
		}
		object, ok := evaluated.(map[string]any)
		if !ok {
			return nil, nil, &Error{Code: CodeLogicCall, Path: id + ".spreads", Detail: fmt.Sprintf("spread expression returned %T, not an object", evaluated)}
		}
		for name, value := range object {
			resolved[name] = value
			// A spread value is already evaluated data: scanning it would turn
			// an object that happens to look like {"node": "rN"} into a
			// structural reference the document never declared.
			delete(structural, name)
		}
	}
	return resolved, structural, nil
}

// evaluate runs one expression in the current component and list scope.
func (f *renderFrame) evaluate(id, expr string) (any, error) {
	if f.rt.logic == nil {
		return nil, &Error{Code: CodeLogicCall, Path: id, Detail: "no logic engine"}
	}
	call := f.callScope().call("")
	value, err := f.rt.logic.Call(expr, call)
	if err != nil {
		var pluginErr *Error
		if ok := asPluginError(err, &pluginErr); ok {
			return nil, pluginErr
		}
		return nil, err
	}
	return value, nil
}

func asPluginError(err error, target **Error) bool {
	if pluginErr, ok := err.(*Error); ok {
		*target = pluginErr
		return true
	}
	return false
}

func boolProp(props map[string]any, name string) bool {
	value, ok := props[name].(bool)
	return ok && value
}

func stringProp(props map[string]any, name, fallback string) string {
	if value, ok := props[name].(string); ok {
		return value
	}
	return fallback
}

// textLabel is the plain text a control shows, for accessibility: a button
// labelled by its text children is one control to a screen reader and to the
// ui package's click target resolution.
func (f *renderFrame) textLabel(node *Node) string {
	var builder strings.Builder
	var walk func(n *Node)
	walk = func(n *Node) {
		if n == nil {
			return
		}
		switch n.Kind {
		case KindText:
			if n.Expr == "" {
				builder.WriteString(n.Value)
			}
		case KindElement, KindFragment:
			for _, child := range n.Children {
				walk(f.rt.ir.Nodes[child])
			}
		}
	}
	walk(node)
	return builder.String()
}

// textOf renders an evaluated value as the text a plugin asked for.
func textOf(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(typed, 10)
	case int:
		return strconv.Itoa(typed)
	case bool:
		if typed {
			return "true"
		}
		return "false"
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

// truthy follows JavaScript's rule, because the expressions are JavaScript.
func truthy(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case bool:
		return typed
	case string:
		return typed != ""
	case float64:
		return typed != 0
	case int64:
		return typed != 0
	case int:
		return typed != 0
	}
	return true
}

// asItems accepts the array forms both engines can return.
func asItems(value any) ([]any, bool) {
	switch typed := value.(type) {
	case nil:
		return nil, true
	case []any:
		return typed, true
	case []string:
		items := make([]any, len(typed))
		for i, item := range typed {
			items[i] = item
		}
		return items, true
	}
	return nil, false
}
