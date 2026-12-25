package genui

import (
	"bytes"
	"encoding/json"
	"html"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func advancedTestNode(t *testing.T, source string) Node {
	t.Helper()
	var n Node
	if err := json.Unmarshal([]byte(source), &n); err != nil {
		t.Fatal(err)
	}
	return n
}
func advancedTestUI(t *testing.T, n *Node, o Options, w, h int) *ui.Tester {
	t.Helper()
	return ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().Padding(12).Background(c.Theme().Background).Children(func() {
			if _, ok := advancedView(c, *n, o); !ok {
				t.Errorf("advanced renderer refused %s", n.Type)
			}
		})
	}, w, h)
}
func advancedClick(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
}
func advancedEvidence(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("GENUI_ADVANCED_EVIDENCE")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name+".png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
	t.Logf("native UI evidence: %s", path)
}
func advancedImageCopy(tt *ui.Tester) *image.RGBA {
	src := tt.Image()
	copy := image.NewRGBA(src.Rect)
	copy.Pix = append(copy.Pix[:0], src.Pix...)
	return copy
}

func TestAdvancedQuizAnswersGradesLocksAndRetries(t *testing.T) {
	n := advancedTestNode(t, `{"type":"quiz","id":"math","question":"2 + 2 = ?","action":"answer","explanation":"两个二相加得到四。","options":[{"label":"3","feedback":"再算一次"},{"label":"4","correct":true,"feedback":"答对了"}]}`)
	events := []Action{}
	tt := advancedTestUI(t, &n, Options{State: NewState(), OnAction: func(a Action) { events = append(events, a) }}, 480, 420)
	advancedClick(t, tt, "3")
	if !tt.HasText("得分 0/1") || !tt.HasText("再算一次") || !tt.HasText("两个二相加得到四。") {
		t.Fatalf("wrong answer feedback missing: %v", tt.Texts())
	}
	_ = tt.Click("4")
	if !tt.HasText("得分 0/1") {
		t.Fatal("answered quiz changed its grade")
	}
	if len(events) != 1 || events[0].Kind != "quiz" || events[0].ID != "answer" || events[0].Value.(map[string]any)["correct"] != false {
		t.Fatalf("wrong-answer event: %+v", events)
	}
	advancedClick(t, tt, "重新作答")
	advancedClick(t, tt, "4")
	if !tt.HasText("得分 1/1") || !tt.HasText("答对了") {
		t.Fatal("correct answer not graded")
	}
	advancedEvidence(t, tt, "quiz-answered")
	n.Fields["id"] = "math-v2"
	tt.Frame()
	if tt.HasText("得分 1/1") {
		t.Fatal("new quiz inherited previous grade")
	}
}
func TestAdvancedQuizMalformedCannotClaimGrade(t *testing.T) {
	n := advancedTestNode(t, `{"type":"quiz","question":"Invalid","options":[{"label":"A","correct":true},{"label":"B","correct":true}]}`)
	tt := advancedTestUI(t, &n, Options{State: NewState()}, 400, 250)
	if !tt.HasText("必须恰有一个正确选项") {
		t.Fatal("bad answer key not diagnosed")
	}
	_ = tt.Click("A")
	if tt.HasText("得分") {
		t.Fatal("ambiguous quiz accepted an answer")
	}
}

func TestAdvancedDiagramDragMovesNodeAndRedrawsConnection(t *testing.T) {
	n := advancedTestNode(t, `{"type":"diagram","id":"system","kind":"architecture","nodes":[{"id":"a","label":"Alpha","description":"Entry service","type":"focal","x":40,"y":40,"w":160,"h":64},{"id":"b","label":"Beta","x":300,"y":150,"w":160,"h":64}],"edges":[{"from":"a","to":"b","label":"request"}]}`)
	state := NewState()
	tt := advancedTestUI(t, &n, Options{State: state}, 640, 470)
	advancedClick(t, tt, "Alpha")
	if !tt.HasText("Entry service") || state.value("system", "") != "a" {
		t.Fatal("node selection did not publish details/value")
	}
	before, ok := tt.Find("Alpha")
	if !ok {
		t.Fatal("node absent")
	}
	old := advancedImageCopy(tt)
	x, y := before.X+before.W/2, before.Y+before.H/2
	tt.Press(x, y)
	tt.Move(x+36, y+28)
	tt.Release(x+36, y+28)
	tt.Frame()
	after, _ := tt.Find("Alpha")
	if after.X-before.X < 30 || after.Y-before.Y < 22 {
		t.Fatalf("drag failed: before=%+v after=%+v", before, after)
	}
	// The middle routing corridor is outside both node boxes. It must change too,
	// otherwise a moving card over a static screenshot could pass this test.
	newImg := tt.Image()
	changed := 0
	for yy := int(before.Y + 82); yy < int(before.Y+100); yy++ {
		for xx := int(before.X + 190); xx < int(before.X+235); xx++ {
			if old.At(xx, yy) != newImg.At(xx, yy) {
				changed++
			}
		}
	}
	if changed < 8 {
		t.Fatalf("connector did not follow dragged node: %d changed pixels", changed)
	}
	advancedEvidence(t, tt, "diagram-dragged")
}

func TestAdvancedSceneOrbitZoomAndResetChangeActualGeometry(t *testing.T) {
	n := advancedTestNode(t, `{"type":"scene3d","title":"Native geometry","background":"#f8fafc","meshes":[{"shape":"box","position":[-1,0.5,0],"rotation":[0.2,0.3,0],"color":"#f97316"},{"shape":"sphere","size":0.55,"position":[0.6,0.5,0],"color":"#2563eb"},{"shape":"torus","size":[0.5,0.14,0.5],"position":[1.5,0.5,0],"color":"#059669"}]}`)
	tt := advancedTestUI(t, &n, Options{State: NewState()}, 640, 380)
	before := advancedImageCopy(tt)
	r, ok := tt.Find("3D 场景：拖动旋转，滚轮缩放")
	if !ok {
		t.Fatal("3D surface absent")
	}
	x, y := r.X+r.W/2, r.Y+r.H/2
	tt.Press(x, y)
	tt.Move(x+70, y+24)
	tt.Release(x+70, y+24)
	orbit := advancedImageCopy(tt)
	if bytes.Equal(before.Pix, orbit.Pix) {
		t.Fatal("orbit drag did not change projected meshes")
	}
	advancedEvidence(t, tt, "scene3d-orbited")
	tt.Scroll(x, y, 0, 180)
	zoom := advancedImageCopy(tt)
	if bytes.Equal(orbit.Pix, zoom.Pix) {
		t.Fatal("wheel did not zoom 3D geometry")
	}
	advancedClick(t, tt, "重置视角")
	reset := tt.Image()
	for yy := int(r.Y + 2); yy < int(r.Y+r.H-2); yy++ {
		for xx := int(r.X + 2); xx < int(r.X+r.W-2); xx++ {
			if before.At(xx, yy) != reset.At(xx, yy) {
				t.Fatal("reset did not restore original projection")
			}
		}
	}
}
func TestAdvancedAllScenePrimitiveMeshesHaveThreeDimensionalGeometry(t *testing.T) {
	for _, shape := range []string{"box", "sphere", "cone", "cylinder", "torus"} {
		t.Run(shape, func(t *testing.T) {
			n := Node{Fields: map[string]any{"shape": shape}}
			triangles, ok := advancedMesh(n, ui.RGB(100, 120, 255))
			if !ok || len(triangles) < 4 {
				t.Fatal("missing mesh")
			}
			minX, maxX, minY, maxY, minZ, maxZ := 1e10, -1e10, 1e10, -1e10, 1e10, -1e10
			for _, triangle := range triangles {
				for _, v := range []advancedVec3{triangle.A, triangle.B, triangle.C} {
					minX = min(minX, v.X)
					maxX = max(maxX, v.X)
					minY = min(minY, v.Y)
					maxY = max(maxY, v.Y)
					minZ = min(minZ, v.Z)
					maxZ = max(maxZ, v.Z)
				}
			}
			if maxX-minX < .5 || maxY-minY < .5 || maxZ-minZ < .5 {
				t.Fatal("primitive is a flat impostor")
			}
		})
	}
}

func TestAdvancedSVGDrawsVectorsAndReportsUnsupportedElements(t *testing.T) {
	n := advancedTestNode(t, `{"type":"svg","title":"Vector red","height":180,"code":"<svg width='200' height='100' xmlns='http://www.w3.org/2000/svg'><path fill='#ff0000' d='M0 0H200V100H0Z'/></svg>"}`)
	tt := advancedTestUI(t, &n, Options{}, 424, 260)
	r, ok := tt.Find("Vector red")
	if !ok {
		t.Fatal("SVG absent")
	}
	img := tt.Image()
	red := 0
	for y := int(r.Y); y < min(img.Rect.Max.Y, int(r.Y+220)); y++ {
		for x := 12; x < img.Rect.Max.X-12; x++ {
			pixel := img.RGBAAt(x, y)
			if pixel.R > 245 && pixel.G < 10 && pixel.B < 10 {
				red++
			}
		}
	}
	if red < 15000 {
		t.Fatalf("native SVG did not paint its vector path: %d red pixels", red)
	}
	advancedEvidence(t, tt, "svg-vector")
	n.Fields["code"] = "<svg width='100' height='100'><rect width='100' height='100' fill='red' filter='url(#f)'/><image href='a.png' width='10' height='10'/></svg>"
	tt.Frame()
	if !tt.HasText("SVG 未绘制的语义") {
		t.Fatal("unsupported SVG pattern not disclosed")
	}
}
func TestAdvancedVisualRequiresRealHostSandbox(t *testing.T) {
	const fragment = `<button id="increment">real HTML</button><script>increment.onclick=()=>increment.textContent='clicked'</script>`
	n := Node{Type: "visual", Fields: map[string]any{"title": `Prototype " < >`, "html": fragment, "marker": "preserve complete authored node"}}
	tt := advancedTestUI(t, &n, Options{}, 420, 250)
	if !tt.HasText("此原型没有被执行") || tt.HasText("real HTML") || tt.HasText("<button") {
		t.Fatal("visual without sandbox pretended to execute HTML")
	}
	calls, document := 0, ""
	o := Options{HTML: func(c *ui.Context, node Node) ui.Element {
		calls++
		if !reflect.DeepEqual(node, n) {
			t.Fatal("HTML host did not receive the complete unchanged authored node")
		}
		document = VisualDocument(node.String("html"), node.String("title"), c.Theme())
		return ui.Text(c, "HOST SANDBOX")
	}}
	tt = advancedTestUI(t, &n, o, 420, 250)
	if calls != 1 || !tt.HasText("HOST SANDBOX") || tt.HasText("此原型没有被执行") || tt.HasText("real HTML") || tt.HasText("<button") {
		t.Fatalf("HTML host hook or content isolation failed: calls=%d texts=%v", calls, tt.Texts())
	}
	for _, required := range []string{`sandbox="allow-scripts"`, `referrerpolicy="no-referrer"`, `connect-src 'none'`, `frame-src about:`, `form-action 'none'`, `object-src 'none'`} {
		if !strings.Contains(document, required) {
			t.Errorf("host document lost isolation boundary %q", required)
		}
	}
	for _, forbidden := range []string{"allow-same-origin", "allow-popups", "mygo.invoke"} {
		if strings.Contains(document, forbidden) {
			t.Errorf("prototype obtained host capability %q", forbidden)
		}
	}
	_, srcdoc, found := strings.Cut(document, `srcdoc="`)
	if !found {
		t.Fatal("HTML host document did not isolate authored content in its child")
	}
	srcdoc, _, _ = strings.Cut(srcdoc, `"`)
	inner := html.UnescapeString(srcdoc)
	if !strings.Contains(inner, fragment) || !strings.Contains(inner, "frame-src 'none'") || strings.Contains(document, fragment) {
		t.Fatal("sandbox changed the authored interactive HTML or leaked it into the policy document")
	}
}

func TestAdvancedEntityOpensSourceAndReportsAction(t *testing.T) {
	n := advancedTestNode(t, `{"type":"entity-card","name":"MyGo","description":"Native toolkit","metadata":[{"label":"Language","value":"Go"}],"href":"https://example.com/toolkit","sourceLabel":"Official","actions":[{"label":"Choose toolkit","action":"choose"}]}`)
	for _, tc := range []struct {
		name  string
		width int
	}{{"390", 390}, {"648", 648}} {
		t.Run(tc.name, func(t *testing.T) {
			events := []Action{}
			tt := advancedTestUI(t, &n, Options{State: NewState(), OnAction: func(a Action) { events = append(events, a) }}, tc.width, 360)
			body, bodyFound := tt.Find("Native toolkit")
			source, sourceFound := tt.Find("Official")
			action, actionFound := tt.Find("Choose toolkit")
			if !bodyFound || !sourceFound || !actionFound || source.X != body.X || action.X < body.X || action.X+action.W > float32(tc.width-12) {
				t.Fatalf("entity actions lost body alignment or overflowed: body=%+v source=%+v action=%+v", body, source, action)
			}
			advancedClick(t, tt, "Official")
			if len(tt.OpenedURLs()) != 1 || tt.OpenedURLs()[0] != "https://example.com/toolkit" {
				t.Fatal("entity source link did not open")
			}
			advancedClick(t, tt, "Choose toolkit")
			want := []Action{{Kind: "action", ID: "choose", Value: map[string]any{"type": "entity-card", "name": "MyGo", "label": "Choose toolkit"}}}
			if !reflect.DeepEqual(events, want) {
				t.Fatalf("entity action changed complete payload: %+v", events)
			}
			advancedEvidence(t, tt, "entity-card-"+tc.name)
		})
	}
}
func TestAdvancedXThreadPreservesTextQuoteAndCopy(t *testing.T) {
	n := advancedTestNode(t, `{"type":"x-post","author":{"name":"Ada Lovelace","handle":"ada","verified":true},"timestamp":"10:00","posts":[{"text":"First line\n\nSecond #Go @native https://example.com/path","quote":{"name":"Grace","handle":"grace","text":"Exact quoted text"}},{"text":"Thread continuation"}]}`)
	tt := advancedTestUI(t, &n, Options{State: NewState()}, 620, 700)
	for _, text := range []string{"Ada Lovelace", "@ada", "Grace", "@grace", "Exact quoted text", "First line\n\nSecond #Go @native", "Thread continuation"} {
		if !tt.HasText(text) {
			t.Fatalf("authored thread content %q missing: %v", text, tt.Texts())
		}
	}
	if tt.HasText("加权字数") || tt.HasText("第 1 条，共 2 条") || tt.HasText("第 2 条，共 2 条") || tt.HasText("X 线程") {
		t.Fatalf("normal thread exposed collapsed metadata: %v", tt.Texts())
	}
	advancedClick(t, tt, "复制帖子 1")
	if tt.Clipboard() != "First line\n\nSecond #Go @native https://example.com/path" || !tt.HasText("已复制") {
		t.Fatalf("copy changed post or omitted feedback: %q texts=%v", tt.Clipboard(), tt.Texts())
	}
	advancedClick(t, tt, "帖子 1 字数与线程")
	if !tt.HasText("第 1 条，共 2 条") || !tt.HasText("加权字数 54/280") {
		t.Fatalf("first post tools lost position or actual weighted count: %v", tt.Texts())
	}
	if _, found := tt.Find("X 加权字数圆环"); !found {
		t.Fatal("first post tools omitted its native counter ring")
	}
	tt.Key(0, ui.KeyEscape)
	if tt.HasText("第 1 条，共 2 条") || tt.HasText("加权字数") {
		t.Fatal("Escape did not dismiss the post metadata popover")
	}
	advancedClick(t, tt, "帖子 2 字数与线程")
	if !tt.HasText("第 2 条，共 2 条") || !tt.HasText("加权字数 19/280") {
		t.Fatalf("second post tools reused first post metadata: %v", tt.Texts())
	}
	advancedEvidence(t, tt, "x-thread-tools")
	tt.Key(0, ui.KeyEscape)
	advancedClick(t, tt, "复制帖子 2")
	if tt.Clipboard() != "Thread continuation" {
		t.Fatalf("copy changed thread continuation: %q", tt.Clipboard())
	}
	advancedEvidence(t, tt, "x-thread")
}
func TestAdvancedXWeightedCounterKnownCases(t *testing.T) {
	for _, tc := range []struct {
		Text string
		Want int
	}{{"abc", 3}, {"中文", 4}, {"e\u0301", 1}, {"👩‍💻", 2}, {"🇨🇳", 2}, {"https://example.com/a-very-long-link", 23}, {"hello @mygo #Go", 15}} {
		if got := advancedXCount(tc.Text); got != tc.Want {
			t.Errorf("%q weighted length=%d want %d", tc.Text, got, tc.Want)
		}
	}
}
func TestAdvancedLinkedInFoldExpandDeviceSwitchAndCopy(t *testing.T) {
	text := strings.Repeat("Readable words ", 28) + "UNIQUE_END"
	n := Node{Type: "linkedin-post", Fields: map[string]any{"text": text, "author": map[string]any{"name": "Ada", "headline": "Researcher"}}}
	tt := advancedTestUI(t, &n, Options{State: NewState()}, 620, 680)
	if tt.HasText("UNIQUE_END") {
		t.Fatal("long post not folded")
	}
	advancedClick(t, tt, "…查看更多")
	if !tt.HasText("UNIQUE_END") {
		t.Fatal("expand did not reveal full authored text")
	}
	advancedClick(t, tt, "手机预览")
	if tt.HasText("UNIQUE_END") {
		t.Fatal("device switch did not restore device-specific fold")
	}
	advancedClick(t, tt, "复制 LinkedIn 帖子")
	if tt.Clipboard() != text {
		t.Fatal("copy did not preserve original full LinkedIn text")
	}
	advancedEvidence(t, tt, "linkedin-folded")
}
func TestAdvancedDisabledAndReadonlyPreventChanges(t *testing.T) {
	n := advancedTestNode(t, `{"type":"quiz","question":"Safe?","options":[{"label":"Yes","correct":true},{"label":"No"}]}`)
	for _, o := range []Options{{}, {State: NewState(), Disabled: true}} {
		tt := advancedTestUI(t, &n, o, 400, 280)
		if !tt.HasText("Safe?") {
			t.Fatal("read-only quiz disappeared")
		}
		_ = tt.Click("Yes")
		if tt.HasText("得分") {
			t.Fatal("read-only/disabled quiz changed")
		}
	}
}
