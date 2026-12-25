package genui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
)

type dataTableRow struct {
	cells        []any
	index        int
	group        bool
	visibleIndex int
}
type dataTableState struct {
	filter                                string
	sortCol, sortDir, page, pageSize      int
	selected, collapsed, expanded         map[int]bool
	width                                 float32
	copied                                string
	searchOpen, focusSearch, focusOptions bool
}

func dataTableRows(node Node, needle string, col, dir int, collapsed map[int]bool) []dataTableRow {
	node = dataTableBound(node)
	columns := node.Strings("columns")
	types := node.Strings("types")
	filterCol := -1
	if n, ok := node.Number("filterColumn"); ok {
		filterCol = int(n)
	}
	needle = strings.ToLower(strings.TrimSpace(needle))
	sections := [][]dataTableRow{{}}
	visibleIndex := 0
	for i, raw := range dataArray(node.Any("rows")) {
		cells := dataArray(raw)
		group := len(types) > 0 && types[0] == "group" && len(cells) > 0 && strings.TrimSpace(dataTableText(cells[0])) != ""
		for j, v := range cells {
			if j > 0 && strings.TrimSpace(dataTableText(v)) != "" {
				group = false
			}
		}
		match := needle == ""
		for j, v := range cells {
			if (filterCol < 0 || filterCol == j) && strings.Contains(strings.ToLower(dataTableText(v)), needle) {
				match = true
			}
		}
		if !match {
			continue
		}
		row := dataTableRow{cells: cells, index: i, group: group, visibleIndex: visibleIndex}
		visibleIndex++
		if group {
			sections = append(sections, []dataTableRow{row})
		} else {
			sections[len(sections)-1] = append(sections[len(sections)-1], row)
		}
	}
	out := []dataTableRow{}
	for _, section := range sections {
		if len(section) == 0 {
			continue
		}
		header := section[0].group
		start := 0
		if header {
			start = 1
			out = append(out, section[0])
			if collapsed[section[0].index] {
				continue
			}
		}
		rows := section[start:]
		if col >= 0 && col < len(columns) && dir != 0 {
			sort.SliceStable(rows, func(i, j int) bool {
				a, b := dataTableCell(rows[i].cells, col), dataTableCell(rows[j].cells, col)
				an, aok := dataTableNumber(a)
				bn, bok := dataTableNumber(b)
				if aok && bok && an != bn {
					return (an < bn) == (dir > 0)
				}
				if aok != bok {
					return aok == (dir > 0)
				}
				return (strings.Compare(dataTableText(a), dataTableText(b)) * dir) < 0
			})
		}
		out = append(out, rows...)
	}
	return out
}
func dataTableCell(row []any, col int) any {
	if col >= 0 && col < len(row) {
		return row[col]
	}
	return nil
}
func dataTableCSV(node Node) string {
	node = dataTableBound(node)
	rows := []string{}
	for _, raw := range dataArray(node.Any("rows")) {
		cells := dataArray(raw)
		row := make([]string, len(cells))
		for j, cell := range cells {
			text := dataTableText(cell)
			if strings.ContainsAny(text, "\",\n") {
				text = "\"" + strings.ReplaceAll(text, "\"", "\"\"") + "\""
			}
			row[j] = text
		}
		rows = append(rows, strings.Join(row, ","))
	}
	return strings.Join(rows, "\n")
}
func dataTableMarkdown(node Node) string {
	node = dataTableBound(node)
	escape := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "\n", " ") }
	var b strings.Builder
	write := func(row []string) {
		b.WriteString("| ")
		for j, v := range row {
			if j > 0 {
				b.WriteString(" | ")
			}
			b.WriteString(escape(v))
		}
		b.WriteString(" |\n")
	}
	cols := node.Strings("columns")
	write(cols)
	separator := make([]string, len(cols))
	for i := range separator {
		separator[i] = "---"
	}
	write(separator)
	for _, raw := range dataArray(node.Any("rows")) {
		cells := dataArray(raw)
		row := make([]string, len(cols))
		for j := range row {
			row[j] = dataTableText(dataTableCell(cells, j))
		}
		write(row)
	}
	return strings.TrimSuffix(b.String(), "\n")
}
func dataTable(c *ui.Context, node Node, opts Options) ui.Element {
	node = dataTableBound(node)
	root := dataRoot(c, node).Gap(8)
	st := ui.Local(root, "table", func() dataTableState {
		return dataTableState{sortCol: -1, pageSize: 10, selected: map[int]bool{}, collapsed: map[int]bool{}, expanded: map[int]bool{}}
	})
	columns := node.Strings("columns")
	types := node.Strings("types")
	details := dataArray(node.Any("details"))
	hasDetails := false
	for _, raw := range details {
		hasDetails = hasDetails || len(dataArray(raw)) > 0
	}
	needle := st.filter
	if id := node.String("filter"); id != "" {
		needle = dataBound(opts, id)
	}
	sortCol, sortDir := st.sortCol, st.sortDir
	if sortDir == 0 {
		for j, col := range columns {
			if col == dataBound(opts, node.String("sortField")) {
				sortCol, sortDir = j, 1
			}
		}
	}
	rows := dataTableRows(node, needle, sortCol, sortDir, st.collapsed)
	allRows := dataTableRows(node, needle, -1, 0, nil)
	numericColumns := dataTableNumeric(allRows, len(columns))
	widths, tableWidth := dataTableWidths(c, node, allRows, opts)
	if hasDetails {
		tableWidth += 36
	}
	if st.width > 0 && st.width < tableWidth {
		minimums := make([]float32, len(widths))
		compactWidth := tableWidth
		for j, col := range columns {
			w, _ := c.MeasureText(0, ui.Span{Text: col, Size: 13 * opts.scale()})
			minimums[j] = max(48*opts.scale(), w+26)
			if !node.Bool("wrap") {
				for _, row := range allRows {
					if row.group {
						continue
					}
					for _, line := range strings.Split(dataTableText(dataTableCell(row.cells, j)), "\n") {
						w, _ := c.MeasureText(0, ui.Span{Text: line, Size: 13 * opts.scale()})
						minimums[j] = max(minimums[j], w+24)
					}
				}
			}
			if node.Bool("total") && j > 0 && numericColumns[j] {
				sum := 0.0
				for _, row := range allRows {
					if n, ok := dataTableNumber(dataTableCell(row.cells, j)); ok && !row.group {
						sum += n
					}
				}
				w, _ := c.MeasureText(0, ui.Span{Text: dataFmt(sum), Size: 13 * opts.scale()})
				minimums[j] = max(minimums[j], w+24)
			}
			if j < len(types) && (types[j] == "bar" || types[j] == "ring" || types[j] == "spark") {
				minimums[j] = max(minimums[j], 96*opts.scale())
			}
			minimums[j] = min(widths[j], minimums[j])
			compactWidth -= widths[j] - minimums[j]
		}
		if compactWidth <= st.width && compactWidth < tableWidth {
			fraction := (st.width - compactWidth) / (tableWidth - compactWidth)
			for j := range widths {
				widths[j] = minimums[j] + (widths[j]-minimums[j])*fraction
			}
			tableWidth = st.width
		}
	}
	if len(widths) > 0 && st.width > tableWidth {
		extra := (st.width - tableWidth) / float32(len(widths))
		for j := range widths {
			widths[j] += extra
		}
		tableWidth = st.width
	}
	root.Draw(func(_ *ui.Painter, r ui.Rect) {
		if abs32(st.width-r.W) > .1 {
			st.width = r.W
			c.AnimationFrame()
		}
	})
	pages := max(1, (len(rows)+st.pageSize-1)/st.pageSize)
	st.page = min(max(0, st.page), pages-1)
	first, last := st.page*st.pageSize, min((st.page+1)*st.pageSize, len(rows))
	copyTable := func(markdown bool) {
		if markdown {
			c.WriteClipboard(dataTableMarkdown(node))
			st.copied = "已复制 Markdown"
		} else {
			c.WriteClipboard(dataTableCSV(node))
			st.copied = "已复制 CSV"
		}
	}
	closeSearch := func() {
		st.searchOpen, st.focusSearch, st.focusOptions = false, false, true
		st.filter, st.page, st.copied = "", 0, ""
	}
	root.Children(func() {
		dataTitle(c, node, opts)
		if node.String("filter") == "" && st.searchOpen {
			ui.Row(c).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
				field := ui.TextInput(c, &st.filter).Label("筛选表格").Placeholder("搜索表格…").FontSize(13 * opts.scale()).Height(34 * opts.scale()).Grow(1).Basis(0).Disabled(opts.Disabled).
					OnChange(func() { st.page = 0; st.copied = "" }).
					OnTextKey(func(key ui.TextKey) bool {
						if key.Key == ui.KeyEscape && key.Mods == 0 {
							closeSearch()
							return true
						}
						return false
					})
				if st.focusSearch {
					field.Focus()
					st.focusSearch = false
				}
				controlsButtonLook(c, "收起", "ghost").Label("收起表格搜索").Tooltip("清空并收起搜索").Disabled(opts.Disabled).OnClick(closeSearch)
			})
		}
		overflow := st.width > 0 && tableWidth > st.width+.5
		viewport := ui.ScrollHorizontal(c).FillWidth().Scrollbars(true).KeepScrollbars(true).Focusable().Label("表格横向滚动")
		if overflow {
			viewport.Padding(0, 0, 12*opts.scale())
		}
		viewport.Children(func() {
			ui.Column(c).Width(tableWidth).Gap(0).Children(func() {
				ui.Row(c).FillWidth().Padding(0, 4).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Width(40)
					for j, col := range columns {
						j := j
						header := controlsButtonLook(c, "", "ghost").Label("排序 "+col).Width(widths[j]).Padding(6, 6).Gap(6).Justify(ui.Start).Disabled(opts.Disabled).OnClick(func() {
							if st.sortCol != j || st.sortDir == 0 {
								st.sortCol, st.sortDir = j, 1
							} else if st.sortDir == 1 {
								st.sortDir = -1
							} else {
								st.sortDir = 0
							}
							st.page = 0
						})
						if numericColumns[j] {
							header.Justify(ui.End)
						}
						header.Children(func() {
							color := c.Theme().TextMuted
							if sortCol == j && sortDir != 0 {
								color = c.Theme().Accent
							}
							basicsInlineLabel(c, col, 13*opts.scale(), color, opts).NoWrap()
							if sortCol == j && sortDir != 0 {
								ui.Box(c).Size(8, 12).Draw(func(p *ui.Painter, r ui.Rect) {
									y, tip := r.Y+8, r.Y+4
									if sortDir < 0 {
										y, tip = tip, y
									}
									p.StrokePolyline([][2]float32{{r.X + 1, y}, {r.X + 4, tip}, {r.X + 7, y}}, 1.5, color)
								})
							}
						})
					}
					if hasDetails {
						ui.Box(c).Width(36)
					}
				})
				for _, row := range rows[first:last] {
					row := row
					if row.group {
						label := dataTableText(dataTableCell(row.cells, 0))
						accessible := "▾ " + label
						if st.collapsed[row.index] {
							accessible = "▸ " + label
						}
						controlsButtonLook(c, "", "ghost").Label(accessible).FillWidth().Justify(ui.Start).OnClick(func() { st.collapsed[row.index] = !st.collapsed[row.index] }).Disabled(opts.Disabled).Children(func() {
							ui.Box(c).Size(12, 16).Draw(func(p *ui.Painter, r ui.Rect) {
								pts := [][2]float32{{r.X + 2, r.Y + 6}, {r.X + 6, r.Y + 10}, {r.X + 10, r.Y + 6}}
								if st.collapsed[row.index] {
									pts = [][2]float32{{r.X + 4, r.Y + 4}, {r.X + 8, r.Y + 8}, {r.X + 4, r.Y + 12}}
								}
								p.StrokePolyline(pts, 1.5, p.Theme().TextMuted)
							})
							basicsInline(c, label, 13*opts.scale(), c.Theme().Text, opts)
						})
						continue
					}
					line := ui.Row(c).FillWidth().MinHeight(40*opts.scale()).Padding(2, 4).AlignItems(ui.Center).Gap(0)
					fill := ui.Transparent
					if row.visibleIndex%2 == 1 {
						fill = c.Theme().Background.Alpha(.65)
					}
					if st.selected[row.index] {
						fill = c.Theme().Accent.Alpha(.10)
					}
					line.Background(fill).Radius(6).Children(func() {
						selected := st.selected[row.index]
						ui.Checkbox(c, &selected, "").Label(fmt.Sprintf("选择第 %d 行", row.index+1)).Width(40).Disabled(opts.Disabled).OnChange(func() {
							if selected {
								st.selected[row.index] = true
							} else {
								delete(st.selected, row.index)
							}
						})
						for j := range columns {
							j := j
							cell := dataTableCell(row.cells, j)
							kind := ""
							if j < len(types) {
								kind = types[j]
							}
							cellBox := ui.Column(c).Width(widths[j]).Padding(6, 6)
							if numericColumns[j] || kind == "num" {
								cellBox.AlignItems(ui.End)
							}
							cellBox.Children(func() { dataTableCellView(c, cell, kind, row.visibleIndex, node.Bool("wrap"), opts) })
						}
						if hasDetails {
							if row.index < len(details) && len(dataArray(details[row.index])) > 0 {
								label := "展开详情"
								if st.expanded[row.index] {
									label = "收起详情"
								}
								controlsButtonLook(c, "", "ghost").Label(fmt.Sprintf("%s %d", label, row.index+1)).Tooltip(label).Width(36).Padding(8).Disabled(opts.Disabled).OnClick(func() { st.expanded[row.index] = !st.expanded[row.index] }).Children(func() {
									ui.Box(c).Size(12, 16).Draw(func(p *ui.Painter, r ui.Rect) {
										pts := [][2]float32{{r.X + 4, r.Y + 4}, {r.X + 8, r.Y + 8}, {r.X + 4, r.Y + 12}}
										if st.expanded[row.index] {
											pts = [][2]float32{{r.X + 2, r.Y + 6}, {r.X + 6, r.Y + 10}, {r.X + 10, r.Y + 6}}
										}
										p.StrokePolyline(pts, 1.5, p.Theme().TextMuted)
									})
								})
							} else {
								ui.Box(c).Width(36)
							}
						}
					})
					if st.expanded[row.index] && row.index < len(details) {
						ui.Column(c).FillWidth().Padding(8, 12, 12, 44).Gap(8).Background(c.Theme().Background.Alpha(.65)).Children(func() {
							for _, raw := range dataArray(details[row.index]) {
								if n, ok := dataNode(raw); ok {
									nodeView(c, n, opts)
								}
							}
						})
					}
				}
				if node.Bool("total") {
					ui.Row(c).FillWidth().Padding(8, 4).Children(func() {
						ui.Box(c).Width(40)
						for j := range columns {
							sum := 0.0
							numeric := numericColumns[j]
							for _, r := range allRows {
								if r.group {
									continue
								}
								if n, ok := dataTableNumber(dataTableCell(r.cells, j)); ok && numeric {
									sum += n
								}
							}
							s := ""
							if j == 0 {
								s = "合计"
							} else if numeric {
								s = dataFmt(sum)
							}
							text := dataText(c, s, opts).FontSize(13*opts.scale()).Width(widths[j]).Padding(3, 6).Bold()
							if numeric {
								text.TextAlign(ui.End)
							}
						}
						if hasDetails {
							ui.Box(c).Width(36)
						}
					})
				}
			})
		})
		ui.Row(c).FillWidth().Wrap().Gap(4).AlignItems(ui.Center).Children(func() {
			if pages > 1 {
				controlsButtonLook(c, "上一页", "ghost").Disabled(opts.Disabled || st.page == 0).OnClick(func() { st.page-- })
				dataText(c, fmt.Sprintf("第 %d/%d 页 · %d 行", st.page+1, pages, len(rows)), opts).TextColor(c.Theme().TextMuted)
				controlsButtonLook(c, "下一页", "ghost").Disabled(opts.Disabled || st.page+1 >= pages).OnClick(func() { st.page++ })
			} else {
				dataText(c, fmt.Sprintf("%d 行", len(rows)), opts).TextColor(c.Theme().TextMuted)
			}
			if overflow {
				dataText(c, "左右滚动查看全部列", opts).FontSize(12 * opts.scale()).TextColor(c.Theme().TextMuted)
			}
			if len(st.selected) > 0 {
				controlsButtonLook(c, fmt.Sprintf("已选 %d · 清除选择", len(st.selected)), "ghost").Label("清除选择").TextColor(c.Theme().Accent).Disabled(opts.Disabled).OnClick(func() { st.selected = map[int]bool{} })
			}
			if st.copied != "" {
				dataText(c, st.copied, opts).TextColor(c.Theme().Success)
			}
			ui.Box(c).Grow(1)
			options := controlsButtonLook(c, "更多", "ghost").FontWeight(450).TextColor(c.Theme().TextMuted).Label("表格选项").Tooltip("搜索、导出与表格设置").Disabled(opts.Disabled).PopoverMenuButton(func(m *ui.Menu) {
				if node.String("filter") == "" && !st.searchOpen {
					if m.Item("搜索表格").Chosen() {
						st.searchOpen, st.focusSearch = true, true
					}
					m.Separator()
				}
				if node.Bool("export") {
					if m.Item("复制 CSV").Chosen() {
						copyTable(false)
					}
					if m.Item("复制 Markdown").Chosen() {
						copyTable(true)
					}
					m.Separator()
				}
				for _, size := range []int{10, 25, 50} {
					if m.Item(fmt.Sprintf("每页 %d 行", size)).Checked(st.pageSize == size).Chosen() {
						st.pageSize, st.page = size, 0
					}
				}
				m.Separator()
				if m.Item("清除选择").Disabled(len(st.selected) == 0).Chosen() {
					st.selected = map[int]bool{}
				}
			})
			if st.focusOptions {
				options.Focus()
				st.focusOptions = false
			}
		})
		if len(rows) == 0 {
			dataText(c, "无匹配数据", opts).Padding(12, 0).TextColor(c.Theme().TextMuted)
		}
	})
	return root
}
func dataNode(v any) (Node, bool) {
	m := dataObject(v)
	if m == nil {
		return Node{}, false
	}
	n := Node{Type: dataString(m["type"]), Fields: m}
	for _, raw := range dataArray(m["items"]) {
		if child, ok := dataNode(raw); ok {
			n.Items = append(n.Items, child)
		}
	}
	return n, n.Type != ""
}
func dataTableCellView(c *ui.Context, cell any, kind string, index int, wrap bool, opts Options) {
	s := dataTableText(cell)
	if kind == "index" {
		s = fmt.Sprint(index + 1)
	}
	switch kind {
	case "bar", "ring":
		v, _ := dataTableNumber(cell)
		ui.Box(c).FillWidth().Height(25).Label(s).Draw(func(p *ui.Painter, r ui.Rect) {
			color := c.Theme().Accent
			if kind == "bar" {
				p.Fill(ui.Rect{X: r.X, Y: r.Y + 8, W: r.W, H: 6}, c.Theme().Border, 3)
				p.Fill(ui.Rect{X: r.X, Y: r.Y + 8, W: r.W * float32(min(100, max(0, v))/100), H: 6}, color, 3)
			} else {
				dataArc(p, r.X+12, r.Y+12, 11, 8, -mathHalfPi, 3*mathHalfPi, c.Theme().Border)
				dataArc(p, r.X+12, r.Y+12, 11, 8, -mathHalfPi, -mathHalfPi+2*mathPi*min(100, max(0, v))/100, color)
				p.Text(r.X+28, r.Y+4, s, 11, c.Theme().Text)
			}
		})
		if kind == "bar" {
			dataText(c, s, opts)
		}
	case "spark":
		values := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == ';' || r == '\n' || r == '\t' })
		pts := []float64{}
		for _, raw := range values {
			if n, ok := dataNum(raw); ok {
				pts = append(pts, n)
			}
		}
		if len(pts) < 2 {
			basicsInline(c, s, 13*opts.scale(), c.Theme().Text, opts)
			return
		}
		lo, hi := pts[0], pts[0]
		for _, n := range pts[1:] {
			lo, hi = min(lo, n), max(hi, n)
		}
		span := hi - lo
		if span == 0 {
			span = 1
		}
		ui.Box(c).FillWidth().Height(25).Label("趋势 " + s).Tooltip(s).Draw(func(p *ui.Painter, r ui.Rect) {
			points := [][2]float32{}
			for i, v := range pts {
				points = append(points, [2]float32{r.X + 2 + (r.W-4)*float32(i)/float32(len(pts)-1), r.Y + r.H - 2 - (r.H-4)*float32((v-lo)/span)})
			}
			area := append([][2]float32{{points[0][0], r.Y + r.H - 2}}, points...)
			area = append(area, [2]float32{points[len(points)-1][0], r.Y + r.H - 2})
			dataPolygon(p, area, c.Theme().Accent.Alpha(.14))
			p.StrokePolyline(points, 1.5, c.Theme().Accent)
			last := points[len(points)-1]
			dataCircle(p, last[0], last[1], 2, c.Theme().Accent)
		})
	default:
		color := c.Theme().Text
		if tone, ok := dataTableTone(c, s, kind == "badge"); ok {
			color = tone
		}
		if kind == "delta" {
			color = c.Theme().Success
			if strings.HasPrefix(strings.TrimSpace(s), "-") || strings.HasPrefix(strings.TrimSpace(s), "−") {
				color = c.Theme().Danger
			}
		}
		text := basicsInline(c, s, 13*opts.scale(), color, opts)
		if !wrap && !strings.ContainsAny(s, "\n\r") {
			text.NoWrap()
		}
		if kind == "badge" {
			text.Padding(2, 5).Radius(4).Background(color.Alpha(.1))
		}
	}
}

const mathPi = 3.141592653589793
const mathHalfPi = mathPi / 2
