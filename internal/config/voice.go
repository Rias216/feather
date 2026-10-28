package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Voice keeps both providers replaceable. Commands are argv, never shell text.
// An empty speech command uses the managed local neural recognizer. An empty
// controller command selects OpenCode with a free model.
type Voice struct {
	Harness       string   `toml:"harness" json:"harness"`
	SpeechCommand Cmd      `toml:"speech_command" json:"speechCommand"`
	Controller    Cmd      `toml:"controller" json:"controller"`
	Model         string   `toml:"model" json:"model"`
	Reasoning     string   `toml:"reasoning" json:"reasoning"`
	SpeechModel   string   `toml:"speech_model" json:"speechModel"`
	Language      string   `toml:"language" json:"language"`
	Vocabulary    []string `toml:"vocabulary" json:"vocabulary"`
}

// HarnessName keeps existing argv-only configurations working.
func (v Voice) HarnessName() string {
	if v.Harness != "" && v.Harness != "builtin" {
		return v.Harness
	}
	if len(v.Controller) > 0 {
		return "custom"
	}
	return "auto"
}

func (v Voice) Validate() error {
	if v.HarnessName() != "auto" && v.HarnessName() != "opencode" && v.HarnessName() != "codex" && v.HarnessName() != "claude" && v.HarnessName() != "custom" {
		return fmt.Errorf("choose OpenCode, Codex, Claude Code, or a custom CLI harness")
	}
	if v.HarnessName() == "custom" && (len(v.Controller) == 0 || strings.TrimSpace(v.Controller[0]) == "") {
		return fmt.Errorf("enter the controller command as a JSON argument array")
	}
	for _, args := range []Cmd{v.Controller, v.SpeechCommand} {
		if len(args) > 64 || len(args) > 0 && strings.TrimSpace(args[0]) == "" {
			return fmt.Errorf("provider commands need an executable and at most 64 arguments")
		}
		for _, arg := range args {
			if len(arg) > 8192 || strings.ContainsRune(arg, 0) {
				return fmt.Errorf("provider argument is too long or contains a null character")
			}
		}
	}
	if len(v.Model) > 256 || len(v.SpeechModel) > 256 || len(v.Language) > 64 || strings.ContainsAny(v.Model+v.SpeechModel+v.Language, "\x00\r\n") {
		return fmt.Errorf("model and language must be short, single-line values")
	}
	if len(v.Reasoning) > 64 || strings.ContainsAny(v.Reasoning, "\x00\r\n#") {
		return fmt.Errorf("reasoning must be a short, single-line effort or variant name without #")
	}
	if v.Reasoning != "" && (v.HarnessName() == "codex" || v.HarnessName() == "claude") {
		allowed := map[string]bool{"low": true, "medium": true, "high": true, "xhigh": true, "max": true}
		if v.HarnessName() == "codex" {
			allowed["none"], allowed["minimal"], allowed["ultra"] = true, true, true
		}
		if !allowed[v.Reasoning] {
			return fmt.Errorf("%s does not accept the reasoning level %q", v.HarnessName(), v.Reasoning)
		}
	}
	if len(v.Vocabulary) > 64 {
		return fmt.Errorf("use at most 64 vocabulary hints")
	}
	for _, term := range v.Vocabulary {
		if len(term) > 128 || strings.ContainsAny(term, "\x00\r\n,") {
			return fmt.Errorf("vocabulary hints must be short names or phrases, separated by commas")
		}
	}
	return nil
}

// UI settings live beside the config so saving never rewrites a user's TOML.
func VoicePath() string {
	if path := Path(); path != "" {
		return path + ".voice.json"
	}
	return ""
}

// Load returns a working config plus a warning if the TOML or saved voice
// settings cannot be read. A bad voice override leaves TOML providers intact.
func Load() (*Config, string) {
	cfg, warning := loadBase()
	data, err := os.ReadFile(VoicePath())
	if os.IsNotExist(err) || VoicePath() == "" {
		return cfg, warning
	}
	var saved Voice
	if err == nil {
		err = json.Unmarshal(data, &saved)
	}
	if err == nil {
		err = saved.Validate()
	}
	if err != nil {
		if warning != "" {
			warning += "; "
		}
		return cfg, warning + "voice settings: " + err.Error()
	}
	cfg.Voice = saved
	return cfg, warning
}

func SaveVoice(v Voice) error {
	if err := v.Validate(); err != nil {
		return err
	}
	path := VoicePath()
	if path == "" {
		return fmt.Errorf("could not determine a config directory")
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".voice-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
