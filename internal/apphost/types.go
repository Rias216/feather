package apphost

import "time"

// UIElement represents an operable control discovered in a native application.
type UIElement struct {
	Ref        string   `json:"ref,omitempty"`
	ParentRef  string   `json:"parentRef,omitempty"`
	Depth      int      `json:"depth"`
	Offscreen  bool     `json:"offscreen"`
	Patterns   []string `json:"patterns,omitempty"`
	Mark       int      `json:"mark,omitempty"`
	ID         string   `json:"id,omitempty"`
	Name       string   `json:"name,omitempty"`
	Type       string   `json:"type,omitempty"`
	Value      string   `json:"value,omitempty"`
	ValueKnown bool     `json:"valueKnown,omitempty"` // distinguish an observed empty value from an unavailable value
	ReadOnly   bool     `json:"readOnly,omitempty"`
	X          int      `json:"x"`
	Y          int      `json:"y"`
	Width      int      `json:"width"`
	Height     int      `json:"height"`
	Enabled    bool     `json:"enabled"`
	// Handle is optional; virtual controls often share a HWND or expose none.
	// Ref identifies the actual UIA element. Both expire when controls disappear.
	Handle uintptr `json:"handle,omitempty"`
	// Class is the native window class (e.g. "Edit", "Chrome_RenderWidgetHostHWND").
	Class string `json:"class,omitempty"`
}

// Instance is one running or attached desktop application.
type Instance struct {
	SessionID string      `json:"sessionId,omitempty"` // durable desktop storage, independent of runtime app IDs
	Kind      string      `json:"kind,omitempty"`      // desktop, or app (default)
	DesktopID string      `json:"desktopId,omitempty"` // containing desktop instance, for shared sessions
	Mode      string      `json:"mode"`
	Isolation *Isolation  `json:"isolation,omitempty"`
	DataDir   string      `json:"dataDir,omitempty"`
	Desktop   string      `json:"desktop,omitempty"`
	Cursor    *AppPointer `json:"cursor,omitempty"`
	ID        string      `json:"id"`
	Owner     string      `json:"owner"`
	Label     string      `json:"label"`
	Index     int         `json:"index"`
	Name      string      `json:"name"`
	Title     string      `json:"title"`
	PID       int         `json:"pid"`
	HWND      uintptr     `json:"hwnd,omitempty"`
	Active    bool        `json:"active"`
	Docked    bool        `json:"docked"`
	Width     int         `json:"width"`
	Height    int         `json:"height"`
	Marks     int         `json:"marks"`
	Elements  []UIElement `json:"elements,omitempty"`
	StartedAt time.Time   `json:"startedAt"`
	Error     string      `json:"error,omitempty"`

	TemporaryProfile bool `json:"temporaryProfile,omitempty"`
	Closing          bool `json:"closing,omitempty"`
	CanForceClose    bool `json:"canForceClose,omitempty"`
}

// AppPointer belongs to this instance and never moves the system pointer.
type AppPointer struct {
	Surface  uintptr `json:"surface,omitempty"` // window whose native client coordinates x/y describe
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Sequence uint64  `json:"sequence"`
	Action   string  `json:"action"`
}

// Request is a structured action sent to the app manager by an agent CLI or the GUI.
type Request struct {
	SessionID       string   `json:"sessionId,omitempty"` // saved desktop to resume, rename or delete
	Name            string   `json:"name,omitempty"`      // desktop/session display name
	Colors          []string `json:"colors,omitempty"`    // desktop palette: background, surface, text, muted, accent
	savedSession    *sessionLease
	streaming       bool
	savedApp        *SavedApp
	targetSpecified bool
	Desktop         string      `json:"desktop,omitempty"`     // launch into this owner's persistent desktop ID
	Steps           []Request   `json:"steps,omitempty"`       // flow: bounded checked sequence, no nested flows
	Points          [][]float64 `json:"points,omitempty"`      // stroke: ordered native client [x,y] coordinates
	Stamp           bool        `json:"stamp,omitempty"`       // stroke: overlapping brush clicks instead of a held drag
	Spacing         int         `json:"spacing,omitempty"`     // stamp distance in native pixels (default 2)
	Observe         bool        `json:"observe,omitempty"`     // launch/flow: inspect after success (flow failures always inspect)
	Ready           string      `json:"ready,omitempty"`       // launch: wait for this enabled target before startup discovery
	Role            string      `json:"role,omitempty"`        // narrows an exact name/id to a UIA control type
	Property        string      `json:"property,omitempty"`    // expect: value (default), name or enabled
	Via             string      `json:"via,omitempty"`         // click: native (default), or explicit input at live UIA bounds
	Mode            string      `json:"mode,omitempty"`        // isolated private desktop only (default)
	Package         string      `json:"package,omitempty"`     // explicit application directory to copy into isolation
	Destination     string      `json:"destination,omitempty"` // explicit import/export destination
	Action          string      `json:"action"`
	Confirm         bool        `json:"confirm,omitempty"` // explicit acknowledgement for force-close
	App             string      `json:"app,omitempty"`
	Window          uintptr     `json:"window,omitempty"`  // expected HWND for queued viewport actions
	Surface         uintptr     `json:"surface,omitempty"` // expected captured surface, including modal dialogs
	UserInput       bool        `json:"-"`                 // GUI input must not appear as the agent's cursor
	Path            string      `json:"path,omitempty"`
	Args            []string    `json:"args,omitempty"`
	Target          string      `json:"target,omitempty"`
	Mark            int         `json:"mark,omitempty"`
	ElementID       string      `json:"elementId,omitempty"`
	Ref             string      `json:"ref,omitempty"`
	MaxElements     int         `json:"maxElements,omitempty"`
	Query           string      `json:"query,omitempty"`       // snapshot: case-insensitive text filter
	Interactive     bool        `json:"interactive,omitempty"` // snapshot: enabled controls with patterns
	Overview        bool        `json:"overview,omitempty"`    // snapshot: navigation/actions/inputs, without document rows
	Compact         bool        `json:"compact,omitempty"`     // MCP: one unambiguous selector per control, without redundant geometry
	Geometry        bool        `json:"geometry,omitempty"`    // include native client bounds in compact snapshots
	Landmarks       bool        `json:"landmarks,omitempty"`   // screenshot: optional uniform-color region candidates
	Capture         bool        `json:"capture,omitempty"`     // MCP launch/flow: include pixels in the same tool response
	Handle          uintptr     `json:"handle,omitempty"`
	Text            string      `json:"text,omitempty"`
	AppFile         string      `json:"appFile,omitempty"` // fill: bind a relative private app file to an absolute UI path
	Commit          string      `json:"commit,omitempty"`  // fill: optional Enter/Tab delivered to this same field
	Key             string      `json:"key,omitempty"`
	Button          string      `json:"button,omitempty"`     // left (default), right, middle
	Phase           string      `json:"phase,omitempty"`      // pointer: down, move, up, cancel
	Clicks          int         `json:"clicks,omitempty"`     // 1 (default) or 2 for double-click
	Delta           int         `json:"delta,omitempty"`      // scroll wheel steps, negative = down/right
	WheelDelta      int         `json:"wheelDelta,omitempty"` // precision wheel units (120 per notch)
	Shell           string      `json:"shell,omitempty"`      // exec shell: powershell (default), pwsh, cmd
	TimeoutMs       int         `json:"timeoutMs,omitempty"`
	Quality         int         `json:"quality,omitempty"` // frame/screenshot JPEG quality
	MaxWidth        int         `json:"maxWidth,omitempty"`
	Revision        string      `json:"revision,omitempty"`    // last frame received by this caller
	Patches         bool        `json:"patches,omitempty"`     // frame: accept lossless patch/atlas updates against revision
	Coordinates     bool        `json:"coordinates,omitempty"` // allows a click at the client origin
	Docked          *bool       `json:"docked,omitempty"`
	X               float64     `json:"x,omitempty"`
	Y               float64     `json:"y,omitempty"`
	Width           int         `json:"width,omitempty"`
	Height          int         `json:"height,omitempty"`
}

// FrameResult is the result of capturing an app's window frame.
type FrameResult struct {
	Surface      uintptr         `json:"surface,omitempty"`        // captured surface; can differ from the app root for a modal
	Regions      []UniformRegion `json:"uniformRegions,omitempty"` // geometric candidates, never semantic UI controls
	Cursor       *AppPointer     `json:"cursor,omitempty"`         // last app-local input position, in native client pixels
	Data         string          `json:"data,omitempty"`           // base64 data URI
	Width        int             `json:"width"`
	Height       int             `json:"height"`
	NativeWidth  int             `json:"nativeWidth"`
	NativeHeight int             `json:"nativeHeight"`
	Revision     string          `json:"revision"`
	Unchanged    bool            `json:"unchanged,omitempty"`
	CaptureMs    float64         `json:"captureMs,omitempty"`
	SourceMs     float64         `json:"sourceMs,omitempty"`
	SourceAgeMs  float64         `json:"sourceAgeMs,omitempty"`
	WorkMs       float64         `json:"workMs,omitempty"` // processing time excluding the synchronous app render wait
	RenderMs     float64         `json:"renderMs,omitempty"`
	ProviderMs   float64         `json:"providerMs,omitempty"`
	ShadowMs     float64         `json:"shadowMs,omitempty"`
	DispatchMs   float64         `json:"dispatchMs,omitempty"` // preview capture call, including worker IPC
	ResizeMs     float64         `json:"resizeMs,omitempty"`
	CompareMs    float64         `json:"compareMs,omitempty"`
	EncodeMs     float64         `json:"encodeMs,omitempty"`
	Patch        *FramePatch     `json:"patch,omitempty"`
	Atlas        *FrameAtlas     `json:"atlas,omitempty"`
}

// FramePatch replaces a rectangle in the caller's already-painted base frame.
// Width/Height on FrameResult always describe the complete image.
type FramePatch struct {
	X            int    `json:"x"`
	Y            int    `json:"y"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	BaseRevision string `json:"baseRevision"`
}

// FrameAtlas packs distant lossless updates into one image and one decode.
// Every rectangle replaces pixels in the exact BaseRevision of the full canvas.
type FrameAtlas struct {
	BaseRevision string      `json:"baseRevision"`
	Rects        []AtlasRect `json:"rects"`
}

type AtlasRect struct {
	X       int `json:"x"`
	Y       int `json:"y"`
	Width   int `json:"width"`
	Height  int `json:"height"`
	SourceX int `json:"sourceX"`
	SourceY int `json:"sourceY"`
}
