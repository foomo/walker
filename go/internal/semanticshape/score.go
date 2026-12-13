package semanticshape

import (
	"cmp"
	"slices"
)

// computeMax sets the maximum score of e and its subtree and returns it, see
// SPEC.md 9.2. An infinite maximum is a lint error and counts as 0, so the
// elements around it are not reported again.
func (c *compiler) computeMax(e *element) int {
	var (
		total   int
		bounded bool
	)
	switch e.kind {
	case kindChoice:
		total, bounded = c.choiceMax(e)
	case kindSequence:
		bounded = true
		for _, child := range e.children {
			total += c.computeMax(child)
		}
	default:
		perNode, perNodeBounded := e.score, e.scorePer == scorePerNode || e.score == 0
		if e.kind == kindComp {
			perNode, perNodeBounded = c.componentMax(e.comp), true
		}
		for _, child := range e.children {
			perNode += c.computeMax(child)
		}
		bounded = perNodeBounded
		e.nodeMax = perNode
		if !perNodeBounded || (e.scoreMax != unbounded && perNode > e.scoreMax) {
			e.nodeMax = e.scoreMax
		}
		switch {
		case e.occ.max == unbounded && (perNode > 0 || !perNodeBounded):
			bounded = false
		case e.occ.max != unbounded:
			total = e.occ.max * perNode
		}
	}
	if e.scoreMax != unbounded {
		if !bounded || total > e.scoreMax {
			total = e.scoreMax
		}
		bounded = true
	}
	if !bounded {
		c.errs = append(c.errs, LintError{File: e.file, Line: e.line, Message: "the maximum score is unbounded, add score-max"})
		total = 0
	}
	e.max = total
	return total
}

// choiceMax is the best combination of instances: first the minimum of every
// component, then the most valuable ones up to their own and the choice's max.
// It reports false if that combination has no limit.
func (c *compiler) choiceMax(e *element) (int, bool) {
	type item struct {
		use   *element
		per   int
		taken int
	}
	items := make([]*item, len(e.children))
	for i, use := range e.children {
		// a use on its own may be unbounded, only the combination counts
		items[i] = &item{use: use, per: c.componentMax(use.comp)}
	}
	slots := e.occ.max
	take := func(it *item, want int) bool {
		if want == unbounded && slots == unbounded {
			return it.per == 0
		}
		n := want
		if n == unbounded || (slots != unbounded && n > slots) {
			n = slots
		}
		it.taken += n
		if slots != unbounded {
			slots -= n
		}
		return true
	}
	bounded := true
	for _, it := range items {
		take(it, it.use.occ.min)
	}
	sorted := slices.Clone(items)
	slices.SortStableFunc(sorted, func(a, b *item) int { return cmp.Compare(b.per, a.per) })
	for _, it := range sorted {
		remaining := unbounded
		if it.use.occ.max != unbounded {
			remaining = it.use.occ.max - it.taken
		}
		if !take(it, remaining) {
			bounded = false
		}
	}
	total := 0
	for _, it := range items {
		points := it.taken * it.per
		if it.use.scoreMax != unbounded && points > it.use.scoreMax {
			points = it.use.scoreMax
		}
		total += points
	}
	return total, bounded
}

func (c *compiler) componentMax(comp *component) int {
	switch comp.maxState {
	case maxDone:
		return comp.max
	case maxComputing:
		// a component containing itself - its own maximum can not count twice
		return 0
	}
	comp.maxState = maxComputing
	total := 0
	for _, e := range comp.body {
		total += c.computeMax(e)
	}
	comp.max = total
	comp.maxState = maxDone
	return total
}
