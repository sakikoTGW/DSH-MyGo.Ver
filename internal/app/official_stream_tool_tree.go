package app

import "github.com/egoist/mygo/ui"

// toolTreeNode is one projected tool call and its recursively nested subcalls.
type toolTreeNode struct {
	message  transcriptMessage
	children []*toolTreeNode
}

// toolTreeRoots groups tool calls by ParentCallID without changing the order in
// which roots or sibling calls appear in messages. Calls whose parent is not in
// this window are kept as roots so a partial transcript remains renderable.
func toolTreeRoots(messages []transcriptMessage) []*toolTreeNode {
	nodes := make([]*toolTreeNode, 0, len(messages))
	byCallID := make(map[string]*toolTreeNode, len(messages))
	for _, message := range messages {
		// The renderer is only handed tool messages, but ignore unrelated rows
		// defensively so they cannot become synthetic roots in the call tree.
		if message.Tool == nil && message.Kind != "tool" && message.Role != "tool" {
			continue
		}
		node := &toolTreeNode{message: message}
		nodes = append(nodes, node)
		if message.Tool != nil && message.Tool.CallID != "" {
			// Call IDs identify a projected call. In malformed duplicate-ID
			// input, attach children to the first occurrence deterministically.
			if _, exists := byCallID[message.Tool.CallID]; !exists {
				byCallID[message.Tool.CallID] = node
			}
		}
	}

	// Resolve parent edges before appending children. This also lets a child
	// precede its parent in the input while preserving sibling input order.
	parentOf := make(map[*toolTreeNode]*toolTreeNode, len(nodes))
	for _, node := range nodes {
		if node.message.Tool == nil || node.message.Tool.ParentCallID == "" {
			continue
		}
		parent := byCallID[node.message.Tool.ParentCallID]
		if parent != nil && parent != node {
			parentOf[node] = parent
		}
	}

	// A cycle cannot be represented as a tree. Break one edge per cycle so
	// malformed persisted input cannot disappear from the roots or recurse
	// forever during rendering.
	state := make(map[*toolTreeNode]uint8, len(nodes))
	var resolve func(*toolTreeNode)
	resolve = func(node *toolTreeNode) {
		if state[node] == 2 {
			return
		}
		state[node] = 1
		if parent := parentOf[node]; parent != nil {
			if state[parent] == 1 {
				delete(parentOf, node)
			} else {
				resolve(parent)
			}
		}
		state[node] = 2
	}
	for _, node := range nodes {
		resolve(node)
	}

	roots := make([]*toolTreeNode, 0, len(nodes))
	for _, node := range nodes {
		if parent := parentOf[node]; parent != nil {
			parent.children = append(parent.children, node)
		} else {
			roots = append(roots, node)
		}
	}
	return roots
}

// toolTreeView renders a call row followed by its subcalls. toolView owns the
// disclosure state for each row, so expanding one call never opens its parent.
func (a *desktop) toolTreeView(c *ui.Context, node *toolTreeNode, depth int) {
	if node == nil {
		return
	}
	a.toolView(c, node.message)

	if len(node.children) == 0 || (node.message.Tool != nil && node.message.Tool.Status == "preparing") {
		return
	}

	// ToolCallTree.module.css:5-12 places each subcall list 22px below its
	// parent, with an 8px text inset, a half-pixel guide and 4px sibling gap.
	ui.Column(c).FillWidth().Margin(4, 0, 2, 22).Padding(0, 0, 0, 8).
		BorderStartWidth(0.5).BorderColor(c.Theme().Border).Gap(4).Children(func() {
		for _, child := range node.children {
			a.toolTreeView(c, child, depth+1)
		}
	})
}

// toolTreeRootFor returns the tree root whose message is m, built from the whole
// transcript so its children are complete. nil means m is not a root (or the
// transcript holds no tool calls).
func (a *desktop) toolTreeRootFor(m transcriptMessage) *toolTreeNode {
	for _, root := range toolTreeRoots(a.transcript.rows) {
		if root.message.ID == m.ID {
			return root
		}
	}
	return nil
}

// toolTreeFor draws each root once; descendants are emitted recursively under
// their parent rather than being flattened back into the surrounding flow.
func (a *desktop) toolTreeFor(c *ui.Context, messages []transcriptMessage) {
	for _, root := range toolTreeRoots(messages) {
		a.toolTreeView(c, root, 0)
	}
}
