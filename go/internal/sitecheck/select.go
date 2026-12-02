package sitecheck

import (
	"fmt"
	"slices"
	"strings"
)

// Tags lists every tag of the rules once, sorted.
func (r *Rules) Tags() []string {
	var tags []string
	for _, rule := range r.List {
		for _, tag := range rule.Tags {
			if !slices.Contains(tags, tag) {
				tags = append(tags, tag)
			}
		}
	}
	slices.Sort(tags)
	return tags
}

// Select returns the rules to run for a tag selection: with tags, only the rules
// that have at least one of them (an untagged rule is not selected), and
// without the rules that have any of skip, which wins. The hosts, probes and
// decisions of the file stay. A tag that no rule has is an error - selecting
// nothing would pass for the wrong reason - and so is a selection that leaves no
// rule. Skipping a tag no rule has is harmless, Tags lets a caller warn about it.
func (r *Rules) Select(tags, skip []string) (*Rules, error) {
	known := r.Tags()
	for _, tag := range tags {
		if !slices.Contains(known, tag) {
			if len(known) == 0 {
				return nil, fmt.Errorf("no rule has the tag %q, the rules have no tags", tag)
			}
			return nil, fmt.Errorf("no rule has the tag %q, the tags are: %s", tag, strings.Join(known, ", "))
		}
	}
	hasAny := func(rule Rule, wanted []string) bool {
		return slices.ContainsFunc(rule.Tags, func(t string) bool { return slices.Contains(wanted, t) })
	}
	selected := *r
	selected.List = nil
	for _, rule := range r.List {
		if (len(tags) > 0 && !hasAny(rule, tags)) || hasAny(rule, skip) {
			continue
		}
		selected.List = append(selected.List, rule)
	}
	if len(selected.List) == 0 {
		return nil, fmt.Errorf("no rule is left after selecting the tags %s and skipping %s", quoteList(tags), quoteList(skip))
	}
	return &selected, nil
}

func quoteList(tags []string) string {
	if len(tags) == 0 {
		return "(none)"
	}
	return strings.Join(tags, ", ")
}
