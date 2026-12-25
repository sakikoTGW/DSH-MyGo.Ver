package slotrender

import (
	"fmt"
	"strings"

	"dsh-mygo/internal/plugins/nativeplugin"
	"dsh-mygo/internal/ui/commandui"
	"dsh-mygo/internal/ui/contextmenus"
)

// The host primitive names the mapped menu/command nodes reference. This package
// only produces data: it neither registers these primitives nor validates their
// props. A host that renders the nodes registers the primitives itself.
const (
	// CommandMenuPrimitive is the host primitive a command candidate menu names.
	CommandMenuPrimitive = "Menu"
	// ContextMenuPrimitive is the host primitive a context menu names.
	ContextMenuPrimitive = "ContextMenu"
)

// MenuMapping is one IR menu/command node plus the runtime faces the IR cannot
// carry. The node is a KindComponent referencing a host primitive; only display
// data travels, never a closure.
type MenuMapping struct {
	// Node is the mapped menu node. For commands it references
	// CommandMenuPrimitive; for context menus ContextMenuPrimitive.
	Node *nativeplugin.Node
	// Gaps lists the behavior closures and other faces that have no IR data
	// form. They are reported, never silently dropped.
	Gaps []Gap
}

// Err returns a *GapError when the mapping dropped any behavior face.
func (m *MenuMapping) Err() error {
	if m == nil || len(m.Gaps) == 0 {
		return nil
	}
	return newGapError("Menu", m.Gaps)
}

// Items returns the mapped row objects (the node's "items" prop), for a host
// that wants the data without reading the node shape.
func (m *MenuMapping) Items() []any {
	if m == nil || m.Node == nil || m.Node.Props == nil {
		return nil
	}
	items, _ := m.Node.Props["items"].([]any)
	return items
}

// CommandMenuFrom synthesizes the command candidates of one registry (the
// official ctx.commandUi candidate pass) and maps them.
func CommandMenuFrom(registry *commandui.Registry, hosts []commandui.HostCommand, session commandui.Session) (*MenuMapping, error) {
	if registry == nil {
		return nil, fmt.Errorf("slotrender: CommandMenuFrom needs a commandui registry")
	}
	candidates, err := registry.Candidates(hosts, session)
	if err != nil {
		return nil, fmt.Errorf("slotrender: command candidates: %w", err)
	}
	return CommandMenu(candidates)
}

// CommandMenu maps command candidates into one IR menu node. The row order is
// the candidate order (host catalog rows first, then client contributions in
// registration order), and the label/description copy is the one Candidates
// resolved, so it follows the active locale snapshot.
func CommandMenu(candidates []commandui.Candidate) (*MenuMapping, error) {
	mapping := &MenuMapping{
		Node: &nativeplugin.Node{
			Kind:  nativeplugin.KindComponent,
			Ref:   CommandMenuPrimitive,
			Props: map[string]any{},
		},
	}
	items := make([]any, 0, len(candidates))
	for _, candidate := range candidates {
		row := map[string]any{
			"name":        candidate.Name,
			"label":       candidate.Label,
			"description": candidate.Description,
			"icon":        candidate.Icon,
			"host":        candidate.Host,
		}
		if candidate.Host {
			row["origin"] = "host"
		} else {
			row["origin"] = "client"
		}
		if kind := commandUIKind(candidate.UI); kind != "" {
			row["kind"] = kind
		}
		if kind := commandUIKind(candidate.Decoration); kind != "" {
			row["decoration"] = kind
		}
		items = append(items, row)
		if kind := commandUIKind(candidate.UI); kind != "" {
			mapping.Gaps = append(mapping.Gaps, Gap{
				Feature: GapCommandUI,
				Detail:  fmt.Sprintf("command %q has a %s behavior closure; IR has no handler id for it", candidate.Name, kind),
			})
		}
		if kind := commandUIKind(candidate.Decoration); kind != "" {
			mapping.Gaps = append(mapping.Gaps, Gap{
				Feature: GapCommandUI,
				Detail:  fmt.Sprintf("host command %q has a %s decoration closure; IR has no handler id for it", candidate.Name, kind),
			})
		}
	}
	mapping.Node.Props["items"] = items
	return mapping, mapping.Err()
}

// ContextMenuFrom maps the items one contextmenu scope currently has registered.
func ContextMenuFrom(registry *contextmenus.Registry, scope contextmenus.Scope) (*MenuMapping, error) {
	if registry == nil {
		return nil, fmt.Errorf("slotrender: ContextMenuFrom needs a contextmenus registry")
	}
	return ContextMenu(scope, registry.Items(scope))
}

// ContextMenu maps one scope's registered items into one IR menu node. Items
// keep registration order, submenus stay nested, and the copy is the one the
// registrant already localized.
func ContextMenu(scope contextmenus.Scope, items []contextmenus.Item) (*MenuMapping, error) {
	if strings.TrimSpace(string(scope)) == "" {
		return nil, fmt.Errorf("slotrender: ContextMenu needs a scope")
	}
	rows, gaps := menuItemRows(items, "items")
	mapping := &MenuMapping{
		Node: &nativeplugin.Node{
			Kind: nativeplugin.KindComponent,
			Ref:  ContextMenuPrimitive,
			Props: map[string]any{
				"scope": string(scope),
				"items": rows,
			},
		},
		Gaps: gaps,
	}
	return mapping, mapping.Err()
}

// menuItemRows maps one menu level. path names the item array for diagnostics.
func menuItemRows(items []contextmenus.Item, path string) ([]any, []Gap) {
	rows := make([]any, 0, len(items))
	gaps := make([]Gap, 0)
	for index, item := range items {
		at := fmt.Sprintf("%s[%d]", path, index)
		row := map[string]any{
			"id":              item.ID,
			"label":           item.Label,
			"icon":            item.IconKey,
			"disabled":        item.Disabled,
			"separatorBefore": item.SeparatorBefore,
		}
		if len(item.Submenu) > 0 {
			submenu, submenuGaps := menuItemRows(item.Submenu, at+".submenu")
			row["submenu"] = submenu
			gaps = append(gaps, submenuGaps...)
		}
		if item.Run != nil {
			gaps = append(gaps, Gap{
				Feature: GapMenuRun,
				Detail:  fmt.Sprintf("menu item %q at %s has a Run closure; IR has no handler id for it", item.ID, at),
			})
		}
		rows = append(rows, row)
	}
	return rows, gaps
}

func commandUIKind(ui commandui.CommandUiSpec) string {
	switch {
	case ui.PopupSelect != nil:
		return "popup-select"
	case ui.Action != nil:
		return "action"
	default:
		return ""
	}
}
