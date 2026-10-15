package repo

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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
	for _, staged := range []bool{false, true} {
		counts := make(map[string]LineStats, len(files))
		for _, paths := range numstatPathBatches(files, staged) {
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
	for i := range files {
		if ctx.Err() != nil {
			break
		}
		if files[i].WorktreeCode == "?" {
			files[i].WorkingStats = untrackedLineStats(root, files[i].Path)
		}
	}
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
	out := make(map[string]LineStats)
	for _, record := range bytes.Split(data, []byte{0}) {
		fields := strings.SplitN(string(record), "\t", 3)
		if len(fields) != 3 || fields[2] == "" {
			continue
		}
		if fields[0] == "-" || fields[1] == "-" {
			out[fields[2]] = LineStats{Binary: true}
			continue
		}
		added, aerr := strconv.Atoi(fields[0])
		removed, rerr := strconv.Atoi(fields[1])
		if aerr == nil && rerr == nil && added >= 0 && removed >= 0 {
			out[fields[2]] = LineStats{Added: added, Removed: removed, Known: true}
		}
	}
	return out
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
