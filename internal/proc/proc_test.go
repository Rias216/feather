package proc

import (
	"os"
	"testing"
)

func TestSnapshotFindsThisProcessAndItsParent(t *testing.T) {
	entries := Snapshot()
	if len(entries) == 0 {
		t.Skip("no readable process table on this platform")
	}

	me := os.Getpid()
	var found bool
	for _, e := range entries {
		if e.PID == me {
			found = true
			if e.Name == "" {
				t.Error("this process has no name")
			}
			if e.PPID == 0 {
				t.Error("this process has no parent")
			}
		}
	}
	if !found {
		t.Errorf("the snapshot of %d processes does not include this one (%d)", len(entries), me)
	}
}

func TestDescendantsWalksTheTreeBreadthFirst(t *testing.T) {
	table := NewTable([]Entry{
		{PID: 1, PPID: 0, Name: "root"},
		{PID: 2, PPID: 1, Name: "claude.exe"},
		{PID: 3, PPID: 2, Name: "node"},
		{PID: 4, PPID: 2, Name: "rg"},
		{PID: 5, PPID: 3, Name: `C:\tools\git.exe`},
		{PID: 9, PPID: 8, Name: "elsewhere"},
	})

	got := table.Descendants(2, 10)
	want := []Child{
		{PID: 3, Name: "node", Depth: 1},
		{PID: 4, Name: "rg", Depth: 1},
		{PID: 5, Name: "git", Depth: 2},
	}
	if len(got) != len(want) {
		t.Fatalf("walked %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("child %d is %v, want %v", i, got[i], want[i])
		}
	}

	if n := len(table.Descendants(2, 2)); n != 2 {
		t.Errorf("the limit was ignored: %d children", n)
	}
	if got := table.Descendants(9, 10); got != nil {
		t.Errorf("a process with no children walked to %v", got)
	}
	if got := table.Descendants(0, 10); got != nil {
		t.Errorf("pid zero walked to %v", got)
	}
}

func TestDescendantsSurvivesATableThatContradictsItself(t *testing.T) {
	// A process table read without a lock can describe a cycle that never
	// existed, and a walk that believes it never returns.
	table := NewTable([]Entry{
		{PID: 1, PPID: 2, Name: "a"},
		{PID: 2, PPID: 1, Name: "b"},
	})
	done := make(chan []Child, 1)
	go func() { done <- table.Descendants(1, 10) }()
	select {
	case got := <-done:
		if len(got) > 2 {
			t.Errorf("a cycle produced %d children", len(got))
		}
	case <-timeout(t):
		t.Fatal("walking a cycle never finished")
	}
}

func TestPrettyTrimsAProcessNameToWhatIsWorthReading(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{`C:\Program Files\nodejs\node.exe`, "node"},
		{"/usr/bin/rg", "rg"},
		{"  git.EXE  ", "git"},
		{"", "?"},
	} {
		if got := Pretty(tt.in); got != tt.want {
			t.Errorf("Pretty(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
