const escapeHTML = (value) => String(value ?? "").replace(/[&<>"']/g, (character) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[character]);

const iconPaths = {
  branch: '<circle cx="5" cy="3.5" r="1.5"/><circle cx="5" cy="12.5" r="1.5"/><circle cx="12" cy="3.5" r="1.5"/><path d="M5 5v6m7-6c0 4-7 2-7 6"/>',
  refresh: '<path d="M13 7a5 5 0 1 0-1.3 4.4M13 3v4H9"/>',
  plus: '<path d="M8 3v10M3 8h10"/>',
  minus: '<path d="M3 8h10"/>',
  close: '<path d="m4 4 8 8m0-8-8 8"/>',
  check: '<path d="m3 8 3 3 7-7"/>',
  down: '<path d="m5 6 3 3 3-3"/>',
  search: '<circle cx="6.5" cy="6.5" r="4"/><path d="m10 10 3.5 3.5"/>',
  fold: '<path d="M2.5 8h11M6 4.5 8 2.5l2 2M6 11.5l2 2 2-2"/>',
  unfold: '<path d="M2.5 8h11M6 4 8 2l2 2M6 12l2 2 2-2"/>',
  wrap: '<path d="M3 4.5h10M3 11.5h2M3 8h7.5a1.75 1.75 0 0 1 0 3.5H7.5m0 0 1.75-1.75M7.5 11.5l1.75 1.75"/>',
};

function gitIcon(name) {
  return `<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${iconPaths[name] || ""}</svg>`;
}

function repositoryKey(repo) {
  return repo?.git ? JSON.stringify([repo.root || "", repo.session || ""]) : "";
}

function hasWorkingChange(file) {
  return file.unstaged === true || (file.unstaged == null && !file.staged);
}

const importanceHint = "Project role: conflicts, entry points and core, application code, configuration, styles, tests, documentation, other assets, generated and vendor files. Paths break ties.";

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
function reviewDiffHTML(diff, path = "") {
  const rows = [];
  const metadata = [];
  let oldLine = null;
  let newLine = null;
  for (const line of String(diff || "").split("\n")) {
    const hunk = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line);
    if (hunk) {
      const start = Number(hunk[2]);
      const skipped = start - (newLine == null ? 1 : newLine);
      if (skipped > 0) rows.push(`<div class="git-diff-gap">${skipped} unmodified line${skipped === 1 ? "" : "s"}</div>`);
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
  return notes + rows.join("") || `<p class="git-review-note">This change contains no text lines. Inspect its file metadata with Git.</p>`;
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

// The three answers to "which changes am I reading?". Git has more, but every
// one of these is a state the panel can already act on.
const reviewScopes = { uncommitted: "Uncommitted", unstaged: "Unstaged", staged: "Staged" };

export function createGitPanel({ send, animate = (_node, _frames, _duration, done) => done?.() }) {
  let repo = null;
  let side = null;
  let key = "";
  let host = null;
  let view = null;
  let dialog = null;
  let sequence = 0;
  let busy = null;
  let feedback = null;
  let filter = "";
  let sort = "priority";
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
  const enterFrames = [{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }];
  const outsideScope = (event) => {
    if (review?.scopeOpen && !review.scopeWrap.contains(event.target)) setScopeOpen(false);
  };
  window.addEventListener("pointerdown", outsideScope);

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
    feedback = message ? { message, bad } : null;
    renderFeedback();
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
    host = nextHost;
    host.innerHTML = `<section class="git-panel" data-git-ui aria-label="Git changes">
      <div class="git-heading"><span class="section-label">Working changes</span><span class="git-total"></span><span class="git-summary"></span><select class="git-sort" aria-label="Sort changed files" title="${importanceHint}"><option value="priority">Project priority</option><option value="path">File path</option><option value="status">Change type</option></select><button type="button" class="git-refresh side-icon" data-git-action="refresh" title="Refresh Git status" aria-label="Refresh Git status">${gitIcon("refresh")}</button></div>
      <p class="git-empty"></p>
      <div class="git-repo">
        <div class="git-repo-toolbar"><div class="git-repo-head"><span class="git-repo-name"></span><button type="button" class="git-branch" data-git-action="branches" aria-haspopup="dialog">${gitIcon("branch")}<span></span>${gitIcon("down")}</button></div><div class="git-actions" role="group" aria-label="Repository actions"><button type="button" data-git-action="fetch">Fetch</button><button type="button" data-git-action="pull">Pull</button><button type="button" data-git-action="push">Push</button><button type="button" data-git-action="history">History</button><button type="button" data-git-action="stashes">Stashes</button></div></div>
        <div class="git-repo-meta"></div>
        <label class="git-search-field">${gitIcon("search")}<input class="git-filter" type="search" placeholder="Search changed files…" aria-label="Filter changed files" autocomplete="off" spellcheck="false"></label>
        <div class="git-files-scroll" aria-label="Changed files">
        <p class="git-filter-empty" hidden>No files match your search.</p>
        <section class="git-file-group git-staged"><div class="git-group-head"><button type="button" class="git-group-toggle" data-group="staged" aria-expanded="true" aria-controls="git-staged-files">${gitIcon("down")}Staged <i></i></button><button type="button" data-git-action="unstage-all">Unstage all</button></div><div class="git-file-list" id="git-staged-files"></div></section>
        <section class="git-file-group git-working"><div class="git-group-head"><button type="button" class="git-group-toggle" data-group="working" aria-expanded="true" aria-controls="git-working-files">${gitIcon("down")}Unstaged <i></i></button><button type="button" data-git-action="stage-all">Stage all</button></div><div class="git-file-list" id="git-working-files"></div></section>
        <p class="git-clean">Working tree clean</p><p class="git-limit" hidden></p>
        </div>
        <form class="git-commit-form"><label class="git-commit-label" for="git-commit-message">Commit message <span>Ctrl / ⌘ + Enter</span></label><textarea id="git-commit-message" class="git-commit-input" rows="2" placeholder="Describe your changes…" aria-label="Commit message" aria-describedby="git-commit-hint" maxlength="10000"></textarea><p id="git-commit-hint" class="git-commit-hint"></p><button type="submit" class="git-commit-submit">Commit staged changes</button></form>
      </div><p class="git-feedback" role="status" aria-live="polite" hidden></p>
    </section>`;
    const panel = host.querySelector(".git-panel");
    const query = (selector) => panel.querySelector(selector);
    view = {
      panel, total: query(".git-total"), empty: query(".git-empty"), repo: query(".git-repo"),
      name: query(".git-repo-name"), branch: query(".git-branch"), branchName: query(".git-branch span"),
      meta: query(".git-repo-meta"), clean: query(".git-clean"), limit: query(".git-limit"), input: query(".git-commit-input"),
      form: query(".git-commit-form"),
      commit: query(".git-commit-submit"), feedback: query(".git-feedback"),
      staged: { element: query(".git-staged"), rows: new Map() },
      working: { element: query(".git-working"), rows: new Map() },
    };
    for (const group of [view.staged, view.working]) {
      group.count = group.element.querySelector("i");
      group.list = group.element.querySelector(".git-file-list");
    }
    view.input.value = drafts.get(key) || "";
    const search = query(".git-filter");
    const sortInput = query(".git-sort");
    sortInput.value = sort;
    sortInput.addEventListener("change", () => { sort = sortInput.value; render(); });
    search.value = filter;
    search.addEventListener("input", () => {
      filter = search.value.toLowerCase().trim();
      filterFiles();
    });
    panel.addEventListener("click", panelClick);
    panel.addEventListener("keydown", (event) => {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "f") {
        event.preventDefault();
        search.focus();
        search.select();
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
    for (const row of view.panel.querySelectorAll(".git-file")) {
      row.hidden = !!filter && !row.dataset.path.toLowerCase().includes(filter);
      if (!row.hidden) visible++;
      // Marked when the review column is showing this exact version of the
      // file, so a partially staged file only lights the side being read.
      const reading = files().find((file) => file.path === row.dataset.path);
      row.classList.toggle("is-selected", !!reading && opened.has(reading.path) && row.dataset.staged === String(reviewStaged(reading)));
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
      if (row !== cursor) group.list.insertBefore(row, cursor);
      cursor = row.nextElementSibling;
    }
    for (const [path, row] of group.rows) {
      if (seen.has(path)) continue;
      const hadFocus = row.contains(document.activeElement);
      row.remove();
      group.rows.delete(path);
      if (hadFocus) view.input.focus();
    }
  }

  function render() {
    if (!view) { renderReview(); return; }
    const visible = !!(side?.open && (side.tab === "tiles" || side.tab === "changes"));
    if (!visible) {
      renderReview();
      return;
    }
    const active = !!repo?.git;
    view.repo.hidden = !active;
    view.empty.hidden = active && !repo.err;
    text(view.empty, repo?.err || "This workspace is not a Git repository.");
    view.empty.classList.toggle("is-error", !!repo?.err);
    text(view.total, active ? (repo.total ? `${repo.total} file${repo.total === 1 ? "" : "s"}` : "Clean") : "");
    text(view.name, (repo?.root || side?.space?.path || "Repository").replace(/[\\/]$/, "").split(/[\\/]/).pop());
    view.name.title = repo?.root || "";
    text(view.branchName, repo?.branch || "Detached HEAD");
    view.branch.title = "Switch or create a branch";
    const relation = [];
    if (repo?.upstream) relation.push(repo.upstream);
    else relation.push("No upstream branch");
    if (repo?.ahead) relation.push(`${repo.ahead} ahead`);
    if (repo?.behind) relation.push(`${repo.behind} behind`);
    if (repo?.conflicts) relation.push(`${repo.conflicts} conflict${repo.conflicts === 1 ? "" : "s"}`);
    text(view.meta, relation.join(" · "));
    renderGroup(view.staged, stagedFiles(), true);
    renderGroup(view.working, workingFiles(), false);
    filterFiles();
    view.clean.hidden = dirty() || !!repo?.err;
    view.form.hidden = false;
    text(view.panel.querySelector(".git-commit-hint"), stagedCount() ? "Only staged changes will be committed." : "Stage files with + to include them in a commit.");
    let added = 0, removed = 0, unknown = false;
    for (const file of files()) {
      const versions = [];
      if (file.staged) versions.push(file.stagedStats);
      if (hasWorkingChange(file)) versions.push(file.workingStats);
      for (const stats of versions) {
        if (stats?.known) { added += stats.added; removed += stats.removed; }
        else unknown = true;
      }
    }
    paint(view.panel.querySelector(".git-summary"), dirty() ? `<span class="git-line-counts" title="${unknown ? "Known text changes; some counts unavailable" : "Staged and unstaged line changes"}"><b>+${added}</b><i>−${removed}</i>${unknown ? '<span aria-label="Some line counts unavailable">*</span>' : ""}</span>` : "");
    view.limit.hidden = !((repo?.total || 0) > files().length);
    text(view.limit, view.limit.hidden ? "" : `Showing ${files().length} of ${repo.total} changed files. Review the remaining files in a terminal. All-file actions include every change.`);
    renderControls();
    renderFeedback();
  }

  function actionReason(action) {
    if (action === "refresh" && available() && !busy) return "";
    if (!ready()) return repo?.err || "Repository is not ready";
    if (busy) return "Wait for the current Git operation";
    if (action === "pull" && !repo.upstream) return "Publish this branch or configure its upstream before pulling";
    if ((action === "push" || action === "publish") && !repo.head) return "Create a commit before publishing";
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
        const reason = action === "diff" ? (!ready() ? "Repository is not ready" : "") : actionReason(action);
        button.disabled = !!reason;
        if (["fetch", "pull", "push"].includes(action)) {
          text(button, busy?.action === action || action === "push" && busy?.action === "publish" ? `${action === "fetch" ? "Fetching" : action === "pull" ? "Pulling" : "Pushing"}…` : action === "push" && !repo?.upstream ? "Publish" : action[0].toUpperCase() + action.slice(1));
          button.title = reason || (action === "pull" ? "Pull with fast-forward only" : action === "push" ? repo?.upstream ? "Push to the upstream branch" : "Publish this branch and set its upstream" : "Fetch remote updates");
        }
      }
      const reason = actionReason("commit") || (!stagedCount() ? "Stage changes before committing" : repo?.conflicts ? "Resolve conflicts before committing" : !view.input.value.trim() ? "Enter a commit message" : "");
      view.commit.disabled = !!reason;
      view.commit.title = reason || "Commit staged changes · Ctrl+Enter";
      text(view.commit, busy?.action === "commit" ? "Committing…" : `Commit${stagedCount() ? ` ${stagedCount()} staged file${stagedCount() === 1 ? "" : "s"}` : " staged changes"}`);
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

  function setContext(nextSide) {
    const previousBranch = repo?.branch;
    const previousHead = repo?.head;
    let nextRepo = nextSide?.repo || null;
    const nextKey = repositoryKey(nextRepo);
    if (nextRepo?.root === repo?.root && olderRevision(nextRepo?.revision, repo?.revision)) nextRepo = { ...repo, session: nextRepo.session };
    side = nextSide;
    repo = nextRepo;
    if (!repo?.err) contentRevision = repo?.revision || "";
    if (nextKey !== key) {
      key = nextKey;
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
      if (dialog && ["history", "stashes", "publish"].includes(dialog.type)) closeDialog(false);
    }
    if (dialog?.confirmButton && !confirmationCurrent(dialog)) {
      setFeedback("The branch changed or has new commits. Close this dialog and review the operation again.", true);
    }
    syncReview();
    render();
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
    if (open) animate(review.scopeMenu, enterFrames, 140);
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
      const parts = file.path.split(/[\\/]/);
      const name = parts.pop();
      const dir = parts.join("/");
      const act = staged ? "Unstage" : "Stage";
      paint(row.head,
        `<button type="button" class="git-review-toggle" data-review-path="${escapeHTML(file.path)}" aria-expanded="${open}" title="${escapeHTML(file.path)}">` +
          `<span class="git-status ${statusTone(code)}">${escapeHTML(code === "?" ? "U" : code)}</span>` +
          `<span class="git-review-path">${dir ? `<small>${escapeHTML(dir)}/</small>` : ""}<b>${escapeHTML(name)}</b></span>` +
          lineStatsHTML(file, staged, stats) +
        `</button>` +
        `<button type="button" class="git-file-action" data-review-stage="${escapeHTML(file.path)}" data-staged="${staged}" title="${act} ${escapeHTML(file.path)}" aria-label="${act} ${escapeHTML(file.path)}"${inputs[6] ? "" : " disabled"}>${gitIcon(staged ? "minus" : "plus")}</button>`);
      row.element.classList.toggle("is-open", open);
      row.body.hidden = !open;
    }
    if (row.state === state && row.open === open) return;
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
    paint(row.body, body);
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
      if (row.element !== cursor) { review.scroll.insertBefore(row.element, cursor); review.visibilityDirty = true; }
      cursor = row.element.nextElementSibling;
    }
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
    const mutates = !["diff", "branches", "history", "commit-show", "stashes", "stash-show", "remotes"].includes(action);
    if (!(action === "refresh" ? available() : ready()) || (mutates && busy)) return null;
    const requestId = `git-${Date.now()}-${++sequence}`;
    const message = { t: "git", requestId, action, root: repo.root, session: repo.session, ...(mutates && action !== "refresh" ? expectedState() : {}), ...fields };
    const entry = { message, action, key, completion, owner: mutates ? null : dialog, timer: null };
    pending.set(requestId, entry);
    if (mutates) {
      busy = entry;
      setFeedback("");
    }
    entry.timer = setTimeout(() => {
      if (pending.has(requestId) && entry.key === key) setFeedback("Git has not responded yet. Wait for the result before retrying.", true);
    }, 120000);
    renderControls();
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
    let acceptedRepo = false;
    if (data.repo && repositoryKey(data.repo) === key && !olderRevision(data.repo.revision, repo?.revision)) {
      const previous = repo;
      repo = data.repo;
      if (!repo.err) contentRevision = repo.revision || "";
      acceptedRepo = true;
      if (previous?.branch !== repo.branch || previous?.head !== repo.head) { loaded.clear(); diffLoads.clear(); }
    }
    if (data.ok && entry.action === "refresh" && (!data.repo || acceptedRepo)) refreshEpoch++;
    // A diff that failed says so where it was asked for, in the row that is
    // open; repeating it across the panel is noise, and worse once the reader
    // has closed the row and moved on.
    if (!data.ok) { if (entry.action !== "diff") setFeedback(data.error || "Git could not complete the operation.", true); }
    else if (!["diff", "branches", "history", "commit-show", "stashes", "stash-show", "remotes"].includes(entry.action)) {
      const messages = { stage: "Changes staged.", unstage: "Changes unstaged.", commit: "Commit created.", checkout: "Branch changed.", fetch: "Remote updates fetched.", pull: "Branch updated.", push: "Commits pushed.", publish: "Branch published and upstream configured.", "stash-save": "Changes saved to a stash.", "stash-apply": "Stash applied. The saved copy is still available.", refresh: "Git status refreshed." };
      setFeedback(messages[entry.action] || "Git operation complete.");
    }
    if (data.ok && entry.action === "commit") {
      if (drafts.get(key) === entry.message.text) drafts.delete(key);
      if (view?.input.value === entry.message.text) view.input.value = "";
    }
    render();
    entry.completion?.(data);
  }

  function commit() {
    if (!view || view.commit.disabled) return;
    request("commit", { text: view.input.value });
  }

  function panelClick(event) {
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
    if (action === "branches") return openBranches();
    if (action === "history") return openHistory();
    if (action === "stashes") return openStashes();
    if (action === "push" && !repo.upstream) return openPublish();
    if (action === "pull" || action === "push") return confirmRemote(action);
    if (action === "diff") {
      const row = button.closest(".git-file");
      return openDiff(row.dataset.path, row.dataset.staged === "true");
    }
    if (action === "stage" || action === "unstage") {
      return request(action, { path: button.closest(".git-file").dataset.path });
    }
    if (action === "stage-all" || action === "unstage-all") return request(action.split("-")[0]);
    if (action === "fetch" || action === "refresh") request(action);
  }

  function openDialog(type, title, body, footer = "") {
    const previousFocus = dialog?.previousFocus || document.activeElement;
    closeDialog(false);
    const backdrop = document.createElement("div");
    backdrop.className = "git-dialog-backdrop";
    backdrop.dataset.gitUi = "";
    backdrop.innerHTML = `<section class="git-dialog git-dialog-${type}" role="dialog" aria-modal="true" aria-labelledby="git-dialog-title" tabindex="-1"><div class="git-dialog-head"><h2 id="git-dialog-title">${escapeHTML(title)}</h2><button type="button" class="side-icon git-dialog-close" aria-label="Close dialog">${gitIcon("close")}</button></div><div class="git-dialog-body">${body}</div><p class="git-feedback" role="status" aria-live="polite" hidden></p><div class="git-dialog-foot">${footer}</div></section>`;
    const inert = new Map();
    for (const child of document.body.children) {
      inert.set(child, child.inert);
      child.inert = true;
    }
    document.body.appendChild(backdrop);
    dialog = { type, backdrop, element: backdrop.querySelector(".git-dialog"), feedback: backdrop.querySelector(".git-feedback"), previousFocus, inert };
    backdrop.querySelector(".git-dialog-close").addEventListener("click", () => closeDialog());
    backdrop.addEventListener("mousedown", (event) => {
      if (event.target === backdrop) event.preventDefault();
    });
    backdrop.addEventListener("click", (event) => {
      if (event.target === backdrop && !busy) closeDialog();
      event.stopPropagation();
    });
    backdrop.addEventListener("keydown", dialogKeydown);
    dialog.element.focus();
    return dialog;
  }

  function closeDialog(restoreFocus = true) {
    if (!dialog) return;
    const old = dialog;
    dialog = null;
    for (const [id, entry] of pending) {
      if (entry.owner !== old) continue;
      clearTimeout(entry.timer);
      pending.delete(id);
    }
    old.backdrop.remove();
    filterFiles();
    for (const [element, wasInert] of old.inert) element.inert = wasInert;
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

  // Opening a file from the changes list is the same gesture as opening it in
  // the review column, so it lands there: the scope follows the side that was
  // clicked, everything else closes, and the file that was asked for is the one
  // in view with the keyboard already on it.
  function openDiff(path, staged) {
    if (!ready()) return;
    reviewScope = staged ? "staged" : "unstaged";
    seeded = true;
    reviewFocus = path;
    opened.clear();
    opened.add(path);
    if (side?.tab !== "review") send({ t: "side", tab: "review" });
    // Build the column now even though Go has yet to say the face changed, so
    // that what was asked for is standing there the moment it does.
    if (!review) mountReview();
    syncReview();
    filterFiles();
  }

  function openBranches() {
    if (!ready() || busy) return;
    setFeedback("");
    const current = openDialog("branches", "Switch branch",
      `<form class="git-branch-form"><label for="git-branch-name">Find or create a branch</label><div class="git-branch-create"><input id="git-branch-name" class="git-branch-input" type="text" placeholder="Branch name" autocomplete="off" spellcheck="false" maxlength="240"><button type="submit" class="git-create-branch" data-git-mutation>Create branch</button></div></form><p class="git-branch-note" role="status">Loading branches…</p><div class="git-branch-list" aria-label="Branches"></div>`);
    current.input = current.element.querySelector(".git-branch-input");
    current.list = current.element.querySelector(".git-branch-list");
    current.note = current.element.querySelector(".git-branch-note");
    current.branches = [];
    current.input.addEventListener("input", () => renderBranches(current));
    current.element.querySelector(".git-branch-form").addEventListener("submit", (event) => {
      event.preventDefault();
      const name = current.input.value.trim();
      if (!name || busy) return;
      if (current.branches.some((branch) => branch.name === name)) {
        setFeedback("That branch already exists. Select it from the list.", true);
        return;
      }
      confirmBranch(name, true);
    });
    current.list.addEventListener("click", (event) => {
      const button = event.target.closest("[data-branch]");
      if (button && !button.disabled) confirmBranch(button.dataset.branch, false);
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
      const selected = !branch.remote && branch.name === repo.branch;
      return `<button type="button" class="git-branch-item${selected ? " is-current" : ""}" data-branch="${escapeHTML(branch.name)}" data-git-mutation${selected || busy || !ready() ? " disabled" : ""}><span>${gitIcon(selected ? "check" : "branch")}${escapeHTML(branch.name)}</span><small>${selected ? "Current" : branch.remote ? "Remote" : "Local"}</small></button>`;
    }).join(""));
    text(current.note, current.failed ? "Could not load branches." : !current.loaded ? "Loading branches…" : shown.length ? `${shown.length} branch${shown.length === 1 ? "" : "es"}` : "No matching branches. Enter a new name to create one.");
    current.element.querySelector(".git-create-branch").disabled = !!busy || !current.input.value.trim();
  }

  function confirmBranch(name, create) {
    const warning = dirty() ? " Local changes are present. Git will refuse a switch that would overwrite them." : "";
    showConfirmation(create ? "Create branch" : "Switch branch", `${create ? "Create and switch to" : "Switch to"} “${name}” from “${repo.branch || "detached HEAD"}”?${warning}`, create ? "Create and switch" : "Switch branch", "checkout", { text: name, create });
  }

  function openHistory() {
    if (!ready() || busy) return;
    setFeedback("");
    const current = openDialog("history", "Commit history",
      `<p class="git-history-note" role="status">Loading recent commits…</p><div class="git-history-layout"><div class="git-history-list" aria-label="Recent commits"></div><section class="git-history-preview" aria-label="Commit changes"><p class="git-history-detail"></p><div class="git-review-body git-history-diff">Select a commit to review its changes.</div></section></div>`);
    const list = current.element.querySelector(".git-history-list");
    const note = current.element.querySelector(".git-history-note");
    const detail = current.element.querySelector(".git-history-detail");
    const diff = current.element.querySelector(".git-history-diff");
    current.commits = [];
    list.addEventListener("click", event => {
      const button = event.target.closest("[data-commit]");
      if (!button) return;
      const commit = current.commits.find(item => item.hash === button.dataset.commit);
      if (!commit) return;
      current.selected = commit.hash;
      for (const row of list.querySelectorAll("[data-commit]")) row.setAttribute("aria-pressed", String(row.dataset.commit === commit.hash));
      text(detail, `${commit.subject} · ${commit.author} · ${commit.date}${commit.refs ? ` · ${commit.refs}` : ""}`);
      text(diff, "Loading commit changes…");
      request("commit-show", { text: commit.hash }, data => {
        if (dialog !== current || current.selected !== commit.hash) return;
        paint(diff, data.ok ? reviewDiffHTML(data.diff) + (data.truncated ? '<p class="git-review-note">Preview truncated.</p>' : "") : `<p class="git-review-note is-error">${escapeHTML(data.error)}</p>`);
      });
    });
    request("history", {}, data => {
      if (dialog !== current) return;
      current.commits = data.commits || [];
      text(note, !data.ok ? "Could not load commit history." : !current.commits.length ? "No commits yet. Stage your changes and create the first commit." : `${current.commits.length} recent commit${current.commits.length === 1 ? "" : "s"}${data.truncated ? " · showing the most recent 100" : ""}`);
      paint(list, current.commits.map(commit => `<button type="button" class="git-history-item" data-commit="${escapeHTML(commit.hash)}" aria-pressed="false"><b>${escapeHTML(commit.subject)}</b><small>${escapeHTML(commit.short)} · ${escapeHTML(commit.author)} · ${escapeHTML(commit.date.slice(0, 10))}</small></button>`).join(""));
      list.querySelector("[data-commit]")?.click();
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
    (view.input.disabled ? view.branch : view.input).focus();
  }

  function destroy() {
    window.removeEventListener("pointerdown", outsideScope);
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
