package repo

import (
	"path"
	"sort"
	"strings"
)

// Project role is a stable, explainable review order, not a dependency score.
func sortByImportance(files []File) {
	sort.SliceStable(files, func(i, j int) bool {
		a, b := importance(files[i]), importance(files[j])
		if a != b {
			return a < b
		}
		return files[i].Path < files[j].Path
	})
}

func importance(file File) int {
	if file.Code == "U" {
		return 0
	}
	p := strings.ToLower(file.Path)
	base := path.Base(p)
	segments := "/" + p + "/"
	for _, dir := range []string{"vendor", "node_modules", "dist", "build", "generated", "__generated__"} {
		if strings.Contains(segments, "/"+dir+"/") {
			return 8
		}
	}
	if strings.HasSuffix(base, ".lock") || strings.HasSuffix(base, ".sum") || strings.Contains(base, "lock.json") || strings.HasSuffix(base, ".min.js") || strings.HasSuffix(base, ".map") || strings.Contains(base, ".generated.") || strings.HasSuffix(base, ".gen.go") {
		return 8
	}
	if strings.Contains(segments, "/test/") || strings.Contains(segments, "/tests/") || strings.Contains(segments, "/testdata/") || strings.Contains(segments, "/__tests__/") || strings.Contains(base, "_test.") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return 5
	}
	if strings.Contains(segments, "/docs/") || strings.Contains(segments, "/doc/") || strings.HasSuffix(base, ".md") || strings.HasSuffix(base, ".rst") || strings.HasPrefix(base, "license") {
		return 6
	}
	stem := strings.TrimSuffix(base, path.Ext(base))
	if stem == "main" || stem == "app" || stem == "server" || stem == "index" || stem == "layout" || strings.Contains(segments, "/core/") {
		return 1
	}
	switch path.Ext(base) {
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
