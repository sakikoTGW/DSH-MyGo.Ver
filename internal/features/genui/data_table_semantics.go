package genui

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
)

// Bound every table consumer to the same published prefix, including exports.
func dataTableBound(node Node) Node { return dataTableRepair(node) }

// Computed cells have separate display and numeric voices. Formatting must not
// change sorting, gauges or totals, and raw values must not leak into exports.
func dataTableText(v any) string {
	switch cell := v.(type) {
	case DataComputedCell:
		return cell.Formatted
	case *DataComputedCell:
		if cell != nil {
			return cell.Formatted
		}
		return ""
	}
	if m := dataObject(v); m != nil {
		if s, ok := m["formatted"].(string); ok {
			return s
		}
	}
	return dataString(v)
}

func dataTableNumber(v any) (float64, bool) {
	switch cell := v.(type) {
	case DataComputedCell:
		return cell.Value, !math.IsNaN(cell.Value) && !math.IsInf(cell.Value, 0)
	case *DataComputedCell:
		if cell != nil {
			return cell.Value, !math.IsNaN(cell.Value) && !math.IsInf(cell.Value, 0)
		}
		return 0, false
	}
	if m := dataObject(v); m != nil {
		return dataNum(m["value"])
	}
	if _, ok := v.(string); !ok {
		return dataNum(v)
	}
	s := strings.TrimSpace(v.(string))
	if s == "" {
		return 0, false
	}
	if strings.ContainsRune("¥$€£", []rune(s)[0]) {
		s = string([]rune(s)[1:])
	}
	s = strings.TrimSuffix(s, "%")
	mult := 1.0
	for _, unit := range []struct {
		suffix string
		factor float64
	}{{"万", 1e4}, {"亿", 1e8}, {"k", 1e3}, {"m", 1e6}, {"b", 1e9}} {
		if strings.HasSuffix(strings.ToLower(s), unit.suffix) {
			s = s[:len(s)-len(unit.suffix)]
			mult = unit.factor
			break
		}
	}
	s = strings.Map(func(r rune) rune {
		if r == ',' || r == '，' || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	n, err := strconv.ParseFloat(s, 64)
	n *= mult
	return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
}

func dataTableNumeric(rows []dataTableRow, cols int) []bool {
	out := make([]bool, cols)
	for j := range out {
		any := false
		valid := true
		for _, row := range rows {
			if row.group {
				continue
			}
			v := dataTableCell(row.cells, j)
			if v == nil || dataTableText(v) == "" {
				continue
			}
			if _, ok := dataTableNumber(v); !ok {
				valid = false
				break
			}
			any = true
		}
		out[j] = any && valid
	}
	return out
}

var dataTableSigned = regexp.MustCompile(`^[+−-]\s*[\d.]`)

func dataTableTone(c *ui.Context, s string, badge bool) (ui.Color, bool) {
	if !badge {
		s = strings.TrimSpace(s)
		if !dataTableSigned.MatchString(s) {
			return c.Theme().Text, false
		}
		if strings.HasPrefix(s, "+") {
			return c.Theme().Success, true
		}
		return c.Theme().Danger, true
	}
	s = strings.ToLower(strings.TrimSpace(s))
	for _, group := range []struct {
		words string
		color ui.Color
	}{
		{"偏高|异常|失败|错误|故障|离线|拒绝|超限|危险|失效|超时|fail|error|down|critical|offline|blocked", c.Theme().Danger},
		{"关注|警告|波动|部分|降级|观察|待定|degraded|partial|pending|warn|slow", c.Theme().Warning},
		{"正常|健康|通过|成功|完成|在线|稳定|有效|命中|启用|healthy|active|done|ready|pass|ok", c.Theme().Success},
	} {
		for _, word := range strings.Split(group.words, "|") {
			if strings.Contains(s, word) {
				return group.color, true
			}
		}
	}
	return c.Theme().Accent, true
}

func dataTableWidths(c *ui.Context, node Node, rows []dataTableRow, opts Options) ([]float32, float32) {
	cols := node.Strings("columns")
	widths := make([]float32, len(cols))
	total := float32(48)
	for j, col := range cols {
		w, _ := c.MeasureText(0, ui.Span{Text: col + " ▼", Size: 13 * opts.scale()})
		widths[j] = max(110*opts.scale(), w+28)
		if !node.Bool("wrap") {
			for _, row := range rows {
				if row.group {
					continue
				}
				s := dataTableText(dataTableCell(row.cells, j))
				for _, line := range strings.Split(s, "\n") {
					w, _ := c.MeasureText(0, ui.Span{Text: line, Size: 13 * opts.scale()})
					widths[j] = max(widths[j], w+18)
				}
			}
		}
		total += widths[j]
	}
	return widths, total
}
