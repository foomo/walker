package semanticshape

import (
	"strconv"

	"github.com/foomo/walker/go/internal/htmlnode"
	"golang.org/x/net/html"
)

// TraceStatus is the state of a node in a validation trace
type TraceStatus string

const (
	TraceStatusOK     TraceStatus = "ok"
	TraceStatusInfo   TraceStatus = "info"
	TraceStatusWarn   TraceStatus = "warn"
	TraceStatusError  TraceStatus = "error"
	TraceStatusAbsent TraceStatus = "absent"
)

// the values of TraceNode.Kind: the page, the kinds of shape elements and one
// match of an element with several
const (
	traceKindPage      = "page"
	traceKindElement   = "element"
	traceKindSelector  = "selector"
	traceKindChoice    = "choice"
	traceKindSequence  = "sequence"
	traceKindComponent = "component"
	traceKindLD        = "ld"
	traceKindProp      = "prop"
	traceKindMatch     = "match"
)

// TraceNode is a shape element evaluated in one context - the shape as a
// tree, for tools that show how a page was validated
type TraceNode struct {
	// Kind is page, element, selector, choice, sequence, component, ld, prop or match
	Kind   string
	Label  string
	Path   string
	Source string
	// Rules are the attributes of the shape element as written
	Rules string
	// Status is the worst severity of the node's own findings, absent if an
	// optional element was not found
	Status TraceStatus
	Points int
	Max    int
	// Penalty of the findings of the node and its subtree
	Penalty int
	// Locators of the matched page nodes, the context if nothing matched
	Locators []string
	Findings []*Finding
	Children []*TraceNode
	// Found is false if nothing matched - the locators point to the context then
	Found bool
	// Via is the wildcard the matches were found through, if a wrapper was skipped
	Via string
}

// Trace validates a page like Validate and returns the evaluated shape as a tree
func (r *Root) Trace(group string, htmlBytes []byte) (*Report, *TraceNode, error) {
	return r.validate(group, htmlBytes, true)
}

// String is the kind as a trace node carries it
func (k kind) String() string {
	switch k {
	case kindElement:
		return traceKindElement
	case kindSelector:
		return traceKindSelector
	case kindChoice:
		return traceKindChoice
	case kindSequence:
		return traceKindSequence
	case kindComp:
		return traceKindComponent
	case kindLD:
		return traceKindLD
	case kindProp:
		return traceKindProp
	}
	return "kind(" + strconv.Itoa(int(k)) + ")"
}

// enter adds node to the trace below the current node and makes it current,
// leave restores the parent - both do nothing while not tracing
func (v *validator) enter(node TraceNode) *TraceNode {
	if v.trace == nil {
		return nil
	}
	// a copy: &node would move the argument to the heap on every call, also while not tracing
	n := &TraceNode{}
	*n = node
	v.trace.Children = append(v.trace.Children, n)
	v.traceStack = append(v.traceStack, v.trace)
	v.trace = n
	return n
}

func (v *validator) enterElement(e *element, path string) *TraceNode {
	if v.trace == nil {
		return nil
	}
	return v.enter(TraceNode{
		Kind:   e.kind.String(),
		Label:  e.label,
		Path:   joinPath(path, e.label),
		Source: e.source(),
		Rules:  e.rules,
		Max:    e.max,
	})
}

func (v *validator) leave(n *TraceNode) {
	if n == nil {
		return
	}
	v.trace = v.traceStack[len(v.traceStack)-1]
	v.traceStack = v.traceStack[:len(v.traceStack)-1]
}

// match records the page nodes a trace node matched
func (n *TraceNode) match(nodes ...*html.Node) {
	if n == nil {
		return
	}
	for _, node := range nodes {
		n.Locators = append(n.Locators, htmlnode.Locator(node))
	}
	n.Found = n.Found || len(nodes) > 0
}

// via records the wildcard, if a match sits below a skipped wrapper
func (n *TraceNode) via(container *html.Node, skip *wildcard, nodes []*html.Node) {
	if n == nil || skip == nil {
		return
	}
	for _, node := range nodes {
		if node.Parent != container {
			n.Via = skip.text
			return
		}
	}
}

// context points a trace node, that matched nothing, to where it is missing
func (n *TraceNode) context(container *html.Node) {
	if n == nil || n.Found || container == nil || container.Type != html.ElementNode {
		return
	}
	n.Locators = []string{htmlnode.Locator(container)}
}

func (n *TraceNode) points(points int) {
	if n != nil {
		n.Points = points
	}
}

// canBeAbsent reports the kinds of nodes that are absent when nothing matched -
// a page, a match and a content model never are
func (n *TraceNode) canBeAbsent() bool {
	switch n.Kind {
	case traceKindElement, traceKindSelector, traceKindComponent, traceKindLD, traceKindProp:
		return true
	}
	return false
}

// finish computes status and penalty of the trace below n
func (n *TraceNode) finish() int {
	worst := Severity("")
	n.Penalty = 0
	for _, f := range n.Findings {
		n.Penalty += f.Penalty
		if f.Severity.rank() > worst.rank() {
			worst = f.Severity
		}
	}
	for _, c := range n.Children {
		n.Penalty += c.finish()
	}
	switch {
	case worst != "":
		n.Status = TraceStatus(worst)
	case !n.Found && n.canBeAbsent():
		n.Status = TraceStatusAbsent
	default:
		n.Status = TraceStatusOK
	}
	return n.Penalty
}
