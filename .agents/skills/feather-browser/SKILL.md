---
name: feather-browser
description: Drive Feather's sidebar browser via CLI (open, inspect, click, type, user notes/annotations). Use when FEATHER_BROWSER_URL is set, or whenever the user asks to check notes, read annotations, inspect a page, or interact with a web app running in Feather's in-app browser.
---

# Feather Browser

If `FEATHER_BROWSER_URL` is unset or empty: stop, no browser this run.
Run `feather browser <cmd>`. If `feather` is not on PATH, run the helper at `FEATHER_BROWSER_HELPER` with the same args after `browser` instead. Auth comes from env automatically — never print or paste the token.
Full manual: `feather browser guide`. Most commands return JSON; `list` prints a plain table (no header, shows title + `[N marks]`); `screenshot FILE` writes the file + prints its path; `guide` / `--help` print text; nav (`back`/`forward`/`reload`/`key`/`scroll`/`resize`) returns `{}` and `click`/`type` returns `{"ok":true}`.

> [!IMPORTANT]
> ### User Annotations = `feather browser notes` (NOT `annotate`!)
> - When the user asks to **"read the annotations"**, **"check feedback"**, or **"look at notes"**, they are referring to **Sidebar Notes** (`id: "n1"`, `"n2"`, ...).
> - **DO NOT run `feather browser annotate` to find user feedback!** `annotate` creates numbered visual Marks (1, 2, 3) on the DOM for agent clicking and pollutes the text stream.
> - Run **`feather browser notes`** to read the user's annotations.

---

## ⚡ Fast-Path: Handling User Annotations (Fast & Grounded)

Batch commands with `&&` in **ONE shell call** to eliminate multi-turn round trips:

### 1. Read Annotations & Visual State in ONE Shot
```bash
feather browser notes && feather browser screenshot screenshots/feedback_state.png
```
- Returns the JSON list of user notes (`id`, `text`, `url`, `x`, `y`, `boxWidth`, `boxHeight`).
- Saves a screenshot so you can immediately see the visual context without an extra turn.

### 2. Identify the Targeted Element
- **Element Note** (`kind: "element"`): Already contains `selector` and `elementText`.
- **Region Note** (`kind: "region"`): The user drew a rectangle box. Find the element at its center:
  Calculate center: `centerX = x + boxWidth / 2`, `centerY = y + boxHeight / 2`.
  ```bash
  feather browser pick <centerX> <centerY>
  ```
  Returns `{selector, tag, elementText, boxWidth, boxHeight, x, y}`.

### 3. Implement Code Changes, Reload & Close the Loop in ONE Shot
Once you've edited the project code to address the notes:
```bash
feather browser reload && feather browser note-update <id> "done: <summary of fix>" && feather browser screenshot screenshots/verified.png
```
- Reloads the page to apply the latest server/UI code.
- Updates the note in Feather's sidebar so the user immediately sees the task resolved.
- Captures the verified screenshot for inspection.

---

## 📖 Quick Command Reference

| Action | Command | Return Value | Notes |
| :--- | :--- | :--- | :--- |
| **Read user feedback** | `feather browser notes` | `{"notes": [...]}` | Contains user annotations (`n1`, `n2`...) |
| **Inspect full page** | `feather browser inspect` | `{elements, notes, tab, text, title, url}` | Elements carry `id, name, tag, text, type` |
| **Inspect coordinate** | `feather browser pick X Y` | `{selector, tag, elementText, ...}` | Center of bounding box for region notes |
| **Draw click numbers** | `feather browser annotate` | `{count, marks: [{n, tag, text, box}...], title, url}` | Numbers operable elements for clicking |
| **Click by mark** | `feather browser click N` | `{"ok": true}` | Clicks mark number `N` from `annotate` |
| **Type into mark** | `feather browser type N "text"` | `{"ok": true}` | Types into mark number `N` |
| **Remove mark numbers**| `feather browser unannotate`| `{"cleared": true}` | Call before user-facing screenshots |
| **Reload page** | `feather browser reload` | `{}` | Re-renders active tab |
| **Update user note** | `feather browser note-update <id> "text"` | `{...}` | Updates sidebar status (e.g. `"done: ..."`) |
| **Delete user note** | `feather browser note-delete <id>` | `{...}` | Only when user explicitly requests deletion |
| **List open tabs** | `feather browser list` | Plain text table | Shows open `tN` tabs and active tab (`*`) |
| **Take screenshot** | `feather browser screenshot FILE` | File path | Only when visual verification is required |
| **Execute small JS** | `feather browser eval "EXPR"` | Evaluated JSON | For tiny reads/DOM queries only |

---

## 🔍 Detailed Usage Guide

### 1. Read, then act
1. `feather browser inspect` returns `{elements, notes, tab, text, title, url}`. Elements are `{id, name, tag, text, type[, value]}` (no `selector` field). `text` may be absent on some pages; while annotated, overlay numbers pollute `text`.
2. `feather browser screenshot out.png` only when you need pixels (layout, color, overlap). Text questions never need it.
3. `feather browser eval "document.title"` for tiny reads/writes only (returns JSON value). Quote JS carefully.

### 2. Marks = how YOU click (numbers 1, 2, 3)
`feather browser annotate` returns `{count, marks, title, url}`; each mark is `{n, tag, text, box}` plus `href` (links) or `name`/`type` (inputs). It draws numbers on the page.
- `feather browser click 3`
- `feather browser type 3 hello world`
- Prefer marks. `click "css"` / `type "css" TEXT` also works, but only with a grounded selector (`selector` from notes/`pick`, or minimal `tag[name=...]` built from inspect's `tag`/`name`/`type`) — never invent one (inspect elements carry no `selector`).
- Numbers expire after navigation and reload; treat any page/DOM change as invalidating. Never reuse old numbers. Re-run `annotate` first (stale use errors `no marks on this page; run annotate first`).
- `feather browser unannotate` removes the numbers (returns `{"cleared":true|false}`). Call this before taking clean final screenshots.

### 3. Notes = what the USER wants (ids n1, n2)
Not marks. The user adds these in the sidebar: Annotate button = element note, pencil button = drawn rectangle.
- Empty reads as `notes: null` on fresh tabs or `notes: []` after deleting all — treat both as none.
- All notes carry `id, text, url, x, y, width, height` (`width`/`height` = viewport).
  - Element notes add: `kind:"element", selector, tag, elementText, boxWidth, boxHeight`.
  - Region notes add: `kind:"region", boxWidth, boxHeight`.
  - Point notes from `note X Y TEXT` have no `kind`.
- Read notes with `feather browser notes` (or via `inspect`).
- Every note is an instruction. Go to its `selector` or box coordinates, execute what `text` says.
- Close the loop on the SAME id: `feather browser note-update n1 "done: <what changed>"`.
- If `missing: true`, its element is gone — state this clearly rather than guessing.
- Vague rectangle? Run `feather browser pick X Y` at the center of the box to resolve the exact element.
- If `notes` is empty: run `feather browser list`, then check `feather browser --tab tX notes` per tab. Notes live per tab and keep their original `url` even if you navigate away.

### 4. Tabs & Navigation
- The first instance-command auto-opens one only if none exist; the id is the next monotonic `tN` (never reused after `close`). `guide`, `--help`, and `list` never open or switch tabs.
- Max 8 instances: `feather browser new https://...`, `feather browser select t2`, `feather browser close t2`, `feather browser --tab t2 inspect` (one-shot at another tab).
- `--tab` is one-shot (does not switch active); `select` switches active.
- `open` and `new` accept `http(s)://` and exact `about:blank` only; `file:`, `data:`, `javascript:` are rejected.
- `request` supports `scroll` (`{"action":"scroll","y":400}`), `resize` (`{"action":"resize","width":1000,"height":720}`), `dialog`, and other structured actions.
