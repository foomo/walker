package sitecheck

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"net/url"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"github.com/foomo/walker/go/internal/vo"
	"golang.org/x/net/html"
)

func lintSize(rule *Rule, add func(string, string, ...any)) {
	if len(rule.Select) == 0 {
		add("select", "select is required")
	}
	if rule.MaxBytes == nil && rule.MaxShare == nil {
		add("", "size rule needs max-bytes or max-share")
	}
	if rule.MaxBytes != nil && *rule.MaxBytes <= 0 {
		add("max-bytes", "max-bytes must be positive")
	}
	if rule.MaxShare != nil && (*rule.MaxShare < 1 || *rule.MaxShare > 100) {
		add("max-share", "max-share is a percentage from 1 to 100")
	}
	if rule.Compress != "" && rule.Compress != "gzip" {
		add("compress", "compress is gzip, the only value")
	}
}

// checkSize measures the gzip size of the selected subtrees against the gzip
// size of the document, both as serialized from the parsed page.
func (rule *Rule) checkSize(doc *goquery.Document, pageURL *url.URL) ([]vo.CheckFinding, bool) {
	selected := map[*html.Node]bool{}
	for _, selector := range rule.Select {
		doc.Find(selector).Each(func(_ int, s *goquery.Selection) { selected[s.Get(0)] = true })
	}
	var subtrees bytes.Buffer
	outermost := 0
	doc.Find("*").Each(func(_ int, s *goquery.Selection) {
		node := s.Get(0)
		if !selected[node] {
			return
		}
		for p := node.Parent; p != nil; p = p.Parent {
			if selected[p] {
				return
			}
		}
		outermost++
		out, err := goquery.OuterHtml(s)
		if err == nil {
			subtrees.WriteString(out)
		}
	})
	if outermost == 0 {
		return nil, false
	}
	whole, err := doc.Html()
	if err != nil {
		return nil, false
	}
	size, total := gzipSize(subtrees.Bytes()), gzipSize([]byte(whole))
	share := 0
	if total > 0 {
		share = (size*100 + total/2) / total
	}
	what := strings.Join(rule.Select, ", ")
	page := pageURL.String()
	var out []vo.CheckFinding
	if rule.MaxBytes != nil && size > *rule.MaxBytes {
		out = append(out, rule.finding(page, "%s: %s gzip, at most %s (%d%% of the document)", what, sizeLabel(size), sizeLabel(*rule.MaxBytes), share))
	}
	if rule.MaxShare != nil && overShare(size, total, *rule.MaxShare) {
		out = append(out, rule.finding(page, "%s: %d%% of the compressed document, at most %d%% (%s gzip)", what, share, *rule.MaxShare, sizeLabel(size)))
	}
	return out, true
}

func gzipSize(data []byte) int {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	_, _ = w.Write(data)
	_ = w.Close()
	return buf.Len()
}

func overShare(size, total, percent int) bool { return total > 0 && size*100 > percent*total }

func sizeLabel(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f KB (%d B)", float64(n)/1024, n)
}
