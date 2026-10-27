package gui

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/Rias216/feather/internal/config"
)

func TestTypographyUsesEmbeddedFonts(t *testing.T) {
	css := read(t, "style.css")
	faces := regexp.MustCompile(`(?s)@font-face\s*\{([^}]+)\}`).FindAllStringSubmatch(css, -1)
	if len(faces) < 3 {
		t.Fatalf("font faces = %d, want UI variable and two terminal weights", len(faces))
	}
	urlPattern := regexp.MustCompile(`url\(["']?([^"')]+)["']?\)`)
	familyPattern := regexp.MustCompile(`font-family\s*:\s*([^;]+)`)
	weightPattern := regexp.MustCompile(`font-weight\s*:\s*([^;]+)`)
	fontFiles := make(map[string]bool)
	families := make(map[string]int)
	weights := make(map[string]map[string]bool)
	for _, face := range faces {
		family := familyPattern.FindStringSubmatch(face[1])
		if len(family) != 2 {
			t.Errorf("font face has no family: %s", face[1])
			continue
		}
		name := strings.Trim(family[1], ` "'`)
		families[name]++
		if weights[name] == nil {
			weights[name] = make(map[string]bool)
		}
		if weight := weightPattern.FindStringSubmatch(face[1]); len(weight) == 2 {
			weights[name][strings.Join(strings.Fields(weight[1]), " ")] = true
		}
		if !strings.Contains(face[1], "font-display: swap") {
			t.Errorf("%s must retain readable fallback text", name)
		}
		urls := urlPattern.FindAllStringSubmatch(face[1], -1)
		if len(urls) == 0 {
			t.Errorf("%s has no bundled source", family[1])
		}
		for _, match := range urls {
			file := match[1]
			if !strings.HasPrefix(file, "/fonts/") || path.Ext(file) != ".woff2" || path.Clean(file) != file {
				t.Errorf("font source must be local WOFF2: %q", file)
				continue
			}
			data, err := assets.ReadFile("assets" + file)
			if err != nil {
				t.Errorf("embedded font %s: %v", file, err)
				continue
			}
			if len(data) < 10000 || string(data[:4]) != "wOF2" {
				t.Errorf("%s is not a complete WOFF2 asset", file)
			}
			fontFiles[file] = true
		}
	}
	var inter, mono bool
	for family, count := range families {
		inter = inter || (strings.Contains(strings.ToLower(family), "inter") && weights[family]["100 900"])
		mono = mono || (strings.Contains(strings.ToLower(family), "jetbrains") && count >= 2 && weights[family]["400"] && weights[family]["700"])
	}
	if !inter || !mono || len(fontFiles) < 3 {
		t.Errorf("bundled families = %v, font files = %d", families, len(fontFiles))
	}
	if strings.Contains(css, "fonts.googleapis.com") || strings.Contains(css, "fonts.gstatic.com") || strings.Contains(css, "@import") {
		t.Error("typography must work without remote stylesheets")
	}
}

func TestTypographyFontAssetsServeLocally(t *testing.T) {
	handler := assetHandler(assets)
	for _, name := range []string{"InterVariable.woff2", "JetBrainsMono-Regular.woff2", "JetBrainsMono-Bold.woff2"} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/fonts/"+name, nil))
		if recorder.Code != http.StatusOK {
			t.Errorf("%s status = %d", name, recorder.Code)
		}
		if contentType := recorder.Header().Get("Content-Type"); contentType != "font/woff2" {
			t.Errorf("%s content type = %q", name, contentType)
		}
		if !strings.HasPrefix(recorder.Body.String(), "wOF2") {
			t.Errorf("%s response is not a font", name)
		}
	}
}

func TestTypographyKeepsDistinctInterfaceAndTerminalRoles(t *testing.T) {
	css := read(t, "style.css")
	for _, pattern := range []string{
		`--ui:\s*"InterVariable"`,
		`--font:\s*"JetBrains Mono"`,
		`--term-line-height:\s*1\.25\s*;`,
		`font-variant-numeric:\s*tabular-nums`,
	} {
		if !regexp.MustCompile(pattern).MatchString(css) {
			t.Errorf("missing typography role: %s", pattern)
		}
	}
	if family := config.Defaults().GUI.FontFamily; !strings.HasPrefix(family, `"JetBrains Mono"`) {
		t.Errorf("default terminal font = %q, want the bundled face first", family)
	}
}

func TestTypographyPreloadsLocalFonts(t *testing.T) {
	html := read(t, "index.html")
	links := regexp.MustCompile(`<link\b[^>]*>`).FindAllString(html, -1)
	hrefPattern := regexp.MustCompile(`href=["']([^"']+)["']`)
	var preloads []string
	for _, link := range links {
		if !strings.Contains(link, `rel="preload"`) || !strings.Contains(link, `as="font"`) {
			continue
		}
		href := hrefPattern.FindStringSubmatch(link)
		if len(href) != 2 || !strings.HasPrefix(href[1], "/fonts/") {
			t.Errorf("font preload is not local: %s", link)
			continue
		}
		if !strings.Contains(link, `type="font/woff2"`) || !strings.Contains(link, "crossorigin") {
			t.Errorf("font preload lacks its type or CORS mode: %s", link)
		}
		if _, err := assets.ReadFile("assets" + href[1]); err != nil {
			t.Errorf("font preload %s: %v", href[1], err)
		}
		preloads = append(preloads, strings.ToLower(href[1]))
	}
	var ui, mono bool
	for _, file := range preloads {
		ui = ui || strings.Contains(file, "inter")
		mono = mono || strings.Contains(file, "jetbrains")
	}
	if !ui || !mono {
		t.Errorf("font preloads = %v, want UI and terminal families", preloads)
	}
}

func TestBundledFontLicensesAreIncluded(t *testing.T) {
	entries, err := fs.ReadDir(assets, "assets/fonts")
	if err != nil {
		t.Fatal(err)
	}
	licenses := 0
	for _, entry := range entries {
		name := strings.ToLower(entry.Name())
		if entry.IsDir() || (!strings.Contains(name, "license") && !strings.Contains(name, "ofl")) {
			continue
		}
		data, err := assets.ReadFile("assets/fonts/" + entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(strings.ToUpper(string(data)), "SIL OPEN FONT LICENSE") {
			t.Errorf("%s lacks the font license terms", entry.Name())
		}
		licenses++
	}
	if licenses < 2 {
		t.Errorf("bundled font licenses = %d, want both typefaces", licenses)
	}
}

func TestReducedMotionCoversAllChrome(t *testing.T) {
	css := read(t, "style.css")
	media := regexp.MustCompile(`@media\s*\(prefers-reduced-motion:\s*reduce\)`).FindStringIndex(css)
	if media == nil {
		t.Fatal("no reduced-motion preference rule")
	}
	body := typographyBlock(t, css[media[1]:])
	reset := regexp.MustCompile(`(?s)([^{}]+)\{([^{}]+)\}`).FindAllStringSubmatch(body, -1)
	covered := make(map[string]bool)
	for _, rule := range reset {
		if !strings.Contains(rule[2], "animation: none !important") || !strings.Contains(rule[2], "transition: none !important") || !strings.Contains(rule[2], "scroll-behavior: auto !important") {
			continue
		}
		for _, selector := range strings.Split(rule[1], ",") {
			covered[strings.TrimSpace(selector)] = true
		}
	}
	for _, selector := range []string{"*", "*::before", "*::after"} {
		if !covered[`body:not([data-feather-motion="full"]) `+selector] {
			t.Errorf("reduced motion does not reset %s", selector)
		}
	}
	if strings.Contains(css, "transition: all") {
		t.Error("motion must target specific properties")
	}
}

func typographyBlock(t *testing.T, text string) string {
	t.Helper()
	start := strings.Index(text, "{")
	if start < 0 {
		t.Fatal("CSS block has no opening brace")
	}
	depth := 0
	for i := start; i < len(text); i++ {
		switch text[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return text[start+1 : i]
			}
		}
	}
	t.Fatal("CSS block has no closing brace")
	return ""
}
