package sitecheck

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Tags lists every tag of the rules once, sorted.
func (r *Rules) Tags() []string {
	var tags []string
	for i := range r.List {
		for _, tag := range r.List[i].Tags {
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
			return nil, UnknownTagError(tag, known)
		}
	}
	selected := r.Narrow(tags, skip)
	if len(selected.List) == 0 {
		return nil, NoRuleLeftError(tags, skip)
	}
	return selected, nil
}

// Narrow is Select without the checks for unknown tags and an empty result. An
// empty result has no hosts and probes either, nothing is left to look at.
func (r *Rules) Narrow(tags, skip []string) *Rules {
	hasAny := func(rule *Rule, wanted []string) bool {
		return slices.ContainsFunc(rule.Tags, func(t string) bool { return slices.Contains(wanted, t) })
	}
	selected := *r
	selected.List = nil
	for i := range r.List {
		rule := &r.List[i]
		if (len(tags) > 0 && !hasAny(rule, tags)) || hasAny(rule, skip) {
			continue
		}
		selected.List = append(selected.List, *rule)
	}
	if len(selected.List) == 0 {
		selected.Hosts, selected.Probes = nil, nil
	}
	return &selected
}

// ErrUnknownTag and ErrNoRuleLeft are what a tag selection fails with; their
// texts are the start of the messages of UnknownTagError and NoRuleLeftError.
var (
	ErrUnknownTag = errors.New("no rule has the tag")
	ErrNoRuleLeft = errors.New("no rule is left")
)

// UnknownTagError is the error for a tag that none of the known tags is.
func UnknownTagError(tag string, known []string) error {
	if len(known) == 0 {
		return fmt.Errorf("%w %q, the rules have no tags", ErrUnknownTag, tag)
	}
	return fmt.Errorf("%w %q, the tags are: %s", ErrUnknownTag, tag, strings.Join(known, ", "))
}

// NoRuleLeftError is the error for a selection that leaves nothing to run.
func NoRuleLeftError(tags, skip []string) error {
	return fmt.Errorf("%w after selecting the tags %s and skipping %s", ErrNoRuleLeft, quoteList(tags), quoteList(skip))
}

func quoteList(tags []string) string {
	if len(tags) == 0 {
		return "(none)"
	}
	return strings.Join(tags, ", ")
}
