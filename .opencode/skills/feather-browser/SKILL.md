---
name: feather-browser
description: Drive Feather's sidebar browser via CLI (open, inspect, click, type, user notes). Use when FEATHER_BROWSER_URL is set and a live page must be read, operated, or user page annotations must be handled.
---

# Feather Browser

If `FEATHER_BROWSER_URL` is unset or empty: stop, no browser this run.
Run `feather browser <cmd>`. If `feather` is not on PATH, run the helper at `FEATHER_BROWSER_HELPER` with the same args after `browser` instead. Auth comes from env automatically — never print or paste the token.
Full manual: `feather browser guide`. Most commands return JSON; `list` prints a plain table (no header, shows title + `[N marks]`); `screenshot FILE` writes the file + prints its path; `guide` / `--help` print text; nav (`back`/`forward`/`reload`/`key`/`scroll`/`resize`) returns `{}` and `click`/`type` returns `{"ok":true}`.

Batch in ONE shell call with `&&`, repeating the prefix:
`feather browser open https://example.com && feather browser inspect`
`feather browser reload && feather browser inspect`

## 1. Read, then act
1. `feather browser inspect` first — returns `{elements, notes, tab, text, title, url}`. Elements are `{id, name, tag, text, type[, value]}` (no `selector` field). `text` may be absent on some pages; while annotated, overlay numbers pollute `text`.
2. `feather browser screenshot out.png` only when you need pixels (layout, color, overlap). Text questions never need it.
3. `feather browser eval "document.title"` for tiny reads/writes only (returns JSON value). Quote JS carefully.

## 2. Marks = how YOU click (numbers 1, 2, 3)
`feather browser annotate` returns `{count, marks, title, url}`; each mark is `{n, tag, text, box}` plus `href` (links) or `name`/`type` (inputs). It also draws the numbers on the page.
- `feather browser click 3`
- `feather browser type 3 hello world`
- Prefer marks. `click "css"` / `type "css" TEXT` also works, but only with a grounded selector (`selector` from notes/`pick`, or minimal `tag[name=...]` built from inspect's `tag`/`name`/`type`) — never invent one (inspect elements carry no `selector`).
- Numbers expire after navigation and reload; treat any page/DOM change as invalidating. Never reuse old numbers. Re-run `annotate` first (stale use errors `no marks on this page; run annotate first`).
- `feather browser unannotate` removes the numbers (returns `{"cleared":true|false}`; do this before a final screenshot for the user). `reload` returns `{}`.

## 3. Notes = what the USER wants (ids n1, n2)
Not marks. The user adds these in the sidebar: Annotate button = element note, pencil button = drawn rectangle. Empty reads as `notes: null` on fresh tabs or `notes: []` after deleting all — treat both as none (same inside `inspect`). All notes carry `id, text, url, x, y, width, height` (`width`/`height` = viewport); element notes add `kind:"element", selector, tag, elementText, boxWidth, boxHeight`; region notes add `kind:"region", boxWidth, boxHeight`; point notes from `note X Y TEXT` have no `kind`.
Read them with `feather browser notes` (the same list is also inside `inspect`). For testing only you may create one: `feather browser note X Y TEXT` or `feather browser request '{"action":"note","kind":"element","selector":"h1","text":"..."}'` / region variant with `x,y,boxWidth,boxHeight`.

- Every note is an instruction. Go to its `selector` / box, do what `text` says.
- Then close the loop on the SAME id: `feather browser note-update n1 "done: <what changed>"`. Use `feather browser note-delete n1` only if the user asked to remove it or it is invalid. Wrong ids error `no note "X" in this instance`.
- Copy the id exactly (`n1`, not `1`). Quote the text (safest for multi-word / special chars).
- If `missing: true`, its element is gone — say so, do not guess (rare; absence of the field does not mean present).
- Vague rectangle? `feather browser pick X Y` (center of its box) returns the full element descriptor (`selector, tag, elementText, kind, boxWidth/boxHeight, x/y, width/height, scrollX/Y, url`), not just a selector.
- User mentions a note but `notes` is empty: `feather browser list`, then `feather browser --tab tX notes` per tab. Notes live per tab and keep their original `url` even after you navigate away — if a note's `url` differs from the current page, `open` that url first.
- After editing files: `feather browser reload && feather browser inspect`, re-check notes, re-test.

## 4. Tabs + nav
- First instance-command auto-opens one only if you have none; the id is the next monotonic `tN` (not necessarily `t1`, never reused after `close`). `guide` / `--help` / `list` never open or switch. Max 8 instances — `new` beyond that fails; `close` one first. `feather browser new https://...`, `feather browser select t2`, `feather browser close t2`, `feather browser --tab t2 inspect` (one-shot at another tab).
- `--tab` is one-shot (does not change current); `select` changes current (`{"active":...}`); bare `close` closes current and returns `{active, closed, remaining}`. Bad ids error `no instance "tX"`.
- `open` / `new` accept http(s) (any port/path/query) and exact lowercase `about:blank` only; `file:` / `data:` / `javascript:` / `ftp:` / `about:blank/...` are rejected. `back | forward | reload | key <Key>` return `{}` as needed.
- `request` supports `scroll` (`{"action":"scroll","y":400}`), `resize` (`{"action":"resize","width":1000,"height":720}`), `dialog`, plus the CLI actions (`open`, `back`, `eval` needs `expression`, etc.); unknown actions error.
- Never loop `list` / `--help` to wait — `inspect` is the source of truth.
