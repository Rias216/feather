//go:build !windows

package core

// Other platforms retain the established polling cadence.
func newRepoChangeMonitor(string) (repoChangeMonitor, error) { return nil, nil }
