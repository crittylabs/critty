package tui

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

type outlineNode struct {
	parent, depth, end int // end is the index after the subtree
	collapsed          bool
}

type outlineTree struct {
	source  any
	symbols []outlineSymbol
	nodes   []outlineNode
	indices []int // visible rows, in source order
	rows    []outlineSymbol
}

func newOutlineTree(source any, symbols []outlineSymbol) *outlineTree {
	tree := &outlineTree{source: source, symbols: symbols, nodes: make([]outlineNode, len(symbols))}
	var ancestors []int
	for i, symbol := range symbols {
		for len(ancestors) > 0 && symbols[ancestors[len(ancestors)-1]].level >= symbol.level {
			tree.nodes[ancestors[len(ancestors)-1]].end = i
			ancestors = ancestors[:len(ancestors)-1]
		}
		node := outlineNode{parent: -1, depth: len(ancestors), end: len(symbols)}
		if len(ancestors) > 0 {
			node.parent = ancestors[len(ancestors)-1]
		}
		tree.nodes[i] = node
		ancestors = append(ancestors, i)
	}
	tree.rebuildRows()
	return tree
}

func (tree *outlineTree) rebuildRows() {
	tree.indices = tree.indices[:0]
	tree.rows = tree.rows[:0]
	for i := 0; i < len(tree.nodes); {
		tree.indices = append(tree.indices, i)
		tree.rows = append(tree.rows, tree.symbols[i])
		if tree.nodes[i].collapsed {
			i = tree.nodes[i].end
		} else {
			i++
		}
	}
}

func (tree *outlineTree) setCollapsed(start, end int, collapsed bool) {
	for i := start; i < end; i++ {
		if tree.nodes[i].end > i+1 {
			tree.nodes[i].collapsed = collapsed
		}
	}
}

func (tree *outlineTree) collapseSiblingBranches(selected int) {
	for i := selected; i >= 0; i = tree.nodes[i].parent {
		node := tree.nodes[i]
		start, end := 0, len(tree.nodes)
		if node.parent >= 0 {
			start, end = node.parent+1, tree.nodes[node.parent].end
		}
		tree.setCollapsed(start, i, true)
		tree.setCollapsed(node.end, end, true)
	}
}

func (m *AppModel) handleOutlineTreeKey(msg tea.KeyPressMsg) bool {
	o := &m.outline
	tree := o.tree
	if len(o.rows) == 0 {
		return false
	}
	current := tree.indices[max(0, o.active)]
	next := current
	node := &tree.nodes[current]
	hasChildren := node.end > current+1
	switch {
	case key.Matches(msg, keys.TreeParent):
		if node.parent >= 0 {
			next = node.parent
		}
	case key.Matches(msg, keys.TreeLeft):
		if hasChildren && !node.collapsed {
			node.collapsed = true
		} else if node.parent >= 0 {
			next = node.parent
		}
	case key.Matches(msg, keys.TreeRight):
		if node.collapsed {
			node.collapsed = false
		} else if hasChildren {
			next++
		}
	case key.Matches(msg, keys.TreeExpandBranch, keys.TreeCollapseBranch):
		tree.setCollapsed(current, node.end, key.Matches(msg, keys.TreeCollapseBranch))
	case key.Matches(msg, keys.TreeExpandAll):
		tree.setCollapsed(0, len(tree.nodes), false)
	case key.Matches(msg, keys.TreeCollapseSiblings):
		tree.collapseSiblingBranches(current)
	case key.Matches(msg, keys.TreeDescendLevel):
		for i := range tree.nodes {
			if tree.nodes[i].depth <= node.depth {
				tree.nodes[i].collapsed = false
			}
		}
		if hasChildren {
			next++
		}
	case key.Matches(msg, keys.TreeAscendLevel, keys.TreeLimitLevel):
		if key.Matches(msg, keys.TreeAscendLevel) {
			if node.parent < 0 {
				return true
			}
			next = node.parent
		}
		depth := tree.nodes[next].depth
		for _, i := range tree.indices {
			if i != next && tree.nodes[i].depth == depth && tree.nodes[i].end > i+1 {
				tree.nodes[i].collapsed = true
			}
		}
	default:
		return false
	}
	tree.rebuildRows()
	if next != current {
		m.jumpOutlineLine(tree.symbols[next].line)
	} else {
		m.updateCommentSidebar()
	}
	return true
}
