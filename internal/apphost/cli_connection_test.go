package apphost

import (
	"io"
	"os"
	"strings"
	"testing"
)

func TestCLIExplicitConnectionOverridesStaleEnvironment(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	m := NewManager()
	defer m.Close()
	m.Register("chosen", "tester")
	o := m.owners["chosen"]
	o.instances["a1"] = &instanceInternal{Instance: Instance{ID: "a1"}}
	o.order = []string{"a1"}
	t.Setenv("FEATHER_APP_URL", "http://127.0.0.1:1")
	t.Setenv("FEATHER_APP_TOKEN", "stale")
	path := connectionFile(m.URL + "|chosen")
	if err := CLI([]string{"--connection", path, "--app", "a1", "select"}); err != nil {
		t.Fatal(err)
	}
	if o.active != "a1" {
		t.Fatal("selection did not reach explicitly chosen owner")
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	previous := os.Stdout
	os.Stdout = writer
	err = CLI([]string{"connections"})
	os.Stdout = previous
	writer.Close()
	raw, readErr := io.ReadAll(reader)
	reader.Close()
	if err != nil || readErr != nil {
		t.Fatal(err, readErr)
	}
	if strings.Contains(string(raw), o.token) || !strings.Contains(string(raw), m.URL) {
		t.Fatal("connection discovery leaked credentials or omitted endpoint")
	}
}
