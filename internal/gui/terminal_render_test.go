package gui

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestTerminalCanvasHasNoGridSeams(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping headless-Chrome pixel rendering in -short mode (5 browser launches)")
	}
	chrome := terminalRenderChrome()
	if chrome == "" {
		t.Skip("Chrome, Chromium, or Edge is not installed")
	}

	assets := assetHandler(assets)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/terminal-render" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, terminalRenderPage)
			return
		}
		assets.ServeHTTP(w, r)
	}))
	defer server.Close()

	for _, scale := range []string{"1", "1.25", "1.5", "1.75", "2"} {
		t.Run("scale-"+strings.ReplaceAll(scale, ".", "-"), func(t *testing.T) {
			for attempt := 0; attempt < 3; attempt++ {
				var stderr bytes.Buffer
				cmd := exec.Command(chrome,
					"--headless=new",
					"--disable-gpu",
					"--hide-scrollbars",
					"--no-first-run",
					"--no-default-browser-check",
					"--disable-background-networking",
					"--no-sandbox",
					"--user-data-dir="+t.TempDir(),
					"--force-device-scale-factor="+scale,
					"--run-all-compositor-stages-before-draw",
					"--virtual-time-budget=3000",
					"--dump-dom",
					server.URL+"/terminal-render",
				)
				cmd.Stderr = &stderr
				out, err := cmd.Output()
				if err != nil {
					t.Fatalf("browser render failed: %v\n%s", err, stderr.String())
				}
				if bytes.Contains(out, []byte(`data-status="pass"`)) {
					return
				}
				if attempt < 2 && bytes.Contains(out, []byte(`data-status="running"`)) {
					continue
				}
				body := string(out)
				if at := strings.Index(body, "<body"); at >= 0 {
					body = body[at:min(len(body), at+2000)]
				}
				t.Fatalf("terminal pixels failed at device scale %s:\n%s\n%s", scale, body, stderr.String())
			}
		})
	}
}

func terminalRenderChrome() string {
	for _, name := range []string{"chrome", "chromium", "chromium-browser", "msedge"} {
		if path, err := exec.LookPath(name); err == nil {
			return path
		}
	}
	for _, root := range []string{os.Getenv("PROGRAMFILES"), os.Getenv("PROGRAMFILES(X86)"), os.Getenv("LOCALAPPDATA")} {
		if root == "" {
			continue
		}
		for _, name := range []string{"Google/Chrome/Application/chrome.exe", "Microsoft/Edge/Application/msedge.exe"} {
			path := filepath.Join(root, filepath.FromSlash(name))
			if _, err := os.Stat(path); err == nil {
				return path
			}
		}
	}
	return ""
}

const terminalRenderPage = `<!doctype html>
<meta charset="utf-8">
<link rel="stylesheet" href="/vendor/xterm.css">
<style>
@font-face { font-family: "JetBrains Mono"; src: url("/fonts/JetBrainsMono-Regular.woff2") format("woff2"); font-weight: 400; }
body { margin: 0; background: #1f1f28; }
.term { width: 640px; height: 240px; }
</style>
<script src="/vendor/xterm.js"></script>
<script src="/vendor/xterm-addon-canvas.js"></script>
<div id="box" class="term"></div>
<div id="fill" class="term"></div>
<script type="module">
document.body.dataset.status = "running";
const wait = () => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
const write = (term, text) => new Promise(resolve => term.write(text, resolve));
const open = (id, cols, rows) => {
  const term = new Terminal({
    cols, rows,
    fontFamily: '"JetBrains Mono"',
    fontSize: 14,
    lineHeight: 1.25,
    customGlyphs: true,
    cursorBlink: false,
    theme: { background: "#1f1f28", foreground: "#957fb8" },
  });
  term.open(document.getElementById(id));
  term.loadAddon(new CanvasAddon.CanvasAddon());
  return term;
};
const longest = values => {
  let best = 0;
  let run = 0;
  for (const value of values) {
    run = value ? run + 1 : 0;
    best = Math.max(best, run);
  }
  return best;
};
const ink = (data, width, x, y) => {
  const at = (y * width + x) * 4;
  return Math.abs(data[at] - 31) + Math.abs(data[at + 1] - 31) + Math.abs(data[at + 2] - 40) > 20;
};
const checkBox = term => {
  const canvas = document.querySelector("#box .xterm-text-layer");
  const data = canvas.getContext("2d").getImageData(0, 0, canvas.width, canvas.height).data;
  const row = index => {
    const start = Math.floor(index * canvas.height / term.rows);
    const end = Math.floor((index + 1) * canvas.height / term.rows);
    return Math.max(...Array.from({ length: end - start }, (_, offset) =>
      longest(Array.from({ length: canvas.width }, (_, x) => ink(data, canvas.width, x, start + offset)))));
  };
  const column = index => {
    const start = Math.floor(index * canvas.width / term.cols);
    const end = Math.floor((index + 1) * canvas.width / term.cols);
    return Math.max(...Array.from({ length: end - start }, (_, offset) =>
      longest(Array.from({ length: canvas.height }, (_, y) => ink(data, canvas.width, start + offset, y)))));
  };
  const values = [
    row(0),
    row(term.rows - 1),
    column(0),
    column(term.cols - 1),
  ];
  const limits = [
    canvas.width - Math.ceil(canvas.width / term.cols),
    canvas.width - Math.ceil(canvas.width / term.cols),
    canvas.height - Math.ceil(canvas.height / term.rows),
    canvas.height - Math.ceil(canvas.height / term.rows),
  ];
  if (values.some((value, index) => value < limits[index])) throw new Error("broken box " + values.join(","));
};
const checkFill = () => {
  const canvas = document.querySelector("#fill .xterm-text-layer");
  const data = canvas.getContext("2d").getImageData(0, 0, canvas.width, canvas.height).data;
  for (let at = 0; at < data.length; at += 4) {
    const first = data[at] === 54 && data[at + 1] === 54 && data[at + 2] === 70;
    const second = data[at] === 45 && data[at + 1] === 45 && data[at + 2] === 59;
    if (!first && !second) throw new Error("background seam at pixel " + at / 4);
  }
};
const drawBox = term => {
  const top = "┌" + "─".repeat(term.cols - 2) + "┐";
  const middle = "│" + " ".repeat(term.cols - 2) + "│";
  const bottom = "└" + "─".repeat(term.cols - 2) + "┘";
  let frame = "\x1b[?25l\x1b[2J\x1b[1;1H" + top;
  for (let y = 2; y < term.rows; y++) frame += "\x1b[" + y + ";1H" + middle;
  frame += "\x1b[" + term.rows + ";1H" + bottom;
  return write(term, frame);
};
try {
  await Promise.all([
    document.fonts.load('14px "JetBrains Mono"'),
    document.fonts.load('700 14px "JetBrains Mono"'),
  ]);
  const cols = 40;
  const rows = 9;
  const box = open("box", cols, rows);
  await drawBox(box);
  await wait();
  checkBox(box);
  const fillCols = 32;
  const fillRows = 6;
  const fill = open("fill", fillCols, fillRows);
  let cells = "\x1b[?25l";
  for (let y = 1; y <= fillRows; y++) {
    cells += "\x1b[" + y + ";1H";
    for (let x = 0; x < fillCols; x++) cells += (x % 2 ? "\x1b[48;2;45;45;59m" : "\x1b[48;2;54;54;70m") + " ";
  }
  await write(fill, cells);
  await wait();
  checkFill();
  document.body.dataset.status = "pass";
} catch (error) {
  document.body.dataset.status = "fail";
  document.body.dataset.error = String(error && (error.stack || error));
}
</script>`
