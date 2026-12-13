package sitecheck

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const taggedRules = `
ownhosts: [shop.test]
hosts: [www.shop.test]
probes: [https://www.shop.test/sitemap.xml]
decisions: {preload: false}
rules:
  - {id: a, tags: [security, Req-01.1], type: status, expect: 200}
  - {id: b, tags: [performance], type: status, expect: 200}
  - {id: c, type: status, expect: 200}
  - {id: d, tags: [security, performance], type: status, expect: 200}
`

func ids(r *Rules) (out []string) {
	for _, rule := range r.List {
		out = append(out, rule.ID)
	}
	return out
}

func TestSelectByTag(t *testing.T) {
	r := mustLoad(t, taggedRules)

	got, err := r.Select([]string{"security"}, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "d"}, ids(got))

	got, err = r.Select([]string{"Req-01.1", "performance"}, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b", "d"}, ids(got), "any of the tags")

	got, err = r.Select(nil, nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b", "c", "d"}, ids(got), "nothing asked for, nothing left out")
}

func TestSelectSkipTag(t *testing.T) {
	r := mustLoad(t, taggedRules)

	got, err := r.Select(nil, []string{"security"})
	require.NoError(t, err)
	assert.Equal(t, []string{"b", "c"}, ids(got), "an untagged rule stays")

	got, err = r.Select([]string{"security", "performance"}, []string{"Req-01.1"})
	require.NoError(t, err)
	assert.Equal(t, []string{"b", "d"}, ids(got), "skip wins over select")
}

func TestSelectNeedsTagsThatExist(t *testing.T) {
	r := mustLoad(t, taggedRules)

	_, err := r.Select([]string{"securty"}, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `no rule has the tag "securty"`)
	require.ErrorIs(t, err, ErrUnknownTag)
	assert.Contains(t, err.Error(), "security", "it names the tags there are")

	_, err = r.Select([]string{"security", "nope"}, nil)
	require.Error(t, err, "one wrong tag among right ones is still a typo")

	_, err = r.Select(nil, []string{"nope"})
	assert.NoError(t, err, "skipping a tag nobody has is harmless, Tags tells the caller")
}

func TestSelectNeverLeavesNothing(t *testing.T) {
	r := mustLoad(t, taggedRules)
	_, err := r.Select([]string{"performance"}, []string{"performance"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no rule is left")
	assert.ErrorIs(t, err, ErrNoRuleLeft)
}

func TestSelectKeepsTheRestOfTheFileAndTheOriginal(t *testing.T) {
	r := mustLoad(t, taggedRules)
	got, err := r.Select([]string{"performance"}, nil)
	require.NoError(t, err)

	assert.Equal(t, r.OwnHosts, got.OwnHosts)
	assert.Equal(t, r.Hosts, got.Hosts)
	assert.Equal(t, r.Probes, got.Probes)
	assert.Equal(t, r.Decisions, got.Decisions)
	assert.Equal(t, []RuleInfo{{ID: "b", Tags: []string{"performance"}, Type: "status"}, {ID: "d", Tags: []string{"security", "performance"}, Type: "status"}}, got.Active())

	assert.Len(t, r.List, 4, "the loaded rules are not touched")
}

func TestTagsListsEveryTagOnce(t *testing.T) {
	assert.Equal(t, []string{"Req-01.1", "performance", "security"}, mustLoad(t, taggedRules).Tags())
	assert.Empty(t, mustLoad(t, "rules:\n  - {id: a, type: status, expect: 200}\n").Tags())
}
