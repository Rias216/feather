package gui

import (
	"encoding/base64"
	"path/filepath"
	"testing"
	"time"

	"github.com/Rias216/feather/internal/config"
	"github.com/Rias216/feather/internal/core"
	"github.com/Rias216/feather/internal/tiling"
)

func benchmarkBridge(tb testing.TB) *bridge {
	tb.Helper()
	sessions := core.NewSessions(config.Defaults(), core.NewNotifier())
	tb.Cleanup(sessions.Shutdown)
	s := sessions.Active()
	s.Area = tiling.Rect(0, 0, 180, 50)
	s.Sidebar = true
	s.Root = &tiling.Node{Axis: tiling.Horizontal}
	for i := range 4 {
		id := tiling.ID(i + 1001)
		s.Panes = append(s.Panes, &core.Pane{
			ID: id, Generation: 1,
			Spec: core.Spec{Label: "shell", Icon: ">"},
		})
		s.Root.Children = append(s.Root.Children, tiling.Leaf(id))
		s.Root.Weights = append(s.Root.Weights, 0.25)
		s.Geom = append(s.Geom, tiling.Tile{Pane: id, Rect: tiling.Rect(i*35, 0, 34, 49)})
	}
	s.Focus = 1001
	return &bridge{
		sessions: sessions, notifier: core.NewNotifier(), commands: make(chan func(), 4096),
		pending: map[tiling.ID][]byte{}, generations: map[tiling.ID]uint64{},
		cellW: 8, cellH: 17,
	}
}

func BenchmarkBridgeState(b *testing.B) {
	bridge := benchmarkBridge(b)
	bridge.state()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		bridge.state()
	}
}

func BenchmarkBridgeOutput(b *testing.B) {
	bridge := benchmarkBridge(b)
	bridge.push()
	data := []byte("build output line\r\n")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		bridge.onOutput(1001, 1, data)
		bridge.push()
	}
}

func BenchmarkBridgeBytes(b *testing.B) {
	bridge := benchmarkBridge(b)
	bridge.push()
	data := []byte("build output line\r\n")
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		bridge.onOutput(1001, 1, data)
		bridge.flush(false)
	}
}

func TestBridgeOutputKeepsCurrentGeneration(t *testing.T) {
	b := benchmarkBridge(t)
	var events []string
	var chunks []dataOut
	b.emitEvent = func(name string, data any) {
		events = append(events, name)
		if chunk, ok := data.(dataOut); ok {
			chunks = append(chunks, chunk)
		}
	}
	b.onOutput(1001, 1, []byte("obsolete"))
	b.onOutput(1001, 2, []byte("first"))
	b.onOutput(1001, 1, []byte("stale"))
	b.onOutput(1001, 2, []byte("second"))
	b.onOutput(1002, 3, []byte("wrong generation"))
	b.onOutput(9999, 1, []byte("closed"))
	b.session().Pane(1001).Generation = 2
	b.push()
	if len(events) != 2 || events[0] != "feather:state" || events[1] != "feather:data" {
		t.Fatalf("event order = %v", events)
	}
	if len(chunks) != 1 || chunks[0].ID != 1001 || chunks[0].Generation != 2 {
		t.Fatalf("chunks = %+v", chunks)
	}
	decoded, err := base64.StdEncoding.DecodeString(chunks[0].Base64)
	if err != nil || string(decoded) != "firstsecond" {
		t.Fatalf("output = %q, error = %v", decoded, err)
	}
	if b.hasPending() {
		t.Fatal("flushed output remained pending")
	}
}

func TestBridgeOutputArrivingDuringStateWaitsForNextFrame(t *testing.T) {
	b := benchmarkBridge(t)
	var output []string
	b.emitEvent = func(name string, data any) {
		if name == "feather:state" {
			b.onOutput(1001, 1, []byte("later"))
		}
		if chunk, ok := data.(dataOut); ok {
			decoded, err := base64.StdEncoding.DecodeString(chunk.Base64)
			if err != nil {
				t.Fatal(err)
			}
			output = append(output, string(decoded))
		}
	}
	b.onOutput(1001, 1, []byte("first"))
	b.push()
	if len(output) != 1 || output[0] != "first" || !b.hasPending() {
		t.Fatalf("first frame = %v, pending = %v", output, b.hasPending())
	}
	b.flush(false)
	if len(output) != 2 || output[1] != "later" || b.hasPending() {
		t.Fatalf("second frame = %v, pending = %v", output, b.hasPending())
	}
}

func TestBridgeOutputReachesHiddenSessions(t *testing.T) {
	b := benchmarkBridge(t)
	b.session().Cfg.Shell = []string{filepath.Join(t.TempDir(), "missing-shell")}
	b.sessions.New()
	var chunks []dataOut
	b.emitEvent = func(name string, data any) {
		if name != "feather:data" {
			t.Fatalf("output-only frame emitted %s", name)
		}
		chunks = append(chunks, data.(dataOut))
	}
	b.onOutput(1001, 1, []byte("hidden output"))
	b.flush(false)
	if len(chunks) != 1 || chunks[0].ID != 1001 {
		t.Fatalf("hidden output = %+v", chunks)
	}
}

func TestOverviewSelectFindsOwnerAndRevealsZoomedTile(t *testing.T) {
	b := benchmarkBridge(t)
	first := b.session()
	first.Cfg.Shell = []string{filepath.Join(t.TempDir(), "missing-shell")}
	first.Zoom = true
	first.Relayout()
	second := b.sessions.New()
	b.apply(inbound{T: "overviewSelect", ID: 1002})
	if b.session() != first || first.Focus != 1002 || !first.Zoom || len(first.Geom) != 1 || first.Geom[0].Pane != 1002 {
		t.Fatalf("cross-session selection failed: focus %d, geometry %+v", first.Focus, first.Geom)
	}
	b.apply(inbound{T: "overviewSelect", ID: 1003})
	if first.Focus != 1003 || len(first.Geom) != 1 || first.Geom[0].Pane != 1003 {
		t.Fatal("active zoom-hidden tile was not revealed")
	}
	b.apply(inbound{T: "overviewSelect", ID: -1})
	if b.session() != first || first.Focus != 1003 || second == first {
		t.Fatal("stale destination changed session")
	}
}

func TestBridgeMetadataAndOutputHaveSeparateCadence(t *testing.T) {
	b := benchmarkBridge(t)
	b.lastState = time.Now()
	lastPush := time.Now().Add(-2 * frame)
	if delay, needed := b.pushDelay(lastPush, false); !needed || delay <= 0 || delay > metadataFrame {
		t.Fatalf("metadata delay = %v, needed = %v", delay, needed)
	}
	if delay, needed := b.pushDelay(lastPush, true); !needed || delay != 0 {
		t.Fatalf("input delay = %v, needed = %v", delay, needed)
	}
	b.onOutput(1001, 1, []byte("output"))
	if delay, needed := b.pushDelay(lastPush, false); !needed || delay != 0 {
		t.Fatalf("output delay = %v, needed = %v", delay, needed)
	}
	b.flush(false)
	b.lastState = time.Now().Add(-2 * metadataFrame)
	if delay, needed := b.pushDelay(lastPush, false); !needed || delay != 0 {
		t.Fatalf("expired metadata delay = %v, needed = %v", delay, needed)
	}
	b.sessions.Clean()
	if _, needed := b.pushDelay(lastPush, false); needed {
		t.Fatal("idle bridge scheduled a frame")
	}
}

func TestBridgeCommandTrafficCannotStarveFrames(t *testing.T) {
	b := benchmarkBridge(t)
	b.started = make(chan struct{})
	close(b.started)
	const limit = 10_000_000
	count := 0
	var command func()
	command = func() {
		count++
		b.session().Dirty = true
		if count < limit {
			b.commands <- command
		}
	}
	b.seed = func() error {
		b.commands <- command
		return nil
	}
	b.emitEvent = func(name string, _ any) {
		if name == "feather:state" && count > 0 {
			b.session().Quit = true
		}
	}
	b.loop()
	if count >= limit {
		t.Fatalf("render waited for %d commands", count)
	}
}

func TestBridgeFlushesMetadataAfterOutputStops(t *testing.T) {
	b := benchmarkBridge(t)
	b.started = make(chan struct{})
	close(b.started)
	states := 0
	var output []string
	b.emitEvent = func(name string, data any) {
		switch name {
		case "feather:state":
			states++
			if states == 1 {
				b.onOutput(1001, 1, []byte("later"))
				b.notifier.Wakeup()
			} else {
				b.commands <- func() { b.session().Quit = true }
			}
		case "feather:data":
			chunk := data.(dataOut)
			decoded, err := base64.StdEncoding.DecodeString(chunk.Base64)
			if err != nil {
				t.Fatal(err)
			}
			output = append(output, string(decoded))
		}
	}
	b.seed = func() error {
		b.onOutput(1001, 1, []byte("first"))
		return nil
	}
	b.loop()
	if states != 2 || len(output) != 2 || output[0] != "first" || output[1] != "later" {
		t.Fatalf("states = %d, output = %v", states, output)
	}
}

func TestBridgeHiddenDimensionsPrecedeResizeAndRestartOutput(t *testing.T) {
	b := benchmarkBridge(t)
	first := b.session()
	first.Rail = true
	first.Cfg.Shell = []string{filepath.Join(t.TempDir(), "missing-shell")}
	b.sessions.Resize(first.Area)
	first.Relayout()
	initialCols, initialRows := first.Pane(1001).Size()
	b.started = make(chan struct{})
	close(b.started)
	b.seed = func() error { return nil }
	phase, statePhase := 0, -1
	var latest stateOut
	var output []string
	commands := []func(){
		func() {
			b.sessions.New()
			cols, _ := first.Pane(1001).Size()
			if cols >= initialCols {
				t.Fatal("new rail did not resize the hidden terminal")
			}
			b.onOutput(1001, 1, []byte("rail redraw"))
		},
		func() {
			b.sessions.Resize(tiling.Rect(0, 0, 220, 60))
			cols, rows := first.Pane(1001).Size()
			if cols <= initialCols || rows <= initialRows {
				t.Fatalf("window resize dimensions = %dx%d", cols, rows)
			}
			b.onOutput(1001, 1, []byte("window redraw"))
		},
		func() {
			old := first.Pane(1001)
			cols, rows := old.Size()
			replacement := &core.Pane{ID: old.ID, Generation: 2, Spec: old.Spec}
			replacement.Resize(cols, rows)
			first.Panes[0] = replacement
			first.Dirty = true
			b.onOutput(1001, 1, []byte("obsolete"))
			b.onOutput(1001, 2, []byte("restart output"))
			b.onOutput(1001, 1, []byte("late obsolete"))
		},
	}
	next := func() {
		if phase == len(commands) {
			b.commands <- func() { b.session().Quit = true }
			return
		}
		b.commands <- func() {
			command := commands[phase]
			phase++
			command()
		}
	}
	b.emitEvent = func(name string, data any) {
		switch name {
		case "feather:state":
			latest = data.(stateOut)
			statePhase = phase
			if phase == 0 {
				next()
			}
		case "feather:data":
			chunk := data.(dataOut)
			if statePhase != phase {
				t.Fatalf("phase %d output preceded its state", phase)
			}
			for _, pane := range latest.Panes {
				if pane.ID == chunk.ID {
					t.Fatal("test terminal was not hidden")
				}
			}
			p := first.Pane(tiling.ID(chunk.ID))
			cols, rows := p.Size()
			want := terminalOut{SessionID: first.ID, ID: chunk.ID, Generation: chunk.Generation, Cols: cols, Rows: rows}
			found := false
			for _, terminal := range latest.Terminals {
				if terminal.ID == chunk.ID {
					found = true
					if terminal != want {
						t.Fatalf("terminal metadata = %+v, want %+v", terminal, want)
					}
				}
			}
			if !found {
				t.Fatalf("hidden terminal %d has no dimensions", chunk.ID)
			}
			decoded, err := base64.StdEncoding.DecodeString(chunk.Base64)
			if err != nil {
				t.Fatal(err)
			}
			output = append(output, string(decoded))
			next()
		}
	}
	b.loop()
	if len(output) != 3 || output[0] != "rail redraw" || output[1] != "window redraw" || output[2] != "restart output" {
		t.Fatalf("hidden output = %v", output)
	}
}

func TestBridgeStateKeepsZoomHiddenTerminalDimensions(t *testing.T) {
	b := benchmarkBridge(t)
	s := b.session()
	s.Relayout()
	cols, rows := s.Pane(1002).Size()
	s.Zoom = true
	s.Relayout()
	state := b.state()
	if len(state.Panes) != 1 || len(state.Terminals) != len(s.Panes) {
		t.Fatalf("visible panes = %d, terminals = %d", len(state.Panes), len(state.Terminals))
	}
	for _, terminal := range state.Terminals {
		if terminal.ID == 1002 {
			if terminal.Cols != cols || terminal.Rows != rows || terminal.Generation != 1 {
				t.Fatalf("zoom-hidden dimensions changed: %+v", terminal)
			}
			return
		}
	}
	t.Fatal("zoom-hidden terminal was omitted")
}

func TestOverviewNumbersFollowLayoutAcrossSessions(t *testing.T) {
	b := benchmarkBridge(t)
	first := b.session()
	first.Cfg.Shell = []string{filepath.Join(t.TempDir(), "missing-shell")}
	first.Root.Children[0], first.Root.Children[2] = first.Root.Children[2], first.Root.Children[0]
	second := b.sessions.New()
	second.Root = tiling.Leaf(2001)
	second.Panes = []*core.Pane{{ID: 2001, Generation: 1, Spec: core.Spec{Label: "shell"}}}
	second.Focus = 2001
	for _, active := range []int{0, 1} {
		b.sessions.Select(active)
		snapshot := b.state()
		for i, session := range b.sessions.All() {
			for _, pane := range snapshot.Overview[i].Panes {
				if want := session.Number(tiling.ID(pane.ID)); pane.Number != want {
					t.Fatalf("session %d pane %d number = %d, want %d", i, pane.ID, pane.Number, want)
				}
			}
		}
	}
}

func BenchmarkBridgeStateScale(b *testing.B) {
	for _, workload := range []struct {
		name            string
		sessions, panes int
	}{
		{"one_session_4_panes", 1, 4},
		{"one_session_64_panes", 1, 64},
		{"four_sessions_16_panes", 4, 16},
	} {
		b.Run(workload.name, func(b *testing.B) {
			bridge := benchmarkBridge(b)
			bridge.session().Cfg.Shell = []string{filepath.Join(b.TempDir(), "missing-shell")}
			for sessionIndex := range workload.sessions {
				session := bridge.session()
				if sessionIndex > 0 {
					session = bridge.sessions.New()
				}
				session.Area = tiling.Rect(0, 0, 180, 50)
				session.Sidebar = true
				session.Root = &tiling.Node{Axis: tiling.Horizontal}
				session.Panes = nil
				for paneIndex := range workload.panes {
					id := tiling.ID(1001 + sessionIndex*workload.panes + paneIndex)
					session.Panes = append(session.Panes, &core.Pane{
						ID: id, Generation: 1, Spec: core.Spec{Label: "shell", Icon: ">"},
					})
					session.Root.Children = append(session.Root.Children, tiling.Leaf(id))
					session.Root.Weights = append(session.Root.Weights, 1)
				}
				session.Focus = session.Panes[0].ID
				session.Relayout()
			}
			bridge.state()
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				bridge.state()
			}
		})
	}
}
