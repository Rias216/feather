package gui

import (
	"io"
	"io/fs"
	"log"
	"net/http"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// logPath is a one-way channel out of the page. A webview that fails early
// fails silently — no console, no stack, nothing on stderr — so the page posts
// its own errors here and they come out where everything else does.
const logPath = "/__log"

// Embedded assets
func assetHandler(files fs.FS) http.Handler {
	bundled := application.BundledAssetFileServer(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == logPath {
			body, _ := io.ReadAll(io.LimitReader(r.Body, 8<<10))
			if text := strings.TrimSpace(string(body)); text != "" {
				log.Printf("feather/window: %s", text)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		bundled.ServeHTTP(w, r)
	})
}
