package sitecheck

import (
	"slices"
	"strings"

	"github.com/foomo/walker/go/internal/vo"
)

var (
	fontDisplayValues  = []string{"auto", "block", "swap", "fallback", "optional"}
	fontDisplayDefault = []string{"swap", "optional", "fallback"}
)

// checkFontDisplay judges every @font-face of a stylesheet: it has to name a
// font-display of the allowed set (swap, optional or fallback by default). A
// response that is not 2xx is left to a status rule, @import is not followed.
func (rule *Rule) checkFontDisplay(requested string, ev vo.ResponseEvidence, body []byte) []vo.CheckFinding {
	if len(ev.Hops) == 0 || len(rule.hops(ev)) == 0 {
		return nil
	}
	final := ev.Hops[len(ev.Hops)-1]
	if final.Status < 200 || final.Status > 299 {
		return nil
	}
	contentType := first(final.Headers["Content-Type"])
	if !strings.Contains(strings.ToLower(contentType), "css") {
		return []vo.CheckFinding{rule.finding(requested, "not a stylesheet: content type %q", contentType)}
	}
	allowed := []string(rule.FontDisplay)
	if len(allowed) == 0 {
		allowed = fontDisplayDefault
	}
	want := strings.Join(allowed, ", ")
	want = strings.Replace(want, ", "+allowed[len(allowed)-1], " or "+allowed[len(allowed)-1], 1)
	if len(allowed) == 1 {
		want = allowed[0]
	}
	var out []vo.CheckFinding
	for _, face := range fontFaces(string(body)) {
		name := face.family
		if name == "" {
			name = "(unnamed)"
		} else {
			name = `"` + name + `"`
		}
		switch {
		case face.display == "":
			out = append(out, rule.finding(requested, "@font-face %s has no font-display, want %s", name, want))
		case !slices.Contains(allowed, face.display):
			out = append(out, rule.finding(requested, "@font-face %s: font-display is %s, want %s", name, face.display, want))
		}
	}
	return out
}

type fontFace struct{ family, display string }

// fontFaces finds the @font-face rules of a stylesheet, also inside @media and
// @supports, and reads their font-family and font-display.
func fontFaces(css string) []fontFace {
	css = stripCSSComments(css)
	lower := strings.ToLower(css)
	var out []fontFace
	for from := 0; ; {
		i := strings.Index(lower[from:], "@font-face")
		if i < 0 {
			return out
		}
		start := from + i + len("@font-face")
		open := strings.IndexByte(css[start:], '{')
		if open < 0 {
			return out
		}
		body, end := cssBlock(css[start+open+1:])
		from = start + open + 1 + end
		var face fontFace
		for _, decl := range cssDeclarations(body) {
			name, value, ok := strings.Cut(decl, ":")
			if !ok {
				continue
			}
			value = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(strings.ToLower(value)), "!important"))
			switch strings.TrimSpace(strings.ToLower(name)) {
			case "font-display":
				face.display = value
			case "font-family":
				face.family = strings.Trim(strings.TrimSpace(strings.SplitN(decl, ":", 2)[1]), `"'`)
			}
		}
		out = append(out, face)
	}
}

func stripCSSComments(css string) string {
	var sb strings.Builder
	for {
		i := strings.Index(css, "/*")
		if i < 0 {
			sb.WriteString(css)
			return sb.String()
		}
		sb.WriteString(css[:i])
		j := strings.Index(css[i+2:], "*/")
		if j < 0 {
			return sb.String()
		}
		css = css[i+2+j+2:]
	}
}

// cssBlock returns what is up to the closing brace and the index after it.
func cssBlock(s string) (string, int) {
	depth, quote := 0, byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '{':
			depth++
		case c == '}':
			if depth == 0 {
				return s[:i], i + 1
			}
			depth--
		}
	}
	return s, len(s)
}

// cssDeclarations splits a block at the semicolons that end a declaration, not
// the ones inside quotes or parentheses such as url(data:font/woff2;base64,...).
func cssDeclarations(block string) []string {
	var out []string
	depth, quote, start := 0, byte(0), 0
	for i := 0; i < len(block); i++ {
		c := block[i]
		switch {
		case quote != 0:
			if c == '\\' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '(':
			depth++
		case c == ')':
			depth = max(depth-1, 0)
		case c == ';' && depth == 0:
			out = append(out, block[start:i])
			start = i + 1
		}
	}
	return append(out, block[start:])
}
