package apphost

import (
	"crypto/rand"
	"encoding/hex"
)

func isolationRandomName() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(raw[:])
}

// Isolation describes desktop separation and shared resources. Apps run with
// regular Windows user permissions, a private desktop and a fresh profile.
// This separates agent interaction from the user's workspace; it is not a
// filesystem security sandbox.
type Isolation struct {
	Boundary  string `json:"boundary"`
	Backend   string `json:"backend"`
	HostFiles bool   `json:"hostFiles"`
	Network   bool   `json:"network"`
	Clipboard bool   `json:"clipboard"`
}
