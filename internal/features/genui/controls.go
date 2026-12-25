package genui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// controlsView draws all eighteen interactive types using MyGo's native UI.
// Unknown types are left to the other native renderers, never a web fallback.
func controlsView(c *ui.Context, node Node, opts Options) (ui.Element, bool) {
	switch node.Type {
	case "button":
		return controlsButton(c, node, opts), true
	case "input", "textarea", "editor":
		return controlsText(c, node, opts), true
	case "select":
		return controlsSelect(c, node, opts), true
	case "segmented-control":
		return controlsSegmented(c, node, opts), true
	case "checkbox":
		return controlsCheckbox(c, node, opts), true
	case "radio":
		return controlsRadio(c, node, opts), true
	case "switch":
		return controlsSwitch(c, node, opts), true
	case "slider":
		return controlsSlider(c, node, opts), true
	case "choices":
		return controlsChoices(c, node, opts), true
	case "submit":
		return controlsSubmit(c, node, opts), true
	case "tabs":
		return controlsTabs(c, node, opts), true
	case "accordion":
		return controlsAccordion(c, node, opts), true
	case "date-picker":
		return controlsDatePicker(c, node, opts), true
	case "popover":
		return controlsPopover(c, node, opts), true
	case "copy":
		return controlsCopy(c, node, opts), true
	case "link":
		return controlsLink(c, node, opts), true
	default:
		return ui.Element{}, false
	}
}

func controlsRoot(c *ui.Context, node Node, opts Options) ui.Element {
	if id := node.String("id"); id != "" {
		c.Key(controlsPrivate + node.Type + ":" + id)
	}
	return ui.Column(c).FillWidth().Gap(8 * opts.scale()).Disabled(controlsDisabled(node, opts))
}

func controlsLabel(c *ui.Context, node Node, opts Options) ui.Element {
	if label := node.String("label"); label != "" {
		return ui.Text(c, label).FontSize(13 * opts.scale()).FontWeight(550).TextColor(c.Theme().Text)
	}
	return ui.Element{}
}

func controlsNamed(node Node, fallback string) string {
	if label := node.String("label"); label != "" {
		return label
	}
	if label := node.String("placeholder"); label != "" {
		return label
	}
	if id := node.String("id"); id != "" {
		return id
	}
	return fallback
}

func controlsButtonLook(c *ui.Context, label, tone string) ui.Element {
	button := ui.Button(c, label).MinHeight(34).Padding(7, 14).Gap(7).
		FontSize(13).FontWeight(550).Radius(10).Border(0, ui.Transparent)
	return designButtonFace(c, button, tone)
}

func controlsButton(c *ui.Context, node Node, opts Options) ui.Element {
	label := node.String("label")
	if node.String("icon") != "" {
		label = ""
	}
	button := controlsButtonLook(c, label, node.String("tone")).AlignSelf(ui.Start).Label(node.String("label"))
	if icon := node.String("icon"); icon != "" {
		color := c.Theme().Text
		switch node.String("tone") {
		case "primary":
			color = c.Theme().AccentText
		case "danger":
			color = c.Theme().Danger
		case "success":
			color = c.Theme().Success
		}
		button.Label(node.String("label")).Children(func() {
			basicsGlyph(c, icon, 16*opts.scale(), color)
			ui.Text(c, node.String("label")).FontSize(13 * opts.scale()).Wrap()
		})
	}
	button.Disabled(controlsDisabled(node, opts) || opts.OnAction == nil || strings.TrimSpace(node.String("action")) == "")
	if node.Bool("full") {
		button.FillWidth()
	}
	if node.Bool("small") {
		button.FontSize(12*opts.scale()).Padding(4*opts.scale(), 9*opts.scale())
	}
	if icon := node.String("icon"); icon != "" {
		button.Tooltip(icon)
	}
	button.OnClick(func() {
		controlsSend(opts, node, "change", map[string]any{"type": "button", "label": node.String("label")})
	})
	return button
}

func controlsText(c *ui.Context, node Node, opts Options) ui.Element {
	root := controlsRoot(c, node, opts)
	key := controlsKey(root, node)
	secret := node.Type == "input" && node.String("inputType") == "password"
	fallback := node.String("value")
	if secret {
		fallback = ""
	}
	value := controlsLocal(root, opts, key, fallback)
	if secret {
		// Password drafts stay in the native field's lifetime, outside State,
		// submit and durable values. Only its explicit action can expose it.
		value = ui.Local(root, "password-draft", func() string { return "" })
	}
	lastSent := ui.Local(root, "last-sent", func() string { return *value })
	send := func(submit bool) {
		if node.Type == "editor" || (node.String("inputType") == "number" && strings.TrimSpace(*value) != "" && !controlsNumberValid(*value)) {
			return
		}
		payload := map[string]any{"type": node.Type, "value": *value}
		if id := node.String("id"); id != "" {
			payload["id"] = id
		}
		if submit {
			payload["submit"] = true
		}
		if opts.OnAction != nil && strings.TrimSpace(node.String("action")) != "" && !controlsDisabled(node, opts) {
			*lastSent = *value
			controlsSend(opts, node, "change", payload)
		}
	}
	root.Children(func() {
		var label ui.Element
		if node.Type == "editor" {
			copied := ui.Local(root, "editor-copy-at", func() time.Time { return time.Time{} })
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				label = controlsLabel(c, node, opts).Grow(1)
				copyLabel := "复制正文"
				if !copied.IsZero() && c.Now().Sub(*copied) < 1500*time.Millisecond {
					copyLabel = "已复制"
					c.After(1500*time.Millisecond - c.Now().Sub(*copied))
				}
				controlsButtonLook(c, copyLabel, "ghost").Label("复制正文").OnClick(func() {
					c.Services().WriteClipboard(*value)
					*copied = c.Now()
				})
			})
		} else {
			label = controlsLabel(c, node, opts)
		}
		if node.Type == "input" && node.String("inputType") == "color" {
			*value = controlsHex(*value)
			color := ui.Local(root, "color", func() ui.Color { return ui.Hex(*value) })
			*color = ui.Hex(*value)
			ui.ColorPicker(c, color).Label(controlsNamed(node, "颜色")).LabelledBy(label).OnChange(func() {
				*value = fmt.Sprintf("#%02x%02x%02x", color.R, color.G, color.B)
				controlsSet(opts, key, *value)
				send(false)
			})
			ui.Text(c, *value).FontSize(12 * opts.scale()).TextColor(c.Theme().TextMuted)
			return
		}
		var field ui.Element
		if node.Type == "input" {
			field = ui.TextInput(c, value).Height(38 * opts.scale())
			if secret {
				field.Password()
			}
			switch node.String("inputType") {
			case "email":
				field.Keyboard(ui.KeyboardEmail)
			case "number":
				field.Keyboard(ui.KeyboardDecimal)
			}
		} else {
			rows := 4.0
			if n, ok := node.Number("rows"); ok {
				rows = min(40, max(1, n))
			}
			field = ui.TextArea(c, value).Height(float32(rows*20+20) * opts.scale())
		}
		field = designField(c, field)
		field.FillWidth().FontSize(14 * opts.scale()).Label(controlsNamed(node, node.Type)).LabelledBy(label).Placeholder(node.String("placeholder"))
		field.OnChange(func() {
			if !secret {
				controlsSet(opts, key, *value)
			}
		})
		field.OnSubmit(func() { send(true) })
		if node.Type == "textarea" {
			field.OnTextKey(func(k ui.TextKey) bool {
				if k.Key != ui.KeyEnter || k.Mods&(ui.Ctrl|ui.Super) == 0 {
					return false
				}
				*value = k.Text()
				controlsSet(opts, key, *value)
				send(true)
				return true
			})
		}
		if field.FocusLeft() && *value != *lastSent {
			send(false)
		}
		if node.String("inputType") == "number" && strings.TrimSpace(*value) != "" && !controlsNumberValid(*value) {
			field.Error("请输入有效数字")
			ui.Text(c, "请输入有效数字").FontSize(12 * opts.scale()).TextColor(c.Theme().Danger)
		}
	})
	return root
}

func controlsSelect(c *ui.Context, node Node, opts Options) ui.Element {
	root := controlsRoot(c, node, opts)
	key := controlsKey(root, node)
	fallback, _ := controlsDefault(node)
	initial, _ := fallback.(string)
	value := controlsLocal(root, opts, key, initial)
	options := node.Strings("options")
	if !slices.Contains(options, *value) {
		*value = ""
	}
	root.Children(func() {
		label := controlsLabel(c, node, opts)
		// The base API keeps an honest unselected placeholder; the first option
		// is never silently registered as an answer.
		selectParts := ui.SelectBase(c, value)
		designField(c, selectParts.Trigger).FillWidth().MinHeight(38*opts.scale()).Padding(8, 12).
			Label(controlsNamed(node, "选择")).LabelledBy(label).Disabled(len(options) == 0).Children(func() {
			label := *value
			if label == "" {
				label = "请选择…"
			}
			ui.Text(c, label).FontSize(13 * opts.scale()).Grow(1)
			basicsGlyph(c, "ChevronDown", 16*opts.scale(), c.Theme().TextMuted)
		})
		selectParts.Trigger.OnChange(func() {
			controlsSet(opts, key, *value)
			payload := map[string]any{"type": "select", "value": *value}
			if id := node.String("id"); id != "" {
				payload["id"] = id
			}
			controlsSend(opts, node, "change", payload)
		})
		selectParts.Popup(func(panel ui.Element) {
			designFloating(c, panel).Padding(5)
			ui.Scroll(c).FillWidth().MaxHeight(260 * opts.scale()).Children(func() {
				for _, option := range options {
					item := selectParts.Item(option).FillWidth().Padding(7, 10).Radius(4)
					if item.Highlighted() {
						item.Background(c.Theme().Accent.Alpha(.15))
					}
					item.Children(func() { ui.Text(c, option).FontSize(13 * opts.scale()) })
				}
			})
		})
	})
	return root
}

func controlsSegmented(c *ui.Context, node Node, opts Options) ui.Element {
	root := controlsRoot(c, node, opts)
	key := controlsKey(root, node)
	fallback := node.String("value")
	value := controlsLocal(root, opts, key, fallback)
	options := node.Strings("options")
	selected := ui.Local(root, "segment", func() int { return -1 })
	*selected = slices.Index(options, *value)
	root.Children(func() {
		label := controlsLabel(c, node, opts)
		parts := ui.SegmentedBase(c, selected, len(options))
		parts.Track.AlignSelf(ui.Start).Padding(4).Gap(4).Radius(12).
			Background(c.Theme().Text.Alpha(.045)).Label(controlsNamed(node, "选项")).LabelledBy(label).Disabled(len(options) == 0).
			Children(func() {
				for i, option := range options {
					segment := parts.Segment(i).Padding(7, 13).Radius(9).FontSize(13)
					fill, ink := ui.Transparent, c.Theme().TextMuted
					if i == *selected {
						fill, ink = c.Theme().Surface, c.Theme().Text
						segment.Shadow(0, 1, 4, 0, ui.RGBA(32, 51, 78, .10)).FontWeight(600)
					} else if segment.Hovered() {
						fill = c.Theme().Accent.Alpha(.07)
					}
					designFeedback(c, segment).Background(designColor(c, segment, "genui:segment", fill)).TextColor(ink).
						Children(func() { ui.Text(c, option).SingleLine() })
				}
			}).OnChange(func() {
			if *selected < 0 || *selected >= len(options) {
				return
			}
			*value = options[*selected]
			controlsSet(opts, key, *value)
			payload := map[string]any{"type": "segmented-control", "value": *value}
			if id := node.String("id"); id != "" {
				payload["id"] = id
			}
			controlsSend(opts, node, "change", payload)
		})
	})
	return root
}

func controlsCheckbox(c *ui.Context, node Node, opts Options) ui.Element {
	root := controlsRoot(c, node, opts)
	key := controlsKey(root, node)
	checked := controlsLocal(root, opts, key, node.Bool("checked"))
	group := node.String("group")
	label := node.String("label")
	identity := CheckboxIdentity(node)
	if group != "" {
		*checked = slices.Contains(controlsStrings(opts.State.value(group, nil)), identity)
	}
	root.Children(func() {
		ui.Checkbox(c, checked, label).Disabled(controlsLocked(node, opts)).OnChange(func() {
			if group != "" {
				values := controlsStrings(opts.State.value(group, nil))
				values = slices.DeleteFunc(values, func(v string) bool { return v == identity })
				if *checked {
					values = append(values, identity)
				}
				controlsSet(opts, group, values)
				return
			}
			controlsSet(opts, key, *checked)
			controlsSend(opts, node, "change", map[string]any{"type": "checkbox", "checked": *checked})
		})
	})
	return root
}

func controlsRadio(c *ui.Context, node Node, opts Options) ui.Element {
	root := controlsRoot(c, node, opts)
	key := controlsKey(root, node)
	if group := node.String("group"); group != "" {
		key = group
	}
	fallback, _ := controlsDefault(node)
	initial, _ := fallback.(string)
	value := controlsLocal(root, opts, key, initial)
	if node.String("group") != "" && opts.State.value(key, nil) == nil {
		*value = initial
	}
	options := node.Strings("options")
	if !slices.Contains(options, *value) {
		*value = ""
	}
	root.Children(func() {
		label := controlsLabel(c, node, opts)
		ui.RadioGroup(c, func() {
			for _, option := range options {
				ui.Radio(c, value, option, option).Disabled(controlsLocked(node, opts)).OnChange(func() {
					controlsSet(opts, key, *value)
					if node.String("group") == "" {
						controlsSend(opts, node, "change", map[string]any{"type": "radio", "value": *value})
					}
				})
			}
		}).Gap(6 * opts.scale()).Label(controlsNamed(node, "单选")).LabelledBy(label)
	})
	return root
}

func controlsSwitch(c *ui.Context, node Node, opts Options) ui.Element {
	root := controlsRoot(c, node, opts)
	key := controlsKey(root, node)
	value := controlsLocal(root, opts, key, node.Bool("checked"))
	root.Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			label := ui.Text(c, node.String("label")).FontSize(13 * opts.scale()).Grow(1)
			ui.Switch(c, value).Label(controlsNamed(node, "开关")).LabelledBy(label).OnChange(func() {
				controlsSet(opts, key, *value)
				controlsSend(opts, node, "change", map[string]any{"type": "switch", "checked": *value})
			})
		})
	})
	return root
}

func controlsSlider(c *ui.Context, node Node, opts Options) ui.Element {
	root := controlsRoot(c, node, opts)
	key := controlsKey(root, node)
	lo, hi, step := controlsSliderRange(node)
	fallback, _ := controlsDefault(node)
	initial, _ := fallback.(string)
	text := controlsLocal(root, opts, key, initial)
	value := ui.Local(root, "slider-value", func() float64 { return lo })
	if v, err := strconv.ParseFloat(*text, 64); err == nil {
		*value = controlsStep(v, lo, hi, step)
	}
	*text = controlsNumericString(*value)
	root.Children(func() {
		var label ui.Element
		ui.Row(c).Gap(10).AlignItems(ui.Baseline).Children(func() {
			label = controlsLabel(c, node, opts)
			ui.Text(c, *text).FontSize(13 * opts.scale()).FontWeight(550).FontFeatures("tnum").TextColor(c.Theme().Accent)
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			slider := ui.Slider(c, value, lo, hi).Step(step).Grow(1).MinWidth(80).Label(controlsNamed(node, "滑块")).LabelledBy(label).Disabled(lo == hi)
			designSliderInput(c, slider, value, lo, hi, step, func() {
				*value = controlsStep(*value, lo, hi, step)
				*text = controlsNumericString(*value)
				controlsSet(opts, key, *text)
				payload := map[string]any{"type": "slider", "value": *value}
				if id := node.String("id"); id != "" {
					payload["id"] = id
				}
				controlsSend(opts, node, "change", payload)
			})
		})
	})
	return root
}
