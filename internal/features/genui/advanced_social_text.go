package genui

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"
	"golang.org/x/text/unicode/norm"
)

// The official upstream renderer uses twitter-text 3.1.0. The same fixed npm
// sources (including twemoji-parser and punycode) execute locally in Go's JS VM.
// No network, browser, screenshot or alternate counting algorithm is involved.
//
//go:embed vendor/twitter-text-3.1.0.js
var advancedTwitterJS string

//go:embed vendor/LICENSE-twitter-text.txt
var advancedTwitterLicense string

type advancedXURL struct {
	URL     string `json:"url"`
	Indices [2]int `json:"indices"`
}
type advancedXStatus struct {
	WeightedLength int            `json:"weightedLength"`
	Valid          bool           `json:"valid"`
	Permillage     int            `json:"permillage"`
	URLs           []advancedXURL `json:"urls"`
	Error          string         `json:"-"`
}
type advancedXCacheEntry struct {
	Key    [32]byte
	Status advancedXStatus
	Bytes  int
}

var advancedTwitterRuntime struct {
	sync.Mutex
	runtime *goja.Runtime
	parse   goja.Callable
	error   error
	cache   []advancedXCacheEntry
	bytes   int
}

func advancedXMeasure(text string, limit int) advancedXStatus {
	text = norm.NFC.String(text)
	if len(text) > 64<<10 {
		return advancedXStatus{Error: "X 草稿超过 64 KiB，无法计算"}
	}
	if limit < 1 {
		limit = 280
	}
	key := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s", limit, text)))
	state := &advancedTwitterRuntime
	state.Lock()
	defer state.Unlock()
	for _, entry := range state.cache {
		if entry.Key == key {
			return entry.Status
		}
	}
	if state.runtime == nil && state.error == nil {
		rt := goja.New()
		if err := advancedInstallTwitterRegex(rt); err != nil {
			state.error = err
		}
		if _, err := rt.RunString("/*\n" + advancedTwitterLicense + "\n*/\n" + advancedTwitterJS); err != nil {
			state.error = err
		} else if call, ok := goja.AssertFunction(rt.Get("__mygoTwitterText")); !ok {
			state.error = fmt.Errorf("official twitter-text export is absent")
		} else {
			state.runtime = rt
			state.parse = call
		}
	}
	if state.error != nil {
		return advancedXStatus{Error: "官方 twitter-text 无法启动：" + state.error.Error()}
	}
	rt := state.runtime
	interrupted := make(chan struct{})
	timer := time.AfterFunc(250*time.Millisecond, func() { rt.Interrupt("twitter-text calculation exceeded 250ms"); close(interrupted) })
	value, err := state.parse(goja.Undefined(), rt.ToValue(text), rt.ToValue(limit))
	if !timer.Stop() {
		<-interrupted
	}
	// Clear a completed timer's interrupt before the next independent draft.
	rt.ClearInterrupt()
	status := advancedXStatus{}
	if err != nil {
		status.Error = "官方 twitter-text 无法计算：" + err.Error()
	} else if err = json.Unmarshal([]byte(value.String()), &status); err != nil {
		status.Error = "官方 twitter-text 返回无效结果：" + err.Error()
	}
	if status.Error == "" {
		for len(state.cache) > 0 && (len(state.cache) >= 256 || state.bytes+len(text) > 2<<20) {
			state.bytes -= state.cache[0].Bytes
			state.cache = state.cache[1:]
		}
		state.cache = append(state.cache, advancedXCacheEntry{key, status, len(text)})
		state.bytes += len(text)
	}
	return status
}
func advancedXCount(text string) int { return advancedXMeasure(text, 280).WeightedLength }

// twitter-text reports UTF-16 indices. Native MyGo spans address UTF-8 bytes.
func advancedUTF16Byte(text string, index int) int {
	units := 0
	for offset, r := range text {
		if units >= index {
			return offset
		}
		units++
		if r > 0xffff {
			units++
		}
	}
	return len(text)
}
func advancedXDisplayURL(text string) string {
	shown := text
	lower := strings.ToLower(shown)
	if strings.HasPrefix(lower, "https://") {
		shown = shown[8:]
	} else if strings.HasPrefix(lower, "http://") {
		shown = shown[7:]
	}
	if strings.HasPrefix(strings.ToLower(shown), "www.") {
		shown = shown[4:]
	}
	if advancedUTF16Length(shown) > 30 {
		shown = shown[:advancedUTF16Byte(shown, 29)] + "…"
	}
	return shown
}
func advancedUTF16Length(text string) int {
	n := utf8.RuneCountInString(text)
	for _, r := range text {
		if r > 0xffff {
			n++
		}
	}
	return n
}
