//go:build !windows

package main

// detachGUI releases the calling console on Windows; elsewhere the
// caller owns backgrounding (`, &, nohup, open) and window mode stays put.
func detachGUI() bool { return false }
