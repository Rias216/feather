// Package proc reads the operating system's process table.
//
// It exists so feather can show what a pane is actually doing. A coding agent
// spends most of its time in children it spawned — a language server, a grep, a
// test run, another agent — and none of that is visible in a terminal that has
// switched to the alternate screen. One snapshot per second is enough to draw
// the tree, and cheap enough not to matter.
package proc

import (
	"sort"
	"strings"
)

// Entry is one process, reduced to the three things a tree needs.
type Entry struct {
	PID  int
	PPID int
	Name string
}

// Snapshot lists every process the current user can see. It returns nil rather
// than an error: a process list feather could not read is a missing decoration,
// never a reason to stop.
func Snapshot() []Entry { return snapshot() }

// Table indexes a snapshot by parent, which is the only lookup Descendants does.
type Table struct {
	byParent map[int][]Entry
	names    map[int]string
}

func NewTable(entries []Entry) *Table {
	t := &Table{byParent: make(map[int][]Entry, len(entries)), names: make(map[int]string, len(entries))}
	for _, e := range entries {
		t.byParent[e.PPID] = append(t.byParent[e.PPID], e)
		t.names[e.PID] = e.Name
	}
	for _, kids := range t.byParent {
		sort.Slice(kids, func(i, j int) bool { return kids[i].PID < kids[j].PID })
	}
	return t
}

func (t *Table) Len() int { return len(t.names) }

// Child is a descendant of a pane's own process, with how far below it sits.
type Child struct {
	PID   int
	Name  string
	Depth int
}

// Descendants walks the tree below pid, breadth-first so the closest children
// come first, and stops at limit. The pane's own process is not included: it is
// already named by the tile.
func (t *Table) Descendants(pid, limit int) []Child {
	if t == nil || pid <= 0 || limit <= 0 {
		return nil
	}
	var (
		out   []Child
		queue = []Child{{PID: pid, Depth: 0}}
		seen  = map[int]bool{pid: true}
	)
	for len(queue) > 0 && len(out) < limit {
		at := queue[0]
		queue = queue[1:]
		for _, kid := range t.byParent[at.PID] {
			// A process table read without a lock can describe a cycle that
			// never existed, and a walk that believes it never returns.
			if seen[kid.PID] {
				continue
			}
			seen[kid.PID] = true
			child := Child{PID: kid.PID, Name: Pretty(kid.Name), Depth: at.Depth + 1}
			out = append(out, child)
			if len(out) == limit {
				return out
			}
			queue = append(queue, child)
		}
	}
	return out
}

// Pretty trims a process name down to what is worth reading in a narrow list:
// no directory, no .exe, and nothing left over when there was no name at all.
//
// Both separators are cut whichever platform this is running on, because a
// name comes from the process table rather than from this filesystem.
func Pretty(name string) string {
	name = strings.TrimSpace(name)
	if at := strings.LastIndexAny(name, `/\`); at >= 0 {
		name = name[at+1:]
	}
	if ext := name[max(len(name)-4, 0):]; strings.EqualFold(ext, ".exe") {
		name = name[:len(name)-4]
	}
	if name == "" || name == "." {
		return "?"
	}
	return name
}
