package apphost

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func TestCodexMCPSetupUsesPrivateRunnerAndInheritedOwner(t *testing.T) {
	helper := filepath.Join(t.TempDir(), `tools with spaces`, `feather.exe`)
	env := map[string]string{"FEATHER_APP_HELPER": helper, "FEATHER_APP_URL": "http://127.0.0.1:1234", "FEATHER_APP_TOKEN": "owner-secret-must-not-appear"}
	for _, argv := range [][]string{
		{"codex", "--model", "user-model", "--profile", "user-profile"},
		{"codex.exe", "resume", "--last"},
		{"codex", "fork", "session"},
		{"codex", "exec", "--json", "task"},
		{"codex", "--no-daemon", "task"},
		{"codex", "--", "--remote=prompt-content"},
	} {
		original := append([]string(nil), argv...)
		got, err := ConfigureAgentMCP(argv, env)
		if err != nil {
			t.Fatal(err)
		}
		joined := strings.Join(got, " ")
		if strings.Count(joined, "--no-daemon") != 1 || !strings.Contains(joined, "required=true") || strings.Contains(joined, env["FEATHER_APP_TOKEN"]) || strings.Contains(joined, env["FEATHER_APP_URL"]) {
			t.Fatalf("Codex launch lost its private connection or exposed credentials: %v", got)
		}
		if !reflect.DeepEqual(argv, original) || !reflect.DeepEqual(got[len(got)-(len(argv)-1):], argv[1:]) {
			t.Fatal("original command changed", argv, got)
		}
		var override string
		for i, arg := range got {
			if arg == "-c" && i+1 < len(got) {
				override = got[i+1]
				break
			}
		}
		var parsed struct {
			Servers map[string]struct {
				Command  string   `toml:"command"`
				Args     []string `toml:"args"`
				EnvVars  []string `toml:"env_vars"`
				Enabled  bool     `toml:"enabled"`
				Required bool     `toml:"required"`
			} `toml:"mcp_servers"`
		}
		if _, err := toml.Decode(override, &parsed); err != nil {
			t.Fatal("invalid Codex TOML", override, err)
		}
		server := parsed.Servers["feather_app"]
		if server.Command != helper || !reflect.DeepEqual(server.Args, []string{"app", "mcp"}) || !reflect.DeepEqual(server.EnvVars, []string{"FEATHER_APP_URL", "FEATHER_APP_TOKEN", "FEATHER_APP_HELPER"}) || !server.Enabled || !server.Required {
			t.Fatalf("wrong connection settings: %+v", server)
		}
		again, err := ConfigureAgentMCP(got, env)
		if err != nil || !reflect.DeepEqual(got, again) {
			t.Fatal("repeated setup changed the command", got, again, err)
		}
	}
}

func TestCodexMCPSetupPreservesManagementAndExplicitRemote(t *testing.T) {
	env := map[string]string{"FEATHER_APP_HELPER": "feather.exe"}
	for _, argv := range [][]string{{"codex", "mcp", "list"}, {"codex", "login"}, {"codex", "app-server"}, {"codex", "--remote", "ws://127.0.0.1:1234"}, {"codex", "--remote=ws://127.0.0.1:1234"}} {
		got, err := ConfigureAgentMCP(argv, env)
		if err != nil || !reflect.DeepEqual(got, argv) {
			t.Fatal("management or remote command changed", got, err)
		}
	}
}

// Exercise the installed Codex parser without making a model request, saving a
// thread, changing user config, or starting any app.
func TestCodexAcceptsFeatherMCPLaunchOverride(t *testing.T) {
	codex, err := exec.LookPath("codex")
	if err != nil {
		t.Skip("Codex CLI is not installed")
	}
	helper := filepath.Join(t.TempDir(), "directory with spaces", "feather.exe")
	configured, err := ConfigureAgentMCP([]string{codex}, map[string]string{"FEATHER_APP_HELPER": helper})
	if err != nil {
		t.Fatal(err)
	}
	args := append(append([]string(nil), configured[1:]...), "mcp", "get", "feather_app", "--json")
	output, err := exec.CommandContext(t.Context(), codex, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("Codex rejected the connection settings: %v\n%s", err, output)
	}
	var server struct {
		Enabled   bool `json:"enabled"`
		Transport struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
			EnvVars []string `json:"env_vars"`
		} `json:"transport"`
	}
	if err := json.Unmarshal(output, &server); err != nil {
		t.Fatal("invalid Codex response", err)
	}
	// mcp get exposes the transport and enabled state, but omits required.
	if server.Transport.Command != helper || !server.Enabled || len(server.Transport.EnvVars) != 3 {
		t.Fatalf("Codex did not load the scoped server: %+v", server)
	}
}

func TestMCPRequiresLiveInheritedOwnerBeforeAdvertisingTools(t *testing.T) {
	var output bytes.Buffer
	t.Setenv("FEATHER_APP_URL", "")
	t.Setenv("FEATHER_APP_TOKEN", "")
	request := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}` + "\n"
	if err := MCP(strings.NewReader(request), &output); err == nil || output.Len() != 0 {
		t.Fatal("disconnected server advertised usable tools", err)
	}
	m := NewManager()
	defer m.Close()
	env := m.Register("stdio-startup", "test")
	t.Setenv("FEATHER_APP_URL", env["FEATHER_APP_URL"])
	t.Setenv("FEATHER_APP_TOKEN", "wrong-owner")
	if err := MCP(strings.NewReader(request), &output); err == nil || output.Len() != 0 {
		t.Fatal("server advertised tools with invalid owner credentials", err)
	}
	t.Setenv("FEATHER_APP_TOKEN", env["FEATHER_APP_TOKEN"])
	if err := MCP(strings.NewReader(request), &output); err != nil || !strings.Contains(output.String(), `"name":"app"`) {
		t.Fatal("live owner could not discover App Lab", err)
	}
	output.Reset()
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closed.Close()
	t.Setenv("FEATHER_APP_URL", closed.URL)
	if err := MCP(strings.NewReader(request), &output); err == nil || output.Len() != 0 {
		t.Fatal("server advertised tools for a closed Feather connection", err)
	}
}
