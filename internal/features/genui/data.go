package genui

// Native data views deliberately do not embed a browser or render a static
// screenshot. Every mark below is redrawn from the live data by MyGo's Painter.
import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

func dataView(c *ui.Context, node Node, opts Options) (ui.Element, bool) {
	switch node.Type {
	case "table":
		return dataTable(c, node, opts), true
	case "chart":
		return dataChart(c, node, opts), true
	case "plot":
		return dataPlot(c, node, opts), true
	case "echart":
		return dataEchart(c, node, opts), true
	case "map":
		return dataMap(c, node, opts), true
	default:
		return ui.Element{}, false
	}
}

func dataObject(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}
func dataArray(v any) []any {
	if a, ok := v.([]any); ok {
		return a
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var a []any
	_ = json.Unmarshal(b, &a)
	return a
}
func dataString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case json.Number:
		return string(x)
	case map[string]any:
		if v, ok := x["value"]; ok {
			return dataString(v)
		}
		if v, ok := x["text"]; ok {
			return dataString(v)
		}
	}
	return fmt.Sprint(v)
}
func dataNum(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case json.Number:
		n, e := x.Float64()
		return n, e == nil
	case string:
		s := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(x, ",", ""), "−", "-"))
		s = strings.TrimSuffix(s, "%")
		n, e := strconv.ParseFloat(s, 64)
		return n, e == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
	case map[string]any:
		return dataNum(x["value"])
	}
	return 0, false
}
func dataN(v any, fallback float64) float64 {
	if n, ok := dataNum(v); ok {
		return n
	}
	return fallback
}
func dataBool(v any) bool { b, _ := v.(bool); return b }
func dataText(c *ui.Context, s string, opts Options) ui.Element {
	return ui.Text(c, s).FontSize(12 * opts.scale())
}
func dataRoot(c *ui.Context, node Node) ui.Element {
	return ui.Column(c).FillWidth().Gap(7).Label(node.Type + " " + node.String("title"))
}
func dataBound(opts Options, id string) string {
	if id == "" {
		return ""
	}
	return dataString(opts.State.value(id, ""))
}
func dataChange(opts Options, id string, value any) {
	if id == "" || opts.State == nil {
		return
	}
	if opts.State.values == nil {
		opts.State.values = map[string]any{}
	}
	opts.State.set(id, value)
	if opts.OnAction != nil {
		opts.OnAction(Action{Kind: "change", ID: id, Value: value})
	}
}
func dataColor(raw string, i int) ui.Color {
	if strings.HasPrefix(raw, "#") && (len(raw) == 4 || len(raw) == 7 || len(raw) == 9) {
		return ui.Hex(raw)
	}
	return []ui.Color{ui.Hex("#4f80f0"), ui.Hex("#16a085"), ui.Hex("#dc7633"), ui.Hex("#9b59b6"), ui.Hex("#d24d69"), ui.Hex("#408eae"), ui.Hex("#a58b21"), ui.Hex("#6169bb")}[i%8]
}
func dataFmt(v float64) string { return strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64) }
func dataPolygon(p *ui.Painter, pts [][2]float32, color ui.Color) {
	if len(pts) < 3 {
		return
	}
	var path ui.Path
	path.MoveTo(pts[0][0], pts[0][1])
	for _, pt := range pts[1:] {
		path.LineTo(pt[0], pt[1])
	}
	path.Close()
	p.FillPath(&path, color)
}
func dataCircle(p *ui.Painter, x, y, r float32, col ui.Color) {
	p.Fill(ui.Rect{X: x - r, Y: y - r, W: 2 * r, H: 2 * r}, col, r)
}
func dataArc(p *ui.Painter, cx, cy, outer, inner float32, start, end float64, col ui.Color) {
	count := max(4, int(math.Abs(end-start)*24))
	pts := make([][2]float32, 0, 2*count+2)
	for i := 0; i <= count; i++ {
		a := start + (end-start)*float64(i)/float64(count)
		pts = append(pts, [2]float32{cx + outer*float32(math.Cos(a)), cy + outer*float32(math.Sin(a))})
	}
	for i := count; i >= 0; i-- {
		a := start + (end-start)*float64(i)/float64(count)
		pts = append(pts, [2]float32{cx + inner*float32(math.Cos(a)), cy + inner*float32(math.Sin(a))})
	}
	dataPolygon(p, pts, col)
}

type dataDatum struct {
	label    string
	value    float64
	valid    bool
	color    string
	x, y     float64
	children []dataDatum
}
type dataSeries struct {
	name, kind, color, stack string
	points                   []dataDatum
	min, max                 float64
	radius                   float64
}

func dataDatums(v any) []dataDatum {
	out := []dataDatum{}
	for _, raw := range dataArray(v) {
		m := dataObject(raw)
		d := dataDatum{}
		if m != nil {
			d.label = dataString(m["label"])
			if d.label == "" {
				d.label = dataString(m["name"])
			}
			d.value, d.valid = dataNum(m["value"])
			d.color = dataString(m["color"])
			if st := dataObject(m["itemStyle"]); st != nil && d.color == "" {
				d.color = dataString(st["color"])
			}
			d.children = dataDatums(m["children"])
		} else {
			d.value, d.valid = dataNum(raw)
		}
		out = append(out, d)
	}
	return out
}
func dataPalette(node Node, i int, raw string) ui.Color {
	if raw != "" {
		return dataColor(raw, i)
	}
	palette := node.Strings("palette")
	if len(palette) > 0 {
		return dataColor(palette[i%len(palette)], i)
	}
	return dataColor("", i)
}
func dataTitle(c *ui.Context, node Node, opts Options) {
	if title := node.String("title"); title != "" {
		ui.Text(c, title).FontSize(14 * opts.scale()).Bold()
	}
}
