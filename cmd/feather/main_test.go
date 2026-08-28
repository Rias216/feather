package main

import (
	"reflect"
	"testing"

	"github.com/Rias216/feather/internal/tiling"
)

func TestParseArgsPlans(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want plan
	}{
		{
			name: "bare feather opens whatever the config says",
			args: nil,
			want: plan{kind: planDefault},
		},
		{
			name: "named agents each get a pane",
			args: []string{"claude", "codex"},
			want: plan{kind: planAgents, agents: []string{"claude", "codex"}},
		},
		{
			name: "a preset by name",
			args: []string{"run", "cockpit"},
			want: plan{kind: planPreset, name: "cockpit"},
		},
		{
			name: "everything after -- is one command",
			args: []string{"--", "npm", "run", "dev"},
			want: plan{kind: planCommand, argv: []string{"npm", "run", "dev"}},
		},
		{
			// A flag that looks like one of ours still belongs to the command.
			name: "options after -- are not feather's",
			args: []string{"--", "ls", "-l", "--gui"},
			want: plan{kind: planCommand, argv: []string{"ls", "-l", "--gui"}},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			opts, done, err := parseArgs(c.args)
			if err != nil || done {
				t.Fatalf("parseArgs(%v) = done %v, err %v", c.args, done, err)
			}
			if !reflect.DeepEqual(opts.plan, c.want) {
				t.Errorf("plan = %+v, want %+v", opts.plan, c.want)
			}
		})
	}
}

func TestParseArgsOptions(t *testing.T) {
	opts, _, err := parseArgs([]string{"-l", "grid", "-g", "claude"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if opts.layout == nil || *opts.layout != tiling.Grid {
		t.Errorf("layout = %v, want grid", opts.layout)
	}
	if !opts.gui {
		t.Error("--gui should select window mode")
	}

	// The last of the two mode flags wins, so a shell alias can be overridden.
	opts, _, err = parseArgs([]string{"--gui", "--tui"})
	if err != nil || opts.gui {
		t.Errorf("--tui after --gui should return to the terminal (gui=%v, err=%v)", opts.gui, err)
	}
}

func TestParseArgsRejectsNonsense(t *testing.T) {
	cases := [][]string{
		{"--nope"},
		{"--layout", "diagonal"},
		{"--layout"},
		{"run"},
		{"--"},
	}
	for _, args := range cases {
		if _, _, err := parseArgs(args); err == nil {
			t.Errorf("parseArgs(%v) should have failed", args)
		}
	}
}

func TestParseArgsHelpAndVersionStopEarly(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"--help"}, {"-V"}, {"--version"}} {
		_, done, err := parseArgs(args)
		if err != nil || !done {
			t.Errorf("parseArgs(%v) = done %v, err %v; want done", args, done, err)
		}
	}
}
