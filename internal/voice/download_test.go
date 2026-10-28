package voice

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSpeechAssetsVerifyBeforePublishingAndReuseOffline(t *testing.T) {
	data := []byte("test speech model data")
	hash := sha256.Sum256(data)
	digest := hex.EncodeToString(hash[:])
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++; w.Write(data) }))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "model.ort")
	if err := downloadAsset(context.Background(), server.URL, path, "sha256", "bad-checksum", int64(len(data)), nil); err == nil {
		t.Fatal("accepted a damaged model")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("published partial or invalid model")
	}
	if err := downloadAsset(context.Background(), server.URL, path, "sha256", digest, int64(len(data)), nil); err != nil {
		t.Fatal(err)
	}
	if requests != 2 {
		t.Fatal("unexpected download count")
	}
	server.Close()
	if err := downloadAsset(context.Background(), server.URL, path, "sha256", digest, int64(len(data)), nil); err != nil {
		t.Fatalf("verified cache needs network: %v", err)
	}
	files, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".download-*.tmp"))
	if len(files) != 0 {
		t.Fatal("temporary download files leaked")
	}
}

func TestSpeechTermsAreBoundedAndIncludeUnfamiliarNames(t *testing.T) {
	terms := SpeechTerms([]string{"Codex", "codex", " Siobhan ", "Qdrant", "", "bad,name", "bad\nname"})
	if len(terms) != 3 || terms[1] != "Siobhan" || terms[2] != "Qdrant" {
		t.Fatalf("unexpected vocabulary: %v", terms)
	}
}
