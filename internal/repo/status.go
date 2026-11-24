// Package repo reads what git knows about a working tree.
//
// It exists because the most valuable thing feather can say about a session is
// not visible in any of its terminals: the agents are editing files, and the
// question anyone has after watching one work for five minutes is "what did it
// touch?". A terminal shows the conversation. This shows the damage.
package repo

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// deadline is how long git gets before we give up on it. A status read on a
// cold, enormous repository can take a while; a status read that never returns
// would leak a goroutine per attempt.
const deadline = 4 * time.Second

// fileLimit is how many changed paths are carried back. A refactor can touch
// thousands, nobody reads past the first dozen, and the panel is narrow.
const fileLimit = 200

// Read ordering is independent of the wall clock and survives asynchronous
// status/action delivery within this process. Zero is reserved for no reading.
var nextReadRevision atomic.Uint64

// File is one path git has something to say about.
type File struct {
	Path string
	// Code is the single letter git uses: M A D R C for tracked changes, U for
	// a conflict, ? for something untracked.
	Code string
	// Staged is true when the change is in the index rather than only in the
	// working tree. Agents rarely stage anything, so a staged file usually
	// means a person was here.
	Staged       bool
	Unstaged     bool
	IndexCode    string
	WorktreeCode string
	OriginalPath string
	WorkingStats LineStats
	StagedStats  LineStats
	// Touched is when the file was last written.
	Touched time.Time
}

// Status is one reading of a working tree.
type Status struct {
	// Git is false when the directory is not inside a repository at all, which
	// is not an error — it is a shell in a downloads folder.
	Git      bool
	Root     string
	Branch   string
	Head     string
	Detached bool
	Upstream string
	Ahead    int
	Behind   int

	Files     []File
	Staged    int
	Changed   int
	Untracked int
	Conflicts int
	total     int

	// Err is set when git was there and refused. The panel says so rather than
	// quietly showing a clean tree, which would be a lie worth acting on.
	Err      string
	Read     time.Time
	Revision uint64
}

// Clean reports a repository with nothing to show for itself.
func (s Status) Clean() bool { return s.Git && s.Err == "" && len(s.Files) == 0 }

// Total is how many paths differ from HEAD, however they differ.
func (s Status) Total() int {
	if s.total != 0 {
		return s.total
	}
	return s.Staged + s.Changed + s.Untracked + s.Conflicts
}

// Root walks up from dir looking for the top of a work tree. It is done here,
// without git, so that a directory outside a repository costs a few stats
// rather than a process every time the panel refreshes.
func Root(dir string) (string, bool) {
	if dir == "" {
		return "", false
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	if canonical, err := filepath.EvalSymlinks(dir); err == nil {
		dir = canonical
	}
	for range 40 {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
	return "", false
}

// Read asks git for status and per-version line counts, ordered by project role.
func Read(dir string) Status {
	return ReadContext(context.Background(), dir)
}

// Read status.
func ReadContext(parent context.Context, dir string) Status {
	return readContext(parent, dir, true)
}

func readContext(parent context.Context, dir string, decorate bool) Status {
	root, ok := Root(dir)
	if !ok {
		return Status{Read: time.Now()}
	}
	out := Status{Git: true, Root: root, Read: time.Now(), Revision: nextReadRevision.Add(1)}

	ctx, cancel := context.WithTimeout(parent, deadline)
	defer cancel()
	result, err := runGit(ctx, root, nil, true, 2*1024*1024,
		"status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all")
	if err != nil {
		out.Err = err.Error()
		return out
	}
	if result.truncated {
		out.Err = "repository status exceeds the output limit"
		return out
	}
	Parse(&out, result.data)
	if !decorate {
		return out
	}

	sortByImportance(out.Files)
	if len(out.Files) > fileLimit {
		out.Files = out.Files[:fileLimit]
	}
	for i := range out.Files {
		if info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(out.Files[i].Path))); err == nil {
			out.Files[i].Touched = info.ModTime()
		}
	}
	readLineStats(ctx, root, out.Files)
	return out
}

// Parse walks the NUL-separated records porcelain v2 emits. The format is
// documented as line-oriented, but -z is worth the small awkwardness: paths go
// through verbatim instead of being quoted and escaped the moment they contain
// anything interesting.
//
// Records are sliced out of data in place: only branch lines and the paths
// that are kept become strings, instead of copying every record and splitting
// each one into fields. A large status output is mostly fields nothing reads.
func Parse(out *Status, data []byte) {
	pos := 0
	next := func() ([]byte, bool) {
		if pos > len(data) {
			return nil, false
		}
		end := pos
		for end < len(data) && data[end] != 0 {
			end++
		}
		rec := data[pos:end]
		pos = end + 1
		return rec, true
	}
	for {
		rec, ok := next()
		if !ok {
			break
		}
		if len(rec) == 0 {
			continue
		}
		switch {
		case bytes.HasPrefix(rec, []byte("# branch.")):
			branchLine(out, string(rec[len("# branch."):]))
		case bytes.HasPrefix(rec, []byte("1 ")), bytes.HasPrefix(rec, []byte("2 ")):
			// A rename carries its old path in the record that follows, which
			// has to be stepped over whether or not it is interesting.
			renamed := rec[0] == '2'
			var original []byte
			var hasOriginal bool
			if renamed {
				original, hasOriginal = next()
			}
			if f, ok := changedFile(rec); ok {
				if f.Staged {
					out.Staged++
				}
				if f.Unstaged {
					out.Changed++
				}
				if renamed && hasOriginal {
					f.OriginalPath = string(original)
				}
				out.total++
				out.Files = append(out.Files, f)
			}
		case bytes.HasPrefix(rec, []byte("u ")):
			if f, ok := changedFile(rec); ok {
				f.Code = "U"
				f.Staged = false
				f.Unstaged = true
				out.Conflicts++
				out.total++
				out.Files = append(out.Files, f)
			}
		case bytes.HasPrefix(rec, []byte("? ")):
			out.Untracked++
			out.total++
			out.Files = append(out.Files, File{Path: string(rec[2:]), Code: "?", Unstaged: true, WorktreeCode: "?"})
		}
	}
	byPath := make(map[string]int, len(out.Files))
	files := out.Files[:0]
	for _, file := range out.Files {
		if index, exists := byPath[file.Path]; exists {
			previous := &files[index]
			previous.Staged = previous.Staged || file.Staged
			previous.Unstaged = previous.Unstaged || file.Unstaged
			if file.Staged {
				previous.Code, previous.IndexCode = file.Code, file.IndexCode
				previous.OriginalPath = file.OriginalPath
			}
			if file.Unstaged {
				previous.WorktreeCode = file.WorktreeCode
			}
			continue
		}
		byPath[file.Path] = len(files)
		files = append(files, file)
	}
	out.Files = files
	out.total = len(files)
}

func branchLine(out *Status, rest string) {
	key, value, _ := strings.Cut(rest, " ")
	switch key {
	case "head":
		out.Detached = value == "(detached)"
		if !out.Detached {
			out.Branch = value
		}
	case "oid":
		if value != "(initial)" {
			out.Head = value
		}
		// A detached head has no branch name; the short commit is what a person
		// would recognise it by.
		if out.Branch == "" && len(value) >= 7 && value != "(initial)" {
			out.Branch = value[:7]
		}
	case "upstream":
		out.Upstream = value
	case "ab":
		ahead, behind, ok := strings.Cut(value, " ")
		if !ok {
			return
		}
		out.Ahead, _ = strconv.Atoi(strings.TrimPrefix(ahead, "+"))
		out.Behind, _ = strconv.Atoi(strings.TrimPrefix(behind, "-"))
	}
}

// changedFile pulls the status letter and the path out of an ordinary or
// unmerged entry. The fields between them are modes and object ids, which
// nothing here has any use for. It works on the raw record so the caller keeps
// the one string it needs — the path — instead of splitting every field.
func changedFile(rec []byte) (File, bool) {
	first := bytes.IndexByte(rec, ' ')
	if first < 0 {
		return File{}, false
	}
	rest := rec[first+1:]
	second := bytes.IndexByte(rest, ' ')
	if second < 0 {
		return File{}, false
	}
	xy := rest[:second]
	if len(xy) < 2 {
		return File{}, false
	}
	// Ordinary entries have eight fields before the path; a rename adds a
	// similarity score, and an unmerged one carries three object ids instead of
	// two plus a stage column.
	skip := 8
	switch rec[0] {
	case '2':
		skip = 9
	case 'u':
		skip = 10
	}
	path := tail(rec, skip)
	if len(path) == 0 {
		return File{}, false
	}
	// X is the index against HEAD and Y the working tree against the index. A
	// dot in either column means "no change here"; the interesting one is
	// whichever is not a dot, and X wins because staged is the stronger claim.
	staged := xy[0] != '.'
	code := string(xy[1])
	if staged {
		code = string(xy[0])
	}
	return File{Path: string(path), Code: code, Staged: staged, Unstaged: xy[1] != '.',
		IndexCode: string(xy[0]), WorktreeCode: string(xy[1])}, true
}

// tail is everything after the first n space-separated fields, which is the
// path — spaces and all, since -z means it was never quoted.
func tail(rec []byte, n int) []byte {
	for range n {
		i := bytes.IndexByte(rec, ' ')
		if i < 0 {
			return nil
		}
		rec = rec[i+1:]
	}
	return rec
}
