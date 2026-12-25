package slotrender

import (
	"fmt"
	"strings"

	"dsh-mygo/internal/plugins/nativeplugin"
)

// Component is one IR component value a registrant contributes into a slot. It
// names the source IR document and either a component id or a raw entry node
// inside it.
//
// The adapter copies only the subgraph reachable from the entry node into the
// rendered output, under ids namespaced per registration. The source document is
// treated as immutable and is never modified.
type Component struct {
	// Document is the IR document that defines the component. A nil Document
	// falls back to Options.Document.
	Document *nativeplugin.IR
	// Component is the component id inside Document. Set exactly one of
	// Component and Node.
	Component string
	// Node is a raw node id inside Document, for content that has no component
	// definition. Set exactly one of Component and Node.
	Node string
}

// Shell marks a declaration-only registration: the host shell registers into
// "root" to declare the child slots it authorizes, but draws no component body.
// Rendering a shell entry reports a *GapError; using it as a parent for
// RenderFrom is its purpose.
type Shell struct{}

// String implements fmt.Stringer, so a diagnostic names the value readably.
func (Shell) String() string { return "slotrender.Shell" }

// registration is the component value the adapter stores in the slotsapi
// ledger. The official registry never interprets a Component value; the adapter
// reads its plan back when the key is rendered.
type registration struct {
	// value is the component value the caller registered, kept for diagnostics.
	value any
	plan  *plan
}

// plan is one registration's frozen IR projection. It is built once at
// registration time, so a render only copies maps and never re-walks the source
// document.
type plan struct {
	// seq is the registration sequence, used for ids outside the source id
	// namespace.
	seq uint64
	// prefix namespaces every copied source id: nodes, components and styles.
	prefix string
	// source is the IR document the component was resolved in.
	source *nativeplugin.IR
	// sourceComponent is the component id the caller named, for diagnostics and
	// RenderedEntry metadata. Empty for raw-node values.
	sourceComponent string
	// component is the namespaced component definition the rendered entry uses.
	// It carries the source hooks, so every slot occurrence owns its own state.
	component string
	// root is the namespaced entry node.
	root string
	// nodes, components and styles are the reachable copies, keyed by their
	// namespaced ids.
	nodes      map[string]*nativeplugin.Node
	components map[string]*nativeplugin.Component
	styles     map[string]*nativeplugin.Style
	// breakpoints are the document breakpoints the copied styles reference.
	breakpoints map[string]float32
	// logic reports that the copied subgraph references logic functions (event
	// handlers, expressions, spreads, callback refs or hook functions). Such a
	// fragment only pairs with its source document's logic module.
	logic bool
	// shell marks a declaration-only registration.
	shell bool
}

// componentTarget is the resolved source identity of one component value.
type componentTarget struct {
	source    *nativeplugin.IR
	component string
	node      string
	hooks     []nativeplugin.Hook
	shell     bool
}

// newPlan resolves a component value and copies its reachable IR subgraph.
func (a *Adapter) newPlan(value any) (*plan, error) {
	target, err := a.resolveTarget(value)
	if err != nil {
		return nil, err
	}
	if target.shell {
		return &plan{shell: true}, nil
	}
	seq := a.next.Add(1)
	projection := &plan{
		seq:         seq,
		prefix:      fmt.Sprintf("sr%d/", seq),
		source:      target.source,
		nodes:       make(map[string]*nativeplugin.Node),
		components:  make(map[string]*nativeplugin.Component),
		styles:      make(map[string]*nativeplugin.Style),
		breakpoints: make(map[string]float32),
	}
	projection.root = projection.prefix + target.node
	// The entry component id lives outside the "srN/" namespace so it can never
	// collide with a copied source component id, and so every registration gets
	// its own state/hook identity.
	projection.component = fmt.Sprintf("slotrender.entry.%d", seq)
	projection.sourceComponent = target.component
	projection.components[projection.component] = &nativeplugin.Component{
		Render: projection.root,
		Hooks:  cloneHooks(target.hooks),
	}

	graph := &graph{
		source:      target.source,
		prefix:      projection.prefix,
		nodes:       make(map[string]struct{}),
		components:  make(map[string]struct{}),
		styles:      make(map[string]struct{}),
		breakpoints: make(map[string]float32),
	}
	if err := graph.visitNode(target.node); err != nil {
		return nil, err
	}
	for _, hook := range target.hooks {
		if hookUsesLogic(hook) {
			graph.logic = true
		}
	}
	graph.build(projection)
	projection.logic = graph.logic
	return projection, nil
}

// resolveTarget reads the component value forms the adapter accepts. A value it
// cannot resolve is a *GapError, never a silent skip.
func (a *Adapter) resolveTarget(value any) (componentTarget, error) {
	switch typed := value.(type) {
	case Shell:
		return componentTarget{shell: true}, nil
	case *Shell:
		return componentTarget{shell: true}, nil
	case Component:
		return a.targetFromComponent(typed)
	case *Component:
		if typed == nil {
			return componentTarget{}, a.componentGap("nil *slotrender.Component")
		}
		return a.targetFromComponent(*typed)
	case nativeplugin.Component:
		return a.targetFromNativeComponent(typed)
	case *nativeplugin.Component:
		if typed == nil {
			return componentTarget{}, a.componentGap("nil *nativeplugin.Component")
		}
		return a.targetFromNativeComponent(*typed)
	case nativeplugin.SlotDecl:
		return a.targetFromSlotDecl(typed)
	case *nativeplugin.SlotDecl:
		if typed == nil {
			return componentTarget{}, a.componentGap("nil *nativeplugin.SlotDecl")
		}
		return a.targetFromSlotDecl(*typed)
	case *nativeplugin.IR:
		if typed == nil {
			return componentTarget{}, a.componentGap("nil *nativeplugin.IR")
		}
		return a.targetFromIR(typed)
	case nativeplugin.IR:
		copied := typed
		return a.targetFromIR(&copied)
	case string:
		return a.targetFromNode(typed)
	default:
		return componentTarget{}, a.componentGap(fmt.Sprintf("component value of type %T", value))
	}
}

func (a *Adapter) componentGap(detail string) *GapError {
	return &GapError{Op: "Register", Gaps: []Gap{{
		Feature: GapComponentValue,
		Detail:  detail + " is not an IR component; use slotrender.Component{Document, Component|Node}, nativeplugin.Component (with Options.Document), nativeplugin.SlotDecl, *nativeplugin.IR, a node id, or slotrender.Shell",
	}}}
}

func (a *Adapter) targetFromComponent(value Component) (componentTarget, error) {
	source := value.Document
	if source == nil {
		source = a.document
	}
	if source == nil {
		return componentTarget{}, &GapError{Op: "Register", Gaps: []Gap{{
			Feature: GapComponentDocument,
			Detail:  "slotrender.Component names no Document and the adapter has no Options.Document to resolve it in",
		}}}
	}
	component := strings.TrimSpace(value.Component)
	node := strings.TrimSpace(value.Node)
	if component != "" && node != "" {
		return componentTarget{}, fmt.Errorf("slotrender: Component %q sets both Component and Node; set exactly one", component)
	}
	if component == "" && node == "" {
		return componentTarget{}, fmt.Errorf("slotrender: Component sets neither Component nor Node")
	}
	if component != "" {
		definition, ok := source.Components[component]
		if !ok || definition == nil {
			return componentTarget{}, &GapError{Op: "Register", Gaps: []Gap{{
				Feature: GapComponentMissing,
				Detail:  fmt.Sprintf("component %q is not defined in IR document %q", component, source.Plugin.Name),
			}}}
		}
		if _, ok := source.Nodes[definition.Render]; !ok {
			return componentTarget{}, &GapError{Op: "Register", Gaps: []Gap{{
				Feature: GapComponentMissing,
				Detail:  fmt.Sprintf("component %q renders node %q, which IR document %q does not define", component, definition.Render, source.Plugin.Name),
			}}}
		}
		return componentTarget{source: source, component: component, node: definition.Render, hooks: definition.Hooks}, nil
	}
	return a.targetFromNodeIn(source, node)
}

func (a *Adapter) targetFromNativeComponent(value nativeplugin.Component) (componentTarget, error) {
	source := a.document
	if source == nil {
		return componentTarget{}, &GapError{Op: "Register", Gaps: []Gap{{
			Feature: GapComponentDocument,
			Detail:  "a nativeplugin.Component names only its entry node; set Options.Document so the adapter can resolve the node graph",
		}}}
	}
	node := strings.TrimSpace(value.Render)
	if node == "" {
		return componentTarget{}, fmt.Errorf("slotrender: nativeplugin.Component has an empty Render node")
	}
	target, err := a.targetFromNodeIn(source, node)
	if err != nil {
		return componentTarget{}, err
	}
	target.hooks = value.Hooks
	return target, nil
}

func (a *Adapter) targetFromSlotDecl(decl nativeplugin.SlotDecl) (componentTarget, error) {
	source := a.document
	if source == nil {
		return componentTarget{}, &GapError{Op: "Register", Gaps: []Gap{{
			Feature: GapComponentDocument,
			Detail:  fmt.Sprintf("slot declaration %q names component %q; set Options.Document so the adapter can resolve it", decl.Name, decl.Component),
		}}}
	}
	component := strings.TrimSpace(decl.Component)
	if component == "" {
		return componentTarget{}, fmt.Errorf("slotrender: slot declaration %q names no component", decl.Name)
	}
	definition, ok := source.Components[component]
	if !ok || definition == nil {
		return componentTarget{}, &GapError{Op: "Register", Gaps: []Gap{{
			Feature: GapComponentMissing,
			Detail:  fmt.Sprintf("component %q is not defined in IR document %q", component, source.Plugin.Name),
		}}}
	}
	return componentTarget{source: source, component: component, node: definition.Render, hooks: definition.Hooks}, nil
}

func (a *Adapter) targetFromIR(source *nativeplugin.IR) (componentTarget, error) {
	node, err := source.RootNode()
	if err != nil {
		return componentTarget{}, fmt.Errorf("slotrender: source IR has no root node: %w", err)
	}
	return a.targetFromNodeIn(source, node)
}

func (a *Adapter) targetFromNode(node string) (componentTarget, error) {
	source := a.document
	if source == nil {
		return componentTarget{}, &GapError{Op: "Register", Gaps: []Gap{{
			Feature: GapComponentDocument,
			Detail:  fmt.Sprintf("node id %q names no document; set Options.Document to resolve it", node),
		}}}
	}
	return a.targetFromNodeIn(source, node)
}

func (a *Adapter) targetFromNodeIn(source *nativeplugin.IR, node string) (componentTarget, error) {
	node = strings.TrimSpace(node)
	if node == "" {
		return componentTarget{}, fmt.Errorf("slotrender: component value names an empty node id")
	}
	if _, ok := source.Nodes[node]; !ok {
		return componentTarget{}, &GapError{Op: "Register", Gaps: []Gap{{
			Feature: GapComponentMissing,
			Detail:  fmt.Sprintf("node %q is not defined in IR document %q", node, source.Plugin.Name),
		}}}
	}
	return componentTarget{source: source, node: node}, nil
}

// graph is one reachable-subgraph walk over a source IR document.
type graph struct {
	source      *nativeplugin.IR
	prefix      string
	nodes       map[string]struct{}
	components  map[string]struct{}
	styles      map[string]struct{}
	breakpoints map[string]float32
	logic       bool
}

func (g *graph) visitNode(id string) error {
	if _, done := g.nodes[id]; done {
		return nil
	}
	node := g.source.Nodes[id]
	if node == nil {
		return &GapError{Op: "Register", Gaps: []Gap{{
			Feature: GapComponentMissing,
			Detail:  fmt.Sprintf("node %q is not defined in IR document %q", id, g.source.Plugin.Name),
		}}}
	}
	g.nodes[id] = struct{}{}
	if nodeUsesLogic(node) {
		g.logic = true
	}
	for _, child := range node.Children {
		if err := g.visitNode(child); err != nil {
			return err
		}
	}
	if node.Kind == nativeplugin.KindComponent {
		if _, defined := g.source.Components[node.Ref]; defined {
			if err := g.visitComponent(node.Ref); err != nil {
				return err
			}
		}
	}
	if node.Style != "" {
		if err := g.visitStyle(node.Style); err != nil {
			return err
		}
	}
	deep := node.Kind == nativeplugin.KindComponent
	for _, name := range sortedMapKeys(node.Props) {
		if err := g.visitPropValue(node.Props[name], deep); err != nil {
			return err
		}
	}
	return nil
}

func (g *graph) visitComponent(id string) error {
	if _, done := g.components[id]; done {
		return nil
	}
	definition := g.source.Components[id]
	if definition == nil {
		return &GapError{Op: "Register", Gaps: []Gap{{
			Feature: GapComponentMissing,
			Detail:  fmt.Sprintf("component %q is not defined in IR document %q", id, g.source.Plugin.Name),
		}}}
	}
	g.components[id] = struct{}{}
	if err := g.visitNode(definition.Render); err != nil {
		return err
	}
	for _, hook := range definition.Hooks {
		if hookUsesLogic(hook) {
			g.logic = true
		}
	}
	return nil
}

func (g *graph) visitStyle(id string) error {
	if _, done := g.styles[id]; done {
		return nil
	}
	style := g.source.Styles[id]
	if style == nil {
		return &GapError{Op: "Register", Gaps: []Gap{{
			Feature: GapComponentMissing,
			Detail:  fmt.Sprintf("style %q is not defined in IR document %q", id, g.source.Plugin.Name),
		}}}
	}
	g.styles[id] = struct{}{}
	collectBreakpoints(style, g.source.Breakpoints, g.breakpoints)
	return nil
}

func (g *graph) visitPropValue(value any, deep bool) error {
	switch typed := value.(type) {
	case map[string]any:
		if id, ok := nodeReference(typed); ok {
			return g.visitNode(id)
		}
		if _, ok := exprReference(typed); ok {
			g.logic = true
			return nil
		}
		if deep {
			for _, name := range sortedMapKeys(typed) {
				if err := g.visitPropValue(typed[name], true); err != nil {
					return err
				}
			}
		}
	case []any:
		if deep {
			for _, item := range typed {
				if err := g.visitPropValue(item, true); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// build copies every visited node, component and style under the plan's prefix.
func (g *graph) build(projection *plan) {
	for id := range g.nodes {
		source := g.source.Nodes[id]
		if source == nil {
			continue
		}
		node := *source
		node.Events = cloneStringMap(source.Events)
		node.Props = remapProps(source.Props, g.prefix, source.Kind == nativeplugin.KindComponent)
		node.Children = append([]string(nil), source.Children...)
		for index, child := range node.Children {
			node.Children[index] = g.prefix + child
		}
		if source.Kind == nativeplugin.KindComponent {
			if _, copied := g.components[source.Ref]; copied {
				node.Ref = g.prefix + source.Ref
			}
		}
		if source.Style != "" {
			node.Style = g.prefix + source.Style
		}
		projection.nodes[g.prefix+id] = &node
	}
	for id := range g.components {
		definition := g.source.Components[id]
		if definition == nil {
			continue
		}
		projection.components[g.prefix+id] = &nativeplugin.Component{
			Render: g.prefix + definition.Render,
			Hooks:  cloneHooks(definition.Hooks),
		}
	}
	for id := range g.styles {
		projection.styles[g.prefix+id] = g.source.Styles[id]
	}
	for name, width := range g.breakpoints {
		projection.breakpoints[name] = width
	}
}

func nodeUsesLogic(node *nativeplugin.Node) bool {
	if node == nil {
		return false
	}
	return node.Expr != "" || len(node.Spreads) > 0 || len(node.Events) > 0 || node.RefCallback != ""
}

func hookUsesLogic(hook nativeplugin.Hook) bool {
	return hook.EffectFunc() != "" || hook.InitExpr != "" || len(hook.Deps) > 0
}

// collectBreakpoints records every breakpoint a style (or one of its state or
// media patches) references.
func collectBreakpoints(style *nativeplugin.Style, declared map[string]float32, into map[string]float32) {
	if style == nil {
		return
	}
	for name, patch := range style.Media {
		if width, ok := declared[name]; ok {
			into[name] = width
		}
		collectBreakpoints(patch, declared, into)
	}
	for _, patch := range style.States {
		collectBreakpoints(patch, declared, into)
	}
}

func remapProps(props map[string]any, prefix string, deep bool) map[string]any {
	if len(props) == 0 {
		return nil
	}
	remapped := make(map[string]any, len(props))
	for name, value := range props {
		remapped[name] = remapPropValue(value, prefix, deep)
	}
	return remapped
}

func remapPropValue(value any, prefix string, deep bool) any {
	switch typed := value.(type) {
	case map[string]any:
		if id, ok := nodeReference(typed); ok {
			return map[string]any{"node": prefix + id}
		}
		copied := make(map[string]any, len(typed))
		for name, item := range typed {
			if deep {
				copied[name] = remapPropValue(item, prefix, true)
			} else {
				copied[name] = item
			}
		}
		return copied
	case []any:
		copied := make([]any, len(typed))
		for index, item := range typed {
			if deep {
				copied[index] = remapPropValue(item, prefix, true)
			} else {
				copied[index] = item
			}
		}
		return copied
	default:
		return value
	}
}

func nodeReference(value map[string]any) (string, bool) {
	if len(value) != 1 {
		return "", false
	}
	raw, ok := value["node"]
	if !ok {
		return "", false
	}
	id, ok := raw.(string)
	if !ok || strings.TrimSpace(id) == "" {
		return "", false
	}
	return id, true
}

func exprReference(value map[string]any) (string, bool) {
	if len(value) != 1 {
		return "", false
	}
	raw, ok := value["expr"]
	if !ok {
		return "", false
	}
	id, ok := raw.(string)
	if !ok || strings.TrimSpace(id) == "" {
		return "", false
	}
	return id, true
}

func cloneHooks(hooks []nativeplugin.Hook) []nativeplugin.Hook {
	if len(hooks) == 0 {
		return nil
	}
	copied := make([]nativeplugin.Hook, len(hooks))
	copy(copied, hooks)
	for index := range copied {
		copied[index].Deps = append([]string(nil), hooks[index].Deps...)
	}
	return copied
}

func cloneStringMap(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	copied := make(map[string]string, len(values))
	for key, value := range values {
		copied[key] = value
	}
	return copied
}

func sortedMapKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	// Small insertion sort keeps the helper dependency-free and deterministic.
	for index := 1; index < len(keys); index++ {
		for cursor := index; cursor > 0 && keys[cursor] < keys[cursor-1]; cursor-- {
			keys[cursor], keys[cursor-1] = keys[cursor-1], keys[cursor]
		}
	}
	return keys
}
