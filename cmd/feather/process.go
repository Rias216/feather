package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
)

// A restrictive ancestor job can reject nested process ownership. Keep Feather
// usable with its normal session cleanup in that environment, and retain the
// latest failure because detached GUI launches have no visible stderr.
func initializeProcessOwnership() {
	if err := ownProcesses(); err != nil {
		recordProcessOwnershipFailure(err)
	}
}

func recordProcessOwnershipFailure(err error) {
	message := fmt.Sprintf("feather: process lifetime job unavailable; using session cleanup: %v", err)
	log.Print(message)
	dir, pathErr := os.UserCacheDir()
	if pathErr != nil {
		return
	}
	dir = filepath.Join(dir, "feather")
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	// Overwrite the previous diagnostic to keep disk usage bounded. A logging
	// failure must never turn optional containment into a startup failure.
	data := fmt.Sprintf("%s pid=%d %s\n", time.Now().Format(time.RFC3339), os.Getpid(), message)
	_ = os.WriteFile(filepath.Join(dir, "process.log"), []byte(data), 0600)
}
