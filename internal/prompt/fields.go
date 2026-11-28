package prompt

import (
	"fmt"
	"text/template/parse"
)

// Check root field references even in branches the current execution skips.
// Inside with and range, dot may refer to a different value.
func checkFields(node parse.Node, data map[string]any, rootDot bool) error {
	field := func(name string) error {
		if _, ok := data[name]; !ok {
			return fmt.Errorf("unknown field .%s at byte %d", name, node.Position())
		}
		return nil
	}
	walk := func(nodes ...parse.Node) error {
		for _, child := range nodes {
			if err := checkFields(child, data, rootDot); err != nil {
				return err
			}
		}
		return nil
	}
	branch := func(node *parse.BranchNode, bodyDot bool) error {
		if err := walk(node.Pipe, node.ElseList); err != nil {
			return err
		}
		return checkFields(node.List, data, bodyDot)
	}
	switch n := node.(type) {
	case *parse.FieldNode:
		if rootDot {
			return field(n.Ident[0])
		}
	case *parse.ListNode:
		if n != nil {
			return walk(n.Nodes...)
		}
	case *parse.ActionNode:
		return walk(n.Pipe)
	case *parse.IfNode:
		return branch(&n.BranchNode, rootDot)
	case *parse.WithNode:
		return branch(&n.BranchNode, false)
	case *parse.RangeNode:
		return branch(&n.BranchNode, false)
	case *parse.TemplateNode:
		return walk(n.Pipe)
	case *parse.PipeNode:
		if n != nil {
			for _, cmd := range n.Cmds {
				if err := walk(cmd.Args...); err != nil {
					return err
				}
			}
		}
	case *parse.ChainNode:
		if _, isDot := n.Node.(*parse.DotNode); isDot && rootDot {
			return field(n.Field[0])
		}
		return walk(n.Node)
	}
	return nil
}
