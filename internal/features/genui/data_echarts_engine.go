package genui

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/ui"
)

// The original, full Apache ECharts UMD distribution is embedded unchanged.
// Its renderer computes real SVG geometry; MyGo draws that vector document.
//
//go:embed assets/echarts/echarts-5.6.0.min.js
var dataEchartsOfficial string

//go:embed assets/echarts/preset-converter.js
var dataEchartsPresets string

//go:embed assets/echarts/native-host.js
var dataEchartsHost string

//go:embed assets/echarts/echarts-wordcloud-2.1.0.min.js
var dataEchartsWordcloud string

//go:embed assets/echarts/native-wordcloud.js
var dataEchartsWordcloudHost string

type dataEchartsCommand struct {
	Type   string         `json:"type,omitempty"`
	X      float32        `json:"x"`
	Y      float32        `json:"y"`
	Delta  float32        `json:"delta,omitempty"`
	Which  int            `json:"which,omitempty"`
	Button int            `json:"button"`
	Action map[string]any `json:"action,omitempty"`
}
type dataEchartsRequest struct {
	ID       uint64               `json:"id"`
	Key      string               `json:"key"`
	Node     json.RawMessage      `json:"node"`
	Theme    map[string]any       `json:"theme"`
	Width    int                  `json:"width"`
	Height   int                  `json:"height"`
	Commands []dataEchartsCommand `json:"commands,omitempty"`
	Close    bool                 `json:"close,omitempty"`
}
type dataEchartsFrame struct {
	SVG           string `json:"svg"`
	Width, Height int
	State         map[string]any   `json:"state"`
	Events        []map[string]any `json:"events"`
	Tip           map[string]any   `json:"tip"`
	Warnings      []string         `json:"warnings"`
	Image         *ui.SVG          `json:"-"`
	Err           error            `json:"-"`
	Revision      uint64           `json:"-"`
}

// A session is a pointer in ui.Local, never a copied mutex. Only its worker
// touches JS. Views and input handlers only copy immutable published frames.
type dataEchartsSession struct {
	mu                  sync.Mutex
	id                  uint64
	request             dataEchartsRequest
	revision, published uint64
	frame               dataEchartsFrame
	events              []map[string]any
	enqueued, closed    bool
	changed             chan struct{}
	context             *ui.Context
}

var dataEchartsNext atomic.Uint64
var dataEchartsWork = struct {
	once  sync.Once
	mu    sync.Mutex
	queue []*dataEchartsSession
	wake  chan struct{}
}{wake: make(chan struct{}, 1)}

func newDataEchartsSession() *dataEchartsSession {
	return &dataEchartsSession{id: dataEchartsNext.Add(1), changed: make(chan struct{})}
}
func (s *dataEchartsSession) signalLocked() {
	close(s.changed)
	s.changed = make(chan struct{})
}
func (s *dataEchartsSession) queueLocked() {
	if s.enqueued {
		return
	}
	s.enqueued = true
	dataEchartsWork.once.Do(func() { go dataEchartsWorker() })
	dataEchartsWork.mu.Lock()
	dataEchartsWork.queue = append(dataEchartsWork.queue, s)
	dataEchartsWork.mu.Unlock()
	select {
	case dataEchartsWork.wake <- struct{}{}:
	default:
	}
}
func (s *dataEchartsSession) configure(c *ui.Context, node json.RawMessage, theme map[string]any, key string, w, h int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.context = c
	if s.request.Key == key && s.request.Width == w && s.request.Height == h {
		return
	}
	s.request.ID, s.request.Node, s.request.Theme, s.request.Key, s.request.Width, s.request.Height = s.id, node, theme, key, w, h
	s.revision++
	s.queueLocked()
}
func (s *dataEchartsSession) command(command dataEchartsCommand) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.request.Width == 0 {
		return
	}
	// Keep only the latest ordinary hover while preserving all drag/click edges.
	if command.Type == "mousemove" && command.Button < 0 && len(s.request.Commands) > 0 {
		i := len(s.request.Commands) - 1
		if s.request.Commands[i].Type == "mousemove" && s.request.Commands[i].Button < 0 {
			s.request.Commands[i] = command
			s.revision++
			s.queueLocked()
			return
		}
	}
	s.request.Commands = append(s.request.Commands, command)
	s.revision++
	s.queueLocked()
}
func (s *dataEchartsSession) snapshot() (dataEchartsFrame, []map[string]any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	frame := s.frame
	events := s.events
	s.events = nil
	return frame, events, s.published < s.revision
}
func (s *dataEchartsSession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		s.request.Close = true
		s.revision++
		s.queueLocked()
		s.signalLocked()
	}
	return nil
}

func dataEchartsWorker() {
	var engine *dataEchartsRuntime
	var initErr error
	for range dataEchartsWork.wake {
		for {
			dataEchartsWork.mu.Lock()
			if len(dataEchartsWork.queue) == 0 {
				dataEchartsWork.mu.Unlock()
				break
			}
			session := dataEchartsWork.queue[0]
			dataEchartsWork.queue[0] = nil
			dataEchartsWork.queue = dataEchartsWork.queue[1:]
			dataEchartsWork.mu.Unlock()
			session.mu.Lock()
			request, revision := session.request, session.revision
			session.request.Commands = nil
			session.enqueued = false
			session.mu.Unlock()
			if engine == nil && initErr == nil {
				engine, initErr = newDataEchartsRuntime()
			}
			frame := dataEchartsFrame{Err: initErr}
			if engine != nil {
				frame = engine.execute(request)
			}
			session.mu.Lock()
			if !session.closed {
				frame.Revision = revision
				session.frame = frame
				session.published = revision
				session.events = append(session.events, frame.Events...)
				session.signalLocked()
			}
			context := session.context
			session.mu.Unlock()
			if context != nil {
				context.Invalidate()
			}
		}
	}
}
func dataEchartsKey(node []byte, theme map[string]any) string {
	raw, _ := json.Marshal(theme)
	hash := sha256.New()
	_, _ = hash.Write(node)
	_, _ = hash.Write(raw)
	return hex.EncodeToString(hash.Sum(nil))
}
func dataEchartsTheme(c *ui.Context, scale float32) map[string]any {
	t := c.Theme()
	css := func(color ui.Color) string {
		return fmt.Sprintf("#%02x%02x%02x%02x", color.R, color.G, color.B, color.A)
	}
	return map[string]any{"accent": css(t.Accent), "labelPrimary": css(t.Text), "labelSecondary": css(t.TextMuted), "labelTertiary": css(t.TextMuted), "border": css(t.Border), "bgLayer1": css(t.Background), "fontData": 12 * scale, "fontMeta": 12.5 * scale, "fontDisplay": 28 * scale}
}
