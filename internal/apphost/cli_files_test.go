package apphost

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestCLIFileAndPackagePathsUseCallerDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	var got Request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		w.Write([]byte(`{}`))
	}))
	defer server.Close()
	t.Setenv("FEATHER_APP_URL", server.URL)
	t.Setenv("FEATHER_APP_TOKEN", "test")
	for _, test := range []struct {
		args  []string
		check func(Request) bool
	}{
		{[]string{"--app", "a1", "import", "source.txt", "inputs/source.txt"}, func(req Request) bool {
			return req.Action == "import" && req.App == "a1" && filepath.IsAbs(req.Path) && filepath.Base(req.Path) == "source.txt" && req.Destination == "inputs/source.txt"
		}},
		{[]string{"--app", "a1", "export", "result.txt", "output.txt"}, func(req Request) bool {
			return req.Action == "export" && req.Path == "result.txt" && filepath.IsAbs(req.Destination) && filepath.Base(req.Destination) == "output.txt"
		}},
		{[]string{"launch", "--package", "application", "tool.exe"}, func(req Request) bool {
			return req.Action == "launch" && filepath.IsAbs(req.Package) && filepath.Base(req.Package) == "application" && req.Path == "tool.exe"
		}},
		{[]string{"launch", filepath.Join("application", "tool.exe")}, func(req Request) bool {
			return req.Action == "launch" && filepath.IsAbs(req.Path) && filepath.Base(req.Path) == "tool.exe"
		}},
	} {
		if err := CLI(test.args); err != nil {
			t.Fatal(err)
		}
		if !test.check(got) {
			t.Fatalf("%v resolved against the wrong directory: %+v", test.args, got)
		}
	}
}
