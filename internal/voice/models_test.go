package voice

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCodexCatalogPreservesPerModelReasoningAndHidesInternalModels(t *testing.T) {
	catalog := `{"models":[{"slug":"model-a","display_name":"Model A","visibility":"list","supported_reasoning_levels":[{"effort":"low"},{"effort":"high"}]},{"slug":"model-b","visibility":"list","supported_reasoning_levels":[]},{"slug":"internal","visibility":"hide"},{"slug":"model-a"}]}`
	directory := t.TempDir()
	t.Setenv("CODEX_HOME", directory)
	if err := os.WriteFile(filepath.Join(directory, "models_cache.json"), []byte(catalog), 0o600); err != nil {
		t.Fatal(err)
	}
	models, err := ControllerModels(context.Background(), "codex")
	if err != nil || len(models) != 2 || models[0].ID != "model-a" || models[0].Name != "Model A" || !slices.Equal(models[0].Reasoning, []string{"low", "high"}) || len(models[1].Reasoning) != 0 {
		t.Fatalf("bad Codex catalog: %+v %v", models, err)
	}
	if _, err := codexModels(strings.NewReader(`{"models":[]}`)); err == nil {
		t.Fatal("empty catalog was accepted")
	}
}

func TestOpenCodeCatalogIncludesRealVariantsAndDetectsFreePrices(t *testing.T) {
	models, err := decodeOpenCodeModels([]byte(`{"data":[
	{"id":"paid","providerID":"provider","name":"Paid","enabled":true,"variants":[{"id":"low"},{"id":"high"},{"id":"high"}],"cost":[{"input":1,"output":2}]},
	{"id":"free-without-suffix","providerID":"opencode","enabled":true,"variants":[],"cost":[{"input":0,"output":0}]},
	{"id":"disabled-free","providerID":"opencode","enabled":false,"cost":[{"input":0,"output":0}]},
	{"id":"unknown-price-free","providerID":"provider","enabled":true,"cost":[]},
	{"id":"tiered-free","providerID":"provider","enabled":true,"cost":[{"input":0,"output":0},{"input":1,"output":2}]}
	]}`))
	if err != nil || len(models) != 4 || models[0].ID != "opencode/free-without-suffix" || !models[0].Free {
		t.Fatalf("bad OpenCode catalog: %+v %v", models, err)
	}
	for _, model := range models[1:] {
		if model.Free {
			t.Fatalf("marked paid or unknown pricing free: %+v", model)
		}
		if model.ID == "provider/paid" && !slices.Equal(model.Reasoning, []string{"low", "high"}) {
			t.Fatalf("lost variants: %+v", model)
		}
	}
}

func TestClaudeAndCustomModelChoices(t *testing.T) {
	models, err := ControllerModels(context.Background(), "claude")
	if err != nil || len(models) < 3 || models[0].ID != "sonnet" || !slices.Contains(models[0].Reasoning, "high") {
		t.Fatalf("bad Claude choices: %+v %v", models, err)
	}
	models, err = ControllerModels(context.Background(), "custom")
	if err != nil || len(models) != 0 {
		t.Fatalf("custom catalog must leave IDs to the adapter: %+v %v", models, err)
	}
}

func TestInstalledControllerModelCatalogs(t *testing.T) {
	if os.Getenv("FEATHER_TEST_OPENCODE_CATALOG") != "1" {
		t.Skip("set FEATHER_TEST_OPENCODE_CATALOG=1 to inspect installed catalogs without model inference")
	}
	for _, harness := range []string{"opencode", "codex", "claude"} {
		t.Run(harness, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			models, err := ControllerModels(ctx, harness)
			if err != nil || len(models) == 0 {
				t.Fatalf("installed %s catalog: %+v %v", harness, models, err)
			}
			t.Logf("%s: %d models; first=%s reasoning=%v", harness, len(models), models[0].ID, models[0].Reasoning)
		})
	}
}
