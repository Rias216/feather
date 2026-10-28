package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestVoiceSettingsPersistWithoutRewritingConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("FEATHER_CONFIG", path)
	original := "# Keep my comments\nleader = 'ctrl+a'\n[voice]\nmodel = 'from-toml'\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	want := Voice{Harness: "custom", Controller: Cmd{"controller", "--model", "{model}", "--reasoning", "{reasoning}"}, Model: "selected-model", Reasoning: "high", Language: "pl-PL"}
	for _, model := range []string{"first-model", "selected-model"} {
		want.Model = model
		if err := SaveVoice(want); err != nil {
			t.Fatal(err)
		}
	}
	cfg, warning := Load()
	if warning != "" || !reflect.DeepEqual(cfg.Voice, want) {
		t.Fatalf("saved providers not loaded: %+v %s", cfg.Voice, warning)
	}
	got, _ := os.ReadFile(path)
	if string(got) != original {
		t.Fatal("saving voice settings rewrote the original config")
	}
	if err := SaveVoice(Voice{Harness: "custom"}); err == nil {
		t.Fatal("saved custom controller without an executable")
	}
	cfg, _ = Load()
	if !reflect.DeepEqual(cfg.Voice, want) {
		t.Fatal("failed save damaged previous settings")
	}
}

func TestVoiceReasoningValidation(t *testing.T) {
	for _, v := range []Voice{{Harness: "codex", Reasoning: "xhigh"}, {Harness: "claude", Reasoning: "max"}, {Harness: "opencode", Reasoning: "thinking"}, {Harness: "custom", Controller: Cmd{"adapter"}, Reasoning: "budget-4096"}} {
		if err := v.Validate(); err != nil {
			t.Fatalf("rejected supported reasoning: %+v: %v", v, err)
		}
	}
	for _, v := range []Voice{{Harness: "codex", Reasoning: "typo"}, {Harness: "claude", Reasoning: "none"}, {Harness: "opencode", Reasoning: "high\n--auto"}, {Harness: "opencode", Reasoning: "high#other"}, {Reasoning: strings.Repeat("x", 65)}} {
		if err := v.Validate(); err == nil {
			t.Fatalf("accepted invalid reasoning: %+v", v)
		}
	}
}

func TestInvalidVoiceSettingsKeepConfiguredProviders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("FEATHER_CONFIG", path)
	if err := os.WriteFile(path, []byte("[voice]\nmodel='from-toml'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(VoicePath(), []byte(`{"harness":"unknown"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, warning := Load()
	if cfg.Voice.Model != "from-toml" || !strings.Contains(warning, "voice settings") {
		t.Fatalf("bad settings replaced config: %+v %s", cfg.Voice, warning)
	}
}
