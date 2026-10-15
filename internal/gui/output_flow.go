package gui

import (
	"github.com/Rias216/feather/internal/tiling"
)

// Credit includes bytes waiting in Go, the event transport, and xterm's parser.
// Producers stop reading their PTY at these limits; the session loop never waits.
const (
	outputPaneLimit  = 256 << 10
	outputTotalLimit = 4 << 20
	outputChunkLimit = 32 << 10
)

// All fields below are protected by bridge.outMu. Closing changed broadcasts
// to producers without allocating a goroutine or channel per write/ACK.
type outputFlow struct {
	viewer  string
	streams map[tiling.ID]*outputStream
	used    uint64
	changed chan struct{}
	stopped bool
}

type outputStream struct {
	generation                   uint64
	produced, sent, acknowledged uint64
	failed                       bool
}

func (f *outputFlow) wake() { close(f.changed); f.changed = make(chan struct{}) }

// A second readiness message from the same parser is harmless. A different
// page has no parser history: resetting credits or replaying only recent bytes
// there would silently corrupt ANSI state. Reload already quits the application;
// explicitly reject such a replacement rather than claiming VT hydration.
func (b *bridge) beginOutput(viewer string) bool {
	if viewer == "" || len(viewer) > 128 {
		return false
	}
	b.outMu.Lock()
	defer b.outMu.Unlock()
	if b.output != nil {
		return !b.output.stopped && b.output.viewer == viewer
	}
	b.output = &outputFlow{viewer: viewer, streams: make(map[tiling.ID]*outputStream), changed: make(chan struct{})}
	return true
}

func (b *bridge) stopOutput() {
	b.outMu.Lock()
	defer b.outMu.Unlock()
	if f := b.output; f != nil && !f.stopped {
		f.stopped = true
		f.streams = nil
		f.used = 0
		b.pending = make(map[tiling.ID][]byte)
		f.wake()
	}
}

func (b *bridge) closeOutput(id tiling.ID) {
	b.outMu.Lock()
	defer b.outMu.Unlock()
	delete(b.pending, id)
	delete(b.generations, id)
	if f := b.output; f != nil {
		if stream := f.streams[id]; stream != nil {
			f.used -= stream.produced - stream.acknowledged
			delete(f.streams, id)
			f.wake()
		}
	}
}

func outputCancelled(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}

func (b *bridge) onPaneOutput(id tiling.ID, generation uint64, data []byte, done <-chan struct{}) {
	b.queueOutput(id, generation, data, done)
}

// onOutput is also used by bridge-only fixtures without a negotiated viewer.
func (b *bridge) onOutput(id tiling.ID, generation uint64, data []byte) {
	b.queueOutput(id, generation, data, nil)
}

func (b *bridge) queueOutput(id tiling.ID, generation uint64, data []byte, done <-chan struct{}) {
	for len(data) > 0 {
		if outputCancelled(done) {
			return
		}
		b.outMu.Lock()
		if outputCancelled(done) || generation < b.generations[id] {
			b.outMu.Unlock()
			return
		}
		f := b.output
		if f == nil { // Headless/legacy fixtures have no consumer credit protocol.
			if generation > b.generations[id] {
				delete(b.pending, id)
			}
			b.generations[id] = generation
			b.pending[id] = append(b.pending[id], data...)
			b.outMu.Unlock()
			return
		}
		if f.stopped {
			b.outMu.Unlock()
			return
		}
		stream := f.streams[id]
		if stream == nil || stream.generation < generation {
			if stream != nil {
				f.used -= stream.produced - stream.acknowledged
			}
			stream = &outputStream{generation: generation}
			f.streams[id] = stream
			b.generations[id] = generation
			delete(b.pending, id)
			f.wake()
		}
		if stream.generation != generation {
			b.outMu.Unlock()
			return
		}
		n := min(len(data), outputChunkLimit)
		if stream.failed || stream.produced-stream.acknowledged+uint64(n) > outputPaneLimit || f.used+uint64(n) > outputTotalLimit {
			changed := f.changed
			b.outMu.Unlock()
			select {
			case <-done:
				return
			case <-changed:
			}
			continue
		}
		stream.produced += uint64(n)
		f.used += uint64(n)
		b.pending[id] = append(b.pending[id], data[:n]...)
		b.outMu.Unlock()
		// A producer may now wait for credit before the core pump can send its
		// usual wakeup. Wake here so pending output can always be flushed.
		if b.notifier != nil {
			b.notifier.Wakeup()
		}
		data = data[n:]
	}
}

// Parser ACKs bypass the session command queue: that goroutine can be busy
// closing a pane or resizing the PTY while its producer waits here.
func (b *bridge) acknowledgeOutput(viewer string, id tiling.ID, generation, end uint64, failed bool) {
	b.outMu.Lock()
	defer b.outMu.Unlock()
	f := b.output
	if f == nil || f.stopped || f.viewer != viewer {
		return
	}
	stream := f.streams[id]
	if stream == nil || stream.generation != generation {
		return
	}
	if failed {
		stream.failed = true
		f.wake()
		return
	}
	if end <= stream.acknowledged || end > stream.sent {
		return
	}
	f.used -= end - stream.acknowledged
	stream.acknowledged = end
	f.wake()
}
