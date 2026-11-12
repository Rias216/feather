package apphost

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
)

type PreviewEndpoint struct {
	URL string `json:"url"`
}

type previewTicket struct {
	owner   *owner
	request Request
	origin  string
	expires time.Time
	used    bool
	ctx     context.Context
	cancel  context.CancelFunc
	wake    chan struct{}
}

type previewPacket struct {
	Sequence uint64       `json:"sequence"`
	Mime     string       `json:"mime,omitempty"`
	ImageKey string       `json:"imageKey,omitempty"`
	Frame    *FrameResult `json:"frame"`
}

type previewAck struct {
	Sequence uint64 `json:"sequence"`
	Revision string `json:"revision"`
}

// PreparePreview is only called by the trusted local GUI, never by the agent
// HTTP action API. One-use tickets bind a read-only stream to the exact owner,
// app root and browser origin. Replacing the preview cancels the previous one.
func (m *Manager) PreparePreview(ownerID string, req Request, origin string) (PreviewEndpoint, error) {
	u, err := url.Parse(origin)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") ||
		(u.Hostname() != "wails.localhost" && u.Hostname() != "127.0.0.1") ||
		u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return PreviewEndpoint{}, errors.New("invalid preview origin")
	}
	if req.App == "" || req.Window == 0 || req.Quality < 1 || req.Quality > 100 || req.MaxWidth < 320 || req.MaxWidth > 4096 {
		return PreviewEndpoint{}, errors.New("preview requires an app, window, quality and bounded width")
	}
	m.mu.Lock()
	o := m.owners[ownerID]
	closed := m.closed
	m.mu.Unlock()
	if o == nil || closed || m.URL == "" || o.ctx.Err() != nil {
		return PreviewEndpoint{}, errors.New("app session is closed")
	}
	inst, _ := m.instanceFor(o, req.App)
	if inst == nil {
		return PreviewEndpoint{}, errors.New("preview app is unavailable")
	}
	inst.targetMu.RLock()
	valid := !inst.retired.Load() && uintptr(inst.targetHWND) == req.Window
	inst.targetMu.RUnlock()
	if !valid {
		return PreviewEndpoint{}, errors.New("preview window changed")
	}
	var nonce [32]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return PreviewEndpoint{}, err
	}
	token := hex.EncodeToString(nonce[:])
	ctx, cancel := context.WithCancel(o.ctx)
	ticket := &previewTicket{owner: o, origin: origin, expires: time.Now().Add(30 * time.Second), ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1),
		request: Request{Action: "frame", App: req.App, Window: req.Window, Quality: req.Quality, MaxWidth: req.MaxWidth, Patches: req.Patches, UserInput: true, streaming: true}}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.owners[ownerID] != o || o.ctx.Err() != nil {
		cancel()
		return PreviewEndpoint{}, errors.New("app session changed")
	}
	for key, previous := range m.previews {
		if previous.owner == o || previous.ctx.Err() != nil || !previous.used && time.Now().After(previous.expires) {
			previous.cancel()
			delete(m.previews, key)
		}
	}
	if len(m.previews) >= 64 {
		cancel()
		return PreviewEndpoint{}, errors.New("too many active previews")
	}
	m.previews[token] = ticket
	return PreviewEndpoint{URL: "ws" + strings.TrimPrefix(m.URL, "http") + "/preview/" + token}, nil
}

func (m *Manager) wakePreview(o *owner, app string) {
	var desktop string
	o.mu.Lock()
	if inst := o.instances[app]; inst != nil {
		desktop = inst.DesktopID
	}
	o.mu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, ticket := range m.previews {
		if ticket.owner == o && (app == "" || ticket.request.App == app || ticket.request.App == desktop) {
			select {
			case ticket.wake <- struct{}{}:
			default:
			}
		}
	}
}

func (m *Manager) servePreview(w http.ResponseWriter, r *http.Request) {
	if "http://"+r.Host != m.URL || r.Method != http.MethodGet {
		http.Error(w, "invalid preview host or method", http.StatusForbidden)
		return
	}
	token := strings.TrimPrefix(r.URL.Path, "/preview/")
	m.mu.Lock()
	ticket := m.previews[token]
	valid := ticket != nil && !ticket.used && ticket.ctx.Err() == nil && time.Now().Before(ticket.expires) && r.Header.Get("Origin") == ticket.origin
	if valid {
		ticket.used = true
	}
	m.mu.Unlock()
	if !valid {
		http.Error(w, "invalid or expired preview", http.StatusForbidden)
		return
	}
	defer func() {
		ticket.cancel()
		m.mu.Lock()
		delete(m.previews, token)
		m.mu.Unlock()
	}()
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{OriginPatterns: []string{ticket.origin}})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	// Upgraded connections outlive the HTTP request. The grant's owner context
	// closes them on revocation/manager shutdown, without following reused IDs.
	runPreview(ticket.ctx, conn, ticket.request, ticket.wake, func(ctx context.Context, req Request) (*FrameResult, error) {
		value, err := m.do(ctx, ticket.owner, req)
		if err != nil {
			return nil, err
		}
		frame, ok := value.(*FrameResult)
		if !ok {
			return nil, errors.New("preview window is unavailable")
		}
		return frame, nil
	})
}

func writePreview(ctx context.Context, conn *websocket.Conn, sequence uint64, frame *FrameResult) error {
	metadata := *frame
	metadata.Data = ""
	packet := previewPacket{Sequence: sequence, Frame: &metadata}
	var pixels []byte
	if frame.Data != "" {
		format, data, ok := strings.Cut(frame.Data, ",")
		if !ok || (format != "data:image/png;base64" && format != "data:image/jpeg;base64") {
			return errors.New("invalid preview image format")
		}
		packet.Mime = strings.TrimSuffix(strings.TrimPrefix(format, "data:"), ";base64")
		var err error
		pixels, err = base64.StdEncoding.DecodeString(data)
		if err != nil {
			return err
		}
		if packet.Mime == "image/jpeg" && frame.Patch == nil && frame.Atlas == nil {
			// Lossy encoding can collapse distinct source RGB images to the
			// same JPEG. Let the viewer acknowledge without counting a paint.
			key := sha256.Sum256(pixels)
			packet.ImageKey = hex.EncodeToString(key[:])
		}
	}
	header, err := json.Marshal(packet)
	if err != nil || len(header) > 65536 {
		return errors.New("invalid preview metadata")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	writer, err := conn.Writer(ctx, websocket.MessageBinary)
	if err != nil {
		return err
	}
	var length [4]byte
	binary.BigEndian.PutUint32(length[:], uint32(len(header)))
	for _, block := range [][]byte{length[:], header, pixels} {
		if _, err := writer.Write(block); err != nil {
			return err
		}
	}
	return writer.Close()
}

// At most two images can be ahead of the painted canvas. Acknowledgements
// release credit in revision order; decoding errors reconnect with a full base.
func runPreview(parent context.Context, conn *websocket.Conn, req Request, wake <-chan struct{}, capture func(context.Context, Request) (*FrameResult, error)) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	conn.SetReadLimit(1024)
	acks := make(chan previewAck, 2)
	go func() {
		defer cancel()
		for {
			kind, raw, err := conn.Read(ctx)
			if err != nil || kind != websocket.MessageText {
				return
			}
			var ack previewAck
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&ack) != nil || decoder.Decode(new(any)) != io.EOF || ack.Sequence == 0 || ack.Revision == "" {
				return
			}
			select {
			case acks <- ack:
			case <-ctx.Done():
				return
			}
		}
	}()
	// Leave headroom above the 60 fps target. Real unchanged RGB images are
	// suppressed, and paint acknowledgements still bound the queue to two.
	const period = time.Second / 90
	var sequence uint64
	var pending []previewAck
	var oldest time.Time
	next, changed, heartbeat := time.Now(), time.Now(), time.Now()
	interval := period
	acceptAck := func(ack previewAck) bool {
		if len(pending) == 0 || pending[0] != ack {
			return false
		}
		pending = pending[1:]
		oldest = time.Now()
		return true
	}
	for ctx.Err() == nil {
		if len(pending) > 0 && time.Since(oldest) > 5*time.Second {
			return
		}
		if len(pending) >= 2 || time.Now().Before(next) {
			wait := time.Until(next)
			if len(pending) >= 2 {
				wait = 5*time.Second - time.Since(oldest)
			}
			timer := time.NewTimer(max(0, wait))
			select {
			case ack := <-acks:
				timer.Stop()
				if !acceptAck(ack) {
					return
				}
			case <-wake:
				timer.Stop()
				interval, changed, next = period, time.Now(), time.Now()
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return
			}
			continue
		}
		select {
		case ack := <-acks:
			if !acceptAck(ack) {
				return
			}
		default:
		}
		captureStart := time.Now()
		frame, err := capture(ctx, req)
		if errors.Is(err, errFrameBusy) {
			// Reconfiguring a read-only stream can overlap the old worker's
			// final capture. Wait for that capture; never queue input here.
			next = time.Now().Add(time.Millisecond)
			continue
		}
		if err != nil {
			_ = conn.Close(websocket.StatusTryAgainLater, "preview unavailable")
			return
		}
		frame.DispatchMs = float64(time.Since(captureStart)) / float64(time.Millisecond)
		req.Revision = frame.Revision
		if frame.Unchanged {
			if time.Since(changed) > 500*time.Millisecond {
				interval = min(time.Second, interval*3/2)
			}
		} else {
			changed, interval = time.Now(), period
		}
		// Preserve the clock phase rather than accumulating timer wake-up and
		// capture jitter on every frame. Bound catch-up to one frame period.
		next = next.Add(interval)
		if next.Before(time.Now().Add(-period)) {
			next = time.Now()
		}
		if frame.Unchanged && (len(pending) > 0 || time.Since(heartbeat) < time.Second) {
			continue
		}
		sequence++
		if err := writePreview(ctx, conn, sequence, frame); err != nil {
			return
		}
		if len(pending) == 0 {
			oldest = time.Now()
		}
		pending = append(pending, previewAck{Sequence: sequence, Revision: frame.Revision})
		heartbeat = time.Now()
	}
}
