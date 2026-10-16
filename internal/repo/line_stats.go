package repo

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"sync"
	"unicode/utf8"
)

// LineStats describes one version of a change. Unknown and binary counts must
// never be displayed as zero; status still works if the optional diff times out.
type LineStats struct {
	Added   int  `json:"added"`
	Removed int  `json:"removed"`
	Known   bool `json:"known"`
	Binary  bool `json:"binary,omitempty"`
}

func readLineStats(ctx context.Context, root string, files []File) {
	// The working and staged diffs are independent. Keep at most two Git
	// processes in flight, while the caller counts untracked files. Collect
	// results separately so workers never read or mutate the displayed rows.
	var versions [2]map[string]LineStats
	var workers sync.WaitGroup
	for version := range versions {
		staged := version == 1
		batches := numstatPathBatches(files, staged)
		if len(batches) == 0 {
			continue
		}
		workers.Go(func() {
			versions[version] = readNumstat(ctx, root, batches, staged)
		})
	}
	for i := range files {
		if ctx.Err() != nil {
			break
		}
		if files[i].WorktreeCode == "?" {
			files[i].WorkingStats = untrackedLineStats(root, files[i].Path)
		}
	}
	workers.Wait()
	for version, counts := range versions {
		staged := version == 1
		for i := range files {
			f := &files[i]
			if !needsNumstat(*f, staged) {
				continue
			}
			stats := LineStats{Known: true}
			// readDiff uses --no-renames and includes both paths as well.
			for _, path := range []string{f.Path, f.OriginalPath} {
				if path == "" {
					continue
				}
				part, ok := counts[path]
				stats.Added += part.Added
				stats.Removed += part.Removed
				stats.Binary = stats.Binary || part.Binary
				stats.Known = stats.Known && ok && part.Known
			}
			if staged {
				f.StagedStats = stats
			} else {
				f.WorkingStats = stats
			}
		}
	}
}

func readNumstat(ctx context.Context, root string, batches [][]string, staged bool) map[string]LineStats {
	pathCount := 0
	for _, paths := range batches {
		pathCount += len(paths)
	}
	counts := make(map[string]LineStats, pathCount)
	for _, paths := range batches {
		if ctx.Err() != nil {
			break
		}
		args := []string{"diff", "--numstat", "-z", "--no-renames", "--no-ext-diff", "--no-textconv"}
		if staged {
			args = append(args, "--cached")
		}
		args = append(args, "--")
		args = append(args, paths...)
		result, err := runGit(ctx, root, nil, true, 2*1024*1024, args...)
		if err != nil || result.truncated {
			continue
		}
		// A requested path missing from numstat has no changed lines. Only
		// successful batches can establish that zero; failures stay unknown.
		for _, path := range paths {
			counts[path] = LineStats{Known: true}
		}
		for path, stats := range parseNumstat(result.data) {
			counts[path] = stats
		}
	}
	return counts
}

func needsNumstat(f File, staged bool) bool {
	return f.Code != "U" && (staged && f.Staged || !staged && f.Unstaged && f.WorktreeCode != "?")
}

// Status retains at most fileLimit paths. Restrict the expensive diff to those
// rows, including both sides of renames, instead of reading every changed file.
// runGit treats paths literally. Budget conservatively for Windows quoting and
// UTF-16 command lines; leave room for the executable, root and fixed options.
const numstatPathBudget = 8 * 1024

func numstatPathBatches(files []File, staged bool) [][]string {
	var batches [][]string
	var batch []string
	used := 0
	seen := make(map[string]bool, len(files))
	for _, f := range files {
		if !needsNumstat(f, staged) {
			continue
		}
		for _, path := range []string{f.Path, f.OriginalPath} {
			if path == "" || seen[path] {
				continue
			}
			seen[path] = true
			cost := 2*len(path) + 3
			if cost > numstatPathBudget {
				// An individual argument beyond the safe budget stays unknown.
				continue
			}
			if used+cost > numstatPathBudget {
				batches = append(batches, batch)
				batch, used = nil, 0
			}
			batch = append(batch, path)
			used += cost
		}
	}
	if len(batch) > 0 {
		batches = append(batches, batch)
	}
	return batches
}

// --no-renames -z keeps each path verbatim, even with tabs and newlines.
func parseNumstat(data []byte) map[string]LineStats {
	n := bytes.Count(data, []byte{0})
	out := make(map[string]LineStats, n)
	for len(data) > 0 {
		idx := bytes.IndexByte(data, 0)
		var record []byte
		if idx >= 0 {
			record = data[:idx]
			data = data[idx+1:]
		} else {
			record = data
			data = nil
		}
		if len(record) == 0 {
			continue
		}
		tab1 := bytes.IndexByte(record, '\t')
		if tab1 < 0 {
			continue
		}
		tab2 := bytes.IndexByte(record[tab1+1:], '\t')
		if tab2 < 0 {
			continue
		}
		tab2 += tab1 + 1

		addedRaw := record[:tab1]
		removedRaw := record[tab1+1 : tab2]
		path := record[tab2+1:]
		if len(path) == 0 {
			continue
		}

		if (len(addedRaw) == 1 && addedRaw[0] == '-') || (len(removedRaw) == 1 && removedRaw[0] == '-') {
			out[string(path)] = LineStats{Binary: true}
			continue
		}

		added, aok := parseNonNegInt(addedRaw)
		removed, rok := parseNonNegInt(removedRaw)
		if aok && rok {
			out[string(path)] = LineStats{Added: added, Removed: removed, Known: true}
		}
	}
	return out
}

func parseNonNegInt(b []byte) (int, bool) {
	if len(b) == 0 {
		return 0, false
	}
	n := 0
	for _, c := range b {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
		if n < 0 {
			return 0, false
		}
	}
	return n, true
}

func untrackedLineStats(root, path string) LineStats {
	if _, err := validatePath(root, path); err != nil {
		return LineStats{}
	}
	full := filepath.Join(root, filepath.FromSlash(path))
	info, err := os.Lstat(full)
	if err != nil {
		return LineStats{}
	}
	var data []byte
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(full)
		if err != nil {
			return LineStats{}
		}
		data = []byte(target)
	} else {
		const limit = 8 * 1024 * 1024
		if !info.Mode().IsRegular() || info.Size() > limit {
			return LineStats{}
		}
		file, err := os.Open(full)
		if err != nil {
			return LineStats{}
		}
		defer file.Close()
		opened, err := file.Stat()
		if err != nil || !os.SameFile(info, opened) {
			return LineStats{}
		}
		return streamLineStats(file, limit)
	}
	if bytes.ContainsRune(data, 0) || !utf8.Valid(data) {
		return LineStats{Binary: true}
	}
	lines := bytes.Count(data, []byte{'\n'})
	if len(data) > 0 && data[len(data)-1] != '\n' {
		lines++
	}
	return LineStats{Added: lines, Known: true}
}

// Count without retaining the file. Preserve incomplete UTF-8 runes across read
// boundaries, and still enforce the limit if a file grows after the size check.
var lineStatsBuffers = sync.Pool{New: func() any { return new([64 * 1024]byte) }}

func streamLineStats(reader io.Reader, limit int) LineStats {
	buffer := lineStatsBuffers.Get().(*[64 * 1024]byte)
	defer lineStatsBuffers.Put(buffer)
	carry, total, lines := 0, 0, 0
	var last byte
	binary := false
	for {
		n, err := io.ReadFull(reader, buffer[carry:])
		total += n
		if total > limit || err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
			return LineStats{}
		}
		data := buffer[:carry+n]
		carry = 0
		if len(data) > 0 {
			last = data[len(data)-1]
			lines += bytes.Count(data, []byte{'\n'})
			binary = binary || bytes.IndexByte(data, 0) >= 0
			if !binary {
				start := len(data) - 1
				for start > 0 && len(data)-start < utf8.UTFMax && !utf8.RuneStart(data[start]) {
					start--
				}
				if !utf8.FullRune(data[start:]) {
					carry = len(data) - start
				}
				binary = !utf8.Valid(data[:len(data)-carry])
				copy(buffer[:], data[len(data)-carry:])
			}
		}
		if err != nil {
			if binary || carry > 0 {
				return LineStats{Binary: true}
			}
			if total > 0 && last != '\n' {
				lines++
			}
			return LineStats{Added: lines, Known: true}
		}
	}
}
