package genui

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
)

// supported is the plugin's full vocabulary: the 65 types of
// omdsh-dev/dsh-genui SKILL.md «组件词汇». A surface naming any other type is
// rejected as a whole, so a typo never renders a half tree.
var supported = map[string]bool{
	// 布局
	"text": true, "row": true, "col": true, "grid": true, "card": true,
	"carousel": true, "divider": true, "spacer": true, "arrow": true, "hero": true,
	// 展示
	"stat": true, "badge": true, "progress": true, "list": true, "table": true,
	"keyvalue": true, "avatar": true, "image": true, "image-group": true,
	"compare": true, "audio": true, "video": true, "timeline": true, "schedule": true,
	"gantt": true, "file-tree": true, "breadcrumb": true, "diff": true, "json": true,
	"code": true, "callout": true, "steps": true, "icon": true, "blocks": true,
	// 图表
	"chart": true, "plot": true, "echart": true, "map": true,
	// 交互
	"button": true, "input": true, "select": true, "date-picker": true,
	"segmented-control": true, "checkbox": true, "radio": true, "switch": true,
	"slider": true, "textarea": true, "editor": true, "choices": true, "submit": true,
	"tabs": true, "accordion": true, "popover": true, "copy": true, "link": true,
	// 高级
	"svg": true, "visual": true, "mermaid": true, "diagram": true, "scene3d": true,
	"quiz": true, "entity-card": true,
	// 社交
	"x-post": true, "linkedin-post": true,
}

// Action is one control event the surface reports to the host: the control's
// id, its field value and the surface-level submit that carried it.
type Action struct {
	Kind  string // "change", "submit", "quiz", "copy-link"
	ID    string
	Value any
	Form  map[string]any
}

// State keeps a surface's interactive values across frames: checkbox/radio
// selections, text drafts, tab and accordion choices, quiz answers.
type State struct {
	values map[string]any
	open   map[string]bool
}

// NewState creates the per-surface interactive state the host keeps alive for
// as long as the answer is on screen.
func NewState() *State {
	return &State{values: map[string]any{}, open: map[string]bool{}}
}

func (s *State) value(key string, fallback any) any {
	if s == nil {
		return fallback
	}
	if value, ok := s.values[key]; ok {
		return value
	}
	return fallback
}

func (s *State) set(key string, value any) {
	if s == nil {
		return
	}
	s.values[key] = value
}

func (s *State) isOpen(key string, fallback bool) bool {
	if s == nil {
		return fallback
	}
	if open, ok := s.open[key]; ok {
		return open
	}
	return fallback
}

// Options carries the per-surface settings and the host callbacks.
type Options struct {
	// State survives frames; nil renders the surface read-only.
	State *State
	// OnAction reports explicit actions. Local controls still work with State.
	OnAction func(Action)
	// Disabled is inherited from an enclosing node's enableWhen condition.
	Disabled bool
	// HTML supplies the real isolated browser document required by visual.
	// Other components are rendered by MyGo. Desktop hosts provide an embedded
	// WebView; browser hosts provide an iframe with sandbox="allow-scripts".
	HTML func(*ui.Context, Node) ui.Element
	// Mermaid runs the official engine in a hidden browser and returns SVG for
	// native MyGo drawing. Browser builds supply a bundled default renderer.
	Mermaid func(context.Context, MermaidRequest) (MermaidResult, error)
	// MediaURL resolves model-authored relative media references in the host.
	MediaURL func(string) string
	// Scale multiplies spacing and type sizes for a narrow host (0 means 1).
	Scale float32
	// basics follows the surface container and native ancestor layout.
	basics basicsScope
}

func (o Options) mediaURL(source string) string {
	if o.MediaURL != nil {
		return o.MediaURL(source)
	}
	return source
}

func (o Options) scale() float32 {
	if o.Scale <= 0 {
		return 1
	}
	return o.Scale
}

// Render draws one surface: an optional title row, then each component.
func Render(c *ui.Context, spec Spec, opts Options) ui.Element {
	spec = ResolveComputedState(spec, opts.State)
	controlsPrepare(spec.Items, opts)
	gap := float32(16)
	if spec.Gap != nil {
		gap = float32(max(0, min(96, *spec.Gap)))
	}
	hostTheme := c.Theme()
	theme := designTheme(hostTheme).WithPreferences(ui.Preferences{HighContrast: c.Preferences().HighContrast})
	root := ui.Themed(c, theme).FillWidth().Gap(gap * opts.scale()).Background(ui.Transparent)
	// A light conversation already supplies the content surface. Only a dark
	// host needs an opaque inset to keep these scoped light controls readable.
	if hostTheme.Dark {
		root.Padding(16 * opts.scale()).Radius(14 * opts.scale()).Background(theme.Background)
	}
	opts.basics.surface = root
	root.Children(func() {
		if title := strings.TrimSpace(spec.Title); title != "" {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(13 * opts.scale()).TextColor(c.Theme().TextMuted)
			})
		}
		for _, node := range spec.Items {
			nodeView(c, node, opts)
		}
	})
	return root
}

// nodeView applies the shared visibility and enablement rules before dispatch.
func nodeView(c *ui.Context, node Node, opts Options) ui.Element {
	if !conditionMatches(node.Any("when"), opts.State) {
		return ui.Box(c).Height(0)
	}
	if !conditionMatches(node.Any("enableWhen"), opts.State) {
		opts.Disabled = true
	}
	if opts.Disabled {
		box := ui.Column(c).Disabled(true)
		box.Children(func() {
			nodeBodyView(c, node, opts)
			if reason := node.String("disabledReason"); reason != "" {
				ui.Text(c, reason).Wrap().TextColor(c.Theme().TextMuted)
			}
		})
		return box
	}
	return nodeBodyView(c, node, opts)
}

func nodeBodyView(c *ui.Context, node Node, opts Options) ui.Element {
	if element, ok := controlsView(c, node, opts); ok {
		return element
	}
	if element, ok := dataView(c, node, opts); ok {
		return element
	}
	if element, ok := mediaView(c, node, opts); ok {
		return element
	}
	if element, ok := advancedView(c, node, opts); ok {
		return element
	}
	switch node.Type {
	// 布局
	case "text":
		return textView(c, node, opts)
	case "row":
		return rowView(c, node, opts)
	case "col":
		return colView(c, node, opts)
	case "grid":
		return gridView(c, node, opts)
	case "card":
		return cardView(c, node, opts)
	case "divider":
		return dividerView(c, node, opts)
	case "spacer":
		return spacerView(c, node, opts)
	case "arrow":
		return arrowView(c, node, opts)
	case "hero":
		return heroView(c, node, opts)
	// 展示
	case "stat":
		return statView(c, node, opts)
	case "badge":
		return badgeView(c, node, opts)
	case "progress":
		return progressView(c, node, opts)
	case "list":
		return listView(c, node, opts)
	case "keyvalue":
		return keyValueView(c, node, opts)
	case "callout":
		return calloutView(c, node, opts)
	case "steps":
		return stepsView(c, node, opts)
	case "timeline":
		return timelineView(c, node, opts)
	case "blocks":
		return blocksView(c, node, opts)
	case "avatar":
		return avatarView(c, node, opts)
	case "icon":
		return iconView(c, node, opts)
	}
	return ui.Text(c, "不支持的组件："+node.Type).TextColor(c.Theme().Danger)
}

// spread applies the shared text scale and color to one text node.
func spread(c *ui.Context, node Node, opts Options) string {
	size := node.String("size")
	if size == "" {
		size = "body"
	}
	return size
}

// toneColor maps the author tone vocabulary to the theme.
func toneColor(c *ui.Context, tone string) ui.Color {
	switch tone {
	case "success":
		return c.Theme().Success
	case "warning", "warn":
		return c.Theme().Warning
	case "danger", "error":
		return c.Theme().Danger
	case "accent", "info":
		return c.Theme().Accent
	default:
		return c.Theme().Text
	}
}

// fill is the tinted background behind one tone.
func toneFill(c *ui.Context, tone string) ui.Color {
	color := toneColor(c, tone)
	return color.Alpha(.10)
}
