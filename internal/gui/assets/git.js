import { afterHidden, listPlacement, retireListItem } from "/motion.js";

const escapeHTML = (value) => String(value ?? "").replace(/[&<>"']/g, (character) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[character]);

const iconPaths = {
  branch: '<circle cx="5" cy="3.5" r="1.5"/><circle cx="5" cy="12.5" r="1.5"/><circle cx="12" cy="3.5" r="1.5"/><path d="M5 5v6m7-6c0 4-7 2-7 6"/>',
  folder: '<path d="M2 4h4l1.5 2H14v7H2Z"/>',
  refresh: '<path d="M13 7a5 5 0 1 0-1.3 4.4M13 3v4H9"/>',
  plus: '<path d="M8 3v10M3 8h10"/>',
  minus: '<path d="M3 8h10"/>',
  close: '<path d="m4 4 8 8m0-8-8 8"/>',
  check: '<path d="m3 8 3 3 7-7"/>',
  down: '<path d="m5 6 3 3 3-3"/>',
  search: '<circle cx="6.5" cy="6.5" r="4"/><path d="m10 10 3.5 3.5"/>',
  sort: '<path d="M3 4h10M3 8h7M3 12h4"/>',
  fold: '<path d="M2.5 8h11M6 4.5 8 2.5l2 2M6 11.5l2 2 2-2"/>',
  unfold: '<path d="M2.5 8h11M6 4 8 2l2 2M6 12l2 2 2-2"/>',
  wrap: '<path d="M3 4.5h10M3 11.5h2M3 8h7.5a1.75 1.75 0 0 1 0 3.5H7.5m0 0 1.75-1.75M7.5 11.5l1.75 1.75"/>',
  files: '<path d="M9 2H4v12h9V6L9 2Z"/><path d="M9 2v4h4M6 9h5M6 11h3"/>',
  issue: '<circle cx="8" cy="8" r="5.5"/><path d="M8 5v3.5M8 11h.01"/>',
  pull: '<circle cx="4" cy="3" r="1.5"/><circle cx="4" cy="13" r="1.5"/><circle cx="12" cy="13" r="1.5"/><path d="M4 4.5v7M12 11.5V6a3 3 0 0 0-3-3H8m1.5-1.5L8 3l1.5 1.5"/>',
  checks: '<circle cx="8" cy="8" r="5.5"/><path d="m5 8 2 2 4-4"/>',
  more: '<circle cx="3" cy="8" r=".7"/><circle cx="8" cy="8" r=".7"/><circle cx="13" cy="8" r=".7"/>',
  history: '<path d="M3 5a5.5 5.5 0 1 1-1 4M2 2v4h4M8 5v3l2 1"/>',
  external: '<path d="M9 2h5v5m0-5L7 9M7 3H3v10h10V9"/>',
  back: '<path d="m6 3-5 5 5 5M1 8h13"/>',
  copy: '<rect x="5" y="5" width="8" height="9" rx="1"/><path d="M10 5V2H2v9h3"/>',
  edit: '<path d="m10.8 2.8 2.4 2.4-6.8 6.9-3.3.9.8-3.4 6.9-6.8Zm-1.5 1.5 2.4 2.4"/>',
  rename: '<path d="M2.5 5h10m-2.5-2.5L12.5 5 10 7.5m3.5 3.5h-10M6 8.5 3.5 11 6 13.5"/>',
};

function gitIcon(name) {
  return `<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${iconPaths[name] || ""}</svg>`;
}

function workspaceStateHTML(icon, heading, note = "", action = "", label = "") {
  return `<div class="git-reader-empty">${gitIcon(icon)}<h3>${escapeHTML(heading)}</h3>${note ? `<p>${escapeHTML(note)}</p>` : ""}${action ? `<button type="button" class="git-reader-action" data-git-action="${action}">${label}</button>` : ""}</div>`;
}

function repositoryKey(repo) {
  return repo?.git ? JSON.stringify([repo.root || "", repo.session || ""]) : "";
}

function hasWorkingChange(file) {
  return file.unstaged === true || (file.unstaged == null && !file.staged);
}

const importanceHint = "Project role: conflicts, entry points and core, application code, configuration, styles, tests, documentation, other assets, generated and vendor files. Paths break ties.";
const sortLabels = { priority: "Priority", path: "Path", status: "Status" };

function lineStatsHTML(file, staged, stats = staged ? file.stagedStats : file.workingStats) {
  const label = stats?.binary ? "Binary file" : "Line counts unavailable";
  if (!stats?.known) return `<span class="git-line-counts is-unknown" title="${label}">${stats?.binary ? "Binary" : "—"}</span>`;
  return `<span class="git-line-counts" aria-label="${stats.added} lines added, ${stats.removed} lines removed"><b>+${stats.added}</b><i>−${stats.removed}</i></span>`;
}

function statusTone(code) {
  return code === "?" || code === "A" ? "is-add" : code === "D" ? "is-remove" : code === "U" ? "is-conflict" : "is-modified";
}

function fileCode(file, staged) {
  return (staged ? file.indexCode : file.worktreeCode) || file.code || "M";
}

function codeHTML(value, path = "") {
  // Tokenize literal source before escaping it; file contents never become HTML.
  const hashComments = /\.(py|sh|bash|rb|ya?ml|toml|conf)$/i.test(path);
  const tokens = /("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|`(?:\\.|[^`\\])*`|\/\/.*$|\/\*.*?(?:\*\/|$)|#[^\n]*|\b(?:async|await|break|case|catch|class|const|continue|def|defer|else|enum|export|extends|false|finally|fn|for|from|func|function|go|if|impl|import|in|interface|let|match|new|nil|null|package|pass|private|pub|public|raise|range|return|select|static|struct|super|switch|this|throw|true|try|type|typeof|undefined|use|var|void|while|with|yield)\b|\b(?:0x[\da-fA-F]+|\d+(?:\.\d+)?)\b)/g;
  let html = "", at = 0;
  for (const match of String(value).matchAll(tokens)) {
    html += escapeHTML(value.slice(at, match.index));
    const token = match[0];
    const comment = token.startsWith("//") || token.startsWith("/*") || hashComments && token.startsWith("#");
    const tone = comment ? "comment" : /^["'`]/.test(token) ? "string" : /^\d/.test(token) ? "number" : token.startsWith("#") ? "" : "keyword";
    html += tone ? `<span class="code-${tone}">${escapeHTML(token)}</span>` : escapeHTML(token);
    at = match.index + token.length;
  }
  return html + escapeHTML(value.slice(at));
}

function diffLineHTML(kind, number, text, path) {
  return `<div class="git-diff-line${kind ? " " + kind : ""}"><span class="git-line-number" aria-hidden="true">${number ?? ""}</span><code class="git-line-text">${codeHTML(text, path) || " "}</code></div>`;
}

// A unified diff carries three things a reader does not want to look at: the
// file headers, which the row above already said; a "+" or "-" down the left
// of every line, which the colour says better; and a pair of line numbers, only
// one of which is ever the one being pointed at. What it leaves out — the runs
// of unchanged code between hunks — is worth showing, so the gaps between hunks
// are counted and drawn as a band rather than left as a "@@" nobody reads.
function reviewDiffHTML(diff, path = "", preview = null) {
  const rows = [];
  const metadata = [];
  let change = 0;
  let oldLine = null;
  let newLine = null;
  for (const line of String(diff || "").split("\n")) {
    const hunk = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,(\d+))? @@\s?(.*)/.exec(line);
    if (hunk) {
      const start = Number(hunk[2]);
      const skipped = start - (newLine == null ? 1 : newLine);
      if (preview) {
        change++;
        const label = preview.staged ? "Unstage hunk" : "Stage hunk";
        const count = Number(hunk[3] ?? 1);
        const range = count ? `L${start}${count > 1 ? "–" + (start + count - 1) : ""}` : `−L${hunk[1]}`;
        const action = preview.patchID ? `<button type="button" data-git-action="${preview.staged ? "unstage-hunk" : "stage-hunk"}" data-hunk-action="${change}" aria-label="${label} ${change}">${gitIcon(preview.staged ? "minus" : "plus")}${label}</button>` : "";
        rows.push(`<div class="git-hunk-bar" data-hunk="${change}"><span class="git-hunk-range">${range}</span><code>${escapeHTML(hunk[4].trim())}</code>${action}</div>`);
      } else if (skipped > 0) rows.push(`<div class="git-diff-gap">${skipped} unmodified line${skipped === 1 ? "" : "s"}</div>`);
      oldLine = Number(hunk[1]);
      newLine = start;
      continue;
    }
    if (/^(?:Binary files |GIT binary patch|old mode |new mode |new file mode |deleted file mode |rename from |rename to |similarity index )/.test(line)) {
      metadata.push(line); continue;
    }
    if (line.startsWith("diff --git ")) {
      oldLine = newLine = null;
      if (!path) rows.push(`<p class="git-review-note git-diff-file-heading">${escapeHTML(line.replace(/^diff --git /, ""))}</p>`);
      continue;
    }
    if (line.startsWith("\\ No newline")) { metadata.push("No newline at end of file"); continue; }
    if (newLine == null || line === "") continue;
    if (line.startsWith("-")) rows.push(diffLineHTML("is-remove", oldLine++, line.slice(1), path));
    else if (line.startsWith("+")) rows.push(diffLineHTML("is-add", newLine++, line.slice(1), path));
    else if (line.startsWith(" ")) {
      rows.push(diffLineHTML("", newLine, line.slice(1), path));
      oldLine++;
      newLine++;
    }
  }
  const notes = metadata.map(line => `<p class="git-review-note git-diff-metadata">${escapeHTML(line)}</p>`).join("");
  // Keep large reviews in small sections. The browser can skip layout of
  // offscreen sections while their text remains searchable and selectable.
  const sections = [];
  for (let at = 0; at < rows.length; at += 40) {
    const chunk = rows.slice(at, at + 40);
    sections.push(`<div class="git-diff-chunk" style="--diff-lines:${chunk.length}">${chunk.join("")}</div>`);
  }
  return notes + sections.join("") || `<p class="git-review-note">This change contains no text lines. Inspect its file metadata with Git.</p>`;
}

function diffStats(diff) {
  const stats = { known: true, added: 0, removed: 0, binary: false };
  let hunk = false;
  for (const line of String(diff || "").split("\n")) {
    if (line.startsWith("diff --git ")) hunk = false;
    if (line.startsWith("Binary files ") || line === "GIT binary patch") { stats.known = false; stats.binary = true; }
    if (line.startsWith("@@ ")) hunk = true;
    else if (hunk && line.startsWith("+")) stats.added++;
    else if (hunk && line.startsWith("-")) stats.removed++;
  }
  return stats;
}

function parseCommitDiff(diff) {
  const [header, ...patches] = diff.split(/(?=^diff --git )/m);
  if (header.startsWith("diff --git ")) patches.unshift(header);
  const message = [...header.matchAll(/^    (.*)$/gm)].map(match => match[1]).slice(1).join("\n").trim();
  const files = patches.map(patch => {
    const metadata = patch.split(/^@@ /m, 1)[0];
    const oldPath = /^--- (.+)$/m.exec(metadata)?.[1];
    const newPath = /^\+\+\+ (.+)$/m.exec(metadata)?.[1];
    const renamed = /^rename to (.+)$/m.exec(metadata)?.[1];
    const copied = /^copy to (.+)$/m.exec(metadata)?.[1];
    const header = patch.split("\n", 1)[0];
    const samePath = /^diff --git a\/(.*) b\/\1$/.exec(header);
    const pair = /^diff --git ("(?:\\.|[^"\\])*"|a\/.*?) ("(?:\\.|[^"\\])*"|b\/.*)$/.exec(header);
    const path = renamed || copied || (newPath && newPath !== "/dev/null" ? newPath : oldPath) ||
      (samePath ? `b/${samePath[1]}` : pair?.[2]) || header.slice("diff --git ".length);
    let decoded = path.replace(/\t$/, "");
    if (decoded.startsWith('"')) { try { decoded = JSON.parse(decoded); } catch {} }
    const code = renamed ? "R" : copied ? "C" : /^new file mode /m.test(metadata) || oldPath === "/dev/null" ? "A" :
      /^deleted file mode /m.test(metadata) || newPath === "/dev/null" ? "D" : "M";
    return { patch, path: renamed || copied ? decoded : decoded.replace(/^[ab]\//, ""), code, stats: diffStats(patch) };
  });
  return { message, files };
}

function commitRefsHTML(value, limit = Infinity) {
  if (!value) return "";
  const refs = value.split(", ");
  const remaining = refs.length - limit;
  return `<span class="git-commit-refs" title="${escapeHTML(value)}">${refs.slice(0, limit).map(ref => {
    const head = ref.startsWith("HEAD -> ");
    return `<span class="git-commit-ref${head ? " is-head" : ""}">${escapeHTML(head ? ref.slice(8) : ref)}</span>`;
  }).join("")}${remaining > 0 ? `<span class="git-commit-ref" aria-label="${remaining} more references">+${remaining}</span>` : ""}</span>`;
}

function commitFileStatusHTML(code) {
  const [icon, label] = { A: ["plus", "Added"], D: ["minus", "Deleted"], R: ["rename", "Renamed"], C: ["copy", "Copied"], M: ["edit", "Modified"] }[code];
  return `<span class="git-commit-file-status ${statusTone(code)}" role="img" aria-label="${label}" title="${label}">${gitIcon(icon)}</span>`;
}

function commitAvatarHTML(commit, compact = false) {
  const initials = (commit.author.trim() || "?").split(/\s+/).slice(0, 2).map(part => [...part][0]).join("").toLocaleUpperCase();
  return `<span class="git-commit-avatar${compact ? " is-compact" : ""}" aria-hidden="true">${escapeHTML(initials)}<img alt="" referrerpolicy="no-referrer"${compact ? ' loading="lazy"' : ""} data-avatar-hash="${escapeHTML(commit.hash)}" data-avatar-fallback="${escapeHTML(commit.avatarUrl)}"></span>`;
}

// The three answers to "which changes am I reading?". Git has more, but every
// one of these is a state the panel can already act on.
const reviewScopes = { uncommitted: "Uncommitted", unstaged: "Unstaged", staged: "Staged" };
const gitSections = { changes: "Changes", history: "History", issues: "Issues", "pull-requests": "Pull requests", runs: "Checks", repository: "Repository" };
const sectionIcons = { changes: "files", history: "history", issues: "issue", "pull-requests": "pull", runs: "checks" };
const avatarActions = new Set(["commit-avatar", "history-avatars"]);
const readOnlyActions = new Set(["diff", "branches", "history", "commit-show", ...avatarActions, "stashes", "stash-show", "remotes", "hosting", "issues", "pull-requests", "runs", "issue", "pull-request", "comments"]);

function relativeTime(value) {
  const elapsed = Math.max(0, Date.now() - Date.parse(value));
  if (!Number.isFinite(elapsed)) return "";
  if (elapsed < 60000) return "just now";
  if (elapsed < 3600000) return `${Math.floor(elapsed / 60000)}m ago`;
  if (elapsed < 86400000) return `${Math.floor(elapsed / 3600000)}h ago`;
  return `${Math.floor(elapsed / 86400000)}d ago`;
}

function markdownInline(value) {
  const pattern = /`([^`]+)`|\[([^\]]+)\]\((https?:\/\/[^\s)]+)\)|\*\*([^*]+)\*\*|~~([^~]+)~~/g;
  let html = "", at = 0;
  for (const match of String(value).matchAll(pattern)) {
    html += escapeHTML(value.slice(at, match.index));
    html += match[1] ? `<code>${escapeHTML(match[1])}</code>` : match[2] ? `<button type="button" class="git-prose-link" data-git-url="${escapeHTML(match[3])}">${escapeHTML(match[2])}</button>` : match[4] ? `<strong>${escapeHTML(match[4])}</strong>` : `<del>${escapeHTML(match[5])}</del>`;
    at = match.index + match[0].length;
  }
  return html + escapeHTML(value.slice(at));
}

// Render a useful subset of GitHub Markdown from source, never remote HTML.
function markdownHTML(value) {
  const lines = String(value || "").replace(/\r/g, "").split("\n"), blocks = [];
  let at = 0;
  while (at < lines.length) {
    const line = lines[at];
    if (!line.trim()) { at++; continue; }
    const fence = /^\s*(```+|~~~+)\s*([\w+-]*)/.exec(line);
    if (fence) {
      const code = []; at++;
      while (at < lines.length && !lines[at].trimStart().startsWith(fence[1])) code.push(lines[at++]);
      at++;
      blocks.push(`<div class="git-code-block">${fence[2] ? `<span>${escapeHTML(fence[2])}</span>` : ""}<pre><code>${escapeHTML(code.join("\n"))}</code></pre></div>`);
      continue;
    }
    const heading = /^(#{1,6})\s+(.+?)\s*#*$/.exec(line);
    if (heading) { const level = Math.min(heading[1].length + 1, 6); blocks.push(`<h${level}>${markdownInline(heading[2])}</h${level}>`); at++; continue; }
    if (/^\s*(?:-{3,}|\*{3,}|_{3,})\s*$/.test(line)) { blocks.push("<hr>"); at++; continue; }
    if (/^\s*>/.test(line)) {
      const quote = [];
      while (at < lines.length && /^\s*>/.test(lines[at])) quote.push(lines[at++].replace(/^\s*>\s?/, ""));
      blocks.push(`<blockquote>${quote.map(markdownInline).join("<br>")}</blockquote>`); continue;
    }
    const list = /^\s*(?:[-*+] |\d+[.)] )/.exec(line);
    if (list) {
      const ordered = /^\s*\d/.test(line), items = [];
      while (at < lines.length && /^\s*(?:[-*+] |\d+[.)] )/.test(lines[at])) {
        const content = lines[at++].replace(/^\s*(?:[-*+] |\d+[.)] )/, ""), task = /^\[([ xX])\]\s*(.*)/.exec(content);
        items.push(task ? `<li class="git-task"><span aria-label="${task[1] === " " ? "Incomplete" : "Complete"}">${task[1] === " " ? "□" : "☑"}</span>${markdownInline(task[2])}</li>` : `<li>${markdownInline(content)}</li>`);
      }
      blocks.push(`<${ordered ? "ol" : "ul"}>${items.join("")}</${ordered ? "ol" : "ul"}>`); continue;
    }
    if (line.includes("|") && /^\s*\|?\s*:?-{3,}/.test(lines[at + 1] || "")) {
      const cells = row => row.trim().replace(/^\||\|$/g, "").split("|").map(cell => markdownInline(cell.trim()));
      const header = cells(line), rows = []; at += 2;
      while (at < lines.length && lines[at].includes("|")) rows.push(`<tr>${cells(lines[at++]).map(cell => `<td>${cell}</td>`).join("")}</tr>`);
      blocks.push(`<div class="git-table-scroll"><table><thead><tr>${header.map(cell => `<th>${cell}</th>`).join("")}</tr></thead><tbody>${rows.join("")}</tbody></table></div>`); continue;
    }
    const paragraph = [line]; at++;
    while (at < lines.length && lines[at].trim() && !/^\s*(?:#{1,6}\s|```|~~~|>|[-*+] |\d+[.)] )/.test(lines[at])) paragraph.push(lines[at++]);
    blocks.push(`<p>${paragraph.map(markdownInline).join("<br>")}</p>`);
  }
  return blocks.join("");
}

export function createGitPanel({ animateMove = () => {}, send, openURL = url => window.open(url, "_blank", "noopener,noreferrer"), onModal = () => {}, animate = (_node, _frames, _duration, done) => done?.() }) {
  let repo = null;
  let side = null;
  let key = "";
  let host = null;
  let view = null;
  let dialog = null;
  let sequence = 0;
  let busy = null;
  let feedback = null;
  let feedbackTimer = null;
  let filter = "";
  let sort = "priority";
  let section = "changes";
  let connection = null;
  let connectionLoading = false;
  let connectionError = "";
  let selectedRemote = "";
  let hostingGeneration = 0;
  const hosted = new Map();
  let history = null;
  let historyPath = "";
  let historyWrapLines = true;
  const historyAvatars = new Map();
  let avatarLookup = null;
  let filePreview = null;
  let fileWrapLines = false;
  let readerFocused = false;
  const collapsed = new Set();
  let wrapLines = true;
  // The review face: one scrolling column of every changed file, each opening
  // its own diff in place. `opened` is which of them are showing one, `loaded`
  // caches what Git sent for each, and `seeded` records that the first file was
  // opened for the reader so that closing it again is not undone next frame.
  let review = null;
  let reviewScope = "uncommitted";
  let reviewFocus = "";
  let seeded = false;
  const opened = new Set();
  const loaded = new Map();
  const diffLoads = new Map();
  const activeDiffs = new Set();
  const diffConcurrency = 4;
  let refreshEpoch = 0;
  let contentRevision = "";
  const pending = new Map();
  const drafts = new Map();
  const painted = new WeakMap();
  const fileSnapshots = new WeakMap();
  const dockInset = 10;
  let dockPosition = null;
  let pickerHoverTimer;

  function positionFilePicker() {
    const { filePicker, listColumn, workbench } = view;
    const { clientWidth, clientHeight } = workbench;
    const dockLeft = filePicker.offsetLeft, dockTop = filePicker.offsetTop;
    const tabHeight = filePicker.offsetHeight, panelWidth = listColumn.offsetWidth;
    const above = dockTop - dockInset;
    const below = clientHeight - dockTop - tabHeight - dockInset;
    const available = Math.max(above, below);
    // A clicked picker can use the whole reader when neither side has room.
    const overlay = available < 144 && view.pickerMode === "open";
    const opensBelow = overlay || below > above;
    const tabTop = overlay ? dockInset : dockTop;
    const height = overlay ? clientHeight - 2 * dockInset - tabHeight : available;
    const left = Math.max(dockInset, Math.min(dockLeft, clientWidth - panelWidth - dockInset));
    const clipLeft = Math.max(0, dockLeft - left);
    const clipRight = Math.max(0, panelWidth - clipLeft - filePicker.offsetWidth);

    workbench.classList.toggle("git-picker-below", opensBelow);
    filePicker.style.setProperty("--git-tab-left", `${left - dockLeft}px`);
    filePicker.style.setProperty("--git-tab-top", `${tabTop - dockTop}px`);
    filePicker.style.setProperty("--git-tab-width", `${panelWidth}px`);
    listColumn.style.setProperty("--git-picker-left", `${left}px`);
    listColumn.style.setProperty("--git-picker-top", opensBelow ? `${tabTop + tabHeight}px` : "auto");
    listColumn.style.setProperty("--git-picker-bottom", opensBelow ? "auto" : `${clientHeight - tabTop}px`);
    listColumn.style.setProperty("--git-picker-max-height", `${Math.max(0, height)}px`);
    listColumn.style.setProperty("--git-picker-clip", `inset(${opensBelow ? "0%" : "100%"} ${clipRight}px ${opensBelow ? "100%" : "0%"} ${clipLeft}px)`);
    listColumn.classList.toggle("is-compact", height < 184);
  }

  function bindChangeDock() {
    const { filePicker, listColumn, local, workbench } = view;
    const bauble = filePicker.firstElementChild;
    let maxLeft = dockInset, maxTop = dockInset;
    let gesture, moved = false, previewArmed = false;

    function placeDock(left, top) {
      filePicker.style.left = `${Math.max(dockInset, Math.min(left, maxLeft))}px`;
      filePicker.style.top = `${Math.max(dockInset, Math.min(top, maxTop))}px`;
      filePicker.style.bottom = "auto";
    }

    function layoutDock() {
      if (!filePicker.offsetWidth) {
        closeFilePicker();
        return;
      }
      maxLeft = workbench.clientWidth - filePicker.offsetWidth - dockInset;
      maxTop = workbench.clientHeight - filePicker.offsetHeight - dockInset;
      if (dockPosition) placeDock(dockPosition.left, dockPosition.top);
      positionFilePicker();
    }

    filePicker.addEventListener("pointerdown", event => {
      if (event.button !== 0 || gesture) return;
      clearTimeout(pickerHoverTimer);
      moved = false;
      const rect = filePicker.getBoundingClientRect();
      const x = event.clientX - rect.left, y = event.clientY - rect.top;
      const shiftX = x < 0 || x > rect.width ? x - rect.width / 2 : 0;
      const shiftY = y < 0 || y > rect.height ? y - rect.height / 2 : 0;
      gesture = { id: event.pointerId, x: event.clientX, y: event.clientY, left: filePicker.offsetLeft + shiftX, top: filePicker.offsetTop + shiftY };
      filePicker.setPointerCapture(event.pointerId);
    });
    filePicker.addEventListener("pointermove", event => {
      if (!gesture && !event.buttons && event.pointerType === "mouse" && previewArmed) {
        previewArmed = false;
        if (!view.pickerMode) openFilePicker("preview");
      }
      if (gesture?.id !== event.pointerId) return;
      const dx = event.clientX - gesture.x, dy = event.clientY - gesture.y;
      if (!moved && Math.hypot(dx, dy) < 4) return;
      if (!moved) {
        moved = true;
        closeFilePicker();
        filePicker.classList.add("is-dragging");
      }
      placeDock(gesture.left + dx, gesture.top + dy);
    });
    filePicker.addEventListener("lostpointercapture", event => {
      if (gesture?.id !== event.pointerId) return;
      gesture = null;
      filePicker.classList.remove("is-dragging");
      if (moved) {
        dockPosition = { left: filePicker.offsetLeft, top: filePicker.offsetTop };
        positionFilePicker();
        animate(bauble, [
          { scale: "1.05 .97" },
          { scale: ".97 1.035", offset: .35 },
          { scale: "1.012 .995", offset: .7 },
          { scale: "1" },
        ], 225);
      }
    });
    filePicker.addEventListener("keydown", event => {
      if (event.ctrlKey || event.metaKey || event.altKey) return;
      if (event.key === "Home") {
        event.preventDefault();
        dockPosition = null;
        filePicker.style.left = filePicker.style.top = filePicker.style.bottom = "";
        positionFilePicker();
        return;
      }
      const direction = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[event.key];
      if (!direction) return;
      event.preventDefault();
      const step = event.shiftKey ? 32 : 8;
      placeDock(filePicker.offsetLeft + direction[0] * step, filePicker.offsetTop + direction[1] * step);
      dockPosition = { left: filePicker.offsetLeft, top: filePicker.offsetTop };
      positionFilePicker();
    });

    function leavePreview(event) {
      if (event.pointerType !== "mouse") return;
      clearTimeout(pickerHoverTimer);
      if (view.pickerMode !== "preview" || filePicker.contains(event.relatedTarget) || listColumn.contains(event.relatedTarget)) return;
      pickerHoverTimer = setTimeout(() => {
        if (view.pickerMode === "preview" && !filePicker.matches(":hover") && !listColumn.matches(":hover")) {
          closeFilePicker(local.contains(document.activeElement));
        }
      }, 45);
    }

    filePicker.addEventListener("pointerenter", event => {
      if (event.pointerType !== "mouse" || gesture) return;
      clearTimeout(pickerHoverTimer);
      // A moving tab can cross a stationary cursor while folding closed.
      previewArmed = true;
    });
    filePicker.addEventListener("click", event => {
      if (event.detail > 0 && moved) return;
      if (view.pickerMode === "open") closeFilePicker(true);
      else openFilePicker();
    });
    filePicker.addEventListener("pointerleave", event => {
      previewArmed = false;
      leavePreview(event);
    });
    listColumn.addEventListener("pointerenter", () => clearTimeout(pickerHoverTimer));
    listColumn.addEventListener("pointerleave", leavePreview);
    const pinPreview = () => { if (view.pickerMode === "preview") view.pickerMode = "open"; };
    local.addEventListener("pointerdown", event => {
      if (event.target.closest("button:not(.git-file-open), input, textarea")) pinPreview();
    });
    local.addEventListener("focusin", event => {
      if (event.target.matches(":focus-visible")) pinPreview();
    });
    local.addEventListener("keydown", pinPreview);

    const observer = new ResizeObserver(layoutDock);
    observer.observe(workbench);
    return observer;
  }

  function closeFilePicker(restoreFocus = false) {
    clearTimeout(pickerHoverTimer);
    if (!view?.pickerMode) return;
    view.pickerMode = "";
    view.filePicker.setAttribute("aria-expanded", "false");
    if (restoreFocus) view.filePicker.focus({ preventScroll: true });
    view.local.inert = true;
  }

  function openFilePicker(mode = "open") {
    if (!view?.filePicker.offsetWidth) return;
    clearTimeout(pickerHoverTimer);
    view.pickerMode = mode;
    positionFilePicker();
    view.local.inert = false;
    view.filePicker.setAttribute("aria-expanded", "true");
    if (mode === "open") view.filter.focus({ preventScroll: true });
  }

  function dismissFilePicker(target) {
    if (!view || view.listColumn.contains(target) || view.filePicker.contains(target) || dialog?.backdrop.contains(target)) return;
    closeFilePicker();
  }

  const outsideScope = (event) => {
    dismissFilePicker(event.target);
    if (review?.scopeOpen && !review.scopeWrap.contains(event.target)) setScopeOpen(false);
    if (dialog?.anchor && !dialog.backdrop.contains(event.target) && !dialog.anchor.contains(event.target)) closeDialog(false);
  };
  window.addEventListener("pointerdown", outsideScope);
  window.addEventListener("resize", positionDropdown);
  document.addEventListener("scroll", positionDropdown, true);

  function paint(element, html) {
    if (painted.get(element) === html) return false;
    element.innerHTML = html;
    painted.set(element, html);
    return true;
  }

  function text(element, value) {
    const next = String(value ?? "");
    if (element.textContent !== next) {
      element.textContent = next;
      painted.delete(element);
    }
  }

  function ready() {
    return available() && !repo.err;
  }

  function available() {
    return !!(repo?.git && repo.root && repo.session);
  }

  function files() {
    return Array.isArray(repo?.files) ? repo.files : [];
  }

  function stagedFiles() {
    return files().filter((file) => file.staged);
  }

  function workingFiles() {
    return files().filter(hasWorkingChange);
  }

  function stagedCount() {
    return Number.isFinite(repo?.staged) ? repo.staged : stagedFiles().length;
  }

  function workingCount() {
    return Number.isFinite(repo?.changed) ? repo.changed + (repo.untracked || 0) + (repo.conflicts || 0) : workingFiles().length;
  }

  function dirty() {
    return !!(repo?.total || files().length);
  }

  function expectedState() {
    return { expectedBranch: repo?.branch || "", expectedUpstream: repo?.upstream || "", expectedHead: repo?.head || "" };
  }

  function confirmationCurrent(current) {
    const expected = expectedState();
    return current.expectedBranch === expected.expectedBranch && current.expectedUpstream === expected.expectedUpstream && current.expectedHead === expected.expectedHead;
  }

  function setFeedback(message, bad = false) {
    clearTimeout(feedbackTimer);
    feedback = message ? { message, bad } : null;
    renderFeedback();
    if (message && !bad) feedbackTimer = setTimeout(() => { feedback = null; renderFeedback(); }, 5000);
  }

  function renderFeedback() {
    for (const node of [view?.feedback, dialog?.feedback].filter(Boolean)) {
      text(node, feedback?.message || "");
      node.hidden = !feedback;
      node.classList.toggle("is-error", !!feedback?.bad);
      node.setAttribute("role", feedback?.bad ? "alert" : "status");
    }
  }

  function mount(nextHost) {
    clearTimeout(pickerHoverTimer);
    view?.pickerObserver.disconnect();
    host = nextHost;
    host.innerHTML = `<section class="git-panel" data-git-ui aria-label="Git workspace">
      <header class="git-workspace-head">
        <nav class="git-workspace-nav" role="tablist" aria-label="Git views">${Object.entries(gitSections).filter(([value]) => value !== "repository").map(([value, label]) => `<button type="button" role="tab" id="git-tab-${value}" data-git-section="${value}" aria-label="${label}" title="${label}" aria-controls="git-view-${["issues", "pull-requests", "runs"].includes(value) ? "hosted" : value}" aria-selected="${section === value}" tabindex="${section === value ? 0 : -1}">${gitIcon(sectionIcons[value])}<span class="git-tab-label">${label}</span>${value === "pull-requests" ? '<span class="git-tab-short">PRs</span>' : ""}<i class="git-nav-count" hidden></i></button>`).join("")}</nav>
        <div class="git-repo-tools">
          <button type="button" class="git-branch" data-git-action="branches" aria-haspopup="dialog" aria-expanded="false">${gitIcon("branch")}<span></span>${gitIcon("down")}</button>
          <div class="git-header-actions"><button type="button" class="git-sync-primary" data-git-action="push">Push</button><button type="button" class="side-icon" data-git-action="tools" title="Repository actions" aria-label="Repository actions" aria-haspopup="menu" aria-expanded="false">${gitIcon("more")}</button></div>
        </div>
      </header>
      <div class="git-unavailable" role="status" hidden></div>
      <div class="git-empty" role="status"><span></span><button type="button" class="git-reader-action" data-git-action="refresh" hidden>Retry</button></div>
      <div class="git-workbench">
      <button type="button" class="git-file-picker" aria-label="Changed files" aria-expanded="false" aria-controls="git-view-changes" aria-keyshortcuts="ArrowUp ArrowDown ArrowLeft ArrowRight Home" title="Changed files · Drag or use arrow keys to move · Home to reset">
        <span class="git-file-bauble" aria-hidden="true">${gitIcon("files")}<span class="git-file-bauble-label">Changed files</span><b></b></span>
      </button><div class="git-list-column">
      <div class="git-local-view" id="git-view-changes" role="tabpanel" aria-labelledby="git-tab-changes" inert>
      <div class="git-repo">
        <div class="git-file-toolbar"><label class="git-search-field">${gitIcon("search")}<input class="git-filter" type="search" placeholder="Filter…" aria-label="Filter changed files" autocomplete="off" spellcheck="false"></label><button type="button" class="git-sort" data-git-action="sort" aria-label="Sort changed files: ${sortLabels[sort]}" aria-haspopup="menu" aria-expanded="false" title="${importanceHint}"><span>${sortLabels[sort]}</span>${gitIcon("down")}${gitIcon("sort")}</button><button type="button" class="side-icon" data-git-action="refresh" title="Refresh Git status" aria-label="Refresh Git status">${gitIcon("refresh")}</button><button type="button" class="side-icon git-picker-close" title="Close changed files" aria-label="Close changed files">${gitIcon("close")}</button></div>
        <div class="git-files-scroll" aria-label="Changed files">
        <p class="git-filter-empty" hidden>No files match your search.</p>
        <section class="git-file-group git-staged"><div class="git-group-head"><button type="button" class="git-group-toggle" data-group="staged" aria-expanded="true" aria-controls="git-staged-files">${gitIcon("down")}Staged <i></i></button><button type="button" data-git-action="unstage-all">Unstage all</button></div><div class="git-file-list" id="git-staged-files"></div></section>
        <section class="git-file-group git-working"><div class="git-group-head"><button type="button" class="git-group-toggle" data-group="working" aria-expanded="true" aria-controls="git-working-files">${gitIcon("down")}Unstaged <i></i></button><button type="button" data-git-action="stage-all">Stage all</button></div><div class="git-file-list" id="git-working-files"></div></section>
        <p class="git-clean">Working tree clean</p><p class="git-limit" hidden></p>
        </div>
        <form class="git-commit-form"><textarea id="git-commit-message" class="git-commit-input" rows="1" placeholder="Commit message…" aria-label="Commit message" aria-describedby="git-commit-hint" maxlength="10000"></textarea><p id="git-commit-hint" class="git-commit-hint"></p><button type="submit" class="git-commit-submit">Commit staged changes</button></form>
      </div></div>
      <section class="git-history-view" id="git-view-history" role="tabpanel" aria-labelledby="git-tab-history" hidden>
        <div class="git-history-scope" hidden>${gitIcon("files")}<span></span><button type="button" title="Show all commits" aria-label="Show all commits">${gitIcon("close")}</button></div>
        <div class="git-file-toolbar"><label class="git-search-field">${gitIcon("search")}<input class="git-history-filter" type="search" placeholder="Find…" aria-label="Filter recent commits" autocomplete="off" spellcheck="false"></label><button type="button" class="side-icon" data-git-action="history-refresh" title="Refresh history" aria-label="Refresh history">${gitIcon("refresh")}</button></div>
        <div class="git-history-list" aria-label="Recent commits"></div><p class="git-history-note" role="status" aria-live="polite"></p>
      </section>
      <section class="git-hosted-view" id="git-view-hosted" role="tabpanel" hidden>
        <form class="git-hosted-search"><label class="git-search-field">${gitIcon("search")}<input type="search" maxlength="256" aria-label="Search GitHub" placeholder="Search…"><button type="submit" title="Search" aria-label="Search">${gitIcon("check")}</button></label><select class="git-hosted-state" aria-label="Filter by state"></select><button type="button" class="git-new-item side-icon" hidden></button></form>
        <div class="git-hosted-empty" aria-live="polite" hidden></div>
        <div class="git-hosted-list" role="listbox" aria-label="Repository work"></div><div class="git-hosted-foot"><p class="git-hosted-status" role="status" aria-live="polite"></p><button type="button" class="git-load-more" hidden>Load more</button></div>
      </section>
      <section class="git-repository-view" id="git-view-repository" aria-label="Repository settings" hidden></section>
      </div><section class="git-reader" aria-label="Selected item"></section></div>
      <p class="git-feedback" role="status" aria-live="polite" hidden></p>
    </section>`;
    const panel = host.querySelector(".git-panel");
    const query = (selector) => panel.querySelector(selector);
    view = {
      panel, unavailable: query(".git-unavailable"), empty: query(".git-empty"), repo: query(".git-repo"),
      branch: query(".git-branch"), branchName: query(".git-branch span"),
      clean: query(".git-clean"), limit: query(".git-limit"), input: query(".git-commit-input"),
      form: query(".git-commit-form"),
      commit: query(".git-commit-submit"), feedback: query(".git-feedback"),
      history: query(".git-history-view"), local: query(".git-local-view"), hosted: query(".git-hosted-view"), repository: query(".git-repository-view"),
      workbench: query(".git-workbench"), reader: query(".git-reader"),
      listColumn: query(".git-list-column"), filePicker: query(".git-file-picker"), fileCount: query(".git-file-picker b"),
      filter: query(".git-filter"), pickerMode: "", hunks: [],
      hostedRows: new Map(),
      staged: { element: query(".git-staged"), rows: new Map() },
      working: { element: query(".git-working"), rows: new Map() },
    };
    for (const group of [view.staged, view.working]) {
      group.count = group.element.querySelector("i");
      group.list = group.element.querySelector(".git-file-list");
    }
    view.input.value = drafts.get(key) || "";
    const search = view.filter;
    query(".git-history-scope button").addEventListener("click", () => openHistory(""));
    view.reader.addEventListener("scroll", event => {
      if (event.target.matches(".git-reader-scroll") && view.hunks.length) syncHunkPosition();
    }, true);
    panel.addEventListener("load", event => {
      if (event.target.matches(".git-commit-avatar img")) event.target.classList.add("is-loaded");
    }, true);
    panel.addEventListener("error", event => {
      if (event.target.matches(".git-commit-avatar img")) event.target.classList.remove("is-loaded");
    }, true);
    view.pickerObserver = bindChangeDock();
    query(".git-picker-close").addEventListener("click", () => closeFilePicker(true));
    search.value = filter;
    search.addEventListener("input", () => {
      filter = search.value.toLowerCase().trim();
      filterFiles();
    });
    query(".git-history-filter").addEventListener("input", event => {
      if (history) { history.query = event.target.value; renderHistory(); }
    });
    panel.addEventListener("click", panelClick);
    query(".git-hosted-search").addEventListener("submit", event => {
      event.preventDefault();
      const state = hostedState();
      state.query = query(".git-hosted-search input").value.trim();
      loadHosted(true);
    });
    query(".git-hosted-state").addEventListener("change", event => {
      const state = hostedState();
      state.state = event.target.value;
      state.query = query(".git-hosted-search input").value.trim();
      loadHosted(true);
    });
    query(".git-hosted-search input").addEventListener("input", event => { hostedState().draft = event.target.value; });
    query(".git-load-more").addEventListener("click", () => loadHosted(false));
    query(".git-new-item").addEventListener("click", () => visit(connection?.url + (section === "issues" ? "/issues/new/choose" : "/compare/" + encodeURIComponent(repo.branch || ""))));
    panel.addEventListener("keydown", (event) => {
      if (event.key === "F7" && section === "changes" && view.hunks.length && !event.target.matches("input,textarea")) {
        event.preventDefault();
        event.stopPropagation();
        moveHunk(event.shiftKey ? -1 : 1);
        return;
      }
      if (event.key === "Tab" && view.pickerMode) {
        requestAnimationFrame(() => dismissFilePicker(document.activeElement));
      }
      if (event.key === "Escape" && view.pickerMode && !(event.target === search && search.value)) {
        event.preventDefault();
        event.stopPropagation();
        closeFilePicker(true);
        return;
      }
      const commitRow = event.target.closest("[data-history-commit]");
      if (commitRow && ["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) {
        event.preventDefault();
        const rows = [...view.history.querySelectorAll("[data-history-commit]")], index = rows.indexOf(commitRow);
        const next = event.key === "Home" ? 0 : event.key === "End" ? rows.length - 1 : Math.max(0, Math.min(rows.length - 1, index + (event.key === "ArrowDown" ? 1 : -1)));
        rows[next]?.focus();
        event.stopPropagation();
        return;
      }
      const commitFile = event.target.closest("[data-history-file]");
      if (commitFile && ["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) {
        event.preventDefault();
        event.stopPropagation();
        const rows = commitFile.parentElement.children;
        const index = Number(commitFile.dataset.historyFile);
        const next = event.key === "Home" ? 0 : event.key === "End" ? rows.length - 1 : Math.max(0, Math.min(rows.length - 1, index + (event.key === "ArrowDown" ? 1 : -1)));
        selectHistoryFile(next);
        rows[next]?.focus();
        return;
      }
      const item = event.target.closest("[data-hosted-number]");
      if (item && ["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) {
        event.preventDefault();
        const rows = [...view.hosted.querySelectorAll("[data-hosted-number]")], index = rows.indexOf(item);
        const next = event.key === "Home" ? 0 : event.key === "End" ? rows.length - 1 : Math.max(0, Math.min(rows.length - 1, index + (event.key === "ArrowDown" ? 1 : -1)));
        openHostedItem(Number(rows[next].dataset.hostedNumber), false);
        rows[next].focus();
        event.stopPropagation();
        return;
      }
      if (event.key === "Escape" && view.reader.contains(event.target)) {
        if (closeHistoryDiff()) {
          event.preventDefault();
          event.stopPropagation();
          return;
        }
        if (view.filePicker.getClientRects().length) {
          view.filePicker.focus();
          event.stopPropagation();
          return;
        }
        readerFocused = false;
        renderReader();
        focusSelectedRow();
        event.stopPropagation();
        return;
      }
      if (event.target.matches(".git-workspace-nav [data-git-section]") && ["ArrowRight", "ArrowLeft", "Home", "End"].includes(event.key)) {
        event.preventDefault();
        const tabs = [...panel.querySelectorAll(".git-workspace-nav [data-git-section]:not([hidden])")], at = tabs.indexOf(event.target);
        const next = event.key === "Home" ? 0 : event.key === "End" ? tabs.length - 1 : (at + (event.key === "ArrowRight" ? 1 : -1) + tabs.length) % tabs.length;
        selectSection(tabs[next].dataset.gitSection);
        tabs[next].focus();
        return;
      }
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "f") {
        event.preventDefault();
        if (section === "changes") openFilePicker();
        if (section === "history" && !view.history.getClientRects().length) {
          if (history?.preview) history.preview.showDiff = false;
          readerFocused = false;
          renderReader();
        }
        const target = section === "changes" ? search : section === "history" ? query(".git-history-filter") : query(".git-hosted-search input");
        if (!target.closest("[hidden]")) { target.focus(); target.select(); }
      }
      if (event.key === "Escape" && event.target === search) {
        event.preventDefault();
        search.value = filter = "";
        filterFiles();
      }
      const file = event.target.closest(".git-file-open");
      if (file && ["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) {
        event.preventDefault();
        const rows = [...panel.querySelectorAll(".git-file:not([hidden]) .git-file-open")].filter(node => !node.closest(".git-file-list").hidden);
        const index = rows.indexOf(file);
        const next = event.key === "Home" ? 0 : event.key === "End" ? rows.length - 1 : Math.max(0, Math.min(rows.length - 1, index + (event.key === "ArrowDown" ? 1 : -1)));
        rows[next]?.focus();
      }
      if ((event.ctrlKey || event.metaKey) && event.key === "Enter" && event.target === view.input) {
        event.preventDefault();
        commit();
      }
      event.stopPropagation();
    });
    view.input.addEventListener("input", () => {
      drafts.set(key, view.input.value);
      renderControls();
    });
    query(".git-commit-form").addEventListener("submit", (event) => {
      event.preventDefault();
      commit();
    });
  }

  function filterFiles() {
    if (!view) return;
    let visible = 0;
    const byPath = new Map(files().map(file => [file.path, file]));
    for (const row of view.panel.querySelectorAll(".git-file:not([inert])")) {
      row.hidden = !!filter && !row.dataset.path.toLowerCase().includes(filter);
      if (!row.hidden) visible++;
      // Marked when the review column is showing this exact version of the
      // file, so a partially staged file only lights the side being read.
      const reading = byPath.get(row.dataset.path);
      row.classList.toggle("is-selected", !!reading && filePreview?.path === reading.path && row.dataset.staged === String(filePreview.staged));
    }
    view.panel.querySelector(".git-filter-empty").hidden = !filter || visible > 0;
    for (const [name, group] of [["staged", view.staged], ["working", view.working]]) {
      const matches = [...group.rows.values()].filter(row => !row.hidden).length;
      group.element.hidden = !(filter ? matches : name === "staged" ? stagedCount() : workingCount());
      const open = !!filter || !collapsed.has(name);
      group.list.hidden = !open;
      const toggle = group.element.querySelector(".git-group-toggle");
      toggle.setAttribute("aria-expanded", String(open));
      toggle.disabled = !!filter;
      toggle.title = filter ? "Clear search to collapse this group" : open ? "Collapse group" : "Expand group";
      if (filter) text(group.count, matches);
      else text(group.count, name === "staged" ? stagedCount() : workingCount());
    }
  }

  function renderGroup(group, entries, staged) {
    if (sort !== "priority") entries = entries.slice().sort((a, b) => {
      const code = file => (staged ? file.indexCode : file.worktreeCode) || file.code || "M";
      return (sort === "status" ? code(a).localeCompare(code(b)) : 0) || a.path.localeCompare(b.path);
    });
    const count = staged ? stagedCount() : workingCount();
    group.element.hidden = !count;
    text(group.count, count);
    const seen = new Set();
    const placement = listPlacement(group.list, animateMove);
    let cursor = group.list.firstElementChild;
    for (const file of entries) {
      seen.add(file.path);
      let row = group.rows.get(file.path);
      if (!row) {
        row = document.createElement("div");
        row.className = "git-file";
        row.innerHTML = `<button type="button" class="git-file-open" data-git-action="diff"><span class="git-status"></span><span class="git-file-path"><small class="git-file-dir"></small><b class="git-file-name"></b></span><span class="git-file-stats"></span></button><button type="button" class="git-file-action" data-git-action="${staged ? "unstage" : "stage"}">${gitIcon(staged ? "minus" : "plus")}</button>`;
        row.dataset.path = file.path;
        row.dataset.staged = String(staged);
        group.rows.set(file.path, row);
      }
      const snapshot = JSON.stringify([file.name, file.dir, file.code, file.indexCode, file.worktreeCode,
        file.staged, hasWorkingChange(file), staged ? file.stagedStats : file.workingStats, ready(), !!busy]);
      if (fileSnapshots.get(row) !== snapshot) {
        fileSnapshots.set(row, snapshot);
        const code = (staged ? file.indexCode : file.worktreeCode) || file.code || "M";
        const status = row.querySelector(".git-status");
        text(status, code === "?" ? "U" : code);
        status.className = `git-status ${code === "?" || code === "A" ? "is-add" : code === "D" ? "is-remove" : code === "U" ? "is-conflict" : "is-modified"}`;
        const name = file.name || file.path.split(/[\\/]/).pop();
        text(row.querySelector(".git-file-name"), name);
        text(row.querySelector(".git-file-dir"), file.dir ? file.dir + "/" : "");
        paint(row.querySelector(".git-file-stats"), lineStatsHTML(file, staged));
        const label = `${file.path}${file.staged && hasWorkingChange(file) ? " · partially staged" : ""}`;
        const open = row.querySelector(".git-file-open");
        open.title = label;
        open.setAttribute("aria-label", `Review ${staged ? "staged" : "working tree"} changes in ${label}`);
        const action = row.querySelector(".git-file-action");
        action.title = `${staged ? "Unstage" : "Stage"} ${file.path}`;
        action.setAttribute("aria-label", action.title);
        action.disabled = !ready() || !!busy;
      }
      if (row !== cursor) placement.insert(row, cursor);
      cursor = row.nextElementSibling;
    }
    placement.finish();
    for (const [path, row] of group.rows) {
      if (seen.has(path)) continue;
      const hadFocus = row.contains(document.activeElement);
      retireListItem(row);
      group.rows.delete(path);
      if (hadFocus) view.input.focus();
    }
  }

  function render(force = false) {
    if (!view) { renderReview(); return; }
    const visible = !!(side?.open && (side.tab === "tiles" || side.tab === "changes"));
    if (!visible) {
      renderReview();
      return;
    }
    renderWorkspace();
    // Poll revisions and file ages change even when the visible repository has
    // not. Keep those updates out of the DOM so typing and scrolling stay cheap.
    const snapshot = JSON.stringify([repo && { ...repo, revision: undefined,
      files: files().map(({ age, ...file }) => file) }, side?.space?.path,
      busy?.action, feedback, filter, sort, reviewScope, [...opened]]);
    if (!force && view.snapshot === snapshot) return;
    view.snapshot = snapshot;
    const active = !!repo?.git;
    view.repo.hidden = !active;
    view.panel.querySelector(".git-workspace-head").hidden = !active;
    view.unavailable.hidden = active;
    if (!active) {
      paint(view.unavailable, repo?.err ? workspaceStateHTML("branch", "Git unavailable", repo.err) :
        workspaceStateHTML("branch", "No Git repository", "Open a Git repository to see changes, history and GitHub activity."));
    }
    view.empty.hidden = !active || !repo.err;
    text(view.empty.querySelector("span"), repo?.err ? (repo.stale ? "Showing the last update · " : "") + repo.err : "");
    view.empty.querySelector("button").hidden = !available() || !repo.err;
    view.empty.classList.toggle("is-error", !!repo?.err);
    const branchLabel = repo?.detached ? "Detached HEAD" : repo?.branch || "Git branches";
    text(view.branchName, branchLabel);
    const branchDetail = repo?.detached ? `${branchLabel} at ${repo.branch}` : branchLabel;
    view.branch.setAttribute("aria-label", `Switch or create a branch: ${branchDetail}`);
    const relation = [];
    if (repo?.upstream && !repo.ahead && !repo.behind) relation.push(`Up to date with ${repo.upstream}`);
    if (repo?.ahead) relation.push(`${repo.ahead} ahead`);
    if (repo?.behind) relation.push(`${repo.behind} behind`);
    if (repo?.conflicts) relation.push(`${repo.conflicts} conflict${repo.conflicts === 1 ? "" : "s"}`);
    view.branch.title = [repo?.root, repo?.detached && branchDetail, "Switch or create a branch", ...relation].filter(Boolean).join(" · ");
    renderGroup(view.staged, stagedFiles(), true);
    renderGroup(view.working, workingFiles(), false);
    filterFiles();
    view.clean.hidden = dirty() || !!repo?.err;
    view.form.hidden = !dirty() && !view.input.value;
    text(view.panel.querySelector(".git-commit-hint"), stagedCount() ? "Only staged changes will be committed." : "Stage files with + to include them in a commit.");
    view.limit.hidden = !((repo?.total || 0) > files().length);
    text(view.limit, view.limit.hidden ? "" : `Showing ${files().length} of ${repo.total} changed files. Review the remaining files in a terminal. All-file actions include every change.`);
    renderControls();
    renderFeedback();
  }

  function actionReason(action) {
    if ((action === "refresh" || action === "workspace-refresh") && available() && !busy) return "";
    if (!ready()) return repo?.err || "Repository is not ready";
    if (busy) return "Wait for the current Git operation";
    if (action === "issue-branch" && repo.branch?.startsWith(`issue-${hosted.get("issues")?.selected}-`)) return "This is already the active issue branch";
    if (action === "pull" && !repo.upstream) return "Publish this branch or configure its upstream before pulling";
    if ((action === "push" || action === "publish") && repo.detached) return "Switch to a local branch before publishing";
    if ((action === "push" || action === "publish") && !repo.head) return "Create a commit before publishing";
    if (action === "history-refresh" && history?.loading) return "History is loading";
    if (action === "stash-save" && !dirty()) return "No changes to stash";
    if (action === "stash-save" && !repo.head) return "Create an initial commit before saving a stash";
    if (action === "stash-apply" && dirty()) return "Commit or stash current changes before applying a stash";
    if ((action === "stash-save" || action === "stash-apply") && repo.conflicts) return "Resolve conflicts first";
    if (action === "pull" && dirty()) return "Commit or stash local changes before pulling";
    if (action === "stage-all" && !workingCount()) return "No working tree changes";
    if (action === "unstage-all" && !stagedCount()) return "No staged changes";
    return "";
  }

  function renderControls() {
    if (view) {
      view.panel.setAttribute("aria-busy", String(!!busy));
      for (const button of view.panel.querySelectorAll("[data-git-action]")) {
        const action = button.dataset.gitAction;
        const working = !!busy && busy.action === action && (!busy.message.path || button.closest("[data-path]")?.dataset.path === busy.message.path);
        button.setAttribute("aria-busy", String(working));
        const reason = action === "diff" ? (!ready() ? "Repository is not ready" : "") : actionReason(action);
        button.disabled = !!reason;
        if (["fetch", "pull", "push"].includes(action)) {
          text(button, busy?.action === action || action === "push" && busy?.action === "publish" ? `${action === "fetch" ? "Fetching" : action === "pull" ? "Pulling" : "Pushing"}…` : action === "push" && !repo?.upstream ? "Publish" : `${action[0].toUpperCase() + action.slice(1)}${action === "push" && repo?.ahead ? ` ${repo.ahead}` : action === "pull" && repo?.behind ? ` ${repo.behind}` : ""}`);
          button.title = reason || (action === "pull" ? "Pull with fast-forward only" : action === "push" ? repo?.upstream ? "Push to the upstream branch" : "Publish this branch and set its upstream" : "Fetch remote updates");
        }
      }
      const reason = actionReason("commit") || (!stagedCount() ? "Stage changes before committing" : repo?.conflicts ? "Resolve conflicts before committing" : !view.input.value.trim() ? "Enter a commit message" : "");
      view.commit.disabled = !!reason;
      view.commit.title = reason || "Commit staged changes · Ctrl+Enter";
      view.commit.setAttribute("aria-label", `Commit ${stagedCount()} staged files`);
      text(view.commit, busy?.action === "commit" ? "Committing…" : `Commit${stagedCount() ? ` (${stagedCount()})` : ""}`);
      view.input.disabled = !ready();
    }
    if (dialog) {
      if (dialog.type === "branches") renderBranches(dialog);
      for (const button of dialog.element.querySelectorAll("[data-git-mutation]")) {
        button.disabled = !ready() || !!busy || button.classList.contains("is-current") || (button.classList.contains("git-create-branch") && !dialog.input?.value.trim()) || (button.classList.contains("git-stash-save") && !!actionReason("stash-save")) || (button.dataset.stashAction === "apply" && !!actionReason("stash-apply"));
      }
      if (dialog.confirmButton) dialog.confirmButton.disabled = !ready() || !!busy || !confirmationCurrent(dialog);
    }
    if (review && !review.element.hidden) renderReview();
  }

  function displayStatus(next) {
    if (next?.err && key && repositoryKey(next) === key && repo?.branch && (!repo.err || repo.stale)) {
      return { ...repo, revision: next.revision, err: next.err, stale: true };
    }
    return next;
  }

  function setContext(nextSide) {
    const previousBranch = repo?.branch;
    const previousHead = repo?.head;
    let nextRepo = nextSide?.repo || null;
    const nextKey = repositoryKey(nextRepo);
    if (nextKey !== key || !nextSide?.open || nextSide.tab !== side?.tab) closeFilePicker();
    if (nextKey && nextKey === key && olderRevision(nextRepo?.revision, repo?.revision)) nextRepo = repo;
    side = nextSide;
    repo = displayStatus(nextRepo);
    if (!repo?.err) contentRevision = repo?.revision || "";
    if (nextKey !== key) {
      key = nextKey;
      historyPath = "";
      hostingGeneration++;
      connection = null;
      connectionLoading = false;
      connectionError = "";
      selectedRemote = "";
      historyAvatars.clear();
      avatarLookup = null;
      hosted.clear();
      filePreview = null;
      readerFocused = false;
      for (const request of pending.values()) clearTimeout(request.timer);
      pending.clear();
      busy = null;
      feedback = null;
      closeDialog(false);
      loaded.clear();
      diffLoads.clear();
      activeDiffs.clear();
      opened.clear();
      seeded = false;
      if (view) view.input.value = drafts.get(key) || "";
    } else if (previousBranch !== repo?.branch || previousHead !== repo?.head) {
      // Every diff on screen is now describing a tree that is no longer there.
      loaded.clear();
      diffLoads.clear();
      filePreview = null;
      if (dialog && ["history", "stashes", "publish"].includes(dialog.type)) closeDialog(false);
    }
    if (dialog?.confirmButton && !confirmationCurrent(dialog)) {
      setFeedback("The branch changed or has new commits. Close this dialog and review the operation again.", true);
    }
    syncReview();
    render();
    positionDropdown();
  }

  function syncReview() {
    const selected = side?.open && side.tab === "review";
    document.getElementById("sidebar")?.classList.toggle("reviewing", selected);
    if (selected && !review) mountReview();
    if (!review) return;
    if (!selected && review.scopeOpen) setScopeOpen(false);
    if (review.element.hidden && selected) review.visibilityDirty = true;
    review.element.hidden = !selected;
  }

  // Which files this scope is asking about, and which side of each one — a file
  // both staged and edited since has two diffs, and the scope decides which one
  // is the one being read.
  function reviewFiles() {
    if (reviewScope === "staged") return files().filter((file) => file.staged);
    if (reviewScope === "unstaged") return files().filter(hasWorkingChange);
    return files();
  }

  function reviewStaged(file) {
    if (reviewScope === "staged") return true;
    if (reviewScope === "unstaged") return false;
    return !hasWorkingChange(file);
  }

  function diffKey(path, staged) {
    return `${reviewScope === "uncommitted" ? "combined" : staged ? "staged" : "working"}:${path}`;
  }

  function reviewStats(file) {
    if (reviewScope === "uncommitted" && file.staged && hasWorkingChange(file)) {
      const state = loaded.get(diffKey(file.path, reviewStaged(file)));
      if (state?.stats) return state.stats;
      return { known: false };
    }
    return reviewStaged(file) ? file.stagedStats : file.workingStats;
  }

  function olderRevision(next, previous) {
    if (!/^\d+$/.test(previous || "")) return false;
    if (!/^\d+$/.test(next || "")) return true;
    return next.length < previous.length || next.length === previous.length && next < previous;
  }

  function diffRevision() { return `${contentRevision}:${refreshEpoch}`; }

  function mountReview() {
    review = { element: document.createElement("section"), rows: new Map(), visibilityDirty: true, visiblePaths: new Set() };
    review.element.className = "git-review";
    review.element.dataset.gitUi = "";
    review.element.setAttribute("aria-label", "Review changes");
    review.element.innerHTML =
      `<header class="git-review-bar">` +
        `<span class="git-scope-wrap">` +
          `<button type="button" class="git-scope" aria-haspopup="menu" aria-expanded="false" title="Which changes to review"><span></span>${gitIcon("down")}</button>` +
          `<div class="git-scope-menu" role="menu" hidden></div>` +
        `</span>` +
        `<span class="git-review-total"></span>` +
        `<span class="git-review-tools">` +
          `<button type="button" class="git-review-icon git-review-fold" data-review-do="fold"></button>` +
          `<button type="button" class="git-review-icon git-review-wrap" data-review-do="wrap" title="Wrap long lines">${gitIcon("wrap")}</button>` +
          `<button type="button" class="git-review-icon git-review-refresh" data-review-do="refresh" title="Refresh Git status" aria-label="Refresh Git status">${gitIcon("refresh")}</button>` +
        `</span>` +
      `</header>` +
      `<div class="git-review-scroll"></div>` +
      `<p class="git-review-empty"></p>`;
    document.getElementById("side-views").appendChild(review.element);
    review.scopeWrap = review.element.querySelector(".git-scope-wrap");
    review.scope = review.element.querySelector(".git-scope");
    review.scopeMenu = review.element.querySelector(".git-scope-menu");
    review.total = review.element.querySelector(".git-review-total");
    review.fold = review.element.querySelector(".git-review-fold");
    review.wrap = review.element.querySelector(".git-review-wrap");
    review.scroll = review.element.querySelector(".git-review-scroll");
    review.empty = review.element.querySelector(".git-review-empty");
    review.element.addEventListener("click", reviewClick);
    review.element.addEventListener("keydown", reviewKeydown);
    review.scroll.addEventListener("scroll", () => { review.visibilityDirty = true; refreshVisibleDiffs(); });
    review.resizeObserver = new ResizeObserver(() => { if (review) { review.visibilityDirty = true; refreshVisibleDiffs(); } });
    review.resizeObserver.observe(review.scroll);
  }

  function setScopeOpen(open) {
    if (!review) return;
    review.scopeOpen = open;
    review.scope.setAttribute("aria-expanded", String(open));
    review.scopeMenu.hidden = !open;
  }

  function reviewClick(event) {
    const scope = event.target.closest("[data-scope]");
    if (scope) {
      reviewScope = scope.dataset.scope;
      setScopeOpen(false);
      review.scope.focus();
      renderReview();
      filterFiles();
      return;
    }
    if (event.target.closest(".git-scope")) {
      setScopeOpen(!review.scopeOpen);
      return;
    }
    const stage = event.target.closest("[data-review-stage]");
    if (stage) {
      if (!stage.disabled) request(stage.dataset.staged === "true" ? "unstage" : "stage", { path: stage.dataset.reviewStage });
      return;
    }
    const toggle = event.target.closest("[data-review-path]");
    if (toggle) {
      const path = toggle.dataset.reviewPath;
      seeded = true;
      if (opened.has(path)) opened.delete(path);
      else opened.add(path);
      review.visibilityDirty = true;
      renderReview();
      filterFiles();
      return;
    }
    const action = event.target.closest("[data-review-do]")?.dataset.reviewDo;
    if (action === "refresh") return request("refresh");
    if (action === "wrap") {
      wrapLines = !wrapLines;
      renderReview();
      return;
    }
    if (action === "fold") {
      seeded = true;
      if (opened.size) opened.clear();
      else for (const file of reviewFiles()) opened.add(file.path);
      review.visibilityDirty = true;
      renderReview();
      filterFiles();
    }
  }

  function reviewKeydown(event) {
    event.stopPropagation();
    if (event.key === "Escape" && review?.scopeOpen) {
      event.preventDefault();
      setScopeOpen(false);
      review.scope.focus();
      return;
    }
    const head = event.target.closest(".git-review-toggle");
    if (!head || !["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
    event.preventDefault();
    const rows = [...review.scroll.querySelectorAll(".git-review-toggle")];
    const index = rows.indexOf(head);
    const next = event.key === "Home" ? 0 : event.key === "End" ? rows.length - 1
      : Math.max(0, Math.min(rows.length - 1, index + (event.key === "ArrowDown" ? 1 : -1)));
    rows[next]?.focus();
  }

  function loadReviewDiff(path, staged) {
    const id = diffKey(path, staged);
    const revision = diffRevision();
    if (loaded.get(id)?.revision === revision || diffLoads.has(id) || activeDiffs.size >= diffConcurrency) return;
    const loading = { revision };
    diffLoads.set(id, loading);
    activeDiffs.add(loading);
    const sent = request("diff", { path, staged, combined: reviewScope === "uncommitted" }, (data) => {
      activeDiffs.delete(loading);
      if (diffLoads.get(id) !== loading) { renderReview(); return; }
      diffLoads.delete(id);
      if (revision !== diffRevision()) { renderReview(); return; }
      const previous = loaded.get(id);
      const next = data.ok
        ? { diff: data.diff || "", stats: diffStats(data.diff), truncated: !!data.truncated, revision }
        : { error: data.error || "Git could not read this diff.", revision };
      // An actual read can validate unchanged content without disturbing the
      // user's selection, parsed markup or scroll position.
      if (previous && previous.diff === next.diff && previous.truncated === next.truncated && previous.error === next.error) previous.revision = revision;
      else loaded.set(id, next);
      renderReview();
    });
    if (!sent) { diffLoads.delete(id); activeDiffs.delete(loading); }
  }

  function refreshVisibleDiffs(entries = reviewFiles()) {
    if (!review || review.element.hidden || activeDiffs.size >= diffConcurrency) return;
    if (review.visibilityDirty || review.scanRevision !== diffRevision()) {
      const viewport = review.scroll.getBoundingClientRect();
      review.visiblePaths.clear();
      for (const file of entries) {
        if (!opened.has(file.path)) continue;
        const row = review.rows.get(file.path);
        if (!row) continue;
        const bounds = row.element.getBoundingClientRect();
        if (bounds.bottom >= viewport.top && bounds.top <= viewport.bottom) review.visiblePaths.add(file.path);
      }
      review.visibilityDirty = false;
      review.scanRevision = diffRevision();
    }
    for (const file of entries) {
      if (!opened.has(file.path) || !review.visiblePaths.has(file.path)) continue;
      const staged = reviewStaged(file), id = diffKey(file.path, staged);
      if (loaded.get(id)?.revision === diffRevision() || diffLoads.has(id)) continue;
      loadReviewDiff(file.path, staged);
      if (activeDiffs.size >= diffConcurrency) break;
    }
  }

  function renderReviewFile(row, file) {
    const staged = reviewStaged(file);
    const open = opened.has(file.path);
    const code = fileCode(file, staged);
    const state = open ? loaded.get(diffKey(file.path, staged)) : null;
    const stats = reviewStats(file);
    const inputs = [staged, code, stats?.known, stats?.binary, stats?.added, stats?.removed, ready() && !busy, open];
    if (!row.inputs || inputs.some((value, index) => value !== row.inputs[index])) {
      row.inputs = inputs;
      const act = staged ? "Unstage" : "Stage";
      if (!row.toggle) {
        const parts = file.path.split(/[\\/]/), name = parts.pop(), dir = parts.join("/");
        paint(row.head,
          `<button type="button" class="git-review-toggle" data-review-path="${escapeHTML(file.path)}" title="${escapeHTML(file.path)}">` +
            `<span class="git-status"></span>` +
            `<span class="git-review-path">${dir ? `<small>${escapeHTML(dir)}/</small>` : ""}<b>${escapeHTML(name)}</b></span>` +
            `<span class="git-line-counts"></span></button>` +
          `<button type="button" class="git-file-action" data-review-stage="${escapeHTML(file.path)}"></button>`);
        row.toggle = row.head.querySelector(".git-review-toggle");
        row.stage = row.head.querySelector("[data-review-stage]");
        row.code = row.head.querySelector(".git-status");
      }
      row.toggle.setAttribute("aria-expanded", String(open));
      text(row.code, code === "?" ? "U" : code);
      row.code.className = `git-status ${statusTone(code)}`;
      const counts = lineStatsHTML(file, staged, stats);
      if (row.counts !== counts) {
        row.toggle.querySelector(".git-line-counts").outerHTML = counts;
        row.counts = counts;
      }
      row.stage.dataset.staged = String(staged);
      row.stage.title = `${act} ${file.path}`;
      row.stage.setAttribute("aria-label", row.stage.title);
      row.stage.disabled = !inputs[6];
      paint(row.stage, gitIcon(staged ? "minus" : "plus"));
      row.element.classList.toggle("is-open", open);
      row.body.hidden = !open;
    }
    row.stage.setAttribute("aria-busy", String(!!busy &&
      ["stage", "unstage"].includes(busy.action) && busy.message.path === file.path));
    if (row.state === state && row.open === open) return;
    const wasOpen = row.open;
    row.state = state;
    row.open = open;
    review.visibilityDirty = true;
    let body = "";
    if (open) {
      if (!state || state.loading) body = `<p class="git-review-note">Loading diff…</p>`;
      else if (state.error) body = `<p class="git-review-note is-error">${escapeHTML(state.error)}</p>`;
      else if (!state.diff) body = `<p class="git-review-note">No changes in this version of the file.</p>`;
      // Unrelated snapshots and controls stop at the result identity above.
      // Closing clears the body's markup as well as its DOM, so cached raw
      // results do not retain a second, expanded copy of every closed diff.
      else body = reviewDiffHTML(state.diff, file.path) +
        (state.truncated ? `<p class="git-review-note">Diff truncated. Read the rest with Git in a terminal.</p>` : "");
    }
    if (wasOpen && !open) {
      afterHidden(row.body, () => paint(row.body, ""));
    } else {
      paint(row.body, body);
    }
  }

  // Asking for a diff redraws the panel's controls, which redraws this column,
  // which would ask for the diff again. One pass at a time.
  function renderReview() {
    if (!review || review.element.hidden || review.rendering) return;
    review.rendering = true;
    try {
      drawReview();
    } finally {
      review.rendering = false;
    }
  }

  function drawReview() {
    const entries = reviewFiles();
    // Landing on an empty column and having to pick something is a step the
    // reader did not ask for; the first file opens itself once, and after that
    // what is open is whatever they left open.
    if (!seeded && entries.length) {
      seeded = true;
      opened.add(entries[0].path);
    }
    text(review.scope.querySelector("span"), reviewScopes[reviewScope]);
    paint(review.scopeMenu, Object.entries(reviewScopes).map(([value, label]) =>
      `<button type="button" role="menuitemradio" class="git-scope-item" data-scope="${value}" aria-checked="${value === reviewScope}">` +
      `<span>${label}</span>${value === reviewScope ? gitIcon("check") : ""}</button>`).join(""));
    let added = 0, removed = 0, unknown = false;
    for (const file of entries) {
      const stats = reviewStats(file);
      if (stats?.known) { added += stats.added; removed += stats.removed; }
      else unknown = true;
    }
    paint(review.total, entries.length
      ? `<span class="git-line-counts"><b>+${added}</b><i>−${removed}</i>${unknown ? '<span aria-label="Some line counts unavailable">*</span>' : ""}</span>`
      : "");
    const folded = opened.size === 0;
    paint(review.fold, gitIcon(folded ? "unfold" : "fold"));
    review.fold.title = folded ? "Open every diff" : "Close every diff";
    review.fold.setAttribute("aria-label", review.fold.title);
    review.fold.disabled = !entries.length;
    review.wrap.setAttribute("aria-pressed", String(wrapLines));
    review.scroll.classList.toggle("wrap-lines", wrapLines);
    const scrolled = review.scroll.scrollTop;
    const active = document.activeElement?.closest?.(".git-review-toggle")?.dataset.reviewPath;
    const seen = new Set();
    const placement = listPlacement(review.scroll, animateMove);
    let cursor = review.scroll.firstElementChild;
    for (const file of entries) {
      seen.add(file.path);
      let row = review.rows.get(file.path);
      if (!row) {
        const element = document.createElement("article");
        element.className = "git-review-file";
        element.dataset.path = file.path;
        const head = document.createElement("div"), body = document.createElement("div");
        head.className = "git-review-head";
        body.className = "git-review-body";
        element.appendChild(head);
        element.appendChild(body);
        row = { element, head, body };
        review.rows.set(file.path, row);
        review.visibilityDirty = true;
      }
      renderReviewFile(row, file);
      if (row.element !== cursor) { placement.insert(row.element, cursor); review.visibilityDirty = true; }
      cursor = row.element.nextElementSibling;
    }
    placement.finish();
    for (const [path, row] of review.rows) {
      if (seen.has(path)) continue;
      row.element.remove();
      review.rows.delete(path);
      review.visibilityDirty = true;
    }
    if (review.scroll.scrollTop !== scrolled) review.scroll.scrollTop = scrolled;
    if (active && !review.scroll.contains(document.activeElement)) reviewToggle(active)?.focus();
    review.empty.hidden = !!entries.length;
    text(review.empty, repo?.err || (!repo?.git ? "This workspace is not a Git repository."
      : reviewScope === "staged" ? "Nothing is staged yet."
      : reviewScope === "unstaged" ? "Every change is staged."
      : "No changes to review. Edited files appear here."));
    if (reviewFocus) {
      const head = reviewToggle(reviewFocus);
      reviewFocus = "";
      if (head) {
        head.scrollIntoView?.({ block: "nearest" });
        head.focus();
      }
    }
    refreshVisibleDiffs(entries);
  }

  // A path is not a selector — it is full of slashes and dots — so rows are
  // found by reading the attribute back rather than by matching on it.
  function reviewToggle(path) {
    for (const node of review.scroll.querySelectorAll(".git-review-toggle")) {
      if (node.dataset.reviewPath === path) return node;
    }
    return null;
  }

  function update(nextHost, nextSide) {
    if (nextSide) setContext(nextSide);
    if (!nextHost) return;
    if (host !== nextHost || !view || !nextHost.contains(view.panel)) {
      mount(nextHost);
      render();
    }
  }

  function request(action, fields = {}, completion = null) {
    const mutates = !readOnlyActions.has(action);
    if (!(action === "refresh" ? available() : ready()) || (mutates && busy)) return null;
    const requestId = `git-${Date.now()}-${++sequence}`;
    const message = { t: "git", requestId, action, root: repo.root, session: repo.session, ...(mutates && action !== "refresh" ? expectedState() : {}), ...fields };
    const entry = { message, action, key, completion, owner: ["branches", "stashes", "stash-show", "remotes"].includes(action) ? dialog : null, timer: null };
    pending.set(requestId, entry);
    if (mutates) {
      busy = entry;
      setFeedback("");
    }
    if (avatarActions.has(action)) {
      entry.timer = setTimeout(() => rejectRequest(requestId, "Avatar lookup timed out."), 25000);
    } else {
      entry.timer = setTimeout(() => {
        if (pending.has(requestId) && entry.key === key) setFeedback("Git has not responded yet. Wait for the result before retrying.", true);
      }, 120000);
      renderControls();
    }
    try {
      Promise.resolve(send(message)).catch((error) => rejectRequest(requestId, error));
    } catch (error) {
      rejectRequest(requestId, error);
    }
    return requestId;
  }

  function rejectRequest(requestId, error) {
    const entry = pending.get(requestId);
    if (!entry) return;
    clearTimeout(entry.timer);
    pending.delete(requestId);
    if (busy === entry) busy = null;
    if (entry.key !== key) return;
    const result = { ok: false, error: `Could not send the Git request: ${error?.message || error}` };
    if (avatarActions.has(entry.action)) { entry.completion?.(result); return; }
    setFeedback(result.error, true);
    entry.completion?.(result);
    renderControls();
  }

  function handleResult(data) {
    const entry = pending.get(data?.requestId);
    if (!entry || data.action !== entry.action || data.root !== entry.message.root || data.session !== entry.message.session) return;
    clearTimeout(entry.timer);
    pending.delete(data.requestId);
    if (busy === entry) busy = null;
    if (entry.key !== key) return;
    if (avatarActions.has(entry.action)) { entry.completion?.(data); return; }
    let acceptedRepo = false;
    if (data.repo && repositoryKey(data.repo) === key && !olderRevision(data.repo.revision, repo?.revision)) {
      const previous = repo;
      repo = displayStatus(data.repo);
      if (!repo.err) contentRevision = repo.revision || "";
      acceptedRepo = true;
      if (previous?.branch !== repo.branch || previous?.head !== repo.head) { loaded.clear(); diffLoads.clear(); }
    }
    if (data.ok && entry.action === "refresh" && (!data.repo || acceptedRepo)) refreshEpoch++;
    // A diff that failed says so where it was asked for, in the row that is
    // open; repeating it across the panel is noise, and worse once the reader
    // has closed the row and moved on.
    if (!data.ok) { if (!["diff", "hosting", "issues", "pull-requests", "runs", "issue", "pull-request", "comments"].includes(entry.action)) setFeedback(data.error || "Git could not complete the operation.", true); }
    else if (!readOnlyActions.has(entry.action)) {
      const messages = { "stage-hunk": "Hunk staged.", "unstage-hunk": "Hunk unstaged.", stage: "Changes staged.", unstage: "Changes unstaged.", commit: "Commit created.", checkout: "Branch changed.", fetch: "Remote updates fetched.", pull: "Branch updated.", push: "Commits pushed.", publish: "Branch published and upstream configured.", "stash-save": "Changes saved to a stash.", "stash-apply": "Stash applied. The saved copy is still available.", refresh: "Git status refreshed." };
      setFeedback(messages[entry.action] || "Git operation complete.");
    }
    if (data.ok && entry.action === "commit") {
      if (drafts.get(key) === entry.message.text) drafts.delete(key);
      if (view?.input.value === entry.message.text) view.input.value = "";
      if (!dirty()) closeFilePicker(true);
    }
    render(true);
    entry.completion?.(data);
  }

  function commit() {
    if (!view || view.commit.disabled) return;
    request("commit", { text: view.input.value });
  }

  function panelClick(event) {
    const hunk = event.target.closest("[data-hunk-action]");
    if (hunk && !hunk.disabled && filePreview?.patchID && !busy && ready()) {
      view.filePicker.focus({ preventScroll: true });
      request(filePreview.staged ? "unstage-hunk" : "stage-hunk", { path: filePreview.path, text: filePreview.patchID, number: Number(hunk.dataset.hunkAction) });
      return;
    }
    const navigation = event.target.closest("[data-git-section]");
    if (navigation) { selectSection(navigation.dataset.gitSection); return; }
    const link = event.target.closest("[data-git-url]");
    if (link) { visit(link.dataset.gitUrl); return; }
    const commitRow = event.target.closest("[data-history-commit]");
    if (commitRow) return openHistoryCommit(commitRow.dataset.historyCommit);
    const commitFile = event.target.closest("[data-history-file]");
    if (commitFile) return selectHistoryFile(Number(commitFile.dataset.historyFile), true);
    const item = event.target.closest("[data-hosted-number]");
    if (item) { openHostedItem(Number(item.dataset.hostedNumber)); return; }
    const toggle = event.target.closest("[data-group]");
    if (toggle) {
      event.stopPropagation();
      if (collapsed.has(toggle.dataset.group)) collapsed.delete(toggle.dataset.group);
      else collapsed.add(toggle.dataset.group);
      filterFiles();
      return;
    }
    const button = event.target.closest("[data-git-action]");
    if (!button || button.disabled) return;
    event.stopPropagation();
    const action = button.dataset.gitAction;
    if (action === "tools") return openTools(button);
    if (action === "reader-back") {
      readerFocused = false;
      renderReader();
      focusSelectedRow();
      return;
    }
    if (action === "copy-context" || action === "copy-hash") return copyReaderContext(button);
    if (action === "history-files") return closeHistoryDiff();
    if (action === "history-wrap") {
      historyWrapLines = !historyWrapLines;
      renderHistoryReader();
      return;
    }
    if (action === "reader-wrap") {
      fileWrapLines = !fileWrapLines;
      renderReader();
      view.reader.querySelector('[data-git-action="reader-wrap"]')?.focus();
      return;
    }
    if (action === "issue-branch") return branchFromIssue();
    if (action === "more-comments") return loadComments();
    if (action === "repository") return selectSection("repository");
    if (action === "workspace-refresh") return refreshWorkspace();
    if (action === "sort") return openSort(button);
    if (action === "branches") return openBranches(button);
    if (action === "file-history" && filePreview) {
      const file = files().find(item => item.path === filePreview.path);
      return openHistory(file?.originalPath || filePreview.path);
    }
    if (action === "history") return openHistory("");
    if (action === "history-refresh") return loadHistory();
    if (action === "history-retry") return openHistoryCommit(history?.selected?.hash, true, true);
    if (action === "stashes") return openStashes();
    if (action === "push" && !repo.upstream) return openPublish();
    if (action === "pull" || action === "push") return confirmRemote(action);
    if (action === "diff") {
      const row = button.closest(".git-file");
      return openDiff(row.dataset.path, row.dataset.staged === "true");
    }
    // A staging operation disables its button and can move the entire row.
    // Keep keyboard input in the picker while Git updates the list.
    if (view.pickerMode && ["stage", "unstage", "stage-all", "unstage-all", "refresh"].includes(action)) {
      view.filter.focus();
    }
    if (action === "stage" || action === "unstage") {
      return request(action, { path: button.closest(".git-file")?.dataset.path || filePreview?.path });
    }
    if (action === "stage-all" || action === "unstage-all") return request(action.split("-")[0]);
    if (action === "fetch" || action === "refresh") request(action);
  }

  function refreshWorkspace() {
    setFeedback("");
    if (section === "history" && ready()) return loadHistory();
    if (section === "changes" || !ready()) return request("refresh");
    if (section === "repository" || !connection || !connection.supported) return loadConnection();
    return loadHosted(true);
  }

  function hostedState(name = section) {
    if (!hosted.has(name)) hosted.set(name, { items: [], details: new Map(), selected: 0, query: "", state: name === "runs" ? "all" : "open", page: 0, total: 0, hasMore: false, loading: false, loaded: false, error: "", version: 0 });
    return hosted.get(name);
  }

  function selectSection(name) {
    if (!gitSections[name]) return;
    const changed = section !== name;
    closeFilePicker();
    section = name;
    readerFocused = false;
    if (history?.preview) history.preview.showDiff = false;
    setFeedback("");
    renderWorkspace();
    if (changed) animate(view.workbench, [{ opacity: .55 }, { opacity: 1 }], 180);
    view.panel.querySelector(`.git-workspace-nav [data-git-section="${name}"]`)?.scrollIntoView({ block: "nearest", inline: "nearest" });
    if (!["changes", "history"].includes(name) && ready()) {
      if (!connection && !connectionLoading) loadConnection();
      else if (connection?.supported && name !== "repository" && !hostedState().loaded && !hostedState().loading) loadHosted(true);
    }
  }

  function loadConnection() {
    if (!ready() || connectionLoading) return;
    connectionLoading = true;
    connectionError = "";
    const generation = ++hostingGeneration;
    renderWorkspace();
    const id = request("hosting", { remote: selectedRemote }, data => {
      if (generation !== hostingGeneration) return;
      connectionLoading = false;
      connectionError = data.ok ? "" : data.error || "Could not read repository remotes.";
      connection = data.hosting || null;
      renderWorkspace();
      if (connection?.supported && ["issues", "pull-requests", "runs"].includes(section) && !hostedState().loaded) loadHosted(true);
    });
    if (!id) { connectionLoading = false; renderWorkspace(); }
  }

  function loadHosted(reset) {
    if (!ready() || !connection?.supported || !["issues", "pull-requests", "runs"].includes(section)) return;
    const name = section, state = hostedState(), generation = hostingGeneration;
    if (!reset && (state.loading || !state.hasMore)) return;
    const page = reset ? 1 : state.page + 1, version = ++state.version;
    state.loading = true;
    state.error = "";
    if (reset) { state.items = []; state.loaded = false; state.hasMore = false; state.details.clear(); }
    renderHosted();
    const id = request(name, { remote: connection.remote, query: state.query, state: state.state, page }, data => {
      if (generation !== hostingGeneration || version !== state.version) return;
      state.loading = false;
      state.error = data.ok ? "" : data.error || "Could not load GitHub activity.";
      if (data.hosting) connection = { ...connection, authenticated: data.hosting.authenticated };
      if (data.ok) {
        const items = new Map(state.items.map(item => [item.number, item]));
        for (const item of data.hosting?.items || []) items.set(item.number, item);
        state.items = [...items.values()];
        state.total = data.hosting?.total || 0;
        state.hasMore = !!data.hosting?.hasMore;
        state.incomplete = !!data.hosting?.incomplete;
        state.page = page;
        state.loaded = true;
        state.updated = new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
      }
      renderGitTabs();
      if (section === name) renderHosted();
    });
    if (!id) { state.loading = false; renderHosted(); }
  }

  function renderWorkspace() {
    if (!view) return;
    const active = !!repo?.git;
    view.local.hidden = !active || section !== "changes";
    view.history.hidden = !active || section !== "history";
    const historyKey = JSON.stringify([key, repo?.branch, repo?.head, historyPath]);
    if (history?.key !== historyKey) {
      history = { key: historyKey, commits: [], query: "", loaded: false, loading: false, error: "", selected: null, preview: null };
      if (section === "history") readerFocused = false;
      view.history.querySelector(".git-history-filter").value = "";
    }
    view.hosted.hidden = !active || !!repo.err || !["issues", "pull-requests", "runs"].includes(section);
    view.repository.hidden = !active || !!repo.err || section !== "repository";
    view.workbench.classList.toggle("is-repository", section === "repository");
    view.workbench.dataset.section = section;
    const count = repo?.total ?? files().length;
    text(view.fileCount, count > 99 ? "99+" : count);
    view.filePicker.setAttribute("aria-label", count ? `Changed files (${count})` : "Changed files");
    view.workbench.hidden = !active || !!repo.err && !(repo.stale && section === "changes");
    view.panel.querySelector(".git-sync-primary").dataset.gitAction = repo?.behind && !repo?.ahead ? "pull" : "push";
    renderGitTabs();
    if (!view.history.hidden) renderHistory();
    if (!view.hosted.hidden) renderHosted();
    if (!view.repository.hidden) renderRepository();
    if (active && ready() && section === "changes") {
      const selected = files().find(file => file.path === filePreview?.path && (filePreview.staged ? file.staged : hasWorkingChange(file)));
      if (!selected) {
        const first = files().find(file => file.path === filePreview?.path) || workingFiles()[0] || stagedFiles()[0];
        filePreview = null;
        if (first) openDiff(first.path, !hasWorkingChange(first), false);
      } else if (filePreview.revision !== diffRevision() && !filePreview.loading) openDiff(filePreview.path, filePreview.staged, false);
    }
    renderReader();
    if (active && ready() && !["changes", "history"].includes(section) && !connection && !connectionLoading && !connectionError) loadConnection();
  }

  function renderGitTabs() {
    if (!view) return;
    for (const tab of view.panel.querySelectorAll(".git-workspace-nav [data-git-section]")) {
      const name = tab.dataset.gitSection, selected = name === section;
      tab.setAttribute("aria-selected", String(selected));
      tab.tabIndex = selected || section === "repository" && name === "changes" ? 0 : -1;
      const state = hosted.get(name), count = state?.loaded ? state.total : 0;
      const badge = tab.querySelector(".git-nav-count");
      text(badge, count > 99 ? "99+" : count);
      badge.hidden = !count;
    }
  }

  function renderHosted() {
    if (!view || !["issues", "pull-requests", "runs"].includes(section)) return;
    const element = view.hosted, state = hostedState();
    element.setAttribute("aria-labelledby", `git-tab-${section}`);
    element.setAttribute("aria-busy", String(state.loading || connectionLoading));
    const connected = !!connection?.supported;
    element.querySelector(".git-hosted-search").hidden = !connected;
    const create = element.querySelector(".git-new-item");
    create.hidden = !connection?.supported || section === "runs";
    paint(create, gitIcon("plus"));
    create.title = section === "issues" ? "New issue on GitHub" : "New pull request on GitHub";
    create.setAttribute("aria-label", create.title);
    const input = element.querySelector("input"), select = element.querySelector("select");
    const inputKey = `${key}:${hostingGeneration}:${section}`;
    if (view.hostedInputKey !== inputKey) {
      input.value = state.draft ?? state.query;
      view.hostedInputKey = inputKey;
    }
    input.placeholder = section === "runs" ? "Branch name…" : "Search…";
    input.setAttribute("aria-label", section === "runs" ? "Filter CI runs by branch" : `Search ${gitSections[section].toLowerCase()}`);
    const options = section === "runs" ? { all: "All runs", failure: "Failed", success: "Passed", in_progress: "Running", queued: "Queued" } : { open: "Open", closed: "Closed", all: "All states" };
    paint(select, Object.entries(options).map(([value, label]) => `<option value="${value}">${label}</option>`).join(""));
    select.value = state.state;
    const empty = element.querySelector(".git-hosted-empty");
    const list = element.querySelector(".git-hosted-list"), seen = new Set();
    empty.hidden = !!state.items.length;
    list.hidden = element.querySelector(".git-hosted-foot").hidden = !empty.hidden;
    if (!empty.hidden) {
      const icon = sectionIcons[section], name = gitSections[section].toLowerCase();
      const error = connectionError || state.error;
      if (error) paint(empty, workspaceStateHTML(icon, "Could not load this view", error, "workspace-refresh", "Try again"));
      else if (connectionLoading || !connection) paint(empty, workspaceStateHTML(icon, "Connecting to GitHub…"));
      else if (!connected) paint(empty, workspaceStateHTML(icon, "Connect a GitHub repository", `Choose a GitHub remote in Repository settings to see ${name}.`, "repository", "Repository settings"));
      else if (state.loading || !state.loaded) paint(empty, workspaceStateHTML(icon, `Loading ${name}…`));
      else paint(empty, workspaceStateHTML(icon, `No ${name} found`, "Try another search or state."));
    }
    const status = element.querySelector(".git-hosted-status");
    text(status, state.error || (state.loading ? "Loading…" : `${state.items.length} of ${state.total}${state.incomplete ? " · Partial results" : ""}`));
    status.classList.toggle("is-error", !!state.error);
    const placement = listPlacement(list, animateMove);
    let cursor = list.firstElementChild;
    for (const item of state.items) {
      const rowKey = `${section}:${item.number}`;
      seen.add(rowKey);
      let row = view.hostedRows.get(rowKey);
      if (!row) {
        row = document.createElement("button");
        row.type = "button";
        row.className = "git-hosted-item";
        row.dataset.hostedNumber = item.number;
        row.setAttribute("role", "option");
        view.hostedRows.set(rowKey, row);
      }
      const selected = state.selected === item.number;
      row.classList.toggle("is-selected", selected);
      row.setAttribute("aria-selected", String(selected));
      row.tabIndex = selected ? 0 : -1;
      const meta = section === "runs" ? [item.branch, relativeTime(item.updated)] : [`#${item.number}`, item.author, relativeTime(item.updated)];
      row.setAttribute("aria-label", `${item.state.replaceAll("_", " ")}: ${item.title}. ${meta.filter(Boolean).join(", ")}`);
      paint(row, `<span class="git-item-symbol" data-state="${escapeHTML(item.state)}" title="${escapeHTML(item.state)}">${gitIcon(section === "runs" ? item.state === "success" ? "check" : "issue" : sectionIcons[section])}</span><span class="git-item-content"><b>${escapeHTML(item.title)}</b><small>${escapeHTML(meta.filter(Boolean).join(" · "))}</small>${item.labels?.length ? `<span class="git-labels">${item.labels.slice(0, 3).map(label => `<span>${escapeHTML(label)}</span>`).join("")}${item.labels.length > 3 ? `<span>+${item.labels.length - 3}</span>` : ""}</span>` : ""}</span>`);
      if (row !== cursor) placement.insert(row, cursor);
      cursor = row.nextElementSibling;
    }
    placement.finish();
    for (const [rowKey, row] of view.hostedRows) {
      if (!seen.has(rowKey)) { retireListItem(row); view.hostedRows.delete(rowKey); }
    }
    const more = element.querySelector(".git-load-more");
    more.hidden = !state.hasMore;
    more.disabled = state.loading;
    text(more, state.loading ? "Loading…" : state.error ? "Retry" : "Load more");
    if (state.loaded && state.items.length) {
      const selected = state.items.find(item => item.number === state.selected) || state.items[0];
      if (!state.details.has(selected.number)) openHostedItem(selected.number, false);
    }
    renderReader();
  }

  function renderRepository() {
    const state = connectionLoading ? "Reading remotes…" : connectionError || (!connection ? "Open this view to read remotes." : connection.supported ? `${connection.name} · ${connection.authenticated ? "Using existing GitHub credentials" : "Public access"}` : connection.remotes.length ? "GitHub activity needs a github.com remote." : "No remotes configured. Add a remote in your terminal to connect this repository.");
    const compareRef = repo.detached ? repo.head : repo.branch;
    paint(view.repository, `<div class="git-repository-title"><h2>Repository</h2><button type="button" class="git-reader-action" data-git-section="changes" aria-label="Back to changes" title="Back to changes">${gitIcon("back")}<span>Back to changes</span></button></div><div class="git-repository-tools" aria-label="Local Git tools"><button type="button" data-git-action="history">${gitIcon("history")}Commit history</button><button type="button" data-git-action="stashes">${gitIcon("files")}Saved stashes</button><button type="button" data-git-action="branches">${gitIcon("branch")}Switch / create branch</button></div>
      <dl class="git-repository-facts"><dt>Working tree</dt><dd>${escapeHTML(repo.root)}</dd><dt>Branch</dt><dd>${escapeHTML(repo.detached ? "Detached HEAD" : repo.branch || "Unknown")}</dd><dt>Commit</dt><dd>${escapeHTML(repo.head?.slice(0, 12) || "No commits yet")}</dd><dt>Upstream</dt><dd>${escapeHTML(repo.upstream || "Not published")}</dd><dt>Changes</dt><dd>${repo.total || 0} files · ${stagedCount()} staged${repo.conflicts ? ` · ${repo.conflicts} conflicts` : ""}</dd></dl>
      <div class="git-connection-heading"><b>Repository connection</b></div><p class="git-connection-status${connectionError ? " is-error" : ""}">${escapeHTML(state)}</p>
      ${connection?.remotes.length ? `<label class="git-remote-select">Remote for GitHub activity<select aria-label="Remote for GitHub activity">${connection.remotes.map(remote => `<option value="${escapeHTML(remote.name)}"${remote.name === connection.remote ? " selected" : ""}>${escapeHTML(remote.name)}</option>`).join("")}</select></label><div class="git-remotes-list">${connection.remotes.map(remote => `<div><b>${escapeHTML(remote.name)}</b>${remote.url ? `<button type="button" data-git-url="${escapeHTML(remote.url)}" title="Open repository in browser">${escapeHTML(remote.url)} ↗</button>` : '<span>Local or unsupported remote address</span>'}</div>`).join("")}</div>` : ""}
      ${connection?.supported ? `<div class="git-repository-links"><button type="button" data-git-url="${escapeHTML(connection.url)}">Open repository ↗</button><button type="button" data-git-url="${escapeHTML(connection.url)}/releases">Releases ↗</button><button type="button" data-git-url="${escapeHTML(connection.url)}/compare/${encodeURIComponent(compareRef || "")}">Compare ${repo.detached ? "commit" : "branch"} ↗</button></div><p class="git-auth-hint">${connection.authenticated ? "Credentials stay on this computer." : 'For private repositories, use <code>gh auth login</code>, your Git credential manager, or set <code>GH_TOKEN</code> before starting Feather.'}</p>` : ""}`);
    const select = view.repository.querySelector("select");
    if (select) select.onchange = () => {
      selectedRemote = select.value;
      hostingGeneration++;
      connection = null;
      connectionLoading = false;
      hosted.clear();
      loadConnection();
    };
    renderControls();
  }

  function visit(address) {
    try {
      const url = new URL(address);
      if (!["https:", "http:"].includes(url.protocol) || url.username || url.password) return;
      Promise.resolve(openURL(url.href)).catch(error => setFeedback(`Could not open the browser: ${error.message || error}`, true));
    } catch { setFeedback("This repository link is unavailable.", true); }
  }

  function openHostedItem(number, focus = true) {
    if (!connection?.supported) return;
    const name = section, state = hostedState(), item = state.items.find(item => item.number === number);
    if (!item) return;
    state.selected = number;
    if (focus) readerFocused = true;
    for (const row of view.hosted.querySelectorAll("[data-hosted-number]")) {
      const selected = Number(row.dataset.hostedNumber) === number;
      row.classList.toggle("is-selected", selected);
      row.setAttribute("aria-selected", String(selected));
      row.tabIndex = selected ? 0 : -1;
    }
    const cached = state.details.get(number);
    const entry = cached || { value: item, loading: name !== "runs", error: "", comments: [], commentsPage: 0, commentsMore: false };
    if (!cached) state.details.set(number, entry);
    renderReader();
    if (focus && !view.hosted.getClientRects().length) view.reader.querySelector(".git-reader-heading h2")?.focus({ preventScroll: true });
    if (cached || name === "runs") return;
    const generation = hostingGeneration;
    request(name === "issues" ? "issue" : "pull-request", { remote: connection.remote, number }, data => {
      if (generation !== hostingGeneration || state.details.get(number) !== entry) return;
      entry.loading = false;
      entry.error = data.ok ? "" : data.error || "Could not load this item.";
      if (data.ok && data.hosting?.item) entry.value = data.hosting.item;
      if (section === name && state.selected === number) renderReader();
      if (entry.value.comments && data.ok) loadComments(name, number);
    });
  }

  function loadComments(name = section, number = hostedState(name).selected) {
    const state = hostedState(name), entry = state.details.get(number), generation = hostingGeneration;
    if (!entry || entry.commentsLoading || !connection?.supported) return;
    entry.commentsLoading = true;
    entry.commentsError = "";
    if (section === name) renderReader();
    request("comments", { remote: connection.remote, number, page: entry.commentsPage + 1 }, data => {
      if (generation !== hostingGeneration || state.details.get(number) !== entry) return;
      entry.commentsLoading = false;
      entry.commentsError = data.ok ? "" : data.error || "Could not load the discussion.";
      if (data.ok) {
        entry.comments.push(...(data.hosting?.comments || []));
        entry.commentsPage++;
        entry.commentsMore = !!data.hosting?.hasMore;
      }
      if (section === name && state.selected === number) renderReader();
    });
  }

  function branchFromIssue() {
    const state = hostedState(), item = state.details.get(state.selected)?.value;
    if (!item || section !== "issues" || busy) return;
    openBranches(view?.branch);
    if (dialog?.input) {
      dialog.input.value = `issue-${item.number}-${item.title.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "").slice(0, 60)}`;
      renderBranches(dialog);
    }
  }

  async function copyReaderContext(button) {
    const state = hostedState(), item = state.details.get(state.selected)?.value;
    const hash = button.dataset.gitAction === "copy-hash" ? history?.selected?.hash : "";
    const value = hash || (section === "history" ? `${history?.selected?.hash} ${history?.selected?.subject}\n\n${history?.preview?.diff || ""}` : section === "changes" ? `${filePreview?.path}\n\n${filePreview?.diff || ""}` : item ? `${item.title} (#${item.number})\n${item.url}\n\n${item.body || ""}` : "");
    try { await navigator.clipboard.writeText(value); setFeedback(hash ? "Commit hash copied." : "Context copied. Paste it into your agent's prompt."); }
    catch { setFeedback("Could not copy to the clipboard.", true); }
  }

  function renderReader() {
    if (!view) return;
    const hasFile = section === "changes" && !!filePreview && (ready() || repo?.stale);
    if (!hasFile) {
      view.hunks = [];
      if (section !== "changes" || !ready()) closeFilePicker();
    }
    view.workbench.classList.toggle("is-reading", readerFocused);
    view.reader.hidden = section === "repository";
    if (section === "history") { renderHistoryReader(); return; }
    let identity = section, title = "", subtitle = "", content = "", actions = "", kind = "";
    const button = (action, label, icon = "", disabled = false) => `<button type="button" class="git-reader-action${action === "issue-branch" || action === "stage" || action === "unstage" ? " is-primary" : ""}" data-git-action="${action}" title="${label}" aria-label="${label}"${disabled ? " disabled" : ""}>${icon ? gitIcon(icon) : ""}<span>${label}</span></button>`;
    if (section === "changes" && filePreview) {
      const preview = filePreview, file = files().find(file => file.path === preview.path);
      identity += `${preview.path}:${preview.staged}`;
      title = preview.path.split("/").pop();
      subtitle = preview.path.includes("/") ? preview.path.slice(0, preview.path.lastIndexOf("/")) : "";
      actions = `<button type="button" class="git-reader-action is-icon" data-git-action="reader-wrap" aria-label="Wrap lines" title="Wrap lines" aria-pressed="${fileWrapLines}">${gitIcon("wrap")}</button>` + button("file-history", "File history", "history") + button("copy-context", "Copy diff", "copy") + button(preview.staged ? "unstage" : "stage", preview.staged ? "Unstage" : "Stage file", preview.staged ? "minus" : "plus", !!actionReason(preview.staged ? "unstage" : "stage"));
      kind = `<span class="git-reader-file-symbol">${gitIcon("files")}</span><div class="git-reader-file" title="${escapeHTML(preview.path)}"><span class="git-reader-filename">${escapeHTML(title)}</span><div class="git-reader-file-meta"><span class="git-reader-file-dir">${escapeHTML(subtitle ? subtitle + "/" : "Repository root")}</span><span>${preview.staged ? "Staged" : "Unstaged"}</span>${file ? lineStatsHTML(file, preview.staged) : ""}</div></div>`;
      if (preview.diff != null) preview.html ??= reviewDiffHTML(preview.diff, preview.path, preview);
      if (file?.originalPath) {
        const change = fileCode(file, preview.staged) === "C" ? "Copied from" : "Renamed from";
        content = `<p class="git-reader-file-origin">${gitIcon("rename")}<span>${change} <code>${escapeHTML(file.originalPath)}</code></span></p>`;
      }
      content += preview.error ? `<p class="git-reader-error">${escapeHTML(preview.error)}</p>` : preview.diff != null ? `<div class="git-review-body git-inline-diff${fileWrapLines ? " wrap-lines" : ""}">${preview.html}${preview.truncated ? '<p class="git-review-note">Preview truncated.</p>' : ""}</div>` : '<div class="git-reader-loading">Loading changes…</div>';
    } else if (["issues", "pull-requests", "runs"].includes(section)) {
      const state = hostedState(), entry = state.details.get(state.selected), item = entry?.value;
      if (item) {
        identity += item.number;
        title = item.title;
        subtitle = `${item.author} · ${relativeTime(item.updated)}${item.assignees?.length ? ` · Assigned to ${item.assignees.join(", ")}` : ""}`;
        kind = `<span class="git-state-badge" data-state="${escapeHTML(item.state)}">${escapeHTML(item.state.replaceAll("_", " "))}</span><span>${section === "runs" ? "Workflow run" : `#${item.number}`}</span>`;
        if (section === "issues" && item.state === "open") {
          const onBranch = repo.branch?.startsWith(`issue-${item.number}-`);
          actions += button("issue-branch", onBranch ? "On issue branch" : "Create branch", "branch", !!busy || onBranch);
        }
        if (section !== "runs") actions += button("copy-context", "Copy context", "copy");
        const externalLabel = section === "runs" ? "Open workflow logs" : "Open on GitHub";
        actions += `<button type="button" class="git-reader-action" data-git-url="${escapeHTML(item.url)}" title="${externalLabel}" aria-label="${externalLabel}">${gitIcon("external")}<span>${section === "runs" ? "View logs" : "GitHub"}</span></button>`;
        const labels = item.labels?.length ? `<div class="git-labels git-reader-labels">${item.labels.map(label => `<span>${escapeHTML(label)}</span>`).join("")}</div>` : "";
        const branches = item.branch ? `<div class="git-reader-branches">${gitIcon("branch")}<code>${escapeHTML(item.branch)}</code>${item.base ? `<span>→</span><code>${escapeHTML(item.base)}</code><span class="git-reader-change-stats">${item.files} files <b>+${item.added}</b> <i>−${item.removed}</i></span>` : `<code>${escapeHTML(item.commit?.slice(0, 7) || "")}</code>`}</div>` : "";
        const comments = entry.comments.map(comment => `<article class="git-discussion-comment"><header><b>${escapeHTML(comment.author)}</b><time>${escapeHTML(relativeTime(comment.date))}</time></header><div class="git-prose">${markdownHTML(comment.body)}</div></article>`).join("");
        content = labels + branches + (entry.error ? `<p class="git-reader-error">${escapeHTML(entry.error)}</p>` : entry.loading ? '<div class="git-reader-loading">Loading description…</div>' : section === "runs" ? `<div class="git-run-summary"><span class="git-run-status" data-state="${escapeHTML(item.state)}">${gitIcon(item.state === "success" ? "checks" : "issue")}</span><h3>${escapeHTML(item.state.replaceAll("_", " "))}</h3>${item.event ? `<p>Triggered by ${escapeHTML(item.event.replaceAll("_", " "))}</p>` : ""}</div>` : `<div class="git-prose">${markdownHTML(item.body || "No description provided.")}</div>`) + (item.comments ? `<section class="git-discussion"><h3>Discussion <span>${item.comments}</span></h3>${comments}${entry.commentsLoading ? '<p class="git-reader-loading">Loading discussion…</p>' : ""}${entry.commentsMore || entry.commentsError ? `<button type="button" class="git-reader-action" data-git-action="more-comments">${entry.commentsError ? "Retry discussion" : "More comments"}</button>` : ""}${entry.commentsError ? `<p class="git-reader-error">${escapeHTML(entry.commentsError)}</p>` : ""}</section>` : "");
      }
    }
    if (!title) {
      const placeholder = section === "changes"
        ? dirty() ? workspaceStateHTML("files", "Review your changes", "Choose a file to review its diff and stage it.")
          : workspaceStateHTML("checks", "Your working tree is clean")
        : workspaceStateHTML(sectionIcons[section] || "branch", "Select an item");
      paint(view.reader, placeholder);
      return;
    }
    const scroll = view.reader.querySelector(".git-reader-scroll"), scrolled = scroll?.scrollTop || 0, left = scroll?.scrollLeft || 0;
    const focusedHeading = view.reader.querySelector(".git-reader-heading h2") === document.activeElement;
    const changed = paint(view.reader, `<div class="git-reader-toolbar"><button type="button" class="git-reader-back side-icon" data-git-action="reader-back" title="Back to list" aria-label="Back to list">${gitIcon("back")}</button><div class="git-reader-kind">${kind}</div><div class="git-reader-actions">${actions}</div></div><div class="git-reader-scroll" tabindex="0">${section === "changes" ? "" : `<header class="git-reader-heading"><h2 tabindex="-1">${escapeHTML(title)}</h2><p>${escapeHTML(subtitle)}</p></header>`}${content}</div>`);
    if (changed) {
      const next = view.reader.querySelector(".git-reader-scroll");
      if (view.readerIdentity !== identity) animate(next, [{ opacity: .5 }, { opacity: 1 }], 180);
      next.scrollTop = view.readerIdentity === identity ? scrolled : 0;
      next.scrollLeft = view.readerIdentity === identity && !fileWrapLines ? left : 0;
      if (focusedHeading && view.readerIdentity === identity) next.querySelector("h2")?.focus({ preventScroll: true });
      view.hunks = [...next.querySelectorAll("[data-hunk]")];
      view.jumpTop = null;
      if (view.hunks.length) syncHunkPosition();
    }
    view.readerIdentity = identity;
  }

  function openDialog(type, title, body, footer = "", anchor = null) {
    const previousFocus = anchor || dialog?.previousFocus || document.activeElement;
    closeDialog(false);
    const backdrop = document.createElement("div");
    backdrop.className = anchor ? `git-dropdown git-dropdown-${type}` : "git-dialog-backdrop";
    backdrop.dataset.gitUi = "";
    backdrop.innerHTML = `<section class="git-dialog git-dialog-${type}" role="${type === "sort" || type === "tools" ? "menu" : "dialog"}"${anchor ? "" : ' aria-modal="true"'} aria-labelledby="git-dialog-title" tabindex="-1"><div class="git-dialog-head"><h2 id="git-dialog-title">${escapeHTML(title)}</h2><button type="button" class="side-icon git-dialog-close" aria-label="Close dialog">${gitIcon("close")}</button></div><div class="git-dialog-body">${body}</div><p class="git-feedback" role="status" aria-live="polite" hidden></p><div class="git-dialog-foot">${footer}</div></section>`;
    const inert = new Map();
    for (const child of anchor ? [] : document.body.children) {
      inert.set(child, child.inert);
      child.inert = true;
    }
    document.body.appendChild(backdrop);
    dialog = { type, backdrop, element: backdrop.querySelector(".git-dialog"), feedback: backdrop.querySelector(".git-feedback"), previousFocus, inert, anchor };
    if (anchor) {
      backdrop.id = `git-dropdown-${type}`;
      anchor.setAttribute("aria-expanded", "true");
      anchor.setAttribute("aria-controls", backdrop.id);
      dialog.resizeObserver = new ResizeObserver(positionDropdown);
      dialog.resizeObserver.observe(anchor);
      dialog.resizeObserver.observe(backdrop);
      positionDropdown();
    } else onModal(true);
    backdrop.querySelector(".git-dialog-close").addEventListener("click", () => closeDialog());
    backdrop.addEventListener("mousedown", (event) => {
      if (event.target === backdrop) event.preventDefault();
    });
    backdrop.addEventListener("click", (event) => {
      if (event.target === backdrop && !busy) closeDialog();
      event.stopPropagation();
    });
    backdrop.addEventListener("keydown", dialogKeydown);
    if (!anchor) animate(backdrop, [{ opacity: 0 }, { opacity: 1 }], 180);
    animate(dialog.element, [
      { opacity: 0, transform: "translateY(8px) scale(.99)" },
      { opacity: 1, transform: "translateY(0) scale(1)" },
    ], anchor ? 120 : 240);
    dialog.element.focus();
    return dialog;
  }

  function positionDropdown() {
    if (!dialog?.anchor) return;
    const { anchor, backdrop, element } = dialog;
    if (!anchor.isConnected || !anchor.getClientRects().length) { closeDialog(false); return; }
    const box = anchor.getBoundingClientRect(), width = backdrop.offsetWidth;
    const below = window.innerHeight - box.bottom - 14, above = box.top - 14;
    const limit = dialog.type === "branches" || dialog.type === "tools" ? 280 : 120;
    const down = below >= Math.min(limit, element.scrollHeight) || below >= above;
    element.style.maxHeight = `${Math.max(0, Math.min(limit, down ? below : above))}px`;
    backdrop.style.left = `${Math.max(8, Math.min(box.right > window.innerWidth / 2 ? box.right - width : box.left, window.innerWidth - width - 8))}px`;
    backdrop.style.top = `${Math.max(8, down ? box.bottom + 4 : box.top - backdrop.offsetHeight - 4)}px`;
  }

  function closeDialog(restoreFocus = true) {
    if (!dialog) return;
    const old = dialog;
    dialog = null;
    old.resizeObserver?.disconnect();
    if (old.anchor) {
      old.anchor.setAttribute("aria-expanded", "false");
      old.anchor.removeAttribute("aria-controls");
    }
    for (const [id, entry] of pending) {
      if (entry.owner !== old) continue;
      clearTimeout(entry.timer);
      pending.delete(id);
    }
    old.backdrop.inert = true;
    old.backdrop.style.pointerEvents = "none";
    if (restoreFocus) animate(old.backdrop, [
      { opacity: getComputedStyle(old.backdrop).opacity }, { opacity: 0 },
    ], 140, () => old.backdrop.remove());
    else old.backdrop.remove();
    filterFiles();
    for (const [element, wasInert] of old.inert) element.inert = wasInert;
    if (!old.anchor) onModal(false);
    if (restoreFocus) {
      if (old.previousFocus?.isConnected && !old.previousFocus.disabled) old.previousFocus.focus();
      else if (view?.branch.isConnected && !view.branch.disabled) view.branch.focus();
    }
  }

  function dialogKeydown(event) {
    event.stopPropagation();
    if (event.key === "Escape") {
      event.preventDefault();
      closeDialog();
      return;
    }
    if (dialog?.anchor) {
      if (event.key === "Tab") { closeDialog(); return; }
      const items = [...dialog.element.querySelectorAll("[data-git-sort], [data-branch]:not(:disabled), [data-tool]:not(:disabled)")];
      if (["ArrowDown", "ArrowUp"].includes(event.key) || !event.target.matches("input") && ["Home", "End"].includes(event.key)) {
        event.preventDefault();
        const index = items.indexOf(document.activeElement);
        const next = event.key === "Home" ? 0 : event.key === "End" ? items.length - 1 :
          index < 0 ? event.key === "ArrowUp" ? items.length - 1 : 0 :
          (index + (event.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
        items[next]?.focus();
        items[next]?.scrollIntoView({ block: "nearest" });
        return;
      }
    }
    if (event.key !== "Tab" || !dialog) return;
    const focusable = [...dialog.element.querySelectorAll("button, input, textarea, [tabindex]")].filter((element) => !element.disabled && !element.hidden && element.tabIndex !== -1 && !element.closest("[hidden]"));
    if (!focusable.length) {
      event.preventDefault();
      dialog.element.focus();
      return;
    }
    const index = focusable.indexOf(document.activeElement);
    if ((event.shiftKey && index <= 0) || (!event.shiftKey && (index < 0 || index === focusable.length - 1))) {
      event.preventDefault();
      focusable[event.shiftKey ? focusable.length - 1 : 0].focus();
    }
  }

  function syncHunkPosition() {
    const scroll = view.reader.querySelector(".git-reader-scroll");
    if (!scroll || scroll.scrollTop === view.jumpTop) return;
    view.jumpTop = null;
    const top = scroll.getBoundingClientRect().top + 5;
    // Only read a few positions per scroll event, even in a diff with hundreds of hunks.
    let start = 0, end = view.hunks.length;
    while (start < end) {
      const middle = Math.floor((start + end) / 2);
      if (view.hunks[middle].getBoundingClientRect().top <= top) start = middle + 1;
      else end = middle;
    }
    view.hunkIndex = Math.max(0, start - 1);
  }

  function moveHunk(step) {
    const index = Math.max(0, Math.min(view.hunks.length - 1, view.hunkIndex + step));
    const node = view.hunks[index];
    if (!node) return;
    closeFilePicker();
    const scroll = view.reader.querySelector(".git-reader-scroll");
    scroll.scrollTop += node.getBoundingClientRect().top - scroll.getBoundingClientRect().top;
    view.jumpTop = scroll.scrollTop;
    view.hunkIndex = index;
  }

  function openDiff(path, staged, focus = true) {
    if (!ready()) return;
    const previous = filePreview?.path === path && filePreview.staged === staged ? filePreview : null;
    const current = { ...previous, path, staged, revision: diffRevision(), loading: true, diff: previous?.diff ?? null, error: "" };
    filePreview = current;
    if (focus) readerFocused = true;
    filterFiles();
    renderReader();
    request("diff", { path, staged }, data => {
      if (filePreview !== current) return;
      current.loading = false;
      current.error = data.ok ? "" : data.error || "Could not read this diff.";
      if (data.ok) {
        if (current.diff !== data.diff || current.patchID !== data.patchID) current.html = null;
        current.diff = data.diff;
        current.patchID = data.patchID;
        current.truncated = data.truncated;
      }
      renderReader();
    });
  }

  function openTools(anchor) {
    if (dialog?.type === "tools") { closeDialog(); return; }
    const tools = [["workspace-refresh", "Refresh Git view", "refresh"], ["fetch", "Fetch remote updates", "refresh"], ["pull", "Pull updates", "down"], ["stashes", "Saved stashes", "files"], ["repository", "Repository & remotes", "branch"], ["issues", "Issues", "issue"], ["pull-requests", "Pull requests", "pull"], ["runs", "Checks", "checks"]];
    const current = openDialog("tools", "Repository actions", tools.map(([action, label, icon]) => `<button type="button" class="menu-action" role="menuitem" data-tool="${action}"${actionReason(action) ? " disabled" : ""}>${gitIcon(icon)}<span>${label}</span></button>`).join(""), "", anchor);
    current.element.addEventListener("click", event => {
      const action = event.target.closest("[data-tool]")?.dataset.tool;
      if (!action) return;
      closeDialog();
      if (action === "workspace-refresh") refreshWorkspace();
      else if (["repository", "issues", "pull-requests", "runs"].includes(action)) selectSection(action);
      else if (action === "stashes") openStashes();
      else if (action === "pull") confirmRemote(action);
      else request(action);
    });
  }

  function openSort(anchor) {
    if (dialog?.type === "sort" && dialog.anchor === anchor) { closeDialog(); return; }
    const current = openDialog("sort", "Sort changed files", Object.entries(sortLabels).map(([value, label]) =>
      `<button type="button" class="menu-action git-sort-option" role="menuitemradio" aria-checked="${sort === value}" data-git-sort="${value}">${gitIcon(sort === value ? "check" : "")}<span>${label}</span></button>`).join(""), "", anchor);
    current.element.addEventListener("click", event => {
      const option = event.target.closest("[data-git-sort]");
      if (!option) return;
      sort = option.dataset.gitSort;
      text(anchor.querySelector("span"), sortLabels[sort]);
      anchor.setAttribute("aria-label", `Sort changed files: ${sortLabels[sort]}`);
      closeDialog();
      render();
    });
    current.element.querySelector('[aria-checked="true"]')?.focus();
  }

  function openBranches(anchor = document.querySelector("[data-app-git]") || view?.branch) {
    if (dialog?.type === "branches" && dialog.anchor === anchor) { closeDialog(); return; }
    if (!ready() || busy || !anchor?.getClientRects().length) return;
    setFeedback("");
    const current = openDialog("branches", "Switch branch",
      `<form class="git-branch-form"><div class="git-branch-create git-branch-search">${gitIcon("search")}<input id="git-branch-name" class="git-branch-input" type="search" aria-label="Find or create a branch" placeholder="Find branch…" autocomplete="off" spellcheck="false" maxlength="240"><button type="submit" class="git-create-branch" data-git-mutation hidden>Create</button></div></form><p class="git-branch-note" role="status">Loading branches…</p><div class="git-branch-list" aria-label="Branches"></div>`, "", anchor);
    current.input = current.element.querySelector(".git-branch-input");
    current.list = current.element.querySelector(".git-branch-list");
    current.note = current.element.querySelector(".git-branch-note");
    current.branches = [];
    current.input.addEventListener("input", () => renderBranches(current));
    current.element.querySelector(".git-branch-form").addEventListener("submit", (event) => {
      event.preventDefault();
      const name = current.input.value.trim();
      if (!name || busy || !current.loaded || current.failed || name === repo.branch) return;
      checkoutBranch(name, !current.branches.some(branch => branch.name === name));
    });
    current.list.addEventListener("click", (event) => {
      const button = event.target.closest("[data-branch]");
      if (button && !button.disabled) checkoutBranch(button.dataset.branch, false);
    });
    request("branches", {}, (data) => {
      if (dialog !== current) return;
      current.loaded = true;
      if (data.ok) current.branches = data.branches || [];
      current.failed = !data.ok;
      renderBranches(current);
    });
    current.input.focus();
  }

  function renderBranches(current) {
    if (dialog !== current) return;
    const query = current.input.value.trim().toLowerCase();
    const shown = current.branches.filter((branch) => branch.name.toLowerCase().includes(query));
    paint(current.list, shown.map((branch) => {
      const selected = !repo.detached && !branch.remote && branch.name === repo.branch;
      return `<button type="button" class="git-branch-item${selected ? " is-current" : ""}" data-branch="${escapeHTML(branch.name)}" title="${escapeHTML(branch.name)}" aria-label="${escapeHTML(branch.name)}${selected ? ", current branch" : branch.remote ? ", remote branch" : ""}" data-git-mutation${selected || busy || !ready() ? " disabled" : ""}><span>${gitIcon(selected ? "check" : "")}<span class="git-branch-name">${escapeHTML(branch.name)}</span></span></button>`;
    }).join(""));
    text(current.note, current.failed ? "Could not load branches." : !current.loaded ? "Loading branches…" : shown.length ? `${shown.length} branch${shown.length === 1 ? "" : "es"}` : "No matching branches.");
    current.note.hidden = current.loaded && !current.failed && shown.length > 0;
    current.input.disabled = !!busy;
    current.element.querySelector(".git-create-branch").hidden = !query || !current.loaded || current.failed || current.branches.some(branch => branch.name.toLowerCase() === query);
    current.element.querySelector(".git-create-branch").disabled = !!busy || !current.input.value.trim();
  }

  function checkoutBranch(name, create) {
    const current = dialog;
    request("checkout", { text: name, create }, data => {
      if (data.ok && dialog === current) closeDialog();
    });
  }

  function focusSelectedRow() {
    const row = section === "history" ? view.history.querySelector('.git-history-item[aria-pressed="true"]') || view.history.querySelector(".git-history-filter") :
      section === "changes" ? view.panel.querySelector('.git-file.is-selected:not([inert]) .git-file-open') : view.hosted.querySelector('.git-hosted-item.is-selected:not([inert])');
    row?.focus();
  }

  function openHistory(path) {
    historyPath = path;
    selectSection("history");
    view.history.querySelector(".git-history-filter").focus();
  }

  function loadHistory() {
    if (!ready() || !history || history.loading) return;
    const current = history;
    const cacheKey = `${selectedRemote}:${current.selected?.hash}`;
    if (historyAvatars.get(cacheKey) === "") historyAvatars.delete(cacheKey);
    current.avatarRemote = null;
    current.loading = true;
    current.error = "";
    renderHistory();
    request("history", { path: historyPath }, data => {
      if (history !== current) return;
      current.loading = false;
      current.loaded = true;
      current.error = data.ok ? "" : data.error || "Could not load commit history.";
      if (data.ok) {
        current.commits = data.commits || [];
        current.truncated = data.truncated;
        current.selected = current.commits.find(commit => commit.hash === current.selected?.hash) || null;
        if (!current.selected) {
          current.preview = null;
          readerFocused = false;
        }
      }
      renderHistory();
      if (data.ok && !current.selected && current.commits.length) openHistoryCommit(current.commits[0].hash, false);
      if (section === "history") renderReader();
    });
  }

  function renderHistoryAvatars() {
    if (section !== "history" || !history || !view) return;
    const remote = selectedRemote;
    for (const image of view.panel.querySelectorAll(".git-commit-avatar img")) {
      const url = historyAvatars.get(`${remote}:${image.dataset.avatarHash}`) || image.dataset.avatarFallback || null;
      if (image.getAttribute("src") === url) continue;
      image.classList.remove("is-loaded");
      if (url) image.src = url;
      else image.removeAttribute("src");
    }
    if (!ready() || history.loading || avatarLookup || connection?.supported === false) return;
    const batch = history.avatarRemote !== remote;
    const commit = batch ? history.commits[0] : history.selected;
    if (!commit) return;
    const cacheKey = `${remote}:${commit.hash}`;
    if (!batch && (historyAvatars.has(cacheKey) || commit.avatarUrl)) return;
    if (batch) history.avatarRemote = remote;
    const lookup = {};
    avatarLookup = lookup;
    const id = request(batch ? "history-avatars" : "commit-avatar", {
      text: commit.hash, remote, ...(batch && historyPath ? { path: historyPath } : {}),
    }, data => {
      if (avatarLookup !== lookup) return;
      avatarLookup = null;
      if (batch) {
        for (const [hash, url] of Object.entries(data.avatarUrls || {})) historyAvatars.set(`${remote}:${hash}`, url);
      } else {
        historyAvatars.set(cacheKey, data.ok ? data.avatarUrl || "" : "");
      }
      renderHistoryAvatars();
    });
    if (!id) avatarLookup = null;
  }

  function renderHistory() {
    if (!view || section !== "history" || !history) return;
    const scope = view.history.querySelector(".git-history-scope");
    scope.hidden = !historyPath;
    text(scope.querySelector("span"), historyPath);
    scope.title = historyPath;
    if (!history.loaded && !history.loading && ready()) { loadHistory(); return; }
    const query = history.query.trim().toLowerCase();
    const commits = history.commits.filter(commit => [commit.subject, commit.author, commit.hash, commit.refs].some(value => value?.toLowerCase().includes(query)));
    const list = view.history.querySelector(".git-history-list");
    const focused = list.contains(document.activeElement) ? document.activeElement.dataset.historyCommit : null;
    let empty = "";
    if (!commits.length) {
      if (history.loading) empty = workspaceStateHTML("history", "Loading history…");
      else if (history.error) empty = workspaceStateHTML("history", "History unavailable", history.error, "history-refresh", "Try again");
      else empty = workspaceStateHTML("history", query ? "No matching commits" : historyPath ? "No commits for this file" : "No commits yet");
    }
    const changed = paint(list, empty || commits.map(commit => `<button type="button" class="git-history-item" data-history-commit="${escapeHTML(commit.hash)}" aria-pressed="false" title="${escapeHTML(commit.subject || "Untitled commit")}">
      <b>${escapeHTML(commit.subject || "Untitled commit")}</b>
      <small><span class="git-history-author">${commitAvatarHTML(commit, true)}<span>${escapeHTML(commit.author || "Unknown author")}</span></span><code>${escapeHTML(commit.short)}</code><time datetime="${escapeHTML(commit.date)}" title="${escapeHTML(commit.date)}">${escapeHTML(relativeTime(commit.date))}</time></small>
      ${commitRefsHTML(commit.refs, 1)}
    </button>`).join(""));
    const selected = list.querySelector('[aria-pressed="true"]');
    const current = [...list.children].find(row => row.dataset.historyCommit === history.selected?.hash);
    if (selected !== current) {
      selected?.setAttribute("aria-pressed", "false");
      current?.setAttribute("aria-pressed", "true");
    }
    if (changed && focused) [...list.children].find(row => row.dataset.historyCommit === focused)?.focus();
    renderHistoryAvatars();
    view.history.setAttribute("aria-busy", String(history.loading));
    view.history.querySelector('[data-git-action="history-refresh"]').disabled = history.loading || !ready();
    const note = view.history.querySelector(".git-history-note");
    text(note, !commits.length ? "" : history.loading ? "Loading history…" : history.error || (history.truncated ? "Showing the latest 100 commits." : ""));
    note.hidden = !note.textContent;
  }

  function renderHistoryReader() {
    const commit = history?.selected, preview = history?.preview;
    const file = preview?.files?.[preview.index];
    view.workbench.classList.toggle("is-showing-diff", Boolean(file && preview.showDiff));
    if (!commit) {
      const message = history?.loading ? "Loading history…" : history?.error ? "History unavailable" : history?.commits.length ? "Select a commit" : historyPath ? "No commits for this file" : "No commits yet";
      paint(view.reader, workspaceStateHTML("history", message));
      return;
    }

    paint(view.reader, `<article class="git-commit-reader">
      <header class="git-commit-header" tabindex="0"><div class="git-commit-summary"></div><p class="git-commit-description" hidden></p><p class="git-commit-notice" hidden>Preview truncated. More changes may be available in Git.</p></header>
      <div class="git-commit-state" role="status" hidden></div>
      <div class="git-commit-workspace" hidden>
        <section class="git-commit-files" aria-label="Changed files"><div class="git-commit-files-heading">Changed files <span></span></div><div class="git-commit-file-list"></div></section>
        <section class="git-commit-preview" aria-label="Selected file diff">
          <div class="git-commit-diff-toolbar"><button type="button" class="git-reader-action git-commit-files-back" data-git-action="history-files" aria-label="Back to changed files">${gitIcon("back")}Files</button><div class="git-commit-diff-path"></div><span class="git-commit-diff-counts"></span><button type="button" class="git-reader-action is-icon" data-git-action="history-wrap" title="Wrap lines" aria-label="Wrap lines">${gitIcon("wrap")}</button></div>
          <div class="git-commit-diff git-review-scroll git-review-body" tabindex="0" aria-label="File diff"></div>
        </section>
      </div>
    </article>`);
    const query = selector => view.reader.querySelector(selector);
    const subject = escapeHTML(commit.subject || "Untitled commit");
    const author = commit.author.trim() || "Unknown author";
    const date = new Date(commit.date).toLocaleString([], { dateStyle: "medium", timeStyle: "short" });
    paint(query(".git-commit-summary"), `<div class="git-commit-heading">
      <button type="button" class="git-reader-back side-icon" data-git-action="reader-back" title="Back to commits" aria-label="Back to commits">${gitIcon("back")}</button>
      <h2 class="git-commit-title" tabindex="-1" title="${subject}">${subject}</h2>
    </div><div class="git-commit-meta">${commitAvatarHTML(commit)}<b>${escapeHTML(author)}</b><time datetime="${escapeHTML(commit.date)}">${escapeHTML(date)}</time></div>
    <div class="git-commit-actions">
        <button type="button" class="git-reader-action git-commit-sha" data-git-action="copy-hash" title="Copy ${escapeHTML(commit.hash)}" aria-label="Copy commit hash"><code>${escapeHTML(commit.short)}</code>${gitIcon("copy")}</button>
        <button type="button" class="git-reader-action git-commit-copy" data-git-action="copy-context" title="Copy commit" aria-label="Copy commit">${gitIcon("copy")}<span>Copy commit</span></button>
    </div>${commitRefsHTML(commit.refs)}`);
    renderHistoryAvatars();
    const description = query(".git-commit-description");
    text(description, preview?.message);
    description.hidden = !preview?.message;
    query(".git-commit-notice").hidden = !preview?.truncated;

    const state = query(".git-commit-state");
    state.hidden = !!file;
    query(".git-commit-workspace").hidden = !file;
    if (!file) {
      paint(state, preview?.error ? `<p class="git-reader-error">${escapeHTML(preview.error)}</p><button type="button" class="git-reader-action" data-git-action="history-retry">Retry</button>` :
        preview?.loading ? '<p class="git-reader-loading">Loading commit…</p>' :
        `${gitIcon("files")}<p>${preview?.truncated ? "File patches are outside this preview." : "No file changes in this commit."}</p>`);
      return;
    }

    const { files, index } = preview;
    const list = query(".git-commit-file-list");
    text(query(".git-commit-files-heading span"), files.length);
    paint(list, files.map(({ path, code }, at) => {
      const name = path.split("/").pop(), dir = path.slice(0, -name.length);
      return `<button type="button" class="git-commit-file-row" data-history-file="${at}" aria-pressed="false" tabindex="-1" title="${escapeHTML(path)}">
        ${commitFileStatusHTML(code)}
        <span class="git-commit-file-name"><b>${escapeHTML(name)}</b>${dir ? `<small><bdi dir="ltr">${escapeHTML(dir)}</bdi></small>` : ""}</span>
        <span class="git-commit-file-open">${gitIcon("down")}</span>
      </button>`;
    }).join(""));
    const selected = list.querySelector('[aria-pressed="true"]'), next = list.children[index];
    if (selected !== next) {
      if (selected) { selected.setAttribute("aria-pressed", "false"); selected.tabIndex = -1; }
      next.setAttribute("aria-pressed", "true");
      next.tabIndex = 0;
    }
    const path = escapeHTML(file.path);
    paint(query(".git-commit-diff-path"), `${commitFileStatusHTML(file.code)}<span class="git-commit-diff-filename" title="${path}">${path}</span>`);
    paint(query(".git-commit-diff-counts"), lineStatsHTML(null, false, file.stats));
    query('[data-git-action="history-wrap"]').setAttribute("aria-pressed", String(historyWrapLines));
    const diff = query(".git-commit-diff");
    diff.classList.toggle("wrap-lines", historyWrapLines);
    file.html ??= reviewDiffHTML(file.patch, file.path, {});
    paint(diff, file.html);
    const identity = `${commit.hash}:${index}`;
    if (diff.dataset.file !== identity) {
      diff.dataset.file = identity;
      diff.scrollTop = diff.scrollLeft = 0;
    }
  }

  function selectHistoryFile(index, open = false) {
    const preview = history?.preview;
    if (section !== "history" || !preview?.files?.[index]) return;
    const opening = open && !view.reader.querySelector(".git-commit-preview").getClientRects().length;
    if (!opening && index === preview.index) return;
    if (opening) preview.showDiff = true;
    preview.index = index;
    renderHistoryReader();
    if (opening) view.reader.querySelector(".git-commit-diff").focus();
  }

  function closeHistoryDiff() {
    if (section !== "history" || !view.reader.querySelector(".git-commit-files-back")?.getClientRects().length) return false;
    history.preview.showDiff = false;
    renderHistoryReader();
    view.reader.querySelector('.git-commit-file-row[aria-pressed="true"]')?.focus();
    return true;
  }

  function openHistoryCommit(hash, focus = true, retry = false) {
    const current = history, commit = current?.commits.find(item => item.hash === hash);
    if (!commit || !ready()) return;
    if (focus) readerFocused = true;
    const changedCommit = current.selected?.hash !== hash;
    const needsPreview = retry || changedCommit;
    current.selected = commit;
    if (needsPreview) {
      current.preview = { loading: true, diff: "", error: "", index: 0 };
      renderHistory();
    } else if (focus && current.preview) {
      current.preview.showDiff = false;
    }
    renderReader();
    if (changedCommit) view.reader.querySelector(".git-commit-header").scrollTop = 0;
    if (focus && !view.history.getClientRects().length) view.reader.querySelector(".git-commit-title")?.focus({ preventScroll: true });
    if (!needsPreview) return;
    const preview = current.preview;
    request("commit-show", { text: hash }, data => {
      if (history !== current || current.preview !== preview) return;
      preview.loading = false;
      preview.error = data.ok ? "" : data.error || "Could not read this commit.";
      preview.diff = data.diff || "";
      preview.truncated = data.truncated;
      if (data.ok) {
        Object.assign(preview, parseCommitDiff(preview.diff));
        preview.index = Math.max(0, preview.files.findIndex(file => file.path === historyPath));
      }
      if (section === "history") renderReader();
    });
  }

  function openStashes() {
    if (!ready() || busy) return;
    setFeedback("");
    const current = openDialog("stashes", "Saved stashes",
      `<form class="git-stash-form"><label for="git-stash-message">Save current changes, including untracked files</label><div class="git-stash-create"><input id="git-stash-message" class="git-branch-input" maxlength="4096" placeholder="Optional stash message" aria-label="Stash message"><button type="submit" class="git-stash-save" data-git-mutation>Save stash</button></div><p class="git-stash-save-note"></p></form><p class="git-stash-note" role="status">Loading stashes…</p><div class="git-stash-list"></div><div class="git-review-body git-stash-preview" hidden></div>`);
    const list = current.element.querySelector(".git-stash-list");
    const note = current.element.querySelector(".git-stash-note");
    const preview = current.element.querySelector(".git-stash-preview");
    const save = current.element.querySelector(".git-stash-save");
    const saveReason = actionReason("stash-save");
    save.disabled = !!saveReason;
    text(current.element.querySelector(".git-stash-save-note"), saveReason || "Saved changes are removed from the worktree. Ignored files stay in place.");
    current.element.querySelector(".git-stash-form").addEventListener("submit", event => {
      event.preventDefault();
      if (actionReason("stash-save")) return;
      const message = current.element.querySelector("#git-stash-message").value.trim();
      showConfirmation("Save changes to a stash?", "Save all staged, unstaged and untracked changes, then leave a clean worktree. Ignored files are not included.", "Save stash", "stash-save", { text: message });
    });
    list.addEventListener("click", event => {
      const button = event.target.closest("[data-stash-hash]");
      if (!button || button.disabled) return;
      if (button.dataset.stashAction === "apply") {
        return showConfirmation("Apply saved stash?", "Restore this stash, including which changes were staged. The saved copy is kept. Conflicts, if any, remain available to resolve in your worktree.", "Apply stash", "stash-apply", { text: button.dataset.stashHash });
      }
      current.selected = button.dataset.stashHash;
      preview.hidden = false; text(preview, "Loading saved changes…");
      request("stash-show", { text: current.selected }, data => {
        if (dialog !== current || current.selected !== button.dataset.stashHash) return;
        paint(preview, data.ok ? reviewDiffHTML(data.diff) + (data.truncated ? '<p class="git-review-note">Preview truncated.</p>' : "") : `<p class="git-review-note is-error">${escapeHTML(data.error)}</p>`);
      });
    });
    request("stashes", {}, data => {
      if (dialog !== current) return;
      const stashes = data.stashes || [];
      text(note, !data.ok ? "Could not load saved stashes." : stashes.length ? "Apply restores changes and keeps the saved copy." : "No saved stashes.");
      const reason = actionReason("stash-apply");
      paint(list, stashes.map(stash => `<div class="git-stash-item"><button type="button" class="git-stash-open" data-stash-hash="${escapeHTML(stash.hash)}" data-stash-action="show"><b>${escapeHTML(stash.message)}</b><small>${escapeHTML(stash.ref)} · ${escapeHTML(stash.date.slice(0, 10))}</small></button><button type="button" data-git-mutation data-stash-hash="${escapeHTML(stash.hash)}" data-stash-action="apply" title="${escapeHTML(reason || "Apply and keep this stash")}"${reason ? " disabled" : ""}>Apply</button></div>`).join(""));
    });
  }

  function openPublish() {
    if (!ready() || busy || actionReason("publish")) return;
    setFeedback("");
    const current = openDialog("publish", "Publish branch",
      `<p>Publish “${escapeHTML(repo.branch)}” and use that remote branch as its upstream.</p><label for="git-publish-remote">Remote</label><select id="git-publish-remote" aria-label="Publish remote" disabled></select><p class="git-publish-note" role="status">Loading remotes…</p>`,
      `<button type="button" class="git-publish-cancel">Cancel</button><button type="button" class="git-publish-submit" disabled>Review publish</button>`);
    const select = current.element.querySelector("#git-publish-remote");
    const submit = current.element.querySelector(".git-publish-submit");
    current.element.querySelector(".git-publish-cancel").addEventListener("click", () => closeDialog());
    submit.addEventListener("click", () => {
      if (submit.disabled) return;
      showConfirmation("Publish branch?", `Push “${repo.branch}” to “${select.value}/${repo.branch}” and set it as the upstream. An existing remote branch will only accept a fast-forward update.`, "Publish branch", "publish", { remote: select.value });
    });
    request("remotes", {}, data => {
      if (dialog !== current) return;
      const remotes = data.remotes || [];
      paint(select, remotes.map(remote => `<option value="${escapeHTML(remote)}">${escapeHTML(remote)}</option>`).join(""));
      select.disabled = submit.disabled = !data.ok || !remotes.length;
      if (remotes.length) select.value = remotes.includes("origin") ? "origin" : remotes[0];
      text(current.element.querySelector(".git-publish-note"), !data.ok ? "Could not load remotes." : remotes.length ? "The next step shows the destination before publishing." : "No Git remotes configured. Add a remote in your terminal first.");
    });
  }

  function confirmRemote(action) {
    if (actionReason(action)) return;
    if (action === "push") showConfirmation("Push commits", `Push “${repo.branch}” to “${repo.upstream}”? This updates the remote branch. Force push is never used.`, "Push commits", "push");
    else showConfirmation("Pull updates", `Update “${repo.branch}” from “${repo.upstream}”? Only a fast-forward update is allowed; no merge commit or automatic stash will be created.`, "Pull updates", "pull");
  }

  function showConfirmation(title, message, label, action, fields = {}) {
    const current = openDialog("confirm", title, `<p class="git-confirm">${escapeHTML(message)}</p><p class="git-confirm-repo">${escapeHTML(repo.root)}</p>`, `<button type="button" class="git-confirm-cancel">Cancel</button><button type="button" class="git-confirm-submit" data-git-mutation>${escapeHTML(label)}</button>`);
    Object.assign(current, expectedState());
    current.confirmButton = current.element.querySelector(".git-confirm-submit");
    const cancel = current.element.querySelector(".git-confirm-cancel");
    cancel.addEventListener("click", () => closeDialog());
    current.confirmButton.addEventListener("click", () => {
      if (current.confirmButton.disabled) return;
      if (!confirmationCurrent(current)) {
        setFeedback("The branch changed or has new commits. Close this dialog and review the operation again.", true);
        return;
      }
      const reason = actionReason(action);
      if (reason) return setFeedback(reason, true);
      request(action, { ...fields, expectedBranch: current.expectedBranch, expectedUpstream: current.expectedUpstream, expectedHead: current.expectedHead }, (data) => {
        if (data.ok && dialog === current) closeDialog();
      });
    });
    renderControls();
    cancel.focus();
  }

  function focus() {
    if (!view) return;
    view.panel.scrollIntoView({ block: "nearest", behavior: "auto" });
    if (view.filePicker.getClientRects().length) { openFilePicker(); return; }
    const target = section === "history" ? view.history.querySelector("input") : section === "changes" && !view.input.disabled && !view.form.hidden ? view.input : !view.hosted.hidden ? view.hosted.querySelector("input") : view.branch;
    target.focus();
  }

  function destroy() {
    clearTimeout(feedbackTimer);
    clearTimeout(pickerHoverTimer);
    window.removeEventListener("pointerdown", outsideScope);
    view?.pickerObserver.disconnect();
    window.removeEventListener("resize", positionDropdown);
    document.removeEventListener("scroll", positionDropdown, true);
    closeDialog(false);
    for (const entry of pending.values()) clearTimeout(entry.timer);
    pending.clear();
    drafts.clear();
    loaded.clear();
    diffLoads.clear();
    activeDiffs.clear();
    opened.clear();
    view?.panel.remove();
    review?.element.remove();
    review?.resizeObserver.disconnect();
    review = null;
    view = null;
    host = null;
  }

  return { update, setContext, handleResult, openBranches, focus, destroy };
}
