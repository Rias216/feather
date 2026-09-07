package config

// Voice keeps both providers replaceable. Commands are argv, never shell text.
// An empty speech command uses Windows' installed speech engine. An empty
// controller command uses the built-in command vocabulary.
type Voice struct {
	SpeechCommand Cmd    `toml:"speech_command" json:"-"`
	Controller    Cmd    `toml:"controller" json:"-"`
	Model         string `toml:"model" json:"model"`
	SpeechModel   string `toml:"speech_model" json:"speechModel"`
	Language      string `toml:"language" json:"language"`
}
