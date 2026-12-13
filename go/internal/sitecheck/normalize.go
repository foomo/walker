package sitecheck

import (
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var normalizers = []string{"text", "lower", "number", "locale", "url", "fold"}

var numberToken = regexp.MustCompile(`\d(?:[\d.,'’\s\x{a0}\x{202f}]*\d)?`)

func collapseSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// normalize brings a value into the form two sources are compared in: the
// whitespace is always collapsed, lower also folds the case, number keeps only
// the number of the value, in one notation ("1.299,00 €" and "1,299.00" are
// 1299).
func normalize(value string, modes StringList) string {
	value = collapseSpace(value)
	for _, mode := range modes {
		switch mode {
		case "lower":
			value = strings.ToLower(value)
		case "number":
			if n, ok := canonicalNumber(value); ok {
				value = n
			}
		case "locale":
			value = normalizeLocale(value)
		case "url":
			value = normalizeURL(value)
		case "fold":
			value = fold(value)
		}
	}
	return value
}

func normalizeAll(values []referenceValue, modes StringList) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = normalize(v.raw, modes)
	}
	return out
}

func normalizeLocale(value string) string {
	language, region, found := strings.Cut(strings.ReplaceAll(value, "-", "_"), "_")
	if !found {
		return strings.ToLower(language)
	}
	return strings.ToLower(language) + "_" + strings.ToUpper(region)
}

func normalizeURL(value string) string {
	u, err := url.Parse(value)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return value
	}
	return strings.TrimSuffix(urlKey(u), "?")
}

var diacritics = strings.NewReplacer(
	"à", "a", "á", "a", "â", "a", "ã", "a", "å", "a", "ā", "a", "ă", "a", "ą", "a", "ä", "a",
	"ç", "c", "ć", "c", "č", "c", "ð", "d", "ł", "l",
	"è", "e", "é", "e", "ê", "e", "ë", "e", "ē", "e", "ę", "e", "ě", "e",
	"ì", "i", "í", "i", "î", "i", "ï", "i", "ñ", "n", "ń", "n",
	"ò", "o", "ó", "o", "ô", "o", "õ", "o", "ø", "o", "ō", "o", "ő", "o", "ö", "o",
	"š", "s", "ś", "s", "ß", "ss",
	"ù", "u", "ú", "u", "û", "u", "ū", "u", "ů", "u", "ű", "u", "ü", "u",
	"ý", "y", "ÿ", "y", "ž", "z", "ź", "z", "ż", "z",
	"æ", "a", "œ", "o",
)

var umlautSpellings = strings.NewReplacer("ae", "a", "oe", "o", "ue", "u")

// fold brings spellings that differ in case, diacritics or umlaut transcription
// to one form: für, Fuer and fur are the same. It is for containment tests, not
// for display.
func fold(s string) string {
	return umlautSpellings.Replace(diacritics.Replace(strings.ToLower(s)))
}

// canonicalNumber reads the first number of s. With both separators the last is
// the decimal one; a single separator is a decimal one unless it is repeated or
// is followed by exactly three digits after one to three leading digits.
func canonicalNumber(s string) (string, bool) {
	token := numberToken.FindString(s)
	if token == "" {
		return "", false
	}
	token = strings.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\'', '’', '\u00a0', '\u202f':
			return -1
		}
		return r
	}, token)
	dot, comma := strings.LastIndex(token, "."), strings.LastIndex(token, ",")
	decimal := -1
	switch {
	case dot >= 0 && comma >= 0:
		decimal = max(dot, comma)
	case dot >= 0 || comma >= 0:
		sep := "."
		if comma >= 0 {
			sep = ","
		}
		at := strings.LastIndex(token, sep)
		before, after := token[:at], token[at+1:]
		repeated := strings.Count(token, sep) > 1
		thousands := len(after) == 3 && len(before) >= 1 && len(before) <= 3 && before != "0"
		if !repeated && !thousands {
			decimal = at
		}
	}
	integer, fraction := token, ""
	if decimal >= 0 {
		integer, fraction = token[:decimal], token[decimal+1:]
	}
	integer = strings.NewReplacer(".", "", ",", "").Replace(integer)
	n, err := strconv.ParseFloat(integer+"."+zeroIfEmpty(fraction), 64)
	if err != nil {
		return "", false
	}
	return strconv.FormatFloat(n, 'f', -1, 64), true
}

func zeroIfEmpty(s string) string {
	if s == "" {
		return "0"
	}
	return s
}

// sortedSet are the members of a set in order. It is never nil: the values of
// a scrape result would turn from [] into null on the wire.
func sortedSet(set map[string]bool) []string {
	out := slices.AppendSeq(make([]string, 0, len(set)), maps.Keys(set))
	slices.Sort(out)
	return out
}

func distinctSorted(values []string) []string {
	out := slices.Clone(values)
	slices.Sort(out)
	return slices.Compact(out)
}
