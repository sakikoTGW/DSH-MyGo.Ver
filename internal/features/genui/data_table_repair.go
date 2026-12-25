package genui

import (
	"encoding/json"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Mirror prepareTableRows and the table field aliases in dsh-genui's guard.
// Repair copies the source: rendering, filtering and exports consume one shape.
func dataTableRepair(node Node) Node {
	fields := make(map[string]any, len(node.Fields))
	for key, value := range node.Fields {
		fields[key] = value
	}
	for _, alias := range [][2]string{{"headers", "columns"}, {"data", "rows"}, {"items", "rows"}} {
		if _, exists := fields[alias[1]]; !exists {
			if value, exists := fields[alias[0]]; exists {
				fields[alias[1]] = value
			}
		}
	}
	declared := dataArray(fields["columns"])
	columns := []any{}
	objectColumns := len(declared) > 0 && dataObject(declared[0]) != nil
	for _, raw := range declared {
		if len(columns) >= 12 {
			break
		}
		if objectColumns {
			columns = append(columns, dataTableTruncate(dataTableColumnText(raw, true), 128))
		} else if text, ok := raw.(string); ok {
			columns = append(columns, dataTableTruncate(text, 128))
		} else if dataObject(raw) != nil {
			columns = append(columns, dataTableTruncate(dataTableColumnText(raw, false), 128))
		}
	}
	rawRows := dataArray(fields["rows"])
	if len(rawRows) > 0 && dataObject(rawRows[0]) != nil {
		keys := []string{}
		if objectColumns {
			for _, column := range declared {
				for _, key := range []string{"key", "dataIndex", "title", "label", "name"} {
					if value, ok := dataObject(column)[key].(string); ok && value != "" {
						keys = append(keys, value)
						break
					}
				}
			}
		} else {
			keys = dataTableRowKeys(node, dataObject(rawRows[0]))
		}
		converted := make([]any, len(rawRows))
		for i, raw := range rawRows {
			object := dataObject(raw)
			if object == nil {
				converted[i] = raw
				continue
			}
			cells := make([]any, len(keys))
			for j, key := range keys {
				value := object[key]
				if value == nil {
					cells[j] = ""
				} else if cell, valid := dataTableRepairCell(value); valid {
					cells[j] = cell
				} else {
					cells[j] = dataTableJSON(value)
				}
			}
			converted[i] = cells
		}
		rawRows = converted
	}
	rows := dataTableRepairRows(rawRows)
	if len(declared) == 0 && len(rawRows) > 0 && dataArray(rawRows[0]) != nil && len(rows) > 0 {
		header := dataArray(rows[0])
		body := rows[1:]
		regular := true
		for _, row := range body {
			regular = regular && len(dataArray(row)) == len(header)
		}
		if len(body) == 0 {
			for _, cell := range header {
				regular = regular && strings.TrimSpace(dataTableText(cell)) != ""
			}
		}
		if regular {
			for _, cell := range header {
				columns = append(columns, dataTableTruncate(strings.TrimSpace(dataTableText(cell)), 128))
			}
			rows = body
		} else if len(body) > 0 {
			for i := range header {
				columns = append(columns, "列"+strconv.Itoa(i+1))
			}
		}
	}
	fields["columns"], fields["rows"] = columns, rows
	if raw, exists := fields["types"]; exists {
		values := dataArray(raw)
		types := make([]any, len(columns))
		for i := range types {
			types[i] = "text"
			if i < len(values) {
				switch dataString(values[i]) {
				case "text", "num", "badge", "delta", "bar", "ring", "spark", "index", "group":
					types[i] = values[i]
				}
			}
		}
		fields["types"] = types
	}
	for _, key := range []string{"filter", "sortField"} {
		if value, ok := fields[key].(string); ok {
			fields[key] = dataTableTruncate(value, 64)
		} else {
			delete(fields, key)
		}
	}
	if value, valid := dataTableFiniteNumber(fields["filterColumn"]); valid && value >= 0 && value <= 11 && math.Trunc(value) == value {
		fields["filterColumn"] = value
	} else {
		delete(fields, "filterColumn")
	}
	if details, exists := fields["details"]; exists {
		values := dataArray(details)
		fields["details"] = values[:min(len(values), len(rows))]
	}
	node.Fields = fields
	return node
}

func dataTableRepairRows(raw []any) []any {
	rows := []any{}
	for _, row := range raw {
		cells := []any{}
		for _, value := range dataArray(row) {
			if len(cells) >= 12 {
				break
			}
			if cell, valid := dataTableRepairCell(value); valid {
				cells = append(cells, cell)
			}
		}
		if len(cells) > 0 {
			rows = append(rows, cells)
			if len(rows) == 50 {
				break
			}
		}
	}
	return rows
}

var dataTableComputedName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

func dataTableRepairCell(value any) (any, bool) {
	switch cell := value.(type) {
	case DataComputedCell:
		return cell, !math.IsNaN(cell.Value) && !math.IsInf(cell.Value, 0)
	case *DataComputedCell:
		return cell, cell != nil && !math.IsNaN(cell.Value) && !math.IsInf(cell.Value, 0)
	case string:
		return dataTableTruncate(cell, 256), true
	}
	if number, valid := dataTableFiniteNumber(value); valid {
		return number, true
	}
	if object := dataObject(value); len(object) == 1 {
		if name, ok := object["$computed"].(string); ok && dataTableComputedName.MatchString(name) {
			return map[string]any{"$computed": name}, true
		}
	}
	return nil, false
}

func dataTableFiniteNumber(value any) (float64, bool) {
	switch value.(type) {
	case float64, float32, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, json.Number:
		text := dataString(value)
		number, err := strconv.ParseFloat(text, 64)
		return number, err == nil && !math.IsNaN(number) && !math.IsInf(number, 0)
	}
	return 0, false
}

func dataTableColumnText(value any, firstObject bool) string {
	object := dataObject(value)
	if object == nil {
		return dataString(value)
	}
	keys := []string{"label", "value", "title", "name"}
	if firstObject {
		keys = []string{"title", "label", "key", "dataIndex", "name"}
	}
	for _, key := range keys {
		if text, ok := object[key].(string); ok && (text != "" || !firstObject && key != "name") {
			return text
		}
	}
	return dataTableJSON(value)
}

func dataTableJSON(value any) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

// JavaScript Object.keys preserves authored non-index key order. Node.Raw lets
// the native renderer retain it instead of depending on Go map iteration order.
func dataTableRowKeys(node Node, row map[string]any) []string {
	keys := []string{}
	var source map[string]json.RawMessage
	if json.Unmarshal(node.Raw, &source) == nil {
		for _, field := range []string{"rows", "data", "items"} {
			encoded, exists := source[field]
			if !exists {
				continue
			}
			var rows []json.RawMessage
			if json.Unmarshal(encoded, &rows) == nil && len(rows) > 0 {
				decoder := json.NewDecoder(strings.NewReader(string(rows[0])))
				if token, err := decoder.Token(); err == nil && token == json.Delim('{') {
					for decoder.More() {
						key, err := decoder.Token()
						if err != nil {
							break
						}
						var ignored json.RawMessage
						if decoder.Decode(&ignored) != nil {
							break
						}
						if text, ok := key.(string); ok {
							keys = append(keys, text)
						}
					}
				}
			}
			break
		}
	}
	if len(keys) == 0 {
		for key := range row {
			keys = append(keys, key)
		}
		sort.Strings(keys)
	}
	sort.SliceStable(keys, func(i, j int) bool {
		a, ea := strconv.ParseUint(keys[i], 10, 32)
		b, eb := strconv.ParseUint(keys[j], 10, 32)
		ai := ea == nil && a < math.MaxUint32 && strconv.FormatUint(a, 10) == keys[i]
		bi := eb == nil && b < math.MaxUint32 && strconv.FormatUint(b, 10) == keys[j]
		if ai != bi {
			return ai
		}
		return ai && a < b
	})
	return keys
}

// JS String.slice counts UTF-16 code units, including supplementary characters.
func dataTableTruncate(text string, limit int) string {
	units := 0
	for index, value := range text {
		width := 1
		if value > 0xffff {
			width = 2
		}
		if units+width > limit {
			if units < limit {
				return text[:index] + "\ufffd"
			}
			return text[:index]
		}
		units += width
	}
	return text
}
