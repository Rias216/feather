// Browser addresses
package browse

import (
	"net"
	"net/url"
	"strings"
)

// Search endpoint
const Search = "https://duckduckgo.com/html/?q="

// Normalize turns whatever was typed into an address worth loading: a bare
// host gains a scheme, a local port stays on http, and anything that is not an
// address at all becomes a search.
func Normalize(input string) string {
	text := strings.TrimSpace(input)
	if text == "" {
		return ""
	}

	lower := strings.ToLower(text)
	// A scheme is followed by "//"; "localhost:3000" is a port, and reading it
	// as a scheme is how a dev server ends up being searched for.
	if at := strings.Index(lower, "://"); at > 0 {
		if scheme := lower[:at]; scheme == "http" || scheme == "https" {
			return text
		}
		// Anything else — ws://, ftp://, file:// — is a scheme feather cannot
		// fetch and could only show as an empty tile.
		return Search + url.QueryEscape(text)
	}
	if strings.HasPrefix(lower, "about:") {
		return text
	}
	for _, scheme := range []string{"javascript:", "mailto:", "tel:", "data:", "blob:", "file:"} {
		if strings.HasPrefix(lower, scheme) {
			return Search + url.QueryEscape(text)
		}
	}

	if host, ok := hostLike(text); ok {
		if isLocal(host) {
			return "http://" + text
		}
		return "https://" + text
	}
	return Search + url.QueryEscape(text)
}

// hostLike reports whether the leading part of the text reads as a host, which
// is the only thing that separates an address from a search.
func hostLike(text string) (string, bool) {
	if strings.ContainsAny(text, " \t\"'<>") {
		return "", false
	}
	head, _, _ := strings.Cut(text, "/")
	head, _, _ = strings.Cut(head, "?")
	if head == "" {
		return "", false
	}
	host := head
	if h, _, err := net.SplitHostPort(head); err == nil {
		host = h
	}
	if isLocal(host) {
		return host, true
	}
	if net.ParseIP(host) != nil {
		return host, true
	}
	// A dot with something on both sides of it, and a plausible last label.
	dot := strings.LastIndex(host, ".")
	if dot <= 0 || dot == len(host)-1 {
		return "", false
	}
	tld := host[dot+1:]
	if len(tld) < 2 {
		return "", false
	}
	for _, r := range tld {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			return "", false
		}
	}
	return host, true
}

func isLocal(host string) bool {
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1", "0.0.0.0":
		return true
	}
	return strings.HasSuffix(strings.ToLower(host), ".localhost")
}

// Host is the part of an address worth showing when there is no page title
// yet: the hostname without its www, or the whole thing if it will not parse.
func Host(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

// Pretty is an address the way a browser shows one: no scheme, no bare
// trailing slash, everything else intact.
func Pretty(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return raw
	}
	tail := u.EscapedPath()
	if u.RawQuery != "" {
		tail += "?" + u.RawQuery
	}
	if u.Fragment != "" {
		tail += "#" + u.Fragment
	}
	if tail == "/" {
		tail = ""
	}
	return u.Host + tail
}
