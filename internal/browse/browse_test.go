package browse

import (
	"strings"
	"testing"
)

func TestNormalizeTellsAnAddressFromAPhrase(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"https://example.com/x", "https://example.com/x"},
		{"example.com", "https://example.com"},
		{"example.com/a/b?c=d", "https://example.com/a/b?c=d"},
		{"localhost:3000", "http://localhost:3000"},
		{"127.0.0.1:8080/health", "http://127.0.0.1:8080/health"},
		{"pkg.go.dev", "https://pkg.go.dev"},
		{"about:blank", "about:blank"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := Normalize(tt.in); got != tt.want {
			t.Errorf("Normalize(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}

	// Anything that is not an address is a search, and so is anything feather
	// could not fetch even if it wanted to.
	for _, phrase := range []string{
		"how do i rebase", "golang tiling wm", "javascript:alert(1)", "file:///etc/passwd",
	} {
		if got := Normalize(phrase); !strings.HasPrefix(got, Search) {
			t.Errorf("Normalize(%q) = %q, want a search", phrase, got)
		}
	}
}

func TestPrettyHidesTheSchemeAndABareSlash(t *testing.T) {
	tests := []struct{ in, want string }{
		{"https://example.com/", "example.com"},
		{"https://www.example.com/a?b=c", "www.example.com/a?b=c"},
		{"about:blank", "about:blank"},
	}
	for _, tt := range tests {
		if got := Pretty(tt.in); got != tt.want {
			t.Errorf("Pretty(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
