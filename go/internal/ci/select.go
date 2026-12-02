package ci

import (
	"slices"

	"github.com/foomo/walker/go/internal/semanticshape"
	"github.com/foomo/walker/go/internal/sitecheck"
)

// Tags lists the tags of the shapes and the checks once, sorted. Either may be nil.
func Tags(root *semanticshape.Root, rules *sitecheck.Rules) []string {
	var tags []string
	if root != nil {
		tags = root.Tags()
	}
	if rules != nil {
		for _, tag := range rules.Tags() {
			if !slices.Contains(tags, tag) {
				tags = append(tags, tag)
			}
		}
	}
	slices.Sort(tags)
	return tags
}

// SelectTags narrows shapes and checks to a tag selection: with tags, the
// elements and rules that carry one of them, without those that carry one of
// skip, which wins. What has none of the tags asked for is dropped, so a tag that
// only the checks have leaves the shapes out and the other way round. A tag that
// neither has is an error, and so is a selection that leaves nothing. The
// results are nil if nothing of that kind is left; the arguments are not changed.
func SelectTags(root *semanticshape.Root, rules *sitecheck.Rules, tags, skip []string) (*semanticshape.Root, *sitecheck.Rules, error) {
	known := Tags(root, rules)
	for _, tag := range tags {
		if !slices.Contains(known, tag) {
			return nil, nil, sitecheck.UnknownTagError(tag, known)
		}
	}
	if root != nil {
		shapeTags := root.Tags()
		include, skipped := within(tags, shapeTags), within(skip, shapeTags)
		if len(tags) > 0 && len(include) == 0 {
			root = nil
		} else {
			root = root.WithTags(include, skipped)
		}
	}
	if rules != nil {
		if rules = rules.Narrow(tags, skip); len(rules.List) == 0 {
			rules = nil
		}
	}
	if root == nil && rules == nil {
		return nil, nil, sitecheck.NoRuleLeftError(tags, skip)
	}
	return root, rules, nil
}

// within are the wanted tags that are in known
func within(wanted, known []string) []string {
	var out []string
	for _, tag := range wanted {
		if slices.Contains(known, tag) {
			out = append(out, tag)
		}
	}
	return out
}
