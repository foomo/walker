package semanticshape

import "slices"

// tagFilter selects the elements whose findings are reported. With include,
// only elements that carry one of the tags report; their ancestors are kept for
// structure but report nothing. An element that carries a skipped tag, and
// everything below it, reports nothing.
type tagFilter struct {
	include, skip []string
}

// Tags lists the tags of all shape elements once, sorted.
func (r *Root) Tags() []string {
	tags := make([]string, 0, len(r.tags))
	for tag := range r.tags {
		tags = append(tags, tag)
	}
	slices.Sort(tags)
	return tags
}

// WithTags returns a root that reports only some findings: with include, the
// findings of elements that carry one of the tags, and without the findings of
// elements that carry one of skip, which wins. Such a run has no score, the
// maximum would count elements that were left out. The root itself is not changed.
func (r *Root) WithTags(include, skip []string) *Root {
	if len(include) == 0 && len(skip) == 0 {
		return r
	}
	filtered := *r
	filtered.filter = &tagFilter{include: slices.Clone(include), skip: slices.Clone(skip)}
	return &filtered
}

type tagFrame struct {
	tags    []string
	skipped bool
}

func intersects(a, b []string) bool {
	return slices.ContainsFunc(a, func(t string) bool { return slices.Contains(b, t) })
}

// push makes e the element that findings belong to, until the returned func is called
func (v *validator) push(e *element) func() {
	frame := tagFrame{tags: e.tags}
	if n := len(v.frames); n > 0 {
		frame.skipped = v.frames[n-1].skipped
	}
	if v.filter != nil && intersects(e.tags, v.filter.skip) {
		frame.skipped = true
	}
	v.frames = append(v.frames, frame)
	return func() { v.frames = v.frames[:len(v.frames)-1] }
}

// current is the tags of the element findings belong to and whether it reports
func (v *validator) current() (tags []string, reports bool) {
	if len(v.frames) == 0 {
		return nil, v.filter == nil || len(v.filter.include) == 0
	}
	frame := v.frames[len(v.frames)-1]
	if frame.skipped {
		return frame.tags, false
	}
	return frame.tags, v.filter == nil || len(v.filter.include) == 0 || intersects(frame.tags, v.filter.include)
}
