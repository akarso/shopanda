package theme

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"text/template/parse"

	"github.com/akarso/shopanda/internal/domain/i18n"
)

// TemplateMsgids lists the msgids a template passes to t / tn, in source
// order (PR-2233, i18n extract). name is used in positions (name:line).
// A t / tn call whose msgid is not a quoted string cannot be extracted and
// is reported as a warning. Slot and layout block markers are blanked out
// first (not expanded, which would shift line numbers); they hold no text.
func TemplateMsgids(name, source string) ([]i18n.Msgid, []string, error) {
	source = blankMarkers(source)
	tree := parse.New(name)
	tree.Mode = parse.SkipFuncCheck
	set := map[string]*parse.Tree{}
	if _, err := tree.Parse(source, "", "", set); err != nil {
		return nil, nil, fmt.Errorf("theme: parse %s: %w", name, err)
	}
	type found struct {
		pos parse.Pos
		id  i18n.Msgid
	}
	var uses []found
	var warnings []string
	for _, t := range set {
		t := t
		walkTemplateNode(t.Root, func(cmd *parse.CommandNode) {
			ident, ok := cmd.Args[0].(*parse.IdentifierNode)
			if !ok || (ident.Ident != "t" && ident.Ident != "tn") {
				return
			}
			pos := templateLine(t, cmd)
			if len(cmd.Args) < 2 {
				warnings = append(warnings, fmt.Sprintf("%s: %s without a msgid", pos, ident.Ident))
				return
			}
			s, ok := cmd.Args[1].(*parse.StringNode)
			if !ok {
				warnings = append(warnings, fmt.Sprintf("%s: %s msgid is not a quoted string: %s", pos, ident.Ident, cmd.Args[1]))
				return
			}
			uses = append(uses, found{pos: cmd.Pos, id: i18n.Msgid{ID: s.Text, Plural: ident.Ident == "tn", Pos: pos}})
		})
	}
	sort.SliceStable(uses, func(i, j int) bool { return uses[i].pos < uses[j].pos })
	sort.Strings(warnings)
	out := make([]i18n.Msgid, len(uses))
	for i, u := range uses {
		out[i] = u.id
	}
	return out, warnings, nil
}

// blankMarkers replaces the theme's own markers ({{slot_container "x"}},
// {{layout_blocks "x"}}, {{block "x"}} and their closing tags), which are
// not template syntax, with an empty comment action.
func blankMarkers(source string) string {
	for _, re := range []*regexp.Regexp{slotContainerOpenPattern, layoutBlocksOpenPattern, blockOpenPattern} {
		source = re.ReplaceAllString(source, "{{/* */}}")
	}
	for _, tag := range []string{slotContainerCloseTag, layoutBlocksCloseTag, blockCloseTag} {
		source = strings.ReplaceAll(source, tag, "{{/* */}}")
	}
	return source
}

// templateLine is name:line of n.
func templateLine(t *parse.Tree, n parse.Node) string {
	loc, _ := t.ErrorContext(n)
	if i := strings.LastIndexByte(loc, ':'); i > 0 {
		return loc[:i]
	}
	return loc
}

func walkTemplateNode(n parse.Node, visit func(*parse.CommandNode)) {
	switch n := n.(type) {
	case *parse.ListNode:
		if n == nil {
			return
		}
		for _, c := range n.Nodes {
			walkTemplateNode(c, visit)
		}
	case *parse.ActionNode:
		walkTemplateNode(n.Pipe, visit)
	case *parse.IfNode:
		walkBranch(&n.BranchNode, visit)
	case *parse.RangeNode:
		walkBranch(&n.BranchNode, visit)
	case *parse.WithNode:
		walkBranch(&n.BranchNode, visit)
	case *parse.TemplateNode:
		walkTemplateNode(n.Pipe, visit)
	case *parse.PipeNode:
		if n == nil {
			return
		}
		for _, c := range n.Cmds {
			walkTemplateNode(c, visit)
		}
	case *parse.CommandNode:
		visit(n)
		for _, a := range n.Args {
			walkTemplateNode(a, visit)
		}
	case *parse.ChainNode:
		walkTemplateNode(n.Node, visit)
	}
}

func walkBranch(b *parse.BranchNode, visit func(*parse.CommandNode)) {
	walkTemplateNode(b.Pipe, visit)
	walkTemplateNode(b.List, visit)
	walkTemplateNode(b.ElseList, visit)
}
