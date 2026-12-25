//go:build !js || !wasm

package genui

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image/color"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/egoist/mygo/ui"
)

type dataEchartsRuntime struct {
	vm     *goja.Runtime
	run    goja.Callable
	parsed map[[32]byte]*ui.SVG
	order  [][32]byte
}

func newDataEchartsRuntime() (*dataEchartsRuntime, error) {
	e := &dataEchartsRuntime{vm: goja.New(), parsed: map[[32]byte]*ui.SVG{}}
	_ = e.vm.Set("global", e.vm.GlobalObject())
	_ = e.vm.Set("__nativeMeasureText", func(text, font string) float64 {
		width, _ := ui.ShapeText(text, dataEchartsFont(font), 0).Size()
		return float64(width)
	})
	_ = e.vm.Set("__nativeRasterMask", func(svg string, w, h int) goja.ArrayBuffer {
		if w < 1 || h < 1 || w > 4096 || h > 4096 {
			panic(e.vm.NewTypeError("invalid wordcloud mask size"))
		}
		doc, err := ui.ParseSVG([]byte(svg))
		if err != nil {
			panic(e.vm.NewTypeError("wordcloud text: %s", err))
		}
		pixels := doc.Image(w, h, color.Black)
		return e.vm.NewArrayBuffer(pixels.Pix)
	})
	for _, part := range []struct{ name, source string }{{"native-host.js", dataEchartsHost}, {"echarts-5.6.0.min.js", dataEchartsOfficial}, {"preset-converter.js", dataEchartsPresets}, {"native-wordcloud.js", dataEchartsWordcloudHost}, {"echarts-wordcloud-2.1.0.min.js", dataEchartsWordcloud}} {
		if _, err := e.vm.RunScript(part.name, part.source); err != nil {
			return nil, err
		}
	}
	e.run, _ = goja.AssertFunction(e.vm.Get("__nativeEchartsRun"))
	if e.run == nil {
		return nil, fmt.Errorf("ECharts native host unavailable")
	}
	return e, nil
}

var dataEchartsFontSize = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)px`)

func dataEchartsFont(css string) ui.Font {
	font := ui.Font{Size: 12}
	if indexes := dataEchartsFontSize.FindStringSubmatchIndex(css); indexes != nil {
		n, _ := strconv.ParseFloat(css[indexes[2]:indexes[3]], 32)
		font.Size = float32(n)
		font.Family = strings.TrimSpace(css[indexes[1]:])
	}
	font.Italic = strings.Contains(css, "italic")
	if strings.Contains(css, "bold") {
		font.Weight = 700
	}
	return font
}

func (e *dataEchartsRuntime) execute(request dataEchartsRequest) (frame dataEchartsFrame) {
	defer func() {
		if value := recover(); value != nil {
			frame.Err = fmt.Errorf("ECharts: %v", value)
		}
	}()
	raw, err := json.Marshal(request)
	if err != nil {
		frame.Err = err
		return
	}
	// Desktop Goja runs outside the native UI thread. Browser builds instead
	// compile and execute this same official engine in a real Web Worker.
	guardDone := make(chan struct{})
	guard := time.AfterFunc(8*time.Second, func() {
		e.vm.Interrupt("ECharts render budget exceeded")
		close(guardDone)
	})
	defer func() {
		if !guard.Stop() {
			<-guardDone
		}
		e.vm.ClearInterrupt()
	}()
	result, err := e.run(goja.Undefined(), e.vm.ToValue(string(raw)))
	if err != nil {
		frame.Err = err
		return
	}
	if request.Close {
		return
	}
	if err = json.Unmarshal([]byte(result.String()), &frame); err != nil {
		frame.Err = err
		return
	}
	sum := sha256.Sum256([]byte(frame.SVG))
	frame.Image = e.parsed[sum]
	if frame.Image == nil {
		frame.Image, frame.Err = ui.ParseSVG([]byte(frame.SVG))
		if frame.Err != nil {
			return
		}
		if len(e.order) >= 64 {
			delete(e.parsed, e.order[0])
			e.order = e.order[1:]
		}
		e.parsed[sum] = frame.Image
		e.order = append(e.order, sum)
	}
	frame.Warnings = append(frame.Warnings, frame.Image.Unsupported()...)
	return
}
