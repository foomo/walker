package sitecheck

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSameURL(t *testing.T) {
	for name, tc := range map[string]struct {
		a, b string
		want bool
	}{
		"identical":            {"https://www.example.com/a", "https://www.example.com/a", true},
		"fragment":             {"https://www.example.com/a#x", "https://www.example.com/a", true},
		"scheme and host case": {"HTTPS://WWW.Example.com/a", "https://www.example.com/a", true},
		"trailing slash":       {"https://www.example.com/a/", "https://www.example.com/a", false},
		"query":                {"https://www.example.com/a?x=1", "https://www.example.com/a", false},
		"scheme":               {"http://www.example.com/a", "https://www.example.com/a", false},
		"path case":            {"https://www.example.com/A", "https://www.example.com/a", false},
		"bare host":            {"https://www.example.com", "https://www.example.com/", true},
		"escape case":          {"https://www.example.com/caf%c3%a9", "https://www.example.com/caf%C3%A9", true},
		"unreserved escape":    {"https://www.example.com/a%7Eb", "https://www.example.com/a~b", true},
		"default port":         {"https://www.example.com:443/a", "https://www.example.com/a", true},
		"other port":           {"https://www.example.com:8443/a", "https://www.example.com/a", false},
		"reserved escape":      {"https://www.example.com/a%2Fb", "https://www.example.com/a/b", false},
	} {
		t.Run(name, func(t *testing.T) {
			a, err := url.Parse(tc.a)
			require.NoError(t, err)
			b, err := url.Parse(tc.b)
			require.NoError(t, err)
			assert.Equal(t, tc.want, sameURL(a, b))
		})
	}
}
