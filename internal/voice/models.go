package voice

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/Rias216/feather/internal/config"
)

const catalogLimit = 8 << 20

// ModelOption contains only display metadata, never provider settings or credentials.
type ModelOption struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Reasoning []string `json:"reasoning"`
	Free      bool     `json:"free,omitempty"`
}

func ControllerModels(ctx context.Context, harness string) ([]ModelOption, error) {
	switch harness {
	case "", "auto", "opencode":
		return openCodeModels(ctx)
	case "codex":
		root := os.Getenv("CODEX_HOME")
		if root == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return nil, err
			}
			root = filepath.Join(home, ".codex")
		}
		f, err := os.Open(filepath.Join(root, "models_cache.json"))
		if err != nil {
			return nil, fmt.Errorf("open Codex once to load its model catalog, or enter a model ID: %w", err)
		}
		defer f.Close()
		return codexModels(io.LimitReader(f, catalogLimit))
	case "claude":
		// Stable CLI aliases follow the user's provider and account. Full version
		// IDs and deployment names remain available through the custom model field.
		var models []ModelOption
		for _, name := range []string{"sonnet", "opus", "haiku", "fable", "best"} {
			models = append(models, ModelOption{ID: name, Name: "Claude " + name, Reasoning: []string{"low", "medium", "high", "xhigh", "max"}})
		}
		return models, nil
	case "custom":
		return []ModelOption{}, nil
	default:
		return nil, fmt.Errorf("unknown controller harness %q", harness)
	}
}

func codexModels(reader io.Reader) ([]ModelOption, error) {
	var catalog struct {
		Models []struct {
			ID         string                    `json:"slug"`
			Name       string                    `json:"display_name"`
			Visibility string                    `json:"visibility"`
			Reasoning  []struct{ Effort string } `json:"supported_reasoning_levels"`
		} `json:"models"`
	}
	if err := json.NewDecoder(reader).Decode(&catalog); err != nil {
		return nil, fmt.Errorf("read Codex model catalog: %w", err)
	}
	var models []ModelOption
	seen := map[string]bool{}
	for _, model := range catalog.Models {
		if model.Visibility == "hide" || model.ID == "" || seen[model.ID] {
			continue
		}
		option := ModelOption{ID: model.ID, Name: model.Name, Reasoning: []string{}}
		for _, level := range model.Reasoning {
			if level.Effort != "" && !slices.Contains(option.Reasoning, level.Effort) {
				option.Reasoning = append(option.Reasoning, level.Effort)
			}
		}
		models = append(models, option)
		seen[model.ID] = true
	}
	if len(models) == 0 {
		return nil, fmt.Errorf("Codex has no cached models; open Codex once, then refresh or enter a model ID")
	}
	return models, nil
}

func openCodeModels(ctx context.Context) ([]ModelOption, error) {
	executable, ok := config.Which("opencode")
	if !ok {
		return nil, fmt.Errorf("install OpenCode to list its models, or enter a model ID")
	}
	directory, err := os.MkdirTemp("", "feather-voice-models-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(directory)
	if err := writeOpenCodeConfig(directory); err != nil {
		return nil, err
	}
	cmd, err := Command(ctx, []string{executable, "api", "model.list", "--standalone"}, "", "", "")
	if err != nil {
		return nil, err
	}
	cmd.Dir = directory
	out, stderr := cappedBuffer{limit: catalogLimit}, cappedBuffer{}
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("list OpenCode models: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return decodeOpenCodeModels(out.Bytes())
}

func decodeOpenCodeModels(data []byte) ([]ModelOption, error) {
	var catalog struct {
		Data []struct {
			ID, Name, ProviderID string
			Enabled              bool
			Variants             []struct{ ID string }
			Cost                 []struct{ Input, Output *float64 }
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &catalog); err != nil {
		return nil, fmt.Errorf("read OpenCode model catalog: %w", err)
	}
	var models []ModelOption
	seen := map[string]bool{}
	for _, model := range catalog.Data {
		id := model.ProviderID + "/" + model.ID
		if !model.Enabled || model.ID == "" || model.ProviderID == "" || seen[id] {
			continue
		}
		option := ModelOption{ID: id, Name: model.Name, Reasoning: []string{}, Free: len(model.Cost) > 0}
		for _, cost := range model.Cost {
			if cost.Input == nil || cost.Output == nil || *cost.Input != 0 || *cost.Output != 0 {
				option.Free = false
			}
		}
		for _, variant := range model.Variants {
			if variant.ID != "" && !slices.Contains(option.Reasoning, variant.ID) {
				option.Reasoning = append(option.Reasoning, variant.ID)
			}
		}
		models = append(models, option)
		seen[id] = true
	}
	if len(models) == 0 {
		return nil, fmt.Errorf("OpenCode reports no available models; refresh after connecting a provider, or enter a model ID")
	}
	sort.SliceStable(models, func(i, j int) bool {
		if models[i].Free != models[j].Free {
			return models[i].Free
		}
		return models[i].ID < models[j].ID
	})
	return models, nil
}
