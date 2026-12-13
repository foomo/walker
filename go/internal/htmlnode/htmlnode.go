// Package htmlnode has the helpers on the nodes of a parsed page that the
// shape validator and the outline extractor share, so both name a page node
// the same way.
package htmlnode

import (
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Locator is a CSS path to the element n of a parsed document, usable with
// document.querySelector
func Locator(n *html.Node) string {
	var parts []string
	for ; n != nil && n.Type == html.ElementNode; n = n.Parent {
		part := n.Data
		index, count := 0, 0
		for s := n.Parent.FirstChild; s != nil; s = s.NextSibling {
			if s.Type == html.ElementNode && s.Data == n.Data {
				count++
				if s == n {
					index = count
				}
			}
		}
		if count > 1 {
			part += ":nth-of-type(" + strconv.Itoa(index) + ")"
		}
		parts = append(parts, part)
	}
	slices.Reverse(parts)
	return strings.Join(parts, " > ")
}

// LookupAttr is the value of the attribute key of n and whether n has it
func LookupAttr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val, true
		}
	}
	return "", false
}

// Attr is the value of the attribute key of n, "" if n does not have it
func Attr(n *html.Node, key string) string {
	val, _ := LookupAttr(n, key)
	return val
}

// HasAttr reports whether n has the attribute key, with or without a value
func HasAttr(n *html.Node, key string) bool {
	_, ok := LookupAttr(n, key)
	return ok
}

// NormalizeSpace trims s and collapses every run of white space in it to one space
func NormalizeSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
