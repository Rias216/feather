package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// A monitor is sampled by the existing session tick. It owns at most three
// directory handles, with no worker goroutine or recursive directory traversal.
type repoChangeMonitor interface {
	changed() (bool, error)
	close()
}

// Git metadata may live outside a linked worktree (or behind a .git symlink).
// Include its common directory so external index, HEAD, ref and config writes
// can invalidate the display, too. Resolve only these few metadata paths.
func repoWatchDirectories(root string) ([]string, error) {
	directories := []string{root}
	gitDir := filepath.Join(root, ".git")
	info, err := os.Stat(gitDir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		data, err := os.ReadFile(gitDir)
		if err != nil {
			return nil, err
		}
		path, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir:")
		if !ok || strings.TrimSpace(path) == "" {
			return nil, fmt.Errorf("invalid Git directory pointer")
		}
		gitDir = strings.TrimSpace(path)
		if !filepath.IsAbs(gitDir) {
			gitDir = filepath.Join(root, gitDir)
		}
	}
	gitDir, err = filepath.EvalSymlinks(gitDir)
	if err != nil {
		return nil, err
	}
	directories = append(directories, gitDir)
	data, err := os.ReadFile(filepath.Join(gitDir, "commondir"))
	if err == nil {
		common := strings.TrimSpace(string(data))
		if common == "" {
			return nil, fmt.Errorf("empty Git common directory pointer")
		}
		if !filepath.IsAbs(common) {
			common = filepath.Join(gitDir, common)
		}
		common, err = filepath.EvalSymlinks(common)
		if err != nil {
			return nil, err
		}
		directories = append(directories, common)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	// A recursive parent already covers a nested metadata directory. Do not
	// allocate redundant notification handles, even for ordinary .git folders.
	var unique []string
	for i, dir := range directories {
		covered := false
		for j, parent := range directories {
			if i == j {
				continue
			}
			relative, err := filepath.Rel(parent, dir)
			if err == nil && (relative == "." && j < i || relative != "." && relative != ".." && !strings.HasPrefix(relative, ".."+string(os.PathSeparator))) {
				covered = true
				break
			}
		}
		if !covered {
			unique = append(unique, dir)
		}
	}
	return unique, nil
}
