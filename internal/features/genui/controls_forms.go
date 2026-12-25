package genui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

func controlsChoices(c *ui.Context, node Node, opts Options) ui.Element {
	root := controlsRoot(c, node, opts)
	key := controlsKey(root, node)
	group := node.String("group")
	if group != "" {
		key = group
	}
	multi := controlsMulti(node)
	selected := ui.Local(root, "choices-selected", func() []string { return nil })
	if opts.State != nil {
		*selected = controlsStrings(opts.State.value(key, nil))
	}
	// A spec update cannot submit a removed or newly disabled option.
	labels := controlsOptionLabels(node)
	*selected = slices.DeleteFunc(slices.Clone(*selected), func(v string) bool { return !slices.Contains(labels, v) })
	limit := len(labels)
	if n, ok := node.Number("max"); ok {
		limit = min(limit, max(1, int(n)))
	}
	if !multi {
		limit = 1
	}
	if len(*selected) > limit {
		*selected = (*selected)[:limit]
	}
	sent := ui.Local(root, "choices-sent", func() bool { return false })
	locked := controlsLocked(node, opts)
	choose := func(label string, checked bool) {
		if locked || controlsDisabled(node, opts) {
			return
		}
		next := slices.Clone(*selected)
		if !multi {
			next = []string{label}
		} else if checked {
			if slices.Contains(next, label) || len(next) >= limit {
				return
			}
			next = append(next, label)
		} else {
			next = slices.DeleteFunc(next, func(v string) bool { return v == label })
		}
		*selected, *sent = next, false
		if !multi && group != "" {
			value := ""
			if len(next) > 0 {
				value = next[0]
			}
			controlsSet(opts, key, value)
		} else {
			controlsSet(opts, key, slices.Clone(next))
		}
	}
	root.Children(func() {
		title := node.String("title")
		if title == "" {
			title = "选择"
		}
		ui.Text(c, title).FontSize(14 * opts.scale()).FontWeight(650)
		if prompt := node.String("prompt"); prompt != "" {
			ui.Text(c, prompt).FontSize(13 * opts.scale())
		}
		ui.Column(c).FillWidth().Gap(6 * opts.scale()).Children(func() {
			for i, item := range controlsRecords(node) {
				label := item.String("label")
				active := slices.Contains(*selected, label)
				fill, edge := c.Theme().Surface, ui.Transparent
				if active {
					fill, edge = c.Theme().Accent.Alpha(.07), c.Theme().Accent.Alpha(.45)
				}
				ui.Column(c).FillWidth().Padding(12).Gap(6).Radius(10).Background(fill).Border(1, edge).Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						if multi {
							checked := ui.Local(root, fmt.Sprintf("choice:%d", i), func() bool { return false })
							*checked = active
							ui.Checkbox(c, checked, label).Grow(1).Disabled(locked || item.Bool("disabled") || (!active && len(*selected) >= limit)).OnChange(func() { choose(label, *checked) })
						} else {
							value := ui.Local(root, "choice-single", func() string { return "" })
							*value = ""
							if len(*selected) > 0 {
								*value = (*selected)[0]
							}
							ui.Radio(c, value, label, label).Grow(1).Disabled(locked || item.Bool("disabled")).OnChange(func() { choose(label, true) })
						}
						if item.Bool("recommended") {
							ui.Badge(c, "推荐").AlignSelf(ui.Center).TextColor(c.Theme().Accent)
						}
					})
					hint := item.String("hint")
					if item.Bool("disabled") {
						hint = item.String("reason")
					}
					if hint != "" {
						ui.Text(c, hint).FontSize(12 * opts.scale()).TextColor(c.Theme().TextMuted)
					}
					if meta := item.String("meta"); meta != "" {
						ui.Text(c, meta).FontSize(12 * opts.scale()).TextColor(c.Theme().TextMuted)
					}
				})
			}
		})
		if group == "" && node.String("submit") != "" {
			controlsButtonLook(c, node.String("submit"), "primary").AlignSelf(ui.Start).Disabled(len(*selected) == 0 || strings.TrimSpace(node.String("action")) == "" || opts.OnAction == nil).OnClick(func() {
				if len(*selected) == 0 {
					return
				}
				mode := "single"
				if multi {
					mode = "multi"
				}
				question := node.String("prompt")
				if question == "" {
					question = node.String("title")
				}
				controlsSend(opts, node, "submit", map[string]any{"question": question, "selected": slices.Clone(*selected), "mode": mode})
				*sent = true
			})
		}
		if *sent {
			ui.Text(c, "已提交").FontSize(12 * opts.scale()).TextColor(c.Theme().Success).Role(ui.RoleStatus)
		} else if multi {
			ui.Text(c, fmt.Sprintf("已选择 %d / %d", len(*selected), limit)).FontSize(12 * opts.scale()).TextColor(c.Theme().TextMuted)
		}
	})
	return root
}

type controlsSubmitState struct {
	answers, fields, form map[string]any
	scope                 []controlsMember
	total, answered       int
	local                 bool
}

func controlsResolveSubmit(node Node, opts Options) controlsSubmitState {
	answers, fields, form, visible := controlsCollected(opts)
	resolved := controlsSubmitState{answers: answers, fields: fields, form: form}
	known := map[string]bool{}
	ordered := []string{}
	for _, member := range controlsRegistryOf(opts).members {
		if !known[member.key] {
			ordered = append(ordered, member.key)
		}
		known[member.key] = true
	}
	groups := node.Strings("groups")
	explicit := node.Any("groups") != nil
	if explicit {
		ordered = groups
	}
	for _, key := range ordered {
		member, exists := visible[key]
		if !exists {
			if explicit && !known[key] {
				resolved.total++
			}
			continue // false when conditions do not count as missing answers
		}
		_, filled := form[key]
		if !explicit && !filled {
			continue
		}
		resolved.scope = append(resolved.scope, member)
		resolved.total++
		if filled {
			resolved.answered++
		}
	}
	allRadio, gradable := len(resolved.scope) > 0, false
	for _, member := range resolved.scope {
		if member.kind != "radio" {
			allRadio = false
		}
		if controlsCorrect(member.node) != "" {
			gradable = true
		}
	}
	inScope := map[string]bool{}
	for _, member := range resolved.scope {
		inScope[member.key] = true
	}
	outOfScope := false
	for key := range form {
		if !inScope[key] {
			outOfScope = true
		}
	}
	canSend := strings.TrimSpace(node.String("action")) != "" && opts.OnAction != nil
	resolved.local = allRadio && gradable && resolved.total == len(resolved.scope) && (!outOfScope || !canSend)
	return resolved
}

func controlsCorrect(node Node) string {
	labels := controlsOptionLabels(node)
	if node.Type == "choices" {
		labels = nil
		for _, item := range controlsRecords(node) {
			labels = append(labels, item.String("label"))
		}
	}
	if n, ok := node.Number("answer"); ok && n >= 0 && n < float64(len(labels)) && n == float64(int(n)) {
		return labels[int(n)]
	}
	if label := node.String("answer"); slices.Contains(labels, label) {
		return label
	}
	return ""
}

func controlsSubmit(c *ui.Context, node Node, opts Options) ui.Element {
	root := controlsRoot(c, node, opts)
	resolved := controlsResolveSubmit(node, opts)
	locked := opts.State != nil && opts.State.value(controlsLockedKey, false) == true
	root.Children(func() {
		if locked {
			graded, score := 0, 0
			for _, member := range resolved.scope {
				correct := controlsCorrect(member.node)
				if member.kind != "radio" || correct == "" {
					continue
				}
				graded++
				if resolved.answers[member.key] == correct {
					score++
				}
			}
			ui.Text(c, fmt.Sprintf("得分 %d / %d", score, graded)).FontSize(18 * opts.scale()).FontWeight(600)
			for _, member := range resolved.scope {
				if member.kind != "radio" {
					continue
				}
				label := member.node.String("label")
				if label == "" {
					label = member.node.String("prompt")
				}
				if label == "" {
					label = member.node.String("title")
				}
				if label == "" {
					label = member.key
				}
				answer, _ := resolved.answers[member.key].(string)
				correct := controlsCorrect(member.node)
				text := label + "：" + answer
				tone := c.Theme().Text
				if correct != "" {
					if answer == correct {
						text += " ✓"
						tone = c.Theme().Success
					} else {
						text += " ✗ · 正确答案：" + correct
						tone = c.Theme().Danger
					}
				}
				ui.Text(c, text).FontSize(13 * opts.scale()).TextColor(tone)
				if explanation := member.node.String("explanation"); explanation != "" {
					ui.Text(c, explanation).FontSize(12 * opts.scale()).TextColor(c.Theme().TextMuted)
				}
			}
			controlsButtonLook(c, "重新作答", "").AlignSelf(ui.Start).OnClick(func() {
				for _, member := range controlsRegistryOf(opts).members {
					if member.kind != "field" {
						delete(opts.State.values, member.key)
					}
				}
				controlsSet(opts, controlsLockedKey, false)
				if action := strings.TrimSpace(node.String("resetAction")); action != "" && opts.OnAction != nil {
					groups := node.Strings("groups")
					if node.Any("groups") == nil {
						for _, member := range resolved.scope {
							groups = append(groups, member.key)
						}
					}
					_, _, form, _ := controlsCollected(opts)
					opts.OnAction(Action{Kind: "submit", ID: node.String("resetAction"), Value: map[string]any{"type": "submit-reset", "groups": groups}, Form: form})
				}
			})
			return
		}
		ready := resolved.answered > 0 && resolved.answered >= resolved.total && (resolved.local || (opts.OnAction != nil && strings.TrimSpace(node.String("action")) != ""))
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			controlsButtonLook(c, node.String("label"), "primary").Disabled(!ready).OnClick(func() {
				current := controlsResolveSubmit(node, opts)
				if current.answered == 0 || current.answered < current.total {
					return
				}
				if current.local {
					controlsSet(opts, controlsLockedKey, true)
					return
				}
				payload := map[string]any{"type": "submit", "answers": current.answers, "total": current.total, "answered": current.answered}
				if len(current.fields) > 0 {
					payload["fields"] = current.fields
				}
				controlsSend(opts, node, "submit", payload)
			})
			if resolved.total > 0 && resolved.answered < resolved.total {
				ui.Text(c, fmt.Sprintf("已填写 %d / %d", resolved.answered, resolved.total)).FontSize(12 * opts.scale()).TextColor(c.Theme().TextMuted)
			}
		})
	})
	return root
}
