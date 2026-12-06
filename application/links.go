package application

import (
	"net/url"
	"regexp"
	"slices"
	"strings"
)

var (
	badURLRe = regexp.MustCompile(`[\x00-\x20\x7f\\]`)
	schemeRe = regexp.MustCompile(`^(?i)([a-z][a-z0-9+.\-]*):`)
)

// safeLink = App\Page\Links::safe: alamat relatif, #, http(s), mailto, atau tel.
func SafeLink(u string) (string, bool) {
	u = strings.TrimSpace(u)
	if u == "" || len(u) > 2000 || badURLRe.MatchString(u) || strings.HasPrefix(u, "//") {
		return "", false
	}
	if m := schemeRe.FindStringSubmatch(u); m != nil {
		s := strings.ToLower(m[1])
		if !slices.Contains([]string{"http", "https", "mailto", "tel"}, s) {
			return "", false
		}
		if s == "http" || s == "https" {
			p, err := url.Parse(u)
			if err != nil || p.Hostname() == "" {
				return "", false
			}
		}
	}
	return u, true
}

func ResolveLink(u string, site func(string) string) string {
	s, ok := SafeLink(u)
	if !ok {
		return ""
	}
	if schemeRe.MatchString(s) || strings.HasPrefix(s, "#") {
		return s
	}
	return site(strings.TrimLeft(s, "/"))
}
