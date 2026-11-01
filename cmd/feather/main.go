// Command feather runs several coding CLIs side by side in one tiled window,
// in this terminal or in one of its own.
package main

import (
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/Rias216/feather/internal/apphost"
	"github.com/Rias216/feather/internal/browse"
	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/control"
	"github.com/Rias216/feather/internal/core"
	"github.com/Rias216/feather/internal/gui"
	"github.com/Rias216/feather/internal/tiling"
	"github.com/Rias216/feather/internal/tui"
	"github.com/Rias216/feather/internal/voice"
)

// version is stamped at build time with -ldflags "-X main.version=...".
var version = "dev"

const help = `feather — a tiling harness for coding agents

USAGE
  feather [OPTIONS] [AGENT...]      open a terminal per agent
  feather [OPTIONS] -- CMD [ARG...] open one pane running CMD
  feather run PRESET                open a named layout
  feather ls                        list agents and presets
  feather init                      write a starter config
  feather browser --help            agent browser control
  feather app --help                agent desktop app control
  feather mcp                       workspace, browser and app MCP (stdio)

OPTIONS
  -l, --layout LAYOUT   columns | rows | grid | main-stack
  -g, --gui             open in a window instead of this terminal
  -t, --tui             stay in this terminal (the default)
  -h, --help            this text
  -V, --version         version

EXAMPLES
  feather claude codex              two agents, side by side
  feather claude browser            an agent with its sidebar browser
  feather -l grid claude codex gemini aider
  feather run cockpit
  feather -- npm run dev

Press the leader key (ctrl+b by default) then ? for the keymap.
`

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "feather: %v\n", err)
		os.Exit(1)
	}
}

// planKind is what to put on screen at startup.
type planKind int

const (
	// planDefault is whatever the config says, or a single shell.
	planDefault planKind = iota
	planPreset
	planAgents
	planCommand
)

type plan struct {
	kind   planKind
	name   string
	agents []string
	argv   []string
}

type options struct {
	plan   plan
	layout *tiling.Layout
	gui    bool
}

func run() error {
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		if os.Getenv("FEATHER_CONTROL_URL") == "" && os.Getenv("FEATHER_APP_URL") != "" {
			return apphost.MCP(os.Stdin, os.Stdout)
		}
		return control.MCP(os.Stdin, os.Stdout)
	}
	if len(os.Args) > 1 && os.Args[1] == "voice-worker" {
		return voice.Worker(os.Args[2:])
	}
	if len(os.Args) > 1 && os.Args[1] == "browser" {
		return browse.CLI(os.Args[2:])
	}
	if len(os.Args) > 1 && os.Args[1] == "app" {
		return apphost.CLI(os.Args[2:])
	}
	opts, done, err := parseArgs(os.Args[1:])
	if err != nil || done {
		return err
	}

	// Window mode belongs to the desktop, not to this console. On Windows it
	// relaunches detached, so the terminal returns at once — the same as
	// double-clicking run.bat. The parent's work is done; only the child
	// continues into gui.Run.
	if opts.gui && detachGUI() {
		return nil
	}
	initializeProcessOwnership()
	if opts.gui {
		initializeDesktopIdentity()
	}

	cfg, warning := config.Load()
	notifier := core.NewNotifier()
	sessions := core.NewSessions(cfg, notifier)
	defer sessions.Shutdown()

	seed := func() error {
		session := sessions.Active()
		if err := open(session, opts); err != nil {
			return err
		}
		if warning != "" {
			session.Say(core.Error, "%s", warning)
		}
		// No config file means feather has never been run here. Say what it is
		// for and which agents it can see, then get out of the way.
		if cfg.Source == "" {
			session.Mode = core.ModeWelcome
		}
		return nil
	}

	if opts.gui {
		return gui.Run(sessions, notifier, seed)
	}
	return tui.Run(sessions, notifier, seed)
}

// open puts the panes the command line asked for on screen. It runs once the
// session knows how big it is, so every pty starts at the right size.
func open(s *core.Session, opts options) error {
	switch opts.plan.kind {
	case planPreset:
		return s.OpenPreset(opts.plan.name)

	case planCommand:
		spec, err := s.SpecForArgv(opts.plan.argv)
		if err != nil {
			return err
		}
		_, err = s.Open(spec, nil, nil)
		return err

	case planDefault:
		if s.Cfg.DefaultPreset != "" {
			return s.OpenPreset(s.Cfg.DefaultPreset)
		}
		_, err := s.OpenAgent("shell", nil)
		return err

	case planAgents:
		// One agent you have not installed should cost you that agent, not the
		// whole session. Open what can be opened and say what could not.
		var (
			missing []string
			first   error
		)
		browserRequested := false
		for _, name := range opts.plan.agents {
			if name == core.BrowserAgent {
				browserRequested = true
				continue
			}
			if _, err := s.OpenAgent(name, nil); err != nil {
				missing = append(missing, name)
				if first == nil {
					first = err
				}
			}
		}
		if browserRequested {
			if _, e := s.OpenBrowser("", nil); e != nil {
				s.Say(core.Info, "%v", e)
			}
		}
		if len(s.Panes) == 0 {
			return first
		}
		if len(missing) > 0 {
			s.Say(core.Warn, "skipped %s — not on PATH", strings.Join(missing, ", "))
		}
	}

	// Arrange them, once every pane exists. Opening one at a time halves
	// whatever each was split from, which would leave the first agent with
	// twice the room; agents named together on one command line are peers, so
	// they get equal space unless --layout says otherwise.
	layout := opts.layout
	if layout == nil && opts.plan.kind == planAgents && len(opts.plan.agents) > 1 {
		layout = &[]tiling.Layout{tiling.Columns}[0]
		if len(opts.plan.agents) > 3 {
			// Four columns on a normal terminal is too narrow to read.
			layout = &[]tiling.Layout{tiling.Grid}[0]
		}
	}
	if layout != nil {
		if ids := s.Order(); len(ids) > 1 {
			s.Root = tiling.FromPreset(ids, *layout)
			s.LayoutHint = layout
			s.SetFocus(ids[0])
			s.Relayout()
		}
	}
	return nil
}

// parseArgs reads the command line. The bool reports that the work is already
// done and feather should exit quietly, which is how --help and init finish.
func parseArgs(args []string) (options, bool, error) {
	var (
		opts    options
		names   []string
		preset  string
		command []string
	)

	for i := 0; i < len(args); i++ {
		arg := args[i]
		next := func(what string) (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s needs a value", what)
			}
			i++
			return args[i], nil
		}

		switch arg {
		case "-h", "--help":
			fmt.Print(help)
			return opts, true, nil

		case "-V", "--version":
			fmt.Printf("feather %s\n", version)
			return opts, true, nil

		case "-g", "--gui":
			opts.gui = true

		case "-t", "--tui":
			opts.gui = false

		case "-l", "--layout":
			value, err := next("--layout")
			if err != nil {
				return opts, false, err
			}
			layout, ok := tiling.ParseLayout(strings.ToLower(value))
			if !ok {
				return opts, false, fmt.Errorf("unknown layout %q", value)
			}
			opts.layout = &layout

		case "--":
			command = args[i+1:]
			if len(command) == 0 {
				return opts, false, fmt.Errorf("`--` needs a command after it")
			}
			i = len(args)

		case "init":
			if len(names) > 0 || preset != "" {
				return opts, false, fmt.Errorf("`init` takes no arguments")
			}
			path, err := config.WriteDefault()
			if err != nil {
				return opts, false, err
			}
			fmt.Printf("wrote %s\n", path)
			return opts, true, nil

		case "ls":
			if len(names) > 0 || preset != "" {
				return opts, false, fmt.Errorf("`ls` takes no arguments")
			}
			list()
			return opts, true, nil

		case "run":
			value, err := next("`run`")
			if err != nil {
				return opts, false, err
			}
			preset = value

		default:
			if strings.HasPrefix(arg, "-") {
				return opts, false, fmt.Errorf("unknown option %q", arg)
			}
			names = append(names, arg)
		}
	}

	switch {
	case preset != "":
		opts.plan = plan{kind: planPreset, name: preset}
	case len(command) > 0:
		opts.plan = plan{kind: planCommand, argv: command}
	case len(names) > 0:
		opts.plan = plan{kind: planAgents, agents: names}
	default:
		opts.plan = plan{kind: planDefault}
	}
	return opts, false, nil
}

func list() {
	cfg, warning := config.Load()

	// PATH walks dominate `feather ls`: each agent binary fans out over every
	// PATH directory times PATHEXT. The binaries are distinct so the cache
	// cannot dedupe them, but the walks are independent, so run them
	// concurrently and print in config order to keep output identical.
	type agentLine struct {
		argv []string
		note string
		key  string
		name string
	}
	lines := make([]agentLine, len(cfg.Agents))
	var wg sync.WaitGroup
	for i, a := range cfg.Agents {
		argv := a.Command(cfg.Shell)
		key := ""
		if a.Key != "" {
			key = fmt.Sprintf("  [%s]", a.Key)
		}
		lines[i] = agentLine{argv: argv, key: key, name: a.Name}
		if len(argv) == 0 {
			lines[i].note = "  (not on PATH)"
			continue
		}
		wg.Add(1)
		go func(i int, bin string) {
			defer wg.Done()
			if _, ok := config.Which(bin); !ok {
				lines[i].note = "  (not on PATH)"
			}
		}(i, argv[0])
	}
	wg.Wait()

	fmt.Println("agents")
	for _, l := range lines {
		fmt.Printf("  %-12s %s%s%s\n", l.name, strings.Join(l.argv, " "), l.key, l.note)
	}
	// The browser is not a program and is on nobody's PATH, which is exactly
	// why it belongs on this list: it is a tile you open by name like any other.
	fmt.Printf("  %-12s %s  [b]\n", core.BrowserAgent, "isolated browser in the sidebar")

	if len(cfg.Presets) > 0 {
		fmt.Println("\npresets")
		for _, p := range cfg.Presets {
			fmt.Printf("  %-12s %-11s %s\n", p.Name, p.Layout, strings.Join(p.Panes, " "))
		}
	}

	if cfg.Source == "" {
		fmt.Println("\nconfig: none (run `feather init` to write one)")
	} else {
		fmt.Printf("\nconfig: %s\n", cfg.Source)
	}
	if warning != "" {
		fmt.Printf("warning: %s\n", warning)
	}
}
