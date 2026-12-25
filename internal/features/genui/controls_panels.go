package genui

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func controlsTabs(c *ui.Context, node Node, opts Options) ui.Element {
	root := controlsRoot(c, node, opts)
	key := controlsKey(root, node) + ":tab"
	selected := controlsLocal(root, opts, key, 0)
	tabs := node.Objects("tabs")
	labels := make([]string, len(tabs))
	for i, tab := range tabs {
		labels[i] = tab.String("label")
	}
	if *selected < 0 || *selected >= len(tabs) {
		*selected = 0
	}
	root.Children(func() {
		parts := ui.TabsBase(c, selected, len(labels))
		parts.List.AlignSelf(ui.Start).Padding(4).Gap(4).Radius(12).
			Background(c.Theme().Text.Alpha(.045)).Disabled(len(tabs) == 0).
			OnChange(func() { controlsSet(opts, key, *selected) }).Children(func() {
			for i, label := range labels {
				tab := parts.Tab(i).Padding(7, 13).Radius(9).FontSize(13)
				fill, ink := ui.Transparent, c.Theme().TextMuted
				if i == *selected {
					fill, ink = c.Theme().Surface, c.Theme().Text
					tab.Shadow(0, 1, 4, 0, ui.RGBA(32, 51, 78, .10)).FontWeight(600)
				} else if tab.Hovered() {
					fill = c.Theme().Surface.Alpha(.55)
				}
				designFeedback(c, tab).Background(tab.AnimateColor("genui:tab", fill, ui.Animation{Duration: 160 * time.Millisecond, NonMotion: true})).TextColor(ink).
					Children(func() { ui.Text(c, label).SingleLine() })
			}
		})
		if len(tabs) > 0 {
			ui.Column(c).Key(fmt.Sprintf("panel:%d", *selected)).FillWidth().Gap(8 * opts.scale()).
				Transition(ui.ElementTransition{Duration: 160 * time.Millisecond, Enter: &ui.Motion{Y: 4}}).Children(func() {
				for _, child := range controlsChildren(tabs[*selected]) {
					nodeView(c, child, opts)
				}
			})
		}
	})
	return root
}

func controlsAccordion(c *ui.Context, node Node, opts Options) ui.Element {
	root := controlsRoot(c, node, opts)
	key := controlsKey(root, node) + ":accordion"
	selected := controlsLocal(root, opts, key, 0)
	items := controlsRecords(node)
	if *selected >= len(items) {
		*selected = -1
	}
	root.Children(func() {
		ui.Accordion(c, func() {
			for i, item := range items {
				open := ui.Local(root, fmt.Sprintf("section:%d", i), func() bool { return false })
				*open = *selected == i
				ui.AccordionItem(c, item.String("title"), open, func() {
					for _, child := range controlsChildren(item) {
						nodeView(c, child, opts)
					}
				}).OnChange(func() {
					*selected = -1
					if *open {
						*selected = i
					}
					controlsSet(opts, key, *selected)
				})
			}
		}).FillWidth()
	})
	return root
}

func controlsDatePicker(c *ui.Context, node Node, opts Options) ui.Element {
	root := controlsRoot(c, node, opts)
	key := controlsKey(root, node)
	fallback, _ := controlsDefault(node)
	initial, _ := fallback.(string)
	value := controlsLocal(root, opts, key, initial)
	start := ui.Local(root, "date-start", func() string { return "" })
	end := ui.Local(root, "date-end", func() string { return "" })
	errorText := ui.Local(root, "date-error", func() string { return "" })
	rangeMode := node.String("mode") == "range"
	lastValue := ui.Local(root, "date-synced", func() string { return "\x00" })
	if *lastValue != *value {
		if *value != "" && !controlsDateValid(*value, node) {
			*value = ""
			controlsSet(opts, key, "")
		}
		parts := strings.Split(*value, "/")
		*start, *end = parts[0], ""
		if len(parts) > 1 {
			*end = parts[1]
		}
		*lastValue = *value
	}
	// Streaming constraint updates invalidate the submission even while a
	// partially filled range remains visible for correction.
	if *value != "" && !controlsDateValid(*value, node) {
		*value = ""
		controlsSet(opts, key, "")
		*errorText = "日期不在允许范围内"
	}
	update := func() {
		*errorText = ""
		text := *start
		if rangeMode {
			text = ""
			if *start != "" && *end != "" {
				text = *start + "/" + *end
				if *start > *end {
					*errorText = "开始日期不能晚于结束日期"
				}
			}
		}
		if text != "" && !controlsDateValid(text, node) {
			text = ""
			if *errorText == "" {
				*errorText = "日期不在允许范围内"
			}
		}
		*value, *lastValue = text, text
		controlsSet(opts, key, text)
	}
	root.Children(func() {
		controlsLabel(c, node, opts)
		ui.Row(c).FillWidth().Gap(8).Wrap().Children(func() {
			parts := []*string{start}
			if rangeMode {
				parts = append(parts, end)
			}
			for i, part := range parts {
				name := controlsNamed(node, "日期")
				if rangeMode {
					if i == 0 {
						name += " 开始"
					} else {
						name += " 结束"
					}
				}
				ui.Row(c).Key(fmt.Sprintf("date:%d", i)).Gap(4).AlignItems(ui.Center).Children(func() {
					label := *part
					if label == "" {
						label = "选择日期"
					}
					trigger := controlsButtonLook(c, "", "").Label(name).Children(func() {
						basicsGlyph(c, "Calendar", 16*opts.scale(), c.Theme().TextMuted)
						ui.Text(c, label).FontSize(13 * opts.scale()).FontFeatures("tnum")
					})
					open := ui.Local(root, fmt.Sprintf("calendar-open:%d", i), func() bool { return false })
					day := ui.Local(root, fmt.Sprintf("calendar-day:%d", i), func() time.Time {
						if parsed, ok := controlsISO(*part); ok {
							return parsed
						}
						if parsed, ok := controlsISO(node.String("min")); ok {
							return parsed
						}
						return c.Now()
					})
					trigger.OnClick(func() {
						*open = !*open
						if date, ok := controlsISO(*part); ok {
							*day = date
						}
					})
					panel := ui.PopoverBase(c, trigger, open, func(panel ui.Element) {
						_, windowHeight := c.Size()
						footerHeight := float32(0)
						if *part != "" {
							footerHeight = 42
						}
						designFloating(c, panel.Column()).Padding(10).Gap(8).AttachEdgeMargin(12).Children(func() {
							ui.Scroll(c).MaxHeight(max(48, windowHeight-44-footerHeight)).Children(func() {
								ui.Calendar(c, day).Browse().AutoFocus().OnChange(func() {
									date := day.Format("2006-01-02")
									check := Node{Fields: map[string]any{"min": node.String("min"), "max": node.String("max")}}
									if !controlsDateValid(date, check) {
										*errorText = "日期不在允许范围内"
										return
									}
									*part = date
									*open = false
									update()
									trigger.Focus()
								})
							})
							if *part != "" {
								controlsButtonLook(c, "清除日期", "ghost").Label(name + " 清除").AlignSelf(ui.End).OnClick(func() {
									*part, *open = "", false
									update()
									trigger.Focus()
								})
							}
						})
					})
					if panel.Valid() && panel.Dismissed() && !panel.PressedOutside() {
						trigger.Focus()
					}
				})
			}
		})
		if *errorText != "" {
			ui.Text(c, *errorText).FontSize(12 * opts.scale()).TextColor(c.Theme().Danger)
		}
	})
	return root
}

func controlsPopover(c *ui.Context, node Node, opts Options) ui.Element {
	root := controlsRoot(c, node, opts)
	open := ui.Local(root, "popover-open", func() bool { return false })
	pinned := ui.Local(root, "popover-pinned", func() bool { return false })
	suppressed := ui.Local(root, "popover-suppressed", func() bool { return false })
	if !*open {
		*pinned = false
	}
	root.Children(func() {
		trigger := controlsButtonLook(c, node.String("label"), "").AlignSelf(ui.Start)
		trigger.OnClick(func() {
			if node.String("trigger") == "hover" {
				*pinned = !*pinned
				*open = *pinned
				*suppressed = !*open
			} else {
				*open = !*open
			}
		})
		if !trigger.Hovered() {
			*suppressed = false
		}
		if node.String("trigger") == "hover" && trigger.Hovered() && !*suppressed && !controlsDisabled(node, opts) {
			*open = true
		}
		panelView := func(panel ui.Element) {
			windowWidth, _ := c.Size()
			designFloating(c, panel.Column()).Padding(16).
				Width(min(360*opts.scale(), max(1, windowWidth-24))).AttachEdgeMargin(12).Gap(6)
			switch node.String("placement") {
			case "bottom":
				panel.Margin(6, 0, 0, 0)
			case "left":
				panel.AttachTo(trigger, ui.AnchorStart, ui.AnchorEnd).MarginEnd(6)
			case "right":
				panel.AttachTo(trigger, ui.AnchorEnd, ui.AnchorStart).MarginStart(6)
			default:
				panel.AttachTo(trigger, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, 6, 0)
			}
			panel.Children(func() {
				ui.Scroll(c).MaxWidth(336 * opts.scale()).MaxHeight(360 * opts.scale()).Children(func() {
					ui.Text(c, node.String("content")).FontSize(13 * opts.scale()).Wrap()
				})
				controlsButtonLook(c, "关闭", "ghost").AlignSelf(ui.End).Label("关闭 " + node.String("label")).OnClick(func() {
					*open, *pinned, *suppressed = false, false, true
				})
			})
		}
		var panel ui.Element
		if node.String("trigger") == "hover" && !*pinned {
			panel = ui.PopoverBaseHover(c, trigger, open, 180*time.Millisecond, panelView)
		} else {
			panel = ui.PopoverBase(c, trigger, open, panelView)
		}
		if panel.Valid() && panel.Dismissed() {
			*suppressed = true
		}
	})
	return root
}

func controlsCopy(c *ui.Context, node Node, opts Options) ui.Element {
	root := controlsRoot(c, node, opts)
	copied := ui.Local(root, "copy-at", func() time.Time { return time.Time{} })
	expanded := ui.Local(root, "copy-expanded", func() bool { return false })
	text := node.String("text")
	canExpand := true
	if n, ok := node.Number("previewLines"); ok {
		lines := min(30, max(0, int(n)))
		canExpand = lines == 0 || strings.Count(strings.ReplaceAll(text, "\r\n", "\n"), "\n")+1 > lines
	}
	services := c.Services()
	root.Children(func() {
		ui.Row(c).Gap(6).Children(func() {
			label := node.String("label")
			if label == "" {
				label = "复制"
			}
			if !copied.IsZero() && c.Now().Sub(*copied) < 1500*time.Millisecond {
				label = "已复制"
				c.After(1500*time.Millisecond - c.Now().Sub(*copied))
			}
			controlsButtonLook(c, label, "").OnClick(func() { services.WriteClipboard(text); *copied = c.Now() })
			if node.Bool("expandable") && canExpand {
				label := "查看文本"
				if *expanded {
					label = "收起文本"
				}
				controlsButtonLook(c, label, "ghost").OnClick(func() { *expanded = !*expanded })
			}
		})
		if node.Bool("expandable") {
			lines := 0
			if n, ok := node.Number("previewLines"); ok {
				lines = min(30, max(0, int(n)))
			}
			preview := text
			if !*expanded {
				if lines == 0 {
					preview = ""
				} else {
					parts := strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")
					preview = strings.Join(parts[:min(lines, len(parts))], "\n")
				}
			}
			if preview != "" {
				ui.Text(c, preview).Selectable().FillWidth().FontSize(13 * opts.scale()).Padding(12).Radius(10).Background(c.Theme().Surface)
			}
		}
	})
	return root
}

func controlsLink(c *ui.Context, node Node, opts Options) ui.Element {
	href := node.String("href")
	if href == "" || !ui.SafeToOpen(href) {
		return ui.Text(c, node.String("label")).FontSize(13 * opts.scale())
	}
	// Link owns native keyboard activation, focus and Services.OpenURL, and
	// never emits a model action for navigation.
	return ui.Link(c, node.String("label"), href).FontSize(13 * opts.scale()).Disabled(controlsDisabled(node, opts))
}
