package genui

import "strings"

// mfenced is the MathML shorthand for an mrow containing explicit fence and
// separator operators. KaTeX currently emits the expanded form; using that
// same layout keeps both representations consistent without a second engine.
func basicsMathFenced(n *basicsMathNode, st basicsMathStyle, depth int) (basicsMathBox, error) {
	open, hasOpen := n.attr["open"]
	if !hasOpen {
		open = "("
	}
	close, hasClose := n.attr["close"]
	if !hasClose {
		close = ")"
	}
	separators, hasSeparators := n.attr["separators"]
	if !hasSeparators {
		separators = ","
	}
	seps := []rune(strings.Join(strings.Fields(separators), ""))
	row := &basicsMathNode{tag: "mrow"}
	if open != "" {
		row.children = append(row.children, &basicsMathNode{tag: "mo", text: open, attr: map[string]string{"fence": "true"}})
	}
	for i, child := range n.children {
		if i > 0 && len(seps) > 0 {
			row.children = append(row.children, &basicsMathNode{tag: "mo", text: string(seps[min(i-1, len(seps)-1)]), attr: map[string]string{"separator": "true", "stretchy": "false"}})
		}
		row.children = append(row.children, child)
	}
	if close != "" {
		row.children = append(row.children, &basicsMathNode{tag: "mo", text: close, attr: map[string]string{"fence": "true"}})
	}
	return basicsMathLayout(row, st, depth+1)
}
