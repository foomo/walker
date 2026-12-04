package sitecheck

import (
	"bytes"
	"image"
	"strconv"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"

	_ "golang.org/x/image/webp"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
)

func lintImage(rule *Rule, add func(string, string, ...any)) {
	if rule.Width == nil && rule.Height == nil && rule.DeclaredWidth == nil && rule.DeclaredHeight == nil {
		add("", "image check needs one of width, height, declared-width, declared-height")
	}
	if rule.Width != nil && *rule.Width <= 0 {
		add("width", "width must be positive")
	}
	if rule.Height != nil && *rule.Height <= 0 {
		add("height", "height must be positive")
	}
	for _, s := range []*Source{rule.DeclaredWidth, rule.DeclaredHeight} {
		if s != nil {
			lintValueSource(s, add)
		}
	}
}

type declaredSource struct {
	key    string
	source *Source
}

func (rule *Rule) declaredSources() []declaredSource {
	return []declaredSource{{"width", rule.DeclaredWidth}, {"height", rule.DeclaredHeight}}
}

// declaredSizes reads what the page says about the size of its images
func (rule *Rule) declaredSizes(doc *goquery.Document) map[string]string {
	if rule.Check != "image" {
		return nil
	}
	out := map[string]string{}
	for _, d := range rule.declaredSources() {
		if d.source == nil {
			continue
		}
		key, s := d.key, d.source
		if values := rule.sourceValues(doc, *s); len(values) > 0 {
			out[key] = values[0]
		}
	}
	return out
}

// checkImage judges the final response of a request for an image: its real
// size against the rule's and against what the page declared. A response that
// is not 2xx is left to a status rule.
func (rule *Rule) checkImage(requested string, ev vo.ResponseEvidence, body []byte, declared map[string]string) []vo.CheckFinding {
	if len(ev.Hops) == 0 || len(rule.hops(ev)) == 0 {
		return nil
	}
	final := ev.Hops[len(ev.Hops)-1]
	if final.Status < 200 || final.Status > 299 {
		return nil
	}
	contentType := first(final.Headers["Content-Type"])
	if !strings.HasPrefix(strings.ToLower(contentType), "image/") {
		return []vo.CheckFinding{rule.finding(requested, "not an image: content type %q", contentType)}
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil {
		return []vo.CheckFinding{rule.finding(requested, "image can not be read: %v", err)}
	}
	var out []vo.CheckFinding
	actual := map[string]int{"width": cfg.Width, "height": cfg.Height}
	for _, w := range []struct {
		key  string
		want *int
	}{{"width", rule.Width}, {"height", rule.Height}} {
		if w.want != nil && actual[w.key] != *w.want {
			out = append(out, rule.finding(requested, "image is %d×%d, want %s %d", cfg.Width, cfg.Height, w.key, *w.want))
		}
	}
	for _, d := range rule.declaredSources() {
		if d.source == nil {
			continue
		}
		key := d.key
		value, ok := declared[key]
		switch {
		case !ok && rule.Optional:
		case !ok:
			out = append(out, rule.finding(requested, "page declares no %s, the image is %d×%d", key, cfg.Width, cfg.Height))
		case value != strconv.Itoa(actual[key]):
			out = append(out, rule.finding(requested, "image is %d×%d, the page declares %s %s", cfg.Width, cfg.Height, key, value))
		}
	}
	return out
}
