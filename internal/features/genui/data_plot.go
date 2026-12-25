package genui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
)

// A bounded parser, never Go/JavaScript eval. Its precedence and builtins match
// dsh-genui SafeMath, including log=base10, ln=natural, and right-associative ^.
type dataExpr func(float64) float64
type dataExprParser struct {
	src       string
	at, depth int
	vars      map[string]float64
	err       error
}

func dataCompile(src string, vars map[string]float64) (dataExpr, error) {
	if len(src) == 0 || len(src) > 512 {
		return nil, fmt.Errorf("表达式长度必须为 1–512")
	}
	p := dataExprParser{src: src, vars: vars}
	f := p.expr()
	p.space()
	if p.at != len(src) && p.err == nil {
		p.fail("多余字符")
	}
	return f, p.err
}
func (p *dataExprParser) fail(s string) {
	if p.err == nil {
		p.err = fmt.Errorf("位置 %d: %s", p.at, s)
	}
}
func (p *dataExprParser) space() {
	for p.at < len(p.src) && unicode.IsSpace(rune(p.src[p.at])) {
		p.at++
	}
}
func (p *dataExprParser) peek() byte {
	p.space()
	if p.at >= len(p.src) {
		return 0
	}
	return p.src[p.at]
}
func (p *dataExprParser) nested(fn func() dataExpr) dataExpr {
	p.depth++
	if p.depth > 32 {
		p.fail("嵌套超过 32 层")
		p.depth--
		return func(float64) float64 { return math.NaN() }
	}
	f := fn()
	p.depth--
	return f
}
func (p *dataExprParser) expr() dataExpr {
	left := p.term()
	for {
		op := p.peek()
		if op != '+' && op != '-' {
			return left
		}
		p.at++
		a, b := left, p.term()
		left = func(x float64) float64 {
			if op == '+' {
				return a(x) + b(x)
			}
			return a(x) - b(x)
		}
	}
}
func (p *dataExprParser) term() dataExpr {
	left := p.unary()
	for {
		op := p.peek()
		if op != '*' && op != '/' && op != '%' {
			return left
		}
		p.at++
		a, b := left, p.unary()
		left = func(x float64) float64 {
			switch op {
			case '*':
				return a(x) * b(x)
			case '/':
				return a(x) / b(x)
			default:
				return math.Mod(a(x), b(x))
			}
		}
	}
}
func (p *dataExprParser) unary() dataExpr {
	op := p.peek()
	if op == '+' || op == '-' {
		p.at++
		f := p.nested(p.unary)
		if op == '-' {
			return func(x float64) float64 { return -f(x) }
		}
		return f
	}
	return p.power()
}
func (p *dataExprParser) power() dataExpr {
	a := p.atom()
	if p.peek() == '^' {
		p.at++
		b := p.nested(p.power)
		return func(x float64) float64 { return math.Pow(a(x), b(x)) }
	}
	return a
}
func (p *dataExprParser) atom() dataExpr {
	constant := func(v float64) dataExpr { return func(float64) float64 { return v } }
	ch := p.peek()
	if ch == '(' {
		p.at++
		f := p.nested(p.expr)
		if p.peek() != ')' {
			p.fail("需要右括号")
		} else {
			p.at++
		}
		return f
	}
	if ch >= '0' && ch <= '9' || ch == '.' {
		start := p.at
		digit := false
		for p.at < len(p.src) && p.src[p.at] >= '0' && p.src[p.at] <= '9' {
			p.at++
			digit = true
		}
		if p.at < len(p.src) && p.src[p.at] == '.' {
			p.at++
			for p.at < len(p.src) && p.src[p.at] >= '0' && p.src[p.at] <= '9' {
				p.at++
				digit = true
			}
		}
		if p.at < len(p.src) && (p.src[p.at] == 'e' || p.src[p.at] == 'E') {
			p.at++
			if p.at < len(p.src) && (p.src[p.at] == '+' || p.src[p.at] == '-') {
				p.at++
			}
			for p.at < len(p.src) && p.src[p.at] >= '0' && p.src[p.at] <= '9' {
				p.at++
			}
		}
		v, e := strconv.ParseFloat(p.src[start:p.at], 64)
		if e != nil || !digit || math.IsInf(v, 0) {
			p.fail("数字无效")
		}
		return constant(v)
	}
	if ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch == '_' {
		start := p.at
		for p.at < len(p.src) {
			c := p.src[p.at]
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_') {
				break
			}
			p.at++
		}
		name := p.src[start:p.at]
		if p.peek() == '(' {
			p.at++
			args := []dataExpr{}
			if p.peek() != ')' {
				for len(args) < 64 {
					args = append(args, p.nested(p.expr))
					if p.peek() != ',' {
						break
					}
					p.at++
				}
			}
			if p.peek() != ')' {
				p.fail("函数调用缺少右括号")
			} else {
				p.at++
			}
			valid := map[string]bool{"sin": true, "cos": true, "tan": true, "asin": true, "acos": true, "atan": true, "sqrt": true, "cbrt": true, "exp": true, "log": true, "ln": true, "abs": true, "floor": true, "ceil": true, "round": true, "min": true, "max": true, "pow": true}
			if !valid[name] {
				p.fail("不允许函数 " + name)
			}
			if (name == "pow" && len(args) != 2) || (name != "min" && name != "max" && name != "pow" && len(args) != 1) || len(args) == 0 {
				p.fail("函数参数数量无效")
			}
			return func(x float64) float64 {
				v := make([]float64, len(args))
				for i, a := range args {
					v[i] = a(x)
				}
				if len(v) == 0 {
					return math.NaN()
				}
				switch name {
				case "sin":
					return math.Sin(v[0])
				case "cos":
					return math.Cos(v[0])
				case "tan":
					return math.Tan(v[0])
				case "asin":
					return math.Asin(v[0])
				case "acos":
					return math.Acos(v[0])
				case "atan":
					return math.Atan(v[0])
				case "sqrt":
					return math.Sqrt(v[0])
				case "cbrt":
					return math.Cbrt(v[0])
				case "exp":
					return math.Exp(v[0])
				case "log":
					return math.Log10(v[0])
				case "ln":
					return math.Log(v[0])
				case "abs":
					return math.Abs(v[0])
				case "floor":
					return math.Floor(v[0])
				case "ceil":
					return math.Ceil(v[0])
				case "round":
					return math.Floor(v[0] + .5)
				case "pow":
					if len(v) == 2 {
						return math.Pow(v[0], v[1])
					}
				case "min":
					n := v[0]
					for _, a := range v[1:] {
						n = min(n, a)
					}
					return n
				case "max":
					n := v[0]
					for _, a := range v[1:] {
						n = max(n, a)
					}
					return n
				}
				return math.NaN()
			}
		}
		switch name {
		case "pi":
			return constant(math.Pi)
		case "tau":
			return constant(math.Pi * 2)
		case "e":
			return constant(math.E)
		case "x":
			return func(x float64) float64 { return x }
		}
		if v, ok := p.vars[name]; ok {
			return constant(v)
		}
		if len(name) == 1 && name[0] >= 'a' && name[0] <= 'z' {
			return constant(1)
		}
		p.fail("未知变量 " + name)
		return constant(math.NaN())
	}
	p.fail("不允许字符")
	if p.at < len(p.src) {
		p.at++
	}
	return constant(math.NaN())
}

type dataPlotState struct {
	values, from                             map[string]float64
	began                                    time.Time
	elapsed                                  time.Duration
	playing, finished, initialized           bool
	xMin, xMax, yMin, yMax, baseMin, baseMax float64
	width, dragX                             float32
	dragMin, dragMax                         float64
	pressed, moved                           bool
	chart                                    dataChartState
}

func dataPlot(c *ui.Context, node Node, opts Options) ui.Element {
	root := dataRoot(c, node).Gap(8)
	st := ui.Local(root, "plot", func() dataPlotState {
		return dataPlotState{values: map[string]float64{}, from: map[string]float64{}, chart: dataChartState{hidden: map[int]bool{}}}
	})
	root.Children(func() { dataPlotSurface(c, root, node, opts, st) })
	return root
}

// Keep the expression grammar independent of renderer state for deterministic
// tests and non-UI validation.
func dataEval(expr string, x float64, vars map[string]float64) (float64, error) {
	f, e := dataCompile(strings.TrimSpace(expr), vars)
	if e != nil {
		return 0, e
	}
	return f(x), nil
}
