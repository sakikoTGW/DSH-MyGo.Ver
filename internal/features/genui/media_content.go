package genui

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type mediaTreeState struct {
	Open     map[string]*bool
	Selected string
}

func (s *mediaTreeState) branch(key string, initial bool) *bool {
	if s.Open == nil {
		s.Open = map[string]*bool{}
	}
	p := s.Open[key]
	if p == nil {
		p = new(bool)
		*p = initial
		s.Open[key] = p
	}
	return p
}
func mediaTreeRow(c *ui.Context, row ui.Element, depth int, selected bool, opts Options) ui.Element {
	s := opts.scale()
	return mediaFeedback(c, row.FillWidth().MinHeight(32*s).Padding(5*s, 8*s).
		PaddingStart((8+float32(depth)*20)*s).Gap(8*s).AlignItems(ui.Center), selected, opts)
}
func mediaDisclosure(c *ui.Context, row ui.Element, open *bool, opts Options) {
	s := opts.scale()
	if open == nil {
		ui.Box(c).Size(14*s, 14*s).Shrink(0).IgnoreInput(true)
		return
	}
	angle := float32(0)
	if *open {
		angle = 90
	}
	if !c.Preferences().ReduceMotion {
		angle = row.AnimateWith("media:disclosure", angle, 160*time.Millisecond, ui.EaseOut)
	}
	mediaIcon(c, "right", 14*s, c.Theme().TextMuted).Rotate(angle).Shrink(0)
}
func mediaFileTree(c *ui.Context, node Node, opts Options) ui.Element {
	s := opts.scale()
	root := basicsSurface(c, ui.Column(c).FillWidth().Padding(8*s), opts)
	state := ui.Local(root, "file-tree", func() mediaTreeState { return mediaTreeState{} })
	root.Children(func() {
		tree := ui.TreeBase(c)
		tree.Root.FillWidth().Gap(2 * s).Children(func() {
			var render func([]Node, string, string)
			render = func(items []Node, parent, parentPath string) {
				for i, item := range items {
					name := item.String("name")
					key := fmt.Sprintf("%s/%d:%s", parent, i, name)
					c.Key(key)
					children := item.Objects("children")
					dir := item.String("type") == "dir" || item.String("type") == "folder" || len(children) > 0
					var open *bool
					if dir {
						open = state.branch(key, true)
					}
					entry := tree.Item(open)
					row := mediaTreeRow(c, entry.Row.Selected(state.Selected == key), entry.Depth(), state.Selected == key, opts).Label(name).TextColor(c.Theme().Text)
					path := item.String("path")
					if path == "" {
						path = strings.TrimPrefix(parentPath+"/"+name, "/")
					}
					row.Tooltip(path).Children(func() {
						mediaDisclosure(c, row, open, opts)
						icon, color := "file", c.Theme().TextMuted
						if dir {
							icon, color = "folder", c.Theme().Accent
						}
						mediaIcon(c, icon, 16*s, color).Shrink(0)
						label := ui.Text(c, name).FontSize(13 * s).TextColor(c.Theme().Text).SingleLine().Grow(1).MinWidth(0).IgnoreInput(true)
						if dir {
							label.FontWeight(550)
						}
					})
					if row.Clicked() {
						state.Selected = key
						if dir {
							*open = !*open
						} else if opts.OnAction != nil {
							if action := item.String("action"); action != "" {
								opts.OnAction(Action{Kind: "action", ID: action, Value: map[string]any{"type": "file-tree", "name": name, "path": path}})
							} else if item.String("path") != "" {
								opts.OnAction(Action{Kind: "open-file", ID: path, Value: path})
							}
						}
					}
					entry.Group(func() { render(children, key, path) }).FillWidth().Gap(2 * s)
				}
			}
			render(node.Objects("items"), "", "")
		})
	})
	return root
}
func mediaBreadcrumb(c *ui.Context, node Node, opts Options) ui.Element {
	root := ui.ScrollHorizontal(c).FillWidth()
	root.Children(func() {
		ui.Row(c).Gap(8 * opts.scale()).AlignItems(ui.Center).Children(func() {
			items := node.Strings("items")
			for i, label := range items {
				if i > 0 {
					ui.Text(c, "/").TextColor(c.Theme().TextMuted)
				}
				color := c.Theme().TextMuted
				if i == len(items)-1 {
					color = c.Theme().Text
				}
				ui.Text(c, label).FontSize(12 * opts.scale()).TextColor(color).Selectable()
			}
		})
	})
	return root
}
func mediaJSON(c *ui.Context, node Node, opts Options) ui.Element {
	s := opts.scale()
	root := basicsSurface(c, ui.Column(c).FillWidth().Padding(8*s), opts)
	state := ui.Local(root, "json-tree", func() mediaTreeState { return mediaTreeState{} })
	copiedUntil := ui.Local(root, "json-copied", func() time.Time { return time.Time{} })
	root.Children(func() {
		ui.Scroll(c).FillWidth().MaxHeight(420 * s).Children(func() {
			tree := ui.TreeBase(c)
			tree.Root.FillWidth().Gap(s).Children(func() {
				var render func(string, any, string, int)
				render = func(label string, value any, path string, depth int) {
					c.Key(path)
					var open *bool
					title := label + mediaJSONText(value, false)
					switch v := value.(type) {
					case map[string]any:
						open = state.branch(path, depth == 0)
						title = fmt.Sprintf("%s{%d}", label, len(v))
					case []any:
						open = state.branch(path, depth == 0)
						title = fmt.Sprintf("%s[%d]", label, len(v))
					}
					entry := tree.Item(open)
					row := mediaTreeRow(c, entry.Row, depth, state.Selected == path, opts).
						MinHeight(28*s).Padding(3*s, 8*s).PaddingStart((8 + float32(depth)*20) * s).
						Label(title).Tooltip(title).ContextMenu(mediaJSONMenu(c, value, path))
					row.Children(func() {
						mediaDisclosure(c, row, open, opts)
						if text, ok := value.(string); ok {
							mediaJSONString(c, label, text, path, opts).Grow(1).MinWidth(0)
						} else {
							ink := c.Theme().Text
							encoded := strings.TrimPrefix(title, label)
							if open != nil {
								ink = c.Theme().TextMuted
							} else {
								switch value.(type) {
								case bool:
									ink = c.Theme().Accent
								case nil:
									ink = c.Theme().TextMuted
								default:
									ink = c.Theme().Warning
								}
							}
							ui.RichText(c, ui.Span{Text: label, Color: c.Theme().Text}, ui.Span{Text: encoded, Color: ink}).
								Font("Consolas").FontSize(13 * s).SingleLine().Grow(1).MinWidth(0).IgnoreInput(true)
						}
						if depth == 0 {
							text, icon := "复制 JSON", "copy"
							if c.Now().Before(*copiedUntil) {
								text, icon = "已复制", "check"
								c.After(copiedUntil.Sub(c.Now()))
							}
							if mediaButton(c, icon, text, "复制 JSON", "ghost", opts).Clicked() {
								c.Services().WriteClipboard(mediaJSONText(node.Any("value"), true))
								*copiedUntil = c.Now().Add(1600 * time.Millisecond)
							}
						}
					})
					if row.Clicked() {
						state.Selected = path
						if open != nil {
							*open = !*open
						}
					}
					entry.Group(func() {
						switch v := value.(type) {
						case map[string]any:
							keys := make([]string, 0, len(v))
							for k := range v {
								keys = append(keys, k)
							}
							sort.Strings(keys)
							for _, k := range keys {
								render(k+": ", v[k], mediaJSONPath(path, k), depth+1)
							}
						case []any:
							for i, v := range v {
								render(fmt.Sprintf("%d: ", i), v, fmt.Sprintf("%s[%d]", path, i), depth+1)
							}
						}
					}).FillWidth().Gap(s)
				}
				render("", node.Any("value"), "$", 0)
			})
		})
	})
	return root
}

func mediaJSONMenu(c *ui.Context, value any, path string) func(*ui.Menu) {
	return func(m *ui.Menu) {
		if m.Item("复制值").Chosen() {
			text, ok := value.(string)
			if !ok {
				text = mediaJSONText(value, false)
			}
			c.Services().WriteClipboard(text)
		}
		if m.Item("复制 JSON").Chosen() {
			c.Services().WriteClipboard(mediaJSONText(value, false))
		}
		if m.Item("复制格式化 JSON").Chosen() {
			c.Services().WriteClipboard(mediaJSONText(value, true))
		}
		if m.Item("复制路径").Chosen() {
			c.Services().WriteClipboard(path)
		}
	}
}

func mediaJSONString(c *ui.Context, label, value, path string, opts Options) ui.Element {
	root := ui.Column(c).FillWidth().Gap(3).Label("JSON字符串 " + path)
	state := ui.Local(root, "raw:"+value, func() struct {
		Expanded bool
		Editor   editor.State
	} {
		return struct {
			Expanded bool
			Editor   editor.State
		}{Editor: editor.State{
			Buffer: editor.NewBuffer(value), ReadOnly: true, NoScrollPastEnd: true,
			LineNumbers: editor.LineNumbersOff, Label: "JSON原始字符串 " + path,
			Font: ui.Font{Size: 12.5 * opts.scale()},
		}}
	})
	root.Children(func() {
		if state.Expanded {
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				ui.Text(c, label).FontSize(12.5 * opts.scale())
				ui.Box(c).Grow(1)
				wrapLabel := "自动换行"
				if state.Editor.SoftWrap {
					wrapLabel = "关闭换行"
				}
				if controlsButtonLook(c, wrapLabel, "ghost").Label("JSON字符串换行 " + path).Clicked() {
					state.Editor.SoftWrap = !state.Editor.SoftWrap
				}
				if controlsButtonLook(c, "收起", "ghost").Label("收起JSON字符串 " + path).Clicked() {
					state.Expanded = false
				}
			})
			_, viewportHeight := c.Size()
			height := min(viewportHeight*.6, float32(max(3, strings.Count(value, "\n")+1))*18*opts.scale()+12)
			editor.View(c, &state.Editor).FillWidth().Height(height).ContextMenu(mediaJSONMenu(c, value, path))
			return
		}
		encoded := label + mediaJSONText(value, false)
		size := 13 * opts.scale()
		width := max(40, mediaContainerWidth(c, root)-8)
		_, height := c.MeasureText(width, ui.Span{Text: encoded, Font: "Consolas", Size: size})
		_, lineHeight := c.MeasureText(0, ui.Span{Text: "M", Font: "Consolas", Size: size})
		ui.RichText(c, ui.Span{Text: label, Color: c.Theme().Text}, ui.Span{Text: mediaJSONText(value, false), Color: c.Theme().Success}).
			FillWidth().Font("Consolas").FontSize(size).MaxLines(3).Selectable().Tooltip(encoded).Label("JSON字符串预览 " + path).ContextMenu(mediaJSONMenu(c, value, path))
		if height > 3*lineHeight+.1 {
			if controlsButtonLook(c, "展开字符串", "ghost").Label("展开JSON字符串 " + path).Clicked() {
				state.Expanded = true
			}
		}
	})
	return root
}
func mediaJSONText(value any, pretty bool) string {
	var data []byte
	var err error
	if pretty {
		data, err = json.MarshalIndent(value, "", "  ")
	} else {
		data, err = json.Marshal(value)
	}
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(data)
}
func mediaJSONPath(parent, key string) string {
	for i, ch := range key {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' || ch == '$' || (i > 0 && ch >= '0' && ch <= '9')) {
			return parent + "[" + mediaJSONText(key, false) + "]"
		}
	}
	if key == "" {
		return parent + "[\"\"]"
	}
	return parent + "." + key
}
func mediaCode(c *ui.Context, node Node, opts Options) ui.Element {
	root := ui.Column(c).FillWidth().Gap(5).Radius(6).Border(1, c.Theme().Border).Clip()
	code := node.String("code")
	lang := node.String("lang")
	state := ui.Local(root, "code:"+lang+":"+code, func() editor.State {
		buffer := editor.NewBuffer(code)
		buffer.SetLanguage(genuiHighlightLanguage(lang))
		return editor.State{Buffer: buffer, ReadOnly: true, SoftWrap: true, NoScrollPastEnd: true, KeepScrollbars: true, NoActiveLine: true, LineNumbers: editor.LineNumbersOff, Label: lang + "代码", Font: ui.Font{Size: 13 * opts.scale()}}
	})
	root.Children(func() {
		ui.Row(c).FillWidth().Padding(6, 8).Gap(8).Children(func() {
			ui.Text(c, lang).FontSize(11).TextColor(c.Theme().TextMuted)
			ui.Box(c).Grow(1)
			wrapLabel := "自动换行"
			if state.SoftWrap {
				wrapLabel = "关闭换行"
			}
			if ui.Button(c, wrapLabel).Label("代码换行").Clicked() {
				state.SoftWrap = !state.SoftWrap
			}
			if ui.Button(c, "复制代码").Clicked() {
				c.Services().WriteClipboard(code)
			}
		})
		height := float32(min(18, max(3, strings.Count(code, "\n")+1)))*20*opts.scale() + 12
		editor.View(c, state).FillWidth().Height(height)
	})
	return root
}
func mediaDiff(c *ui.Context, node Node, opts Options) ui.Element {
	root := ui.Column(c).FillWidth().Gap(8)
	presentation := ui.Local(root, "diff-presentation", func() struct {
		Signature         string
		Rows              []mediaDiffRow
		Wrapped, Expanded bool
	} {
		return struct {
			Signature         string
			Rows              []mediaDiffRow
			Wrapped, Expanded bool
		}{}
	})
	changes := node.Objects("diffs")
	signature := mediaJSONText(node.Any("diffs"), false)
	if presentation.Signature != signature {
		presentation.Signature = signature
		presentation.Rows = mediaDiffRows(changes)
	}
	rows := presentation.Rows
	root.Children(func() {
		ui.Row(c).FillWidth().Gap(8).Wrap().Children(func() {
			ui.Box(c).Grow(1)
			label := "自动换行"
			if presentation.Wrapped {
				label = "关闭换行"
			}
			if ui.Button(c, label).Label("差异换行").Clicked() {
				presentation.Wrapped = !presentation.Wrapped
			}
			if ui.Button(c, "复制差异").Clicked() {
				c.Services().WriteClipboard(mediaDiffText(rows))
			}
		})
		if len(rows) > 16 && !presentation.Expanded {
			renderRows := func(entries []mediaDiffRow, key string) {
				c.Key(key)
				ui.ScrollHorizontal(c).FillWidth().Children(func() {
					ui.Column(c).FillWidth().Gap(0).Children(func() {
						for _, row := range entries {
							color, background, prefix := c.Theme().Text, ui.Color{}, "  "
							switch row.Kind {
							case "add":
								color, background, prefix = c.Theme().Success, c.Theme().Success.Alpha(.10), "+ "
							case "del":
								color, background, prefix = c.Theme().Danger, c.Theme().Danger.Alpha(.10), "− "
							case "path", "gap":
								color, prefix = c.Theme().TextMuted, ""
							}
							size := 12 * opts.scale()
							spans := []ui.Span{{Text: prefix + row.Text}}
							if row.SourceLine >= 0 && row.ChangeIndex < len(changes) {
								change := changes[row.ChangeIndex]
								source := change.String("newText")
								if row.UseOld {
									source = change.String("oldText")
								}
								if syntax := genuiHighlightSpans(c, root, source, change.String("path"), row.SourceLine, size); len(syntax) > 0 {
									spans = append([]ui.Span{{Text: prefix}}, syntax...)
								}
							}
							line := ui.RichText(c, spans...).Font("Consolas").FontSize(size).Padding(3, 8).TextColor(color).Background(background).PreserveSpaces().Selectable().Label(fmt.Sprintf("差异代码 %d %s %d", row.ChangeIndex, row.Kind, row.SourceLine))
							if presentation.Wrapped {
								line.FillWidth().Wrap()
							} else {
								line.SingleLine()
							}
						}
					})
				})
			}
			renderRows(rows[:8], "diff-head")
			if ui.Button(c, fmt.Sprintf("展开中间 %d 行", len(rows)-16)).Label("展开全部差异").Clicked() {
				presentation.Expanded = true
			}
			renderRows(rows[len(rows)-8:], "diff-tail")
			return
		}
		for i, change := range changes {
			c.Key(i)
			panel := ui.Column(c).FillWidth().Gap(4).Border(1, c.Theme().Border).Radius(6).Clip()
			oldText, newText, path := change.String("oldText"), change.String("newText"), change.String("path")
			state := ui.Local(panel, "diff:"+path+"\x00"+oldText+"\x00"+newText, func() editor.DiffState {
				old, next := editor.NewBuffer(oldText), editor.NewBuffer(newText)
				language := genuiHighlightLanguageFor(path)
				old.SetLanguage(language)
				next.SetLanguage(language)
				return editor.DiffState{Old: old, New: next, Layout: editor.DiffUnified, Indicators: editor.DiffClassic, KeepScrollbars: true, Font: ui.Font{Size: 12 * opts.scale()}}
			})
			state.Wrap = presentation.Wrapped
			panel.Children(func() {
				ui.Row(c).FillWidth().Padding(6, 8).Gap(8).Wrap().Children(func() {
					ui.Text(c, path).FontSize(12)
					ui.Box(c).Grow(1)
					label := "并排"
					if state.Layout == editor.DiffSplit {
						label = "合并"
					}
					if ui.Button(c, label).Clicked() {
						if state.Layout == editor.DiffSplit {
							state.Layout = editor.DiffUnified
						} else {
							state.Layout = editor.DiffSplit
						}
					}
				})
				count := strings.Count(oldText, "\n") + strings.Count(newText, "\n") + 2
				editor.DiffView(c, state).FillWidth().Height(float32(min(40, max(4, count)))*20*opts.scale() + 12)
			})
		}
		if len(rows) > 16 && ui.Button(c, "收起中间行").Label("收起全部差异").Clicked() {
			presentation.Expanded = false
		}
	})
	return root
}
