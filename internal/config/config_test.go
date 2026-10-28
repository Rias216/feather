package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/BurntSushi/toml"

	"github.com/Rias216/feather/internal/tiling"
)

func TestSplitArgsHonoursQuotes(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"claude --resume", []string{"claude", "--resume"}},
		{`sh -c "echo hi there"`, []string{"sh", "-c", "echo hi there"}},
		{"   ", nil},
		{`a "" b`, []string{"a", "", "b"}},
		{`'single quoted'`, []string{"single quoted"}},
	}
	for _, c := range cases {
		if got := SplitArgs(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("SplitArgs(%q) = %#v, want %#v", c.in, got, c.want)
		}
	}
}

func TestVoiceProvidersRemainIndependent(t *testing.T) {
	var raw rawConfig
	_, err := toml.Decode(`[voice]
controller = ["my-harness", "--model", "{model}"]
model = "chosen-controller-model"
reasoning = "high"
speech_command = ["my-stt", "{model}"]
speech_model = "small-speech-model"
language = "pl-PL"
`, &raw)
	if err != nil {
		t.Fatal(err)
	}
	c := Defaults()
	c.apply(raw)
	if len(c.Voice.Controller) != 3 || c.Voice.Model != "chosen-controller-model" || c.Voice.Reasoning != "high" || c.Voice.SpeechModel != "small-speech-model" || c.Voice.Language != "pl-PL" {
		t.Fatalf("%+v", c.Voice)
	}
}

func TestParseColor(t *testing.T) {
	if c, ok := ParseColor("#7dd3fc"); !ok || c.R != 0x7d || c.G != 0xd3 || c.B != 0xfc {
		t.Errorf("hex parse gave %v, %v", c, ok)
	}
	if c, ok := ParseColor("7dd3fc"); !ok || c.B != 0xfc {
		t.Errorf("bare hex parse gave %v, %v", c, ok)
	}
	if c, ok := ParseColor("#f0a"); !ok || c.R != 0xff || c.G != 0x00 || c.B != 0xaa {
		t.Errorf("short hex parse gave %v, %v", c, ok)
	}
	// A bare number is an ANSI palette index, never shorthand hex.
	if c, ok := ParseColor("196"); !ok || c.R != 255 || c.G != 0 || c.B != 0 {
		t.Errorf("palette index 196 gave %v, %v", c, ok)
	}
	if _, ok := ParseColor("chartreuse"); ok {
		t.Error("unknown colour names should not parse")
	}
	round, _ := ParseColor("#7dd3fc")
	if got := Hex(round); got != "#7dd3fc" {
		t.Errorf("Hex round-trip gave %q", got)
	}
}

func TestShippedConfigParsesAndIsComplete(t *testing.T) {
	var raw rawConfig
	meta, err := toml.Decode(DefaultTOML, &raw)
	if err != nil {
		t.Fatalf("the shipped config does not parse: %v", err)
	}
	// A key the loader ignores is a key the file promises and does not deliver.
	if undecoded := meta.Undecoded(); len(undecoded) > 0 {
		t.Errorf("shipped config has keys the loader ignores: %v", undecoded)
	}

	cfg := Defaults()
	cfg.apply(raw)
	if _, ok := cfg.Agent("claude"); !ok {
		t.Error("claude should be configured")
	}
	if len(cfg.Presets) == 0 {
		t.Error("the shipped config should define presets")
	}
	if p, ok := cfg.Preset("cockpit"); !ok || p.Layout != tiling.MainStack {
		t.Errorf("cockpit preset = %+v, %v", p, ok)
	}
}

func TestDefaultPaletteMatchesShippedConfig(t *testing.T) {
	var raw rawConfig
	if _, err := toml.Decode(DefaultTOML, &raw); err != nil {
		t.Fatal(err)
	}
	defaults := Defaults()
	shipped := Defaults()
	shipped.apply(raw)
	if !reflect.DeepEqual(defaults.Theme, shipped.Theme) {
		t.Fatalf("default and shipped themes differ: %+v, %+v", defaults.Theme, shipped.Theme)
	}
	if Hex(defaults.Theme.Surface) != "#1b1c1e" || Hex(defaults.Theme.Accent) != "#b4d4c4" {
		t.Fatalf("unexpected default palette: %+v", defaults.Theme)
	}
}

func TestLoadMergesOverBuiltins(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	err := os.WriteFile(path, []byte(`
leader = "ctrl+space"
gap = 3
border = "thick"

[[agent]]
name = "claude"
cmd = ["claude", "--resume"]
icon = "C"
key = "c"

[[agent]]
name = "notes"
cmd = "hx notes.md"
key = "n"

[[preset]]
name = "pair"
layout = "rows"
panes = ["claude", "notes"]
`), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FEATHER_CONFIG", path)

	cfg, warning := Load()
	if warning != "" {
		t.Fatalf("unexpected warning: %s", warning)
	}
	if cfg.Leader != "ctrl+space" || cfg.Gap != 3 || cfg.Border != BorderThick {
		t.Errorf("scalars did not apply: %q %d %v", cfg.Leader, cfg.Gap, cfg.Border)
	}

	// Redefining a built-in replaces it rather than adding a duplicate.
	count := 0
	for _, a := range cfg.Agents {
		if a.Name == "claude" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("claude appears %d times, want 1", count)
	}
	claude, _ := cfg.Agent("claude")
	if !reflect.DeepEqual(claude.Argv, []string{"claude", "--resume"}) {
		t.Errorf("claude argv = %#v", claude.Argv)
	}

	// A new agent is appended, and a string command is split.
	notes, ok := cfg.Agent("notes")
	if !ok || !reflect.DeepEqual(notes.Argv, []string{"hx", "notes.md"}) {
		t.Errorf("notes agent = %+v, %v", notes, ok)
	}
	if a, ok := cfg.AgentForKey("n"); !ok || a.Name != "notes" {
		t.Errorf("key lookup gave %+v, %v", a, ok)
	}
	if p, ok := cfg.Preset("pair"); !ok || p.Layout != tiling.Rows {
		t.Errorf("pair preset = %+v, %v", p, ok)
	}
	// The untouched built-ins survive.
	if _, ok := cfg.Agent("shell"); !ok {
		t.Error("the shell agent should still exist")
	}
}

func TestLoadSurvivesABrokenFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("leader = [[[broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FEATHER_CONFIG", path)

	cfg, warning := Load()
	if warning == "" {
		t.Error("a broken config should warn")
	}
	// Still completely usable.
	if cfg.Leader != "ctrl+b" || len(cfg.Agents) == 0 {
		t.Errorf("defaults were not preserved: %q, %d agents", cfg.Leader, len(cfg.Agents))
	}
}

func TestUnknownKeysWarn(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("leadr = \"ctrl+a\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FEATHER_CONFIG", path)

	_, warning := Load()
	if warning == "" {
		t.Error("a misspelled key should warn rather than pass silently")
	}
}

func TestAgentCommandFallsBackToTheShell(t *testing.T) {
	shell := []string{"pwsh", "-NoLogo"}
	if got := (Agent{}).Command(shell); !reflect.DeepEqual(got, shell) {
		t.Errorf("empty argv should use the shell, got %#v", got)
	}
	a := Agent{Argv: []string{"claude"}}
	if got := a.Command(shell); !reflect.DeepEqual(got, []string{"claude"}) {
		t.Errorf("explicit argv should win, got %#v", got)
	}
}
