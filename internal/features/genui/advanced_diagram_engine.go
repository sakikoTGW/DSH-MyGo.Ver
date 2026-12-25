package genui

import (
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/egoist/mygo/ui"
)

// The checked-in bundle contains the unmodified official layout.ts, geometry.ts
// and limits.ts. Desktop Goja and browser-native JS execute the same fixed pure
// computation module; no DOM, HTML, screenshot, network, or authored JavaScript
// participates in native drawing.
//
//go:embed vendor/diagram-layout.js
var advancedDiagramJS string

type advancedDiagramLine struct {
	Text  string  `json:"text"`
	Width float32 `json:"width"`
}
type advancedDiagramText struct {
	Name []advancedDiagramLine `json:"name"`
	Sub  *advancedDiagramLine  `json:"sub"`
	Tag  *advancedDiagramLine  `json:"tag"`
}
type advancedDiagramResult struct {
	Nodes []struct {
		Node Node                `json:"node"`
		Box  ui.Rect             `json:"box"`
		Text advancedDiagramText `json:"text"`
	} `json:"nodes"`
	Edges []struct {
		Edge     Node     `json:"edge"`
		FromID   string   `json:"fromId"`
		ToID     string   `json:"toId"`
		LabelCx  *float32 `json:"labelCx"`
		Path     string   `json:"path"`
		LabelBox *ui.Rect `json:"labelBox"`
	} `json:"edges"`
	Width  float32 `json:"width"`
	Height float32 `json:"height"`
}
type advancedDiagramCache struct {
	Key  [32]byte
	JSON string
}

var advancedDiagramRuntime struct {
	sync.Mutex
	Cache []advancedDiagramCache
}

func advancedOfficialDiagramJSON(n Node, positions map[string]ui.Point) (string, error) {
	raw, err := json.Marshal(n)
	if err != nil {
		return "", err
	}
	if len(raw) > 128<<10 {
		return "", fmt.Errorf("diagram specification exceeds 128 KiB")
	}
	moved := map[string]map[string]float32{}
	for id, point := range positions {
		moved[id] = map[string]float32{"x": point.X, "y": point.Y}
	}
	moveJSON, err := json.Marshal(moved)
	if err != nil {
		return "", err
	}
	key := sha256.Sum256(append(append(raw, 0), moveJSON...))
	state := &advancedDiagramRuntime
	state.Lock()
	defer state.Unlock()
	for _, cached := range state.Cache {
		if cached.Key == key {
			return cached.JSON, nil
		}
	}
	result, err := advancedEvaluateDiagramJSON(string(raw), string(moveJSON))
	if err != nil {
		return "", err
	}
	if len(state.Cache) >= 64 {
		state.Cache = state.Cache[1:]
	}
	state.Cache = append(state.Cache, advancedDiagramCache{key, result})
	return result, nil
}

func advancedResolveDiagram(n Node, positions map[string]ui.Point) (advancedDiagramResult, error) {
	var result advancedDiagramResult
	raw, err := advancedOfficialDiagramJSON(n, positions)
	if err != nil {
		return result, err
	}
	err = json.Unmarshal([]byte(raw), &result)
	return result, err
}
