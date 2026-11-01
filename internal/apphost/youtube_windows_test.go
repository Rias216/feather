//go:build windows

package apphost

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// Opt-in verification of the reported Brave/YouTube failure. CDP belongs only
// to this disposable profile; the ordinary App Lab launch keeps its sandbox.
func TestPrivateYouTubePlayback(t *testing.T) {
	browser, videoURL := os.Getenv("FEATHER_CHROMIUM_FIXTURE"), os.Getenv("FEATHER_YOUTUBE_VIDEO")
	if browser == "" || videoURL == "" {
		t.Skip("set FEATHER_CHROMIUM_FIXTURE and FEATHER_YOUTUBE_VIDEO for live playback verification")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	m := NewManager()
	defer m.Close()
	m.Register("youtube-test", "YouTube verification")
	value, err := m.Do(ctx, "youtube-test", Request{Action: "launch", Path: browser, Args: []string{"--no-first-run", "--no-default-browser-check", "--disable-component-update", "--remote-debugging-port=0", "--autoplay-policy=no-user-gesture-required", "--mute-audio", videoURL}})
	if err != nil {
		t.Fatal(err)
	}
	app := value.(Instance)
	inst, _ := m.instanceFor(m.owners["youtube-test"], app.ID)
	var port int
	for port == 0 && ctx.Err() == nil {
		if raw, err := os.ReadFile(filepath.Join(inst.desktop.isolation.state, "Chromium", "DevToolsActivePort")); err == nil {
			port, _ = strconv.Atoi(strings.Split(string(raw), "\n")[0])
		}
		if port == 0 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if port == 0 {
		t.Fatal("private browser did not publish its own debugging port")
	}
	request, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://127.0.0.1:%d/json/list", port), nil)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	var tabs []struct{ Type, URL, WebSocketDebuggerURL string }
	err = json.NewDecoder(response.Body).Decode(&tabs)
	response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	var endpoint string
	for _, tab := range tabs {
		if tab.Type == "page" && strings.Contains(tab.URL, "youtube.com") {
			endpoint = tab.WebSocketDebuggerURL
			break
		}
	}
	if endpoint == "" {
		t.Fatalf("YouTube page target missing: %+v", tabs)
	}
	connection, _, err := websocket.Dial(ctx, endpoint, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.CloseNow()
	connection.SetReadLimit(1 << 20)
	sequence := 0
	evaluate := func(expression string) map[string]any {
		t.Helper()
		sequence++
		if err := wsjson.Write(ctx, connection, map[string]any{"id": sequence, "method": "Runtime.evaluate", "params": map[string]any{"expression": expression, "returnByValue": true, "awaitPromise": true}}); err != nil {
			t.Fatal(err)
		}
		for {
			var reply struct {
				ID     int
				Result struct {
					Result           struct{ Value map[string]any }
					ExceptionDetails json.RawMessage
				}
				Error json.RawMessage
			}
			if err := wsjson.Read(ctx, connection, &reply); err != nil {
				t.Fatal(err)
			}
			if reply.ID != sequence {
				continue
			}
			if len(reply.Error) > 0 || len(reply.Result.ExceptionDetails) > 0 {
				t.Fatalf("browser evaluation: %s %s", reply.Error, reply.Result.ExceptionDetails)
			}
			return reply.Result.Result.Value
		}
	}
	stateExpression := `(()=>{const v=document.querySelector('video');return {title:document.title,url:location.href,ad:!!document.querySelector('.ad-showing'),text:document.body?.innerText.slice(0,1600),video:v?{time:v.currentTime,frames:v.getVideoPlaybackQuality().totalVideoFrames,paused:v.paused,ready:v.readyState,width:v.videoWidth,height:v.videoHeight,error:v.error?.message}:null}})()`
	var before, after map[string]any
	var previous float64
	var previousFrames float64
	previouslyPlaying := false
	playing := false
	for ctx.Err() == nil {
		// YouTube can show its consent dialog after creating the video element.
		evaluate(`(()=>{const b=Array.from(document.querySelectorAll('button')).find(b=>/^Reject all$/i.test(b.innerText.trim()) && b.getClientRects().length);if(b)b.click();return {rejected:!!b}})()`)
		state := evaluate(stateExpression)
		if strings.Contains(fmt.Sprint(state["text"]), "Video unavailable") {
			t.Fatalf("YouTube reports the selected video is unavailable: %v", state)
		}
		if video, ok := state["video"].(map[string]any); ok {
			current, _ := video["time"].(float64)
			ready, _ := video["ready"].(float64)
			width, _ := video["width"].(float64)
			frames, _ := video["frames"].(float64)
			if state["ad"] == false && width > 0 && previouslyPlaying && video["paused"] == false && ready >= 2 && current > previous+1 && frames > previousFrames && previous > 0 {
				after = state
				playing = true
				break
			}
			if ready >= 2 && video["paused"] == true {
				evaluate(`(async()=>{try{await document.querySelector('video').play();return {played:true}}catch(error){return {error:String(error)}}})()`)
			}
			previous = current
			previousFrames = frames
			previouslyPlaying = state["ad"] == false && video["paused"] == false
			before = state
		} else {
			before = state
		}
		select {
		case <-ctx.Done():
		case <-time.After(1500 * time.Millisecond):
		}
	}
	if !playing {
		t.Fatalf("YouTube playback not verified: %+v", before)
	}
	t.Logf("video progressed: %v -> %v", before, after)
	if artifacts := os.Getenv("FEATHER_LAB_ARTIFACTS"); artifacts != "" {
		if err := os.MkdirAll(artifacts, 0700); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.MarshalIndent(map[string]any{"instance": app, "before": before, "after": after}, "", "  ")
		if err := os.WriteFile(filepath.Join(artifacts, "youtube-playback.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := m.Do(ctx, "youtube-test", Request{Action: "screenshot", App: app.ID, Path: filepath.Join(artifacts, "youtube-playback.png")}); err != nil {
			t.Fatal(err)
		}
	}
}
