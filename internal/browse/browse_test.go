package browse

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCLIAnnotationRouting(t *testing.T) {
	requests := make(chan Request, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request Request
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		requests <- request
		w.Write([]byte(`{"accepted":true}`))
	}))
	defer server.Close()
	t.Setenv("FEATHER_BROWSER_URL", server.URL)
	t.Setenv("FEATHER_BROWSER_TOKEN", "fixture-token")
	if err := CLI([]string{"--tab", "t2", "pick", "120", "80"}); err != nil {
		t.Fatal(err)
	}
	if r := <-requests; r.Tab != "t2" || r.Action != "pick" || r.X != 120 || r.Y != 80 {
		t.Fatal(r)
	}
	if err := CLI([]string{"--tab", "t2", "request", `{"action":"note","kind":"region","x":20,"y":30,"boxWidth":100,"boxHeight":60,"text":"Tighten spacing"}`}); err != nil {
		t.Fatal(err)
	}
	if r := <-requests; r.Tab != "t2" || r.Kind != "region" || r.BoxWidth != 100 || r.Text != "Tighten spacing" {
		t.Fatal(r)
	}
	for _, args := range [][]string{{"pick"}, {"pick", "x", "40"}, {"pick", "10", "y"}} {
		if CLI(args) == nil {
			t.Fatal("invalid selection accepted", args)
		}
	}
}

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
