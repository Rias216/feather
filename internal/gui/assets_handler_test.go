package gui

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFrontendAssetsAndLogs(t *testing.T) {
	handler := assetHandler(assets)
	for _, tt := range []struct {
		path string
		code int
	}{{"/app.js", 200}, {"/voice.js", 200}, {"/voice.css", 200}, {logPath, 204}, {"/__net/1/https/example.com", 404}} {
		r := httptest.NewRequest("GET", tt.path, http.NoBody)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tt.code {
			t.Errorf("%s: %d", tt.path, w.Code)
		}
	}
}
