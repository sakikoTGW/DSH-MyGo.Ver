package genui

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/egoist/mygo/ui"
)

type advancedDiagramOracle struct {
	Provenance struct {
		SourceHashes map[string]string `json:"sourceHashes"`
		Kinds        []string          `json:"kinds"`
	} `json:"provenance"`
	Cases []struct {
		Name     string            `json:"name"`
		Spec     Node              `json:"spec"`
		Expected json.RawMessage   `json:"expected"`
		Text     []json.RawMessage `json:"text"`
	} `json:"cases"`
}

func advancedLoadDiagramOracle(t *testing.T) advancedDiagramOracle {
	t.Helper()
	raw, err := os.ReadFile("testdata/advanced_diagram_official_v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus advancedDiagramOracle
	if err = json.Unmarshal(raw, &corpus); err != nil {
		t.Fatal(err)
	}
	return corpus
}
func TestAdvancedDiagramUnmodifiedOfficialSource(t *testing.T) {
	corpus := advancedLoadDiagramOracle(t)
	if len(corpus.Provenance.SourceHashes) != 3 {
		t.Fatal("missing official source provenance")
	}
	for name, want := range corpus.Provenance.SourceHashes {
		raw, err := os.ReadFile(filepath.Join("vendor/diagram", name))
		if err != nil {
			t.Fatal(err)
		}
		hash := sha256.Sum256(raw)
		if got := hex.EncodeToString(hash[:]); got != want {
			t.Errorf("official %s changed: %s != %s", name, got, want)
		}
	}
}
func TestAdvancedDiagramOfficialNodeConformance(t *testing.T) {
	corpus := advancedLoadDiagramOracle(t)
	kinds := map[string]int{}
	if len(corpus.Cases) != 243 || len(corpus.Provenance.Kinds) != 27 {
		t.Fatalf("incomplete official corpus: cases=%d kinds=%d", len(corpus.Cases), len(corpus.Provenance.Kinds))
	}
	for _, test := range corpus.Cases {
		t.Run(test.Name, func(t *testing.T) {
			kinds[test.Spec.String("kind")]++
			raw, err := advancedOfficialDiagramJSON(test.Spec, nil)
			if err != nil {
				t.Fatal(err)
			}
			var got, want map[string]any
			if err = json.Unmarshal([]byte(raw), &got); err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(test.Expected, &want); err != nil {
				t.Fatal(err)
			}
			for i, item := range got["nodes"].([]any) {
				node := item.(map[string]any)
				var wantText any
				if err = json.Unmarshal(test.Text[i], &wantText); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(node["text"], wantText) {
					t.Errorf("node %d grapheme wrapping differs from Node: got %#v want %#v", i, node["text"], wantText)
				}
				delete(node, "text")
			}
			if !reflect.DeepEqual(got, want) {
				g, _ := json.Marshal(got)
				w, _ := json.Marshal(want)
				t.Fatalf("official boxes/paths/labels/bounds differ\ngot %s\nwant %s", g, w)
			}
			// Verify the actual native graph consumes the same result, not just
			// a detached JS helper that the UI can accidentally bypass.
			g := advancedDiagramLayout(test.Spec)
			if g.Error != "" {
				t.Fatal(g.Error)
			}
			var expected advancedDiagramResult
			if err = json.Unmarshal(test.Expected, &expected); err != nil {
				t.Fatal(err)
			}
			if g.Width != expected.Width || g.Height != expected.Height || len(g.Nodes) != len(expected.Nodes) || len(g.Edges) != len(expected.Edges) {
				t.Fatalf("native graph lost official canvas/nodes/edges: %#v", g)
			}
			for i, n := range g.Nodes {
				if n.Box != expected.Nodes[i].Box {
					t.Errorf("native node %d box differs", i)
				}
			}
			for i, e := range g.Edges {
				if e.Path != expected.Edges[i].Path || !reflect.DeepEqual(e.LabelBox, expected.Edges[i].LabelBox) {
					t.Errorf("native edge %d lost official path/mask", i)
				}
				if e.Path != "" && e.NativePath == nil {
					t.Errorf("native edge %d has no native path", i)
				}
			}
		})
	}
	for _, kind := range corpus.Provenance.Kinds {
		if kinds[kind] != 9 {
			t.Errorf("kind %s has %d/9 cases", kind, kinds[kind])
		}
	}
}
func TestAdvancedDiagramDragReroutesWithOfficialGeometry(t *testing.T) {
	corpus := advancedLoadDiagramOracle(t)
	var n Node
	for _, test := range corpus.Cases {
		if test.Name == "tree/branch-tree" {
			n = test.Spec
			break
		}
	}
	if n.Type != "diagram" {
		t.Fatal("fixture absent")
	}
	initial, err := advancedResolveDiagram(n, nil)
	if err != nil {
		t.Fatal(err)
	}
	moved := map[string]ui.Point{"n1": {X: 600, Y: 300}}
	actual := advancedDiagramMovedLayout(n, moved)
	if actual.Error != "" {
		t.Fatal(actual.Error)
	}
	// Independently ask the official coordinate grammar to route the exact
	// moved boxes; rule layout must not overwrite an interactive drag.
	authored := make([]any, len(initial.Nodes))
	for i, placed := range initial.Nodes {
		fields := map[string]any{}
		for k, v := range placed.Node.Fields {
			fields[k] = v
		}
		b := placed.Box
		if point, ok := moved[placed.Node.String("id")]; ok {
			b.X, b.Y = point.X, point.Y
		}
		fields["x"], fields["y"], fields["w"], fields["h"] = b.X, b.Y, b.W, b.H
		authored[i] = fields
	}
	fields := map[string]any{}
	for k, v := range n.Fields {
		fields[k] = v
	}
	fields["kind"], fields["nodes"] = "architecture", authored
	want := advancedDiagramLayout(Node{Type: "diagram", Fields: fields})
	if len(actual.Nodes) != len(want.Nodes) {
		t.Fatal("drag lost nodes")
	}
	changed := false
	for i, node := range actual.Nodes {
		if node.Box != want.Nodes[i].Box {
			t.Errorf("node %s moved incorrectly", node.ID)
		}
	}
	for i, edge := range actual.Edges {
		if edge.Path != want.Edges[i].Path || !reflect.DeepEqual(edge.LabelBox, want.Edges[i].LabelBox) {
			t.Errorf("edge %d did not reroute officially", i)
		}
		if edge.Path != initial.Edges[i].Path {
			changed = true
		}
	}
	if !changed {
		t.Fatal("drag did not reroute any edge")
	}
}
func TestAdvancedDiagramPathMarkerTangent(t *testing.T) {
	for _, test := range []struct {
		path          string
		end, previous ui.Point
	}{
		{"M 0 0 L 40 20", ui.Point{X: 40, Y: 20}, ui.Point{}},
		{"M 0 0 H 20 Q 28 0 28 8 V 48", ui.Point{X: 28, Y: 48}, ui.Point{X: 28, Y: 8}},
	} {
		t.Run(fmt.Sprint(test.path), func(t *testing.T) {
			end, previous := advancedDiagramPathEnd(test.path)
			if end != test.end || previous != test.previous {
				t.Fatalf("%v %v", end, previous)
			}
		})
	}
}
