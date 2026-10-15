package repo

import (
	"cmp"
	"slices"
	"strings"
)

type scoredFile struct {
	file  File
	score int
}

// Project role is a stable, explainable review order, not a dependency score.
func sortByImportance(files []File) {
	if len(files) <= 1 {
		return
	}
	scored := make([]scoredFile, len(files))
	for i := range files {
		scored[i] = scoredFile{file: files[i], score: importance(files[i])}
	}
	slices.SortStableFunc(scored, func(a, b scoredFile) int {
		if c := cmp.Compare(a.score, b.score); c != 0 {
			return c
		}
		return strings.Compare(a.file.Path, b.file.Path)
	})
	for i := range files {
		files[i] = scored[i].file
	}
}

func containsDirSegment(path, dir string) bool {
	dirLen := len(dir)
	pathLen := len(path)
	if pathLen < dirLen {
		return false
	}
	for i := 0; i+dirLen <= pathLen; {
		idx := strings.Index(path[i:], dir)
		if idx < 0 {
			return false
		}
		start := i + idx
		end := start + dirLen
		if (start == 0 || path[start-1] == '/') && (end == pathLen || path[end] == '/') {
			return true
		}
		i = start + 1
	}
	return false
}

var vendorDirs = [...]string{"vendor", "node_modules", "dist", "build", "generated", "__generated__"}
var testDirs = [...]string{"test", "tests", "testdata", "__tests__"}
var docDirs = [...]string{"docs", "doc"}

func importance(file File) int {
	if file.Code == "U" {
		return 0
	}
	p := strings.ToLower(file.Path)
	base := p
	if j := strings.LastIndexByte(p, '/'); j >= 0 {
		base = p[j+1:]
	}
	for _, dir := range vendorDirs {
		if containsDirSegment(p, dir) {
			return 8
		}
	}
	if strings.HasSuffix(base, ".lock") || strings.HasSuffix(base, ".sum") || strings.Contains(base, "lock.json") || strings.HasSuffix(base, ".min.js") || strings.HasSuffix(base, ".map") || strings.Contains(base, ".generated.") || strings.HasSuffix(base, ".gen.go") {
		return 8
	}
	for _, dir := range testDirs {
		if containsDirSegment(p, dir) {
			return 5
		}
	}
	if strings.Contains(base, "_test.") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return 5
	}
	for _, dir := range docDirs {
		if containsDirSegment(p, dir) {
			return 6
		}
	}
	if strings.HasSuffix(base, ".md") || strings.HasSuffix(base, ".rst") || strings.HasPrefix(base, "license") {
		return 6
	}
	ext := ""
	stem := base
	if k := strings.LastIndexByte(base, '.'); k >= 0 {
		ext = base[k:]
		stem = base[:k]
	}
	if stem == "main" || stem == "app" || stem == "server" || stem == "index" || stem == "layout" || containsDirSegment(p, "core") {
		return 1
	}
	switch ext {
	case ".go", ".js", ".jsx", ".ts", ".tsx", ".py", ".rs", ".c", ".cpp", ".h", ".java", ".swift", ".kt", ".rb", ".vue", ".svelte", ".cs", ".php":
		return 2
	case ".css", ".scss", ".sass", ".less", ".html":
		return 4
	case ".json", ".toml", ".yaml", ".yml", ".ini":
		return 3
	}
	if base == "go.mod" || base == "dockerfile" || base == "makefile" || strings.HasPrefix(base, ".env") {
		return 3
	}
	return 7
}

