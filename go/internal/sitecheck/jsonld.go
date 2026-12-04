package sitecheck

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
)

// ldProfiles are the properties of the types that search engines need for rich
// results; a rule's require adds to them.
var ldProfiles = map[string]map[string][]string{
	"rich-results": {
		"Product":        {"name", "offers.price", "offers.priceCurrency", "offers.availability"},
		"BreadcrumbList": {"itemListElement.position", "itemListElement.name"},
		"ItemList":       {"itemListElement"},
	},
}

type ldEntity struct {
	block int
	types []string
	data  map[string]any
}

// ldEntities reads the JSON-LD of the page: the entities of every block, the
// members of a @graph included. A block that is not valid JSON is a problem.
func ldEntities(doc *goquery.Document) (entities []ldEntity, problems []string) {
	doc.Find(jsonldSelector).Each(func(i int, s *goquery.Selection) {
		var data any
		if err := json.Unmarshal([]byte(s.Text()), &data); err != nil {
			problems = append(problems, fmt.Sprintf("JSON-LD block %d is not valid JSON: %v", i+1, err))
			return
		}
		var add func(node any)
		add = func(node any) {
			switch v := node.(type) {
			case []any:
				for _, item := range v {
					add(item)
				}
			case map[string]any:
				if types := ldTypes(v["@type"]); len(types) > 0 {
					entities = append(entities, ldEntity{block: i + 1, types: types, data: v})
				}
				if graph, ok := v["@graph"]; ok {
					add(graph)
				}
			}
		}
		add(data)
	})
	return entities, problems
}

func ldTypes(t any) []string {
	switch v := t.(type) {
	case string:
		return []string{v}
	case []any:
		var out []string
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func (rule *Rule) checkJSONLD(doc *goquery.Document, pageURL *url.URL) []vo.CheckFinding {
	page := pageURL.String()
	entities, problems := ldEntities(doc)
	var out []vo.CheckFinding
	for _, p := range problems {
		out = append(out, rule.finding(page, "%s", p))
	}
	for _, t := range rule.Types {
		if !slices.ContainsFunc(entities, func(e ldEntity) bool { return slices.Contains(e.types, t) }) {
			out = append(out, rule.finding(page, "no %s in the JSON-LD", t))
		}
	}
	for _, t := range sortedKeys(rule.require()) {
		for _, e := range entities {
			if !slices.Contains(e.types, t) {
				continue
			}
			for _, path := range rule.require()[t] {
				if !ldHasValue(e.data, strings.Split(path, ".")) {
					out = append(out, rule.finding(page, "%s (JSON-LD block %d): %s is missing", t, e.block, path))
				}
			}
		}
	}
	return append(out, rule.ldConflicts(page, entities)...)
}

// ldConflicts finds entities of one type, in different blocks or graph members,
// that disagree on a property. Entities with different @id are different things
// and entities that agree are plain duplicates, which do no harm to the data.
func (rule *Rule) ldConflicts(page string, entities []ldEntity) []vo.CheckFinding {
	var out []vo.CheckFinding
	reported := map[string]bool{}
	for i, a := range entities {
		for _, b := range entities[i+1:] {
			if differentID(a.data, b.data) {
				continue
			}
			for _, t := range a.types {
				if !slices.Contains(b.types, t) {
					continue
				}
				for _, key := range sortedKeys(a.data) {
					bv, ok := b.data[key]
					if !ok || strings.HasPrefix(key, "@") || reported[t+" "+key] || canonicalJSON(a.data[key]) == canonicalJSON(bv) {
						continue
					}
					reported[t+" "+key] = true
					out = append(out, rule.finding(page, "%s: JSON-LD blocks %d and %d disagree on %s", t, a.block, b.block, key))
				}
			}
		}
	}
	return out
}

func differentID(a, b map[string]any) bool {
	ida, okA := a["@id"].(string)
	idb, okB := b["@id"].(string)
	return okA && okB && ida != idb
}

func canonicalJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// ldHasValue says whether the path leads to a value that is not empty, through
// objects and through arrays (any element will do)
func ldHasValue(node any, path []string) bool {
	switch v := node.(type) {
	case []any:
		return slices.ContainsFunc(v, func(item any) bool { return ldHasValue(item, path) })
	case map[string]any:
		if len(path) == 0 {
			return len(v) > 0
		}
		child, ok := v[path[0]]
		return ok && ldHasValue(child, path[1:])
	case string:
		return len(path) == 0 && strings.TrimSpace(v) != ""
	case nil:
		return false
	}
	return len(path) == 0
}

// require is the required properties of the rule joined with its profile's
func (rule *Rule) require() map[string]StringList {
	out := map[string]StringList{}
	for t, paths := range ldProfiles[rule.Profile] {
		out[t] = append(StringList(nil), paths...)
	}
	for t, paths := range rule.Require {
		for _, p := range paths {
			if !out[t].contains(p) {
				out[t] = append(out[t], p)
			}
		}
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func lintJSONLD(rule *Rule, add func(string, string, ...any)) {
	if rule.Profile != "" {
		if _, ok := ldProfiles[rule.Profile]; !ok {
			add("profile", "unknown profile %q, want %s", rule.Profile, strings.Join(sortedKeys(ldProfiles), ", "))
		}
	}
	for t, paths := range rule.Require {
		for _, p := range paths {
			if strings.TrimSpace(p) == "" {
				add("require", "%s: property paths must not be empty", t)
			}
		}
	}
}
