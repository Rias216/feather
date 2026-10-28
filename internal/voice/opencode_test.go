package voice

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Rias216/feather/internal/config"
)

func TestOpenCodeJSONEventsProduceOnlyValidatedActionText(t *testing.T) {
	textEvent := func(text string) string {
		data, _ := json.Marshal(map[string]any{"type": "text", "part": map[string]string{"text": text}})
		return string(data)
	}
	data := "{\"type\":\"step_start\"}\n{\"type\":\"reasoning\",\"part\":{\"text\":\"ignored reasoning\"}}\n" +
		textEvent(`{"actions":[`) + "\n" + textEvent(`{"kind":"focus","pane":25}]}`) + "\n" + `{"type":"step_finish"}`
	plan, err := openCodeResult([]byte(data))
	if err != nil || len(plan.Actions) != 1 || plan.Actions[0].Pane != 25 {
		t.Fatalf("bad OpenCode plan: %+v %v", plan, err)
	}
	if err := Validate(plan, workspace()); err != nil {
		t.Fatal(err)
	}
	plan, err = openCodeResult([]byte(textEvent("```json\n" + `{"actions":[{"kind":"focus","pane":25}]}` + "\n```")))
	if err != nil || len(plan.Actions) != 1 {
		t.Fatalf("fenced JSON failed: %+v %v", plan, err)
	}
}

func TestOpenCodeProviderFailuresAndInvalidOutputNeverBecomePlans(t *testing.T) {
	for _, data := range []string{
		`{"type":"error","error":{"type":"provider.quota","message":"Free usage limit reached"}}`,
		`{"type":"error","error":{"data":{"message":"API key unavailable"}}}`,
		`{"type":"step_finish"}`,
		`{"type":"text","part":{"text":"Some prose, not a plan"}}`,
		`{"type":"tool_use"}`,
		`{"type":"text","part":{"text":"{\"actions\":[]} {\"actions\":[]}"}}`,
		`not JSON`,
	} {
		if plan, err := openCodeResult([]byte(data)); err == nil {
			t.Fatalf("accepted failed or malformed output: %+v", plan)
		}
	}
	_, err := openCodeResult([]byte(`{"type":"error","error":{"type":"provider.quota","message":"Free usage limit reached"}}`))
	if !strings.Contains(err.Error(), "Free usage limit reached") {
		t.Fatal("lost quota explanation")
	}
}

func TestOpenCodeVoiceAgentUsesAnIsolatedConfigWithToolsDenied(t *testing.T) {
	directory := t.TempDir()
	if err := writeOpenCodeConfig(directory); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(directory, ".opencode", "agents", openCodeAgentID()+".md"))
	if err != nil || !strings.Contains(string(body), "effect: deny") || !strings.Contains(string(body), Instructions) {
		t.Fatalf("missing isolated voice agent: %v", err)
	}
}

func TestInstalledOpenCodeFreeCatalog(t *testing.T) {
	if os.Getenv("FEATHER_TEST_OPENCODE_CATALOG") != "1" {
		t.Skip("set FEATHER_TEST_OPENCODE_CATALOG=1 for the installed CLI catalog smoke test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	models, err := FreeOpenCodeModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(models, DefaultOpenCodeModel) {
		t.Fatalf("default not in installed catalog: %v", models)
	}
	t.Logf("OpenCode reports %d free models, including %s", len(models), DefaultOpenCodeModel)
}

func TestInstalledOpenCodeLoadsIsolatedVoiceAgent(t *testing.T) {
	if os.Getenv("FEATHER_TEST_OPENCODE_CATALOG") != "1" {
		t.Skip("set FEATHER_TEST_OPENCODE_CATALOG=1 for the installed agent configuration check")
	}
	directory := t.TempDir()
	if override := os.Getenv("FEATHER_TEST_OPENCODE_DIR"); override != "" {
		directory = override
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeOpenCodeConfig(directory); err != nil {
		t.Fatal(err)
	}
	_, path, _, err := Controller(config.Voice{Harness: "opencode"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := prepareOpenCodeAgent(ctx, path, directory); err != nil {
		t.Fatal(err)
	}
	cmd, err := Command(ctx, []string{path, "debug", "agents"}, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	cmd.Dir = directory
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var agents []struct {
		ID, System  string
		Permissions []struct{ Action, Resource, Effect string }
	}
	if err := json.Unmarshal(out, &agents); err != nil {
		t.Fatal(err)
	}
	for _, agent := range agents {
		if agent.ID != openCodeAgentID() {
			continue
		}
		if agent.System != Instructions {
			t.Fatal("voice instructions were not loaded")
		}
		denied, featherAllowed := false, false
		for _, rule := range agent.Permissions {
			if rule.Action == "*" && rule.Resource == "*" {
				denied = rule.Effect == "deny"
			}
			if rule.Resource == "feather_*" && rule.Effect == "allow" {
				featherAllowed = true
			}
		}
		if !denied || !featherAllowed {
			t.Fatal("voice agent must allow Feather tools and deny unrelated tools")
		}
		return
	}
	t.Fatalf("OpenCode did not load the isolated voice agent in %s", directory)
}
