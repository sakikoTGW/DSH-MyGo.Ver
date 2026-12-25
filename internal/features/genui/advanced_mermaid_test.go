package genui

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// These are executable full-DSL regressions against the exact embedded official
// bundle and production SVG adapter. No hand-written parser supplies fixtures.
var advancedMermaidComplexCases = []struct {
	Name, Source string
	Labels       []string
}{
	{"flow", `flowchart LR
 subgraph Client[Client boundary]
 direction TB
 A[Receive request] --> B{Approved?}
 B -->|Yes| C[Execute]
 B -.->|No| D[Reject]
 end
 C ==> E[(Database)]
 classDef ready fill:#dcfce7,stroke:#16a34a,color:#14532d
 class C ready
 style Client fill:#eff6ff,stroke:#3b82f6`, []string{"Client boundary", "Approved?", "Execute", "Database", "Yes", "No"}},
	{"sequence", `sequenceDiagram
 autonumber 10 2
 actor U as Reader
 participant A as API
 participant D as Store
 U->>+A: Query
 Note over A,D: Cache and retry policy
 alt Cached
 A-->>U: Cached result
 else Missing
 loop Retry twice
 A->>+D: Load
 D-->>-A: Value
 end
 A-->>U: Fresh result
 end
 deactivate A`, []string{"Cache and retry policy", "loop", "Retry twice", "alt", "Cached", "Missing", "10", "12", "14", "16", "18"}},
	{"class", `classDiagram
 namespace Domain {
 class Animal {
 <<interface>>
 +String name
 +speak() String
 }
 class Duck {
 +swim()
 }
 }
 Animal <|-- Duck
 Pond "1" o-- "*" Duck : contains`, []string{"Domain", "interface", "Animal", "String name", "speak()", "swim()", "contains", "1", "*"}},
	{"state", `stateDiagram-v2
 [*] --> Idle
 state Processing {
 [*] --> Validate
 Validate --> Save : valid
 Save --> [*]
 }
 Idle --> Processing : submit
 Processing --> Idle : complete
 note right of Idle : Waiting for input`, []string{"Processing", "Validate", "Save", "valid", "submit", "complete", "Waiting for input"}},
	{"gantt", `gantt
 title Delivery schedule
 dateFormat YYYY-MM-DD
 axisFormat %m/%d
 excludes weekends
 section Build
 Native UI :crit, ui, 2026-01-05, 5d
 Tests :done, test, after ui, 3d
 Release :milestone, after test, 0d`, []string{"Delivery schedule", "Native UI", "Tests", "Release", "Build", "01/05"}},
	{"er", `erDiagram
 USER ||--o{ ORDER : places
 USER {
 int id PK
 string name
 }
 ORDER ||--|{ ITEM : contains
 ORDER {
 int id PK
 int user_id FK
 }
 ITEM {
 int id PK
 decimal amount
 }`, []string{"USER", "ORDER", "ITEM", "places", "contains", "PK", "FK", "decimal", "amount"}},
}

type advancedMermaidBrowserRow struct {
	Code   string        `json:"code"`
	Result MermaidResult `json:"result"`
	Error  string        `json:"error"`
}

var advancedMermaidBrowserOnce sync.Once
var advancedMermaidBrowserResults map[string]MermaidResult
var advancedMermaidBrowserError error
var advancedMermaidBrowserUnavailable bool

func advancedSystemMermaidResults(t *testing.T) map[string]MermaidResult {
	t.Helper()
	advancedMermaidBrowserOnce.Do(func() {
		edge := filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(edge); err != nil {
			advancedMermaidBrowserUnavailable = true
			return
		}
		codes := []string{}
		for _, tc := range advancedMermaidComplexCases {
			codes = append(codes, tc.Source)
		}
		for _, entry := range Catalog() {
			if entry.Type == "mermaid" && len(entry.Spec.Items) > 0 {
				codes = append(codes, entry.Spec.Items[0].String("code"))
			}
		}
		codes = append(codes, "flowchart LR\n A -->[broken")
		raw, _ := json.Marshal(codes)
		done := make(chan []advancedMermaidBrowserRow, 1)
		mux := http.NewServeMux()
		mux.HandleFunc("/mermaid.js", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/javascript")
			_, _ = io.WriteString(w, mermaidBootScript())
		})
		mux.HandleFunc("/done", func(w http.ResponseWriter, r *http.Request) {
			var rows []advancedMermaidBrowserRow
			err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&rows)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			select {
			case done <- rows:
			default:
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"></head><body><script src="/mermaid.js"></script><script>(async()=>{const rows=[];for(const code of %s){try{rows.push({code,result:await __mygoMermaidRender({code,width:960,fontFamily:'Segoe UI, sans-serif',fontSize:13})})}catch(error){rows.push({code,error:String(error)})}}await fetch('/done',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(rows)})})()</script></body></html>`, raw)
		})
		server := httptest.NewServer(mux)
		defer server.Close()
		profile, err := os.MkdirTemp("", "mygo-mermaid-official-")
		if err != nil {
			advancedMermaidBrowserError = err
			return
		}
		defer os.RemoveAll(profile)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		// This is an isolated headless test process under the harness's Low
		// integrity token. Match Playwright's no-sandbox launch; production
		// rendering retains its Untrusted WebView/CSP security boundary.
		command := exec.CommandContext(ctx, edge, "--headless", "--no-sandbox", "--disable-gpu", "--no-first-run", "--disable-extensions", "--disable-background-mode", "--user-data-dir="+profile, server.URL)
		var output bytes.Buffer
		command.Stdout = &output
		command.Stderr = &output
		if err := command.Start(); err != nil {
			advancedMermaidBrowserError = err
			return
		}
		exited := make(chan error, 1)
		go func() { exited <- command.Wait() }()
		var rows []advancedMermaidBrowserRow
		select {
		case rows = <-done:
			_ = command.Process.Kill()
			<-exited
		case err := <-exited:
			advancedMermaidBrowserError = fmt.Errorf("official engine browser exited before publishing SVG: %v\n%s", err, output.String())
			return
		case <-ctx.Done():
			_ = command.Process.Kill()
			<-exited
			advancedMermaidBrowserError = fmt.Errorf("official engine did not publish SVG: %w\n%s", ctx.Err(), output.String())
			return
		}
		if len(rows) != len(codes) {
			advancedMermaidBrowserError = fmt.Errorf("received %d diagrams for %d sources", len(rows), len(codes))
			return
		}
		advancedMermaidBrowserResults = map[string]MermaidResult{}
		for i, row := range rows {
			if i == len(rows)-1 {
				if row.Error == "" {
					advancedMermaidBrowserError = fmt.Errorf("invalid DSL was accepted")
				}
				continue
			}
			if row.Error != "" {
				advancedMermaidBrowserError = fmt.Errorf("official engine source %d: %s", i, row.Error)
				return
			}
			advancedMermaidBrowserResults[row.Code] = row.Result
		}
	})
	if advancedMermaidBrowserUnavailable {
		t.Skip("system Edge unavailable for the actual embedded Mermaid engine regression")
	}
	if advancedMermaidBrowserError != nil {
		t.Fatal(advancedMermaidBrowserError)
	}
	return advancedMermaidBrowserResults
}

func advancedMermaidSVGText(source string) string {
	var text strings.Builder
	decoder := xml.NewDecoder(strings.NewReader(source))
	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}
		if value, ok := token.(xml.CharData); ok {
			text.Write(value)
			text.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(text.String()), " ")
}

func advancedWaitMermaidView(t *testing.T, tt *ui.Tester) {
	t.Helper()
	guard, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for {
		tt.Frame()
		_, hasFigure := tt.Find("Mermaid 图形")
		_, hasTools := tt.Find("Mermaid 工具")
		if hasFigure && hasTools {
			return
		}
		for _, text := range tt.Texts() {
			if strings.Contains(text, "Mermaid 无法绘制") {
				t.Fatal(text)
			}
		}
		select {
		case <-guard.Done():
			t.Fatal("native Mermaid view never published its SVG")
		default:
			runtime.Gosched()
		}
	}
}

func TestAdvancedMermaidOfficialComplexDSLToNativeSVG(t *testing.T) {
	results := advancedSystemMermaidResults(t)
	for _, tc := range advancedMermaidComplexCases {
		t.Run(tc.Name, func(t *testing.T) {
			result := results[tc.Source]
			if strings.Contains(result.SVG, "<foreignObject") || strings.Contains(result.SVG, "<style") {
				t.Fatal("adapter left HTML labels or browser stylesheet in native SVG")
			}
			text := advancedMermaidSVGText(result.SVG)
			for _, label := range tc.Labels {
				if !strings.Contains(text, label) {
					t.Fatalf("official diagram lost semantic label %q: %s", label, text)
				}
			}
			svg, err := ui.ParseSVG([]byte(result.SVG))
			if err != nil {
				t.Fatal(err)
			}
			if missing := svg.Unsupported(); len(missing) > 0 {
				t.Fatalf("native drawing loses semantics: %v", missing)
			}
			if len(result.Warnings) > 0 {
				t.Fatalf("complex regression has drawing warnings: %v", result.Warnings)
			}
			w, h := svg.Size()
			if w < 100 || h < 80 {
				t.Fatalf("invalid official layout %gx%g", w, h)
			}
			tt := ui.NewTester(func(c *ui.Context) {
				ui.Box(c).Fill().Background(ui.Hex("#ffffff")).Children(func() { ui.Image(c, svg).Fill().Fit(ui.Contain) })
			}, int(w+.5), int(h+.5))
			img := tt.Image()
			foreground := 0
			for y := 0; y < img.Bounds().Dy(); y++ {
				for x := 0; x < img.Bounds().Dx(); x++ {
					p := img.RGBAAt(x, y)
					if int(p.R)+int(p.G)+int(p.B) < 700 {
						foreground++
					}
				}
			}
			if foreground < 1000 {
				t.Fatalf("official SVG did not draw native geometry: %d pixels", foreground)
			}
			advancedEvidence(t, tt, "official-mermaid-"+tc.Name)
		})
	}
}

func TestAdvancedMermaidNativeZoomFitCopyAndVisibleEngineFailure(t *testing.T) {
	results := advancedSystemMermaidResults(t)
	code := advancedMermaidComplexCases[0].Source
	n := Node{Type: "mermaid", Fields: map[string]any{"code": code, "action": "diagram-action"}}
	events := []Action{}
	tt := advancedTestUI(t, &n, Options{Mermaid: func(context.Context, MermaidRequest) (MermaidResult, error) { return results[code], nil }, OnAction: func(a Action) { events = append(events, a) }}, 760, 700)
	advancedWaitMermaidView(t, tt)
	if tt.HasText("复制源码") || tt.HasText("复制 SVG") {
		t.Fatal("copy commands should be discoverable inside Mermaid tools")
	}
	advancedClick(t, tt, "Mermaid 工具")
	if !tt.HasText("缩小") || !tt.HasText("放大") || !tt.HasText("适应宽度") {
		t.Fatalf("compact tool chip omitted zoom commands: %v", tt.Texts())
	}
	advancedClick(t, tt, "放大")
	if !tt.HasText("125%") {
		t.Fatal("native zoom control did not change scale")
	}
	advancedClick(t, tt, "Mermaid 工具")
	advancedClick(t, tt, "适应宽度")
	if !tt.HasText("100%") {
		t.Fatal("native fit did not reset scale")
	}
	advancedClick(t, tt, "Mermaid 工具")
	for _, command := range []string{"适应宽度", "复制源码", "复制 SVG"} {
		if !tt.HasText(command) {
			t.Fatalf("native Mermaid menu omitted command %q: %v", command, tt.Texts())
		}
	}
	advancedEvidence(t, tt, "mermaid-tools")
	advancedClick(t, tt, "复制源码")
	if tt.Clipboard() != code || !tt.HasText("源码已复制") {
		t.Fatal("copy source did not write original full DSL or provide feedback")
	}
	if tt.HasText("复制 SVG") {
		t.Fatal("chosen source-copy command did not dismiss its menu")
	}
	advancedClick(t, tt, "Mermaid 工具")
	advancedClick(t, tt, "复制 SVG")
	if tt.Clipboard() != results[code].SVG || !tt.HasText("SVG 已复制") {
		t.Fatal("copy SVG did not write official engine geometry or provide feedback")
	}
	wantEvents := []Action{
		{Kind: "mermaid", ID: "diagram-action", Value: map[string]any{"action": "zoom", "value": float32(1.25)}},
		{Kind: "mermaid", ID: "diagram-action", Value: map[string]any{"action": "fit", "value": 1}},
		{Kind: "mermaid", ID: "diagram-action", Value: map[string]any{"action": "copy-source", "value": code}},
		{Kind: "mermaid", ID: "diagram-action", Value: map[string]any{"action": "copy-svg", "value": results[code].SVG}},
	}
	if !reflect.DeepEqual(events, wantEvents) {
		t.Fatalf("native action callbacks changed kind, ID, order or payload: got %+v want %+v", events, wantEvents)
	}
	// A desktop with no engine must display the actual configuration failure.
	// Drawing a smaller hand-parsed graph here would hide a broken host hookup.
	if defaultMermaidRenderer() == nil {
		failed := advancedTestUI(t, &n, Options{}, 600, 200)
		if !failed.HasText("未连接官方 Mermaid 引擎") {
			t.Fatalf("missing host silently fell back: %v", failed.Texts())
		}
	}
}
