package sitecheck

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/andybalholm/cascadia"
	yaml "gopkg.in/yaml.v3"
)

type Rules struct {
	OwnHosts  []string        `yaml:"ownhosts"`
	Hosts     []string        `yaml:"hosts"`
	Probes    []string        `yaml:"probes"`
	Decisions map[string]bool `yaml:"decisions"`
	// Oracle holds expected values by page: the key is a url, or a path with
	// an optional query, the value the fields of that page. OracleFile names a
	// yaml or json file of the same shape, relative to the rule file.
	Oracle     map[string]map[string]any `yaml:"oracle"`
	OracleFile string                    `yaml:"oracle-file"`
	List       []Rule                    `yaml:"rules"`

	keyLines map[string]int
}

type Rule struct {
	ID          string                `yaml:"id"`
	Tags        StringList            `yaml:"tags"`
	Type        RuleType              `yaml:"type"`
	Severity    string                `yaml:"severity"`
	Scope       string                `yaml:"scope"`
	When        When                  `yaml:"when"`
	EnabledIf   string                `yaml:"enabled-if"`
	DisabledIf  string                `yaml:"disabled-if"`
	Name        string                `yaml:"name"`
	Count       *int                  `yaml:"count"`
	Value       *ValueMatch           `yaml:"value"`
	Contains    string                `yaml:"contains"`
	AbsentText  string                `yaml:"absent-text"`
	Expect      StringList            `yaml:"expect"`
	From        string                `yaml:"from"`
	To          string                `yaml:"to"`
	Hops        *int                  `yaml:"hops"`
	MaxHops     *int                  `yaml:"max-hops"`
	Target      *Target               `yaml:"target"`
	Code        int                   `yaml:"code"`
	Forbid      string                `yaml:"forbid"`
	Ignore      []string              `yaml:"ignore"`
	Accept      []string              `yaml:"accept"`
	Refuse      []string              `yaml:"refuse"`
	Verify      bool                  `yaml:"verify"`
	Names       []string              `yaml:"names"`
	MinDays     int                   `yaml:"min-days"`
	Select      StringList            `yaml:"select"`
	Sample      int                   `yaml:"sample"`
	Request     *Request              `yaml:"request"`
	Check       CheckType             `yaml:"check"`
	GroupBy     string                `yaml:"group-by"`
	Attr        string                `yaml:"attr"`
	Sources     []Source              `yaml:"sources"`
	ForbidURL   string                `yaml:"forbid-url"`
	RequireURL  string                `yaml:"require-url"`
	Follow      bool                  `yaml:"follow"`
	Self        bool                  `yaml:"self"`
	Agent       string                `yaml:"agent"`
	Normalize   StringList            `yaml:"normalize"`
	Optional    bool                  `yaml:"optional"`
	Field       string                `yaml:"field"`
	Min         *int                  `yaml:"min"`
	Max         *int                  `yaml:"max"`
	Declared    *Source               `yaml:"declared"`
	Types       StringList            `yaml:"types"`
	Require     map[string]StringList `yaml:"require"`
	Profile     string                `yaml:"profile"`
	Match       string                `yaml:"match"`
	Variants    []Variant             `yaml:"variants"`
	Compare     string                `yaml:"compare"`
	Strip       []string              `yaml:"strip"`
	MaxBytes    *int                  `yaml:"max-bytes"`
	MaxShare    *int                  `yaml:"max-share"`
	Compress    string                `yaml:"compress"`
	Link        string                `yaml:"link"`
	AllowFile   string                `yaml:"allow-file"`
	URLsFile    string                `yaml:"urls-file"`
	RequireFile string                `yaml:"require-file"`
	Absolute    bool                  `yaml:"absolute"`
	// Key names the attribute of a selected element that tells under which
	// name it refers to the url (hreflang), KeyRegex keeps the first capture
	// group of it and drops the elements it does not match
	Key      string `yaml:"key"`
	KeyRegex string `yaml:"key-regex"`
	// Sitemaps selects the sitemaps by url, {key} stands for the key of a reference
	Sitemaps string `yaml:"sitemaps"`
	// RequireAgents are the User-agent groups a robots-file rule wants in the
	// file, RequireSitemap the regex one Sitemap line has to match, DenyAll
	// whether the file disallows the whole site for Agent (default *)
	RequireAgents   StringList      `yaml:"require-agents"`
	RequireSitemap  string          `yaml:"require-sitemap"`
	DenyAll         *bool           `yaml:"deny-all"`
	One             bool            `yaml:"one"`
	NonEmpty        bool            `yaml:"non-empty"`
	Distinct        bool            `yaml:"distinct"`
	DistinctWords   bool            `yaml:"distinct-words"`
	Equals          StringList      `yaml:"equals"`
	StartsWith      StringList      `yaml:"starts-with"`
	EndsWith        StringList      `yaml:"ends-with"`
	MinLength       *int            `yaml:"min-length"`
	MaxLength       *int            `yaml:"max-length"`
	Artefacts       bool            `yaml:"artefacts"`
	Separators      StringList      `yaml:"separators"`
	USP             *USP            `yaml:"usp"`
	Template        string          `yaml:"template"`
	Actual          *Source         `yaml:"actual"`
	Slots           map[string]Slot `yaml:"slots"`
	Shorten         string          `yaml:"shorten"`
	ShortenSlots    StringList      `yaml:"shorten-slots"`
	Separator       string          `yaml:"separator"`
	KeepSegments    *int            `yaml:"keep-segments"`
	Width           *int            `yaml:"width"`
	Height          *int            `yaml:"height"`
	DeclaredWidth   *Source         `yaml:"declared-width"`
	DeclaredHeight  *Source         `yaml:"declared-height"`
	FormFactor      string          `yaml:"form-factor"`
	Runs            int             `yaml:"runs"`
	LighthouseMajor *int            `yaml:"lighthouse-major"`
	SendHeaders     bool            `yaml:"send-headers"`
	MaxLCP          *time.Duration  `yaml:"max-lcp"`
	MaxFCP          *time.Duration  `yaml:"max-fcp"`
	MaxTBT          *time.Duration  `yaml:"max-tbt"`
	MaxLCPWorst     *time.Duration  `yaml:"max-lcp-worst"`
	MaxTask         *time.Duration  `yaml:"max-task"`
	MaxTTFB         *time.Duration  `yaml:"max-ttfb"`
	MaxCLS          *float64        `yaml:"max-cls"`
	MinScore        *int            `yaml:"min-score"`
	LCPElement      *ElementRule    `yaml:"lcp-element"`
	ForbidShift     StringList      `yaml:"forbid-shift"`
	AllowOrigins    StringList      `yaml:"allow-origins"`
	FontDisplay     StringList      `yaml:"font-display"`
	// AllowParams are the query parameters that may stay: in the canonical of
	// a canonical-of rule, on the urls a reference rule reads. Empty allows none.
	AllowParams   StringList `yaml:"allow-params"`
	ParamOrder    string     `yaml:"param-order"`
	StripFragment bool       `yaml:"strip-fragment"`
	// Text and Fingerprint make a cross-page rule compare the text of the
	// selected elements instead of an attribute; main hashes it
	Text        bool   `yaml:"text"`
	Fingerprint string `yaml:"fingerprint"`
	// Own limits a reference rule to the urls on the ownhosts
	Own bool `yaml:"own"`
	// OnStatus are the response statuses a page rule judges the page of,
	// 2xx by default
	OnStatus StringList `yaml:"on-status"`
	// MaxDuplicateDownloads is how many urls may be downloaded more than once
	MaxDuplicateDownloads *int `yaml:"max-duplicate-downloads"`
	Percentile            *int `yaml:"percentile"`
	Requests              *int `yaml:"requests"`
	Warmup                *int `yaml:"warmup"`

	line     int
	keyLines map[string]int
	// paramPolicy is set when allow-params is, an empty list included
	paramPolicy bool
	groupRe     *regexp.Regexp

	forbidRe, requireRe *regexp.Regexp
	sitemapRe           *regexp.Regexp
	keyRe               *regexp.Regexp
	matchRe             *regexp.Regexp
	stripRe             []*regexp.Regexp
	list, requireList   *urlList
	normalizeRe         []*regexp.Regexp
	forbidTextRe        *regexp.Regexp
	nodes               []templateNode
	lcpForbidRe         []*regexp.Regexp
	shiftForbidRe       []*regexp.Regexp
	selectors           []cascadia.Selector
	linkSelector        cascadia.Selector
	separators          []separator
}

// Target is the url a redirect rule expects a request to end on, derived from the
// requested url: what is set is replaced, what is not is kept. The query string
// is never touched.
type Target struct {
	Scheme             string `yaml:"scheme"`
	Host               string `yaml:"host"`
	LowercasePath      bool   `yaml:"lowercase-path"`
	StripTrailingSlash bool   `yaml:"strip-trailing-slash"`
	// PathMapping lets the path of the final url differ: only the first redirect
	// is checked, it has to apply the other normalizations and leave the path
	// alone
	PathMapping bool `yaml:"path-mapping"`
}

// Request is what a subresource rule changes about its requests.
type Request struct {
	Headers map[string]string `yaml:"headers"`
}

type When struct {
	Hop         string            `yaml:"hop"`
	Scheme      string            `yaml:"scheme"`
	Status      string            `yaml:"status"`
	Host        string            `yaml:"host"`
	ContentType string            `yaml:"content-type"`
	Kind        Kind              `yaml:"kind"`
	URL         string            `yaml:"url"`
	NotURL      string            `yaml:"not-url"`
	Header      []HeaderCondition `yaml:"header"`
	Own         bool              `yaml:"own"`
	Has         StringList        `yaml:"has"`
	NotHas      StringList        `yaml:"not-has"`
	// Robots limits a rule to the pages robots.txt disallows or allows for
	// Agent, default *
	Robots string `yaml:"robots"`
	// Indexable limits a rule to pages that a noindex keeps out of the index
	// (false) or that none does (true), for Agent, default any
	Indexable *bool  `yaml:"indexable"`
	Agent     string `yaml:"agent"`

	urlRe, notURLRe   *regexp.Regexp
	hasSel, notHasSel []cascadia.Selector
	ownHosts          []string
}

// HeaderCondition limits a rule to responses whose header has, or lacks, a
// value: regex holds if any line matches, not-regex if no line does (also for
// a missing header), absent if there is no line.
type HeaderCondition struct {
	Name     string `yaml:"name"`
	Regex    string `yaml:"regex"`
	NotRegex string `yaml:"not-regex"`
	Absent   bool   `yaml:"absent"`

	re, notRe *regexp.Regexp
}

type ValueMatch struct {
	Regex    string `yaml:"regex"`
	Min      *int   `yaml:"min"`
	Max      *int   `yaml:"max"`
	Optional bool   `yaml:"optional"`
	// Join matches the lines of a list header sent on several lines as one,
	// joined with ", "
	Join bool `yaml:"join"`

	re *regexp.Regexp
}

// StringList reads a yaml scalar or a sequence of scalars.
type StringList []string

func (s *StringList) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*s = StringList{n.Value}
		return nil
	}
	var list []string
	if err := n.Decode(&list); err != nil {
		return err
	}
	*s = list
	return nil
}

type LintError struct {
	Line    int
	Message string
}

func (e LintError) Error() string {
	return "line " + strconv.Itoa(e.Line) + ": " + e.Message
}

type LintErrors []LintError

func (e LintErrors) Error() string {
	lines := make([]string, len(e))
	for i, le := range e {
		lines[i] = le.Error()
	}
	return strings.Join(lines, "\n")
}

var yamlLine = regexp.MustCompile(`line (\d+): (.*)`)

// Load parses a rule file. Problems come back as LintErrors, with the line of
// the offending key.
func Load(data []byte) (*Rules, error) {
	r := &Rules{}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(r); err != nil && !errors.Is(err, io.EOF) {
		return nil, yamlLintErrors(err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, yamlLintErrors(err)
	}
	attachLines(r, &doc)
	if lint := r.lint(); len(lint) > 0 {
		return nil, lint
	}
	return r, nil
}

func (r *Rules) loadOracleFile(dir string) error {
	if r.OracleFile == "" {
		return nil
	}
	file := r.OracleFile
	if !filepath.IsAbs(file) {
		file = filepath.Join(dir, file)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return fmt.Errorf("oracle-file: %w", err)
	}
	var entries map[string]map[string]any
	if err := yaml.Unmarshal(data, &entries); err != nil {
		return fmt.Errorf("oracle-file %s: %w", r.OracleFile, err)
	}
	if r.Oracle == nil {
		r.Oracle = map[string]map[string]any{}
	}
	for page, fields := range entries {
		if _, ok := r.Oracle[page]; !ok {
			r.Oracle[page] = fields
		}
	}
	return nil
}

// LoadFile reads and loads a rule file.
func LoadFile(file string) (*Rules, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	r, err := Load(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if err := r.loadOracleFile(filepath.Dir(file)); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if err := r.loadListFiles(filepath.Dir(file)); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return r, nil
}

func yamlLintErrors(err error) LintErrors {
	messages := []string{err.Error()}
	if typeErr, ok := errors.AsType[*yaml.TypeError](err); ok {
		messages = typeErr.Errors
	}
	out := make(LintErrors, 0, len(messages))
	for _, m := range messages {
		le := LintError{Message: m}
		if match := yamlLine.FindStringSubmatch(m); match != nil {
			le.Line, _ = strconv.Atoi(match[1])
			le.Message = match[2]
		}
		if strings.HasPrefix(le.Message, "field ref not found") {
			le.Message = "ref is not a key any more, use tags: [..]"
		}
		out = append(out, le)
	}
	return out
}

func attachLines(r *Rules, doc *yaml.Node) {
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return
	}
	top := doc.Content[0]
	r.keyLines = map[string]int{}
	for i := 0; i+1 < len(top.Content); i += 2 {
		r.keyLines[top.Content[i].Value] = top.Content[i].Line
		if top.Content[i].Value != "rules" || top.Content[i+1].Kind != yaml.SequenceNode {
			continue
		}
		for j, item := range top.Content[i+1].Content {
			if j >= len(r.List) {
				break
			}
			r.List[j].line = item.Line
			r.List[j].keyLines = map[string]int{}
			for k := 0; k+1 < len(item.Content); k += 2 {
				r.List[j].keyLines[item.Content[k].Value] = item.Content[k].Line
			}
		}
	}
}

func (r *Rules) lint() LintErrors {
	l := &linter{}
	for _, pattern := range r.OwnHosts {
		if !globOK(pattern) {
			l.errorf(r.keyLines["ownhosts"], "ownhosts: invalid glob %q", pattern)
		}
	}
	seen := map[string]bool{}
	for i := range r.List {
		rule := &r.List[i]
		l.rule = rule
		if rule.ID == "" {
			l.addf("id", "id is required")
		} else if seen[rule.ID] {
			l.addf("id", "duplicate id %q", rule.ID)
		}
		seen[rule.ID] = true
		if !slices.Contains(ruleTypes, rule.Type) {
			l.addf("type", "unknown type %q", rule.Type)
			continue
		}
		switch rule.Severity {
		case "", "error", "warning", "info":
		default:
			l.addf("severity", "unknown severity %q", rule.Severity)
		}
		switch rule.Scope {
		case "", "response", "host":
		default:
			l.addf("scope", "unknown scope %q", rule.Scope)
		}
		for _, tag := range rule.Tags {
			if strings.TrimSpace(tag) == "" {
				l.addf("tags", "tags must not be empty")
				break
			}
		}
		rule.When.ownHosts = r.OwnHosts
		rule.paramPolicy = len(rule.AllowParams) > 0 || rule.keyLines["allow-params"] != 0
		if rule.When.Own && len(r.OwnHosts) == 0 {
			l.addf("when", "own needs ownhosts")
		}
		if rule.Own && rule.Type != RuleTypeReference {
			l.addf("own", "own is only for reference rules")
		} else if rule.Own && len(r.OwnHosts) == 0 {
			l.addf("own", "own needs ownhosts")
		}
		lintWhen(rule, l)
		for _, key := range []string{rule.EnabledIf, rule.DisabledIf} {
			if _, ok := r.Decisions[key]; key != "" && !ok {
				l.addf("enabled-if", "unknown decision %q", key)
			}
		}
		if rule.ForbidURL != "" && rule.Type != RuleTypeReference && rule.Type != RuleTypeSitemap && rule.Type != RuleTypeRobotsFile {
			l.addf("forbid-url", "forbid-url is only for reference, sitemap and robots-file rules")
		}
		if rule.RequireURL != "" && rule.Type != RuleTypeReference && rule.Type != RuleTypeSitemap {
			l.addf("require-url", "require-url is only for reference and sitemap rules")
		}
		if (len(rule.RequireAgents) > 0 || rule.RequireSitemap != "" || rule.DenyAll != nil) && rule.Type != RuleTypeRobotsFile {
			l.addf("require-agents", "require-agents, require-sitemap and deny-all are only for robots-file rules")
		}
		if rule.Type != RuleTypeSize {
			l.onlyFor("size rules", keySet{"max-bytes", rule.MaxBytes != nil}, keySet{"max-share", rule.MaxShare != nil}, keySet{"compress", rule.Compress != ""})
		}
		if rule.Link != "" && rule.Type != RuleTypeNesting {
			l.addf("link", "link is only for nesting rules")
		}
		if rule.AllowFile != "" && rule.Type != RuleTypeReference && rule.Type != RuleTypeSitemap {
			l.addf("allow-file", "allow-file is only for reference and sitemap rules")
		}
		if rule.RequireFile != "" && rule.Type != RuleTypeSitemap {
			l.addf("require-file", "require-file is only for sitemap rules")
		}
		if rule.Absolute && rule.Type != RuleTypeSitemap && rule.Type != RuleTypeRobotsFile {
			l.addf("absolute", "absolute is only for sitemap and robots-file rules")
		}
		if rule.URLsFile != "" && rule.Type != RuleTypeLinkedFrom {
			l.addf("urls-file", "urls-file is only for linked-from rules")
		}
		if rule.Agent != "" && rule.Type != RuleTypeRobots && rule.Type != RuleTypeRobotsFile && rule.Check != CheckTypeIndexable {
			l.addf("agent", "agent is only for robots rules, robots-file rules and indexable checks")
		}
		if rule.Check != "" && rule.Type != RuleTypeSubresource {
			l.addf("check", "check is only for subresource rules")
		}
		if (rule.ParamOrder != "" || rule.StripFragment) && rule.Type != RuleTypeCanonicalOf {
			l.addf("param-order", "param-order and strip-fragment are only for canonical-of rules")
		}
		if rule.paramPolicy && rule.Type != RuleTypeCanonicalOf && rule.Type != RuleTypeReference {
			l.addf("allow-params", "allow-params is only for canonical-of and reference rules")
		}
		if (rule.Text || rule.Fingerprint != "") && rule.Type != RuleTypeCrossPage {
			l.addf("text", "text is only for cross-page rules, fingerprint is only for cross-page rules")
		}
		if rule.Self && rule.Type != RuleTypeReference && rule.Type != RuleTypeReciprocal {
			l.addf("self", "self is only for reference and reciprocal rules")
		}
		lintOnStatus(rule, l)
		lintVitalsKeys(rule, l)
		if (rule.Key != "" || rule.KeyRegex != "") && !rule.readsRefs() {
			l.addf("key", "key and key-regex are only for reciprocal, sitemap-coverage and sitemap-agree rules")
		}
		if rule.Sitemaps != "" && rule.Type != RuleTypeSitemapCoverage && rule.Type != RuleTypeSitemapAgree {
			l.addf("sitemaps", "sitemaps is only for sitemap-coverage and sitemap-agree rules")
		}
		if rule.Follow && rule.Type != RuleTypeSitemap {
			l.addf("follow", "follow is only for sitemap rules")
		}
		if rule.Target != nil && rule.Type != RuleTypeRedirect || rule.MaxHops != nil && rule.Type != RuleTypeRedirect {
			l.addf("target", "target and max-hops are only for redirect rules")
		}
		if rule.Attr != "" && rule.Type != RuleTypeSubresource && rule.Type != RuleTypeCrossPage && rule.Type != RuleTypeRobots {
			l.addf("attr", "attr is only for subresource, robots and cross-page rules")
		}
		lintTextKeys(rule, l)
		lintTemplateKeys(rule, l)
		if rule.Check != CheckTypeImage && (rule.Width != nil || rule.Height != nil || rule.DeclaredWidth != nil || rule.DeclaredHeight != nil) {
			l.addf("width", "width, height, declared-width and declared-height are only for image checks")
		}
		lintFontDisplay(rule, l)
		lintType(rule, l)
	}
	if len(r.Oracle) == 0 && r.OracleFile == "" {
		for i := range r.List {
			if r.List[i].Type == RuleTypeOracle {
				l.errorf(r.List[i].line, "oracle rules need an oracle or an oracle-file")
			}
		}
	}
	return l.errs
}

func lintWhen(rule *Rule, l *linter) {
	var err error
	for i := range rule.When.Header {
		lintHeaderCondition(&rule.When.Header[i], l)
	}
	if rule.When.URL != "" {
		if rule.When.urlRe, err = regexp.Compile(rule.When.URL); err != nil {
			l.addf("when", "url regex: %v", err)
		}
	}
	if rule.When.NotURL != "" {
		if rule.When.notURLRe, err = regexp.Compile(rule.When.NotURL); err != nil {
			l.addf("when", "not-url regex: %v", err)
		}
	}
	if len(rule.When.Has)+len(rule.When.NotHas) > 0 && !rule.readsPage() {
		l.addf("when", "has and not-has are for rules that read a page")
	}
	rule.When.hasSel = l.selectors("when", rule.When.Has)
	rule.When.notHasSel = l.selectors("when", rule.When.NotHas)
	if rule.When.Host != "" && !globOK(rule.When.Host) {
		l.addf("when", "host: invalid glob %q", rule.When.Host)
	}
	switch rule.When.Robots {
	case "", "allowed", "disallowed":
	default:
		l.addf("when", "unknown robots %q, want allowed or disallowed", rule.When.Robots)
	}
	if (rule.When.Robots != "" || rule.When.Indexable != nil) && !rule.judgesPage() {
		l.addf("when", "robots and indexable are for rules that judge a page: not %s", rule.Type)
	}
	if rule.When.Agent != "" && rule.When.Robots == "" && rule.When.Indexable == nil {
		l.addf("when", "agent needs robots or indexable")
	}
	switch rule.When.Hop {
	case "", "final", "redirect", "any":
	default:
		l.addf("when", "unknown hop %q", rule.When.Hop)
	}
	switch rule.When.Scheme {
	case "", "http", "https":
	default:
		l.addf("when", "unknown scheme %q", rule.When.Scheme)
	}
	switch rule.When.Kind {
	case "", KindPage, KindProbe:
	default:
		l.addf("when", "unknown kind %q", rule.When.Kind)
	}
}

func lintHeaderCondition(c *HeaderCondition, l *linter) {
	if c.Name == "" {
		l.addf("when", "header condition: name is required")
	}
	tests := 0
	for _, set := range []bool{c.Regex != "", c.NotRegex != "", c.Absent} {
		if set {
			tests++
		}
	}
	switch {
	case tests == 0:
		l.addf("when", "header condition needs one of regex, not-regex, absent")
	case tests > 1:
		l.addf("when", "header condition takes only one of regex, not-regex, absent")
	}
	var err error
	if c.Regex != "" {
		if c.re, err = regexp.Compile(c.Regex); err != nil {
			l.addf("when", "header condition regex: %v", err)
		}
	}
	if c.NotRegex != "" {
		if c.notRe, err = regexp.Compile(c.NotRegex); err != nil {
			l.addf("when", "header condition not-regex: %v", err)
		}
	}
}

func lintHeader(rule *Rule, l *linter) {
	if rule.Name == "" {
		l.addf("name", "name is required")
	}
	if rule.Count == nil && rule.Value == nil && rule.Contains == "" && rule.AbsentText == "" {
		l.addf("", "header rule needs one of count, value, contains, absent-text")
	}
	if rule.Value != nil {
		re, err := regexp.Compile(rule.Value.Regex)
		if err != nil {
			l.addf("value", "regex: %v", err)
		}
		rule.Value.re = re
		if rule.Value.Min != nil && rule.Value.Max != nil && *rule.Value.Min > *rule.Value.Max {
			l.addf("value", "min is above max")
		}
		if err == nil && rule.Value.Regex != "" && re.NumSubexp() < 1 {
			if rule.Value.Min != nil {
				l.addf("value", "min needs a capture group in the regex")
			}
			if rule.Value.Max != nil {
				l.addf("value", "max needs a capture group in the regex")
			}
		}
	}
	if rule.Value != nil && rule.Value.Regex == "" && rule.Value.Max != nil {
		l.addf("value", "max needs a regex")
	}
}

func lintExpect(rule *Rule, l *linter) {
	if len(rule.Expect) == 0 {
		l.addf("", "expect is required")
	}
}

func lintType(rule *Rule, l *linter) {
	switch rule.Type {
	case RuleTypeHeader:
		lintHeader(rule, l)
	case RuleTypeProto, RuleTypeStatus:
		lintExpect(rule, l)
	case RuleTypeRedirect:
		lintRedirect(rule, l)
	case RuleTypeSubresourceScheme, RuleTypeLinkScheme:
		if rule.Forbid == "" {
			l.addf("", "forbid is required")
		}
	case RuleTypeReference:
		lintReference(rule, l)
	case RuleTypeSitemap:
		lintURLPatterns(rule, l)
		if rule.Sample < 0 {
			l.addf("sample", "sample must not be negative")
		}
	case RuleTypeSubresource:
		lintSubresource(rule, l)
	case RuleTypeRobots:
		lintRobots(rule, l)
	case RuleTypeRobotsFile:
		lintRobotsFile(rule, l)
	case RuleTypeCrossPage:
		lintCrossPage(rule, l)
	case RuleTypeEqual, RuleTypeOracle, RuleTypeCount, RuleTypeNoscript, RuleTypeJSONLD, RuleTypeLinkedFrom, RuleTypeParity, RuleTypeRendered,
		RuleTypeSize, RuleTypeNesting, RuleTypeClickDepth, RuleTypeText, RuleTypeTemplate, RuleTypeUnique:
		lintContent(rule, l)
	case RuleTypeReciprocal, RuleTypeSitemapCoverage, RuleTypeSitemapAgree:
		lintRefRule(rule, l)
		if rule.Type != RuleTypeReciprocal {
			lintSitemapSetRule(rule, l)
		}
	case RuleTypeCanonicalOf:
		lintCanonicalOf(rule, l)
	case RuleTypeWebVitals:
		lintWebVitals(rule, l)
	case RuleTypeTTFB:
		lintTTFB(rule, l)
	case RuleTypeConsole:
		lintConsole(rule, l)
	case RuleTypeTLS:
		if len(rule.Accept) == 0 && len(rule.Refuse) == 0 {
			l.addf("", "needs accept or refuse")
		}
		for _, name := range append(slices.Clone(rule.Accept), rule.Refuse...) {
			if _, ok := tlsVersions[name]; !ok {
				l.addf("", "unknown TLS version %q, want 1.0, 1.1, 1.2 or 1.3", name)
			}
		}
	case RuleTypeCertificate:
		if !rule.Verify && len(rule.Names) == 0 && rule.MinDays <= 0 {
			l.addf("", "certificate rule needs one of verify, names, min-days")
		}
	}
}

func lintCheck(rule *Rule, l *linter) {
	switch rule.Check {
	case CheckTypeHeader:
		lintHeader(rule, l)
	case CheckTypeStatus:
		lintExpect(rule, l)
	case CheckTypeRedirect:
		lintRedirect(rule, l)
	case CheckTypeImage:
		lintImage(rule, l)
	}
}

func lintSubresource(rule *Rule, l *linter) {
	if len(rule.Select) == 0 {
		l.addf("select", "select is required")
	}
	rule.selectors = l.selectors("select", rule.Select)
	if rule.Sample < 0 {
		l.addf("sample", "sample must not be negative")
	}
	if rule.Request != nil {
		for name := range rule.Request.Headers {
			if strings.TrimSpace(name) == "" {
				l.addf("request", "header names must not be empty")
			}
		}
	}
	switch {
	case rule.Check == "":
		l.addf("check", "check is required, one of %s", joined(checkTypes, ", "))
	case !slices.Contains(checkTypes, rule.Check):
		l.addf("check", "unknown check %q, want %s", rule.Check, joined(checkTypes, ", "))
	default:
		lintCheck(rule, l)
	}
}

func lintGroupBy(rule *Rule, l *linter) {
	if rule.GroupBy == "" {
		l.addf("group-by", "group-by is required")
	} else if re, err := regexp.Compile(rule.GroupBy); err != nil {
		l.addf("group-by", "regex: %v", err)
	} else if re.NumSubexp() < 1 {
		l.addf("group-by", "group-by needs a capture group, it names the entity")
	} else {
		rule.groupRe = re
	}
}

func lintCrossPage(rule *Rule, l *linter) {
	lintGroupBy(rule, l)
	if len(rule.Select) == 0 {
		l.addf("select", "select is required")
	}
	rule.selectors = l.selectors("select", rule.Select)
	modes := 0
	for _, set := range []bool{rule.Attr != "", rule.Text, rule.Fingerprint != ""} {
		if set {
			modes++
		}
	}
	switch {
	case modes == 0:
		l.addf("attr", "attr is required, or text or fingerprint")
	case modes > 1:
		l.addf("attr", "attr, text and fingerprint: only one of them")
	}
	if rule.Fingerprint != "" && rule.Fingerprint != "main" {
		l.addf("fingerprint", "fingerprint is main, the only mode")
	}
	lintNormalize(rule.Normalize, l)
	if len(rule.Expect) > 1 || (len(rule.Expect) == 1 && rule.Expect[0] != "same") {
		l.addf("expect", "expect is same, the only mode")
	}
	rule.stripRe = nil
	for _, pattern := range rule.Strip {
		re, err := regexp.Compile(pattern)
		if err != nil {
			l.addf("strip", "strip regex: %v", err)
			continue
		}
		rule.stripRe = append(rule.stripRe, re)
	}
	if rule.Compare != "" && rule.Compare != "values" && rule.Compare != "count" {
		l.addf("compare", "compare is values or count")
	}
}

func lintRedirect(rule *Rule, l *linter) {
	switch rule.From {
	case "http", "https", "any":
	case "":
		l.addf("from", "from is required")
	default:
		l.addf("from", "unknown scheme %q, want http, https or any", rule.From)
	}
	if rule.To == "" && rule.Target == nil {
		l.addf("to", "to or target is required")
	}
	if rule.MaxHops != nil && *rule.MaxHops < 0 {
		l.addf("max-hops", "max-hops must not be negative")
	}
	if rule.Hops != nil && rule.MaxHops != nil {
		l.addf("max-hops", "hops and max-hops exclude each other")
	}
	t := rule.Target
	if t == nil {
		return
	}
	switch t.Scheme {
	case "", "http", "https":
	default:
		l.addf("target", "unknown scheme %q, want http or https", t.Scheme)
	}
	if t.Scheme == "" && t.Host == "" && !t.LowercasePath && !t.StripTrailingSlash {
		l.addf("target", "target needs one of scheme, host, lowercase-path, strip-trailing-slash")
	}
}

func lintFontDisplay(rule *Rule, l *linter) {
	if len(rule.FontDisplay) > 0 && rule.Check != CheckTypeFontDisplay {
		l.addf("font-display", "font-display is only for font-display checks")
	}
	for _, v := range rule.FontDisplay {
		if !slices.Contains(fontDisplayValues, v) {
			l.addf("font-display", "unknown font-display %q, want %s", v, strings.Join(fontDisplayValues, ", "))
		}
	}
}
