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

function lineStatsHTML(file, staged) {
  const stats = staged ? file.stagedStats : file.workingStats;
  const label = stats?.binary ? "Binary file" : "Line counts unavailable";
  if (!stats?.known) return `<span class="git-line-counts is-unknown" title="${label}">${stats?.binary ? "Binary" : "—"}</span>`;
  return `<span class="git-line-counts" aria-label="${stats.added} lines added, ${stats.removed} lines removed"><b>+${stats.added}</b><i>−${stats.removed}</i></span>`;
}

function fileOptionHTML(file, index, activePath, selectedPath, staged, listbox = true) {
  const parts = file.path.split(/[\\/]/);
  const name = parts.pop();
  const code = (staged ? file.indexCode : file.worktreeCode) || file.code || "M";
  const tone = code === "?" || code === "A" ? "is-add" : code === "D" ? "is-remove" : code === "U" ? "is-conflict" : "is-modified";
  return `<button type="button" ${listbox ? `role="option" id="git-choice-${index}" aria-selected="${file.path === activePath}" tabindex="-1"` : ""} class="git-picker-option${file.path === activePath ? " active" : ""}" data-picker-path="${escapeHTML(file.path)}" title="${escapeHTML(file.path)}"><span class="git-status ${tone}">${escapeHTML(code === "?" ? "U" : code)}</span><span class="git-picker-file">${escapeHTML(name)}<small>${escapeHTML(parts.join("/") || "Project root")}</small></span>${lineStatsHTML(file, staged)}<span class="git-picker-check">${file.path === selectedPath ? gitIcon("check") : ""}</span></button>`;
}

function diffHTML(diff) {
  let oldLine = null;
  let newLine = null;
  return String(diff || "").split("\n").map((line) => {
    let kind = "";
    let before = "";
    let after = "";
    const hunk = /^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@/.exec(line);
    if (hunk) {
      oldLine = Number(hunk[1]);
      newLine = Number(hunk[2]);
      kind = " is-hunk";
    } else if (line.startsWith("diff --git ") || (oldLine == null && /^(index |--- |\+\+\+ |new file |deleted file |rename |similarity |Binary files |GIT binary patch)/.test(line))) {
      kind = " is-meta";
      oldLine = null;
      newLine = null;
    } else if (oldLine != null && line.startsWith("-")) {
      kind = " is-remove";
      before = oldLine++;
    } else if (newLine != null && line.startsWith("+")) {
      kind = " is-add";
      after = newLine++;
    } else if (oldLine != null && line.startsWith(" ")) {
      before = oldLine++;
      after = newLine++;
    }
    return `<div class="git-diff-line${kind}"><span class="git-line-number" aria-hidden="true">${before}</span><span class="git-line-number" aria-hidden="true">${after}</span><span class="git-line-text">${escapeHTML(line) || " "}</span></div>`;
  }).join("");
}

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
  let reviewHome = null;
  const pending = new Map();
  const drafts = new Map();
  const painted = new WeakMap();
  const enterFrames = [{ opacity: 0, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }];
  const outsidePicker = (event) => {
    if (dialog?.pickerOpen && !dialog.chooser.contains(event.target)) setPickerOpen(dialog, false);
  };
  window.addEventListener("pointerdown", outsidePicker);

  function paint(element, html) {
    if (painted.get(element) === html) return;
    element.innerHTML = html;
    painted.set(element, html);
  }

  function text(element, value) {
    const next = String(value ?? "");
    if (element.textContent !== next) element.textContent = next;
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
      <div class="git-heading"><span class="section-label">Working changes</span><span class="git-total"></span><span class="git-summary"></span><button type="button" class="git-refresh side-icon" data-git-action="refresh" title="Refresh Git status" aria-label="Refresh Git status">${gitIcon("refresh")}</button></div>
      <p class="git-empty"></p>
      <div class="git-repo">
        <div class="git-repo-toolbar"><div class="git-repo-head"><span class="git-repo-name"></span><button type="button" class="git-branch" data-git-action="branches" aria-haspopup="dialog">${gitIcon("branch")}<span></span>${gitIcon("down")}</button></div><div class="git-actions" role="group" aria-label="Repository actions"><button type="button" data-git-action="fetch">Fetch</button><button type="button" data-git-action="pull">Pull</button><button type="button" data-git-action="push">Push</button></div></div>
        <div class="git-repo-meta"></div>
        <label class="git-search-field">${gitIcon("search")}<input class="git-filter" type="search" placeholder="Search changed files…" aria-label="Filter changed files" autocomplete="off" spellcheck="false"></label>
        <label class="git-sort-label">Changed files <select class="git-sort" aria-label="Sort changed files" title="${importanceHint}"><option value="priority">Project priority</option><option value="path">File path</option><option value="status">Change type</option></select></label>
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
      updateDiffControls();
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
      row.classList.toggle("is-selected", dialog?.type === "diff" && dialog.path === row.dataset.path && String(dialog.staged) === row.dataset.staged);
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
        row.innerHTML = `<button type="button" class="git-file-open" data-git-action="diff"><span class="git-status"></span><span class="git-file-name"></span><span class="git-file-dir"></span><span class="git-file-age"></span><span class="git-file-stats"></span></button><button type="button" class="git-file-action" data-git-action="${staged ? "unstage" : "stage"}">${gitIcon(staged ? "minus" : "plus")}</button>`;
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
      text(row.querySelector(".git-file-dir"), file.dir || "");
      text(row.querySelector(".git-file-age"), file.age || "");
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
    if (!view) return;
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
    if ((action === "push" || action === "pull") && !repo.upstream) return "Configure an upstream branch in Git first";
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
          text(button, busy?.action === action ? `${action === "fetch" ? "Fetching" : action === "pull" ? "Pulling" : "Pushing"}…` : action[0].toUpperCase() + action.slice(1));
          button.title = reason || (action === "pull" ? "Pull with fast-forward only" : action === "push" ? "Push to the upstream branch" : "Fetch remote updates");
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
        button.disabled = !ready() || !!busy || button.classList.contains("is-current") || (button.classList.contains("git-create-branch") && !dialog.input?.value.trim());
      }
      if (dialog.confirmButton) dialog.confirmButton.disabled = !ready() || !!busy || !confirmationCurrent(dialog);
      if (dialog.type === "diff") updateDiffControls();
    }
  }

  function setContext(nextSide) {
    if (nextSide === side) return;
    const previousBranch = repo?.branch;
    const previousHead = repo?.head;
    const nextRepo = nextSide?.repo || null;
    const nextKey = repositoryKey(nextRepo);
    side = nextSide;
    repo = nextRepo;
    if (nextKey !== key) {
      key = nextKey;
      for (const request of pending.values()) clearTimeout(request.timer);
      pending.clear();
      busy = null;
      feedback = null;
      closeDialog(false);
      if (view) view.input.value = drafts.get(key) || "";
    } else if (dialog?.type === "diff" && (previousBranch !== repo?.branch || previousHead !== repo?.head)) {
      closeDialog();
      setFeedback("The branch changed or has new commits. Open the file again to review its current changes.");
    }
    if (dialog?.confirmButton && !confirmationCurrent(dialog)) {
      setFeedback("The branch changed or has new commits. Close this dialog and review the operation again.", true);
    }
    syncReview();
    render();
  }

  function syncReview() {
    const reviewing = dialog?.type === "diff";
    const selected = side?.tab === "review";
    const visible = reviewing && selected;
    document.getElementById("sidebar")?.classList.toggle("reviewing", selected);
    if (reviewing) {
      dialog.backdrop.hidden = !visible;
      if (visible && dialog.focusOnShow && dialog.content) {
        dialog.content.focus();
        dialog.focusOnShow = false;
      }
    }
    if (reviewing && !visible && dialog.pickerOpen) setPickerOpen(dialog, false);
    if (selected && !reviewHome) {
      reviewHome = document.createElement("section");
      reviewHome.className = "git-review-home";
      reviewHome.dataset.gitUi = "";
      reviewHome.setAttribute("aria-label", "Files to review");
      reviewHome.innerHTML = `<label class="git-search-field">${gitIcon("search")}<input type="search" class="git-review-search" placeholder="Search changed files…" aria-label="Search files to review" autocomplete="off" spellcheck="false"></label><div class="git-sort-label" title="${importanceHint}">Project priority <span>Most important first</span></div><div class="git-review-list git-picker-list"></div><p class="git-review-empty"></p>`;
      document.getElementById("side-views").appendChild(reviewHome);
      reviewHome.querySelector("input").addEventListener("input", renderReviewHome);
      reviewHome.addEventListener("click", event => {
        const button = event.target.closest("[data-picker-path]");
        const file = files().find(file => file.path === button?.dataset.pickerPath);
        if (file) openDiff(file.path, !hasWorkingChange(file));
      });
      reviewHome.addEventListener("keydown", event => event.stopPropagation());
    }
    if (reviewHome) {
      reviewHome.hidden = !selected || reviewing;
      if (!reviewHome.hidden) renderReviewHome();
    }
  }

  function renderReviewHome() {
    const query = reviewHome.querySelector("input").value.trim().toLowerCase();
    const entries = files().filter(file => file.path.toLowerCase().includes(query));
    paint(reviewHome.querySelector(".git-review-list"), entries.map((file, index) => fileOptionHTML(file, index, "", "", !hasWorkingChange(file), false)).join(""));
    const empty = reviewHome.querySelector(".git-review-empty");
    empty.hidden = !!entries.length;
    text(empty, repo?.err || (!repo?.git ? "This workspace is not a Git repository." : query ? "No files match your search." : "No changes to review. Changed files will appear here."));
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
    const mutates = !["diff", "branches"].includes(action);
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
    if (data.repo && repositoryKey(data.repo) === key) repo = data.repo;
    if (!data.ok) setFeedback(data.error || "Git could not complete the operation.", true);
    else if (entry.action !== "diff" && entry.action !== "branches") {
      const messages = { stage: "Changes staged.", unstage: "Changes unstaged.", commit: "Commit created.", checkout: "Branch changed.", fetch: "Remote updates fetched.", pull: "Branch updated.", push: "Commits pushed.", refresh: "Git status refreshed." };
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
    backdrop.className = "git-dialog-backdrop" + (type === "diff" ? " git-review-dock" : "");
    backdrop.dataset.gitUi = "";
    backdrop.innerHTML = `<section class="git-dialog git-dialog-${type}" role="dialog" aria-modal="true" aria-labelledby="git-dialog-title" tabindex="-1"><div class="git-dialog-head"><h2 id="git-dialog-title">${escapeHTML(title)}</h2><button type="button" class="side-icon git-dialog-close" aria-label="Close dialog">${gitIcon("close")}</button></div><div class="git-dialog-body">${body}</div><p class="git-feedback" role="status" aria-live="polite" hidden></p><div class="git-dialog-foot">${footer}</div></section>`;
    const inert = new Map();
    for (const child of type === "diff" ? [] : document.body.children) {
      inert.set(child, child.inert);
      child.inert = true;
    }
    (type === "diff" ? document.getElementById("side-views") : document.body).appendChild(backdrop);
    dialog = { type, backdrop, element: backdrop.querySelector(".git-dialog"), feedback: backdrop.querySelector(".git-feedback"), previousFocus, inert };
    if (type === "diff") {
      dialog.element.setAttribute("role", "region");
      dialog.element.setAttribute("aria-modal", "false");
      backdrop.querySelector(".git-dialog-close").setAttribute("aria-label", "Close file review");
      backdrop.querySelector(".git-dialog-close").innerHTML = "← Files";
      backdrop.querySelector(".git-dialog-close").title = "Back to review files";
    }
    syncReview();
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
    syncReview();
    filterFiles();
    for (const [element, wasInert] of old.inert) element.inert = wasInert;
    if (restoreFocus) {
      if (old.type === "diff" && side?.tab === "review") {
        animate(reviewHome, enterFrames, 180);
        reviewHome?.querySelector("input").focus();
      } else if (old.previousFocus?.isConnected && !old.previousFocus.disabled) old.previousFocus.focus();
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
    if (event.key !== "Tab" || !dialog || dialog.type === "diff") return;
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

  function pickerEntries(current) {
    const query = current.pickerSearch.value.trim().toLowerCase();
    return files().filter(file => !query || file.path.toLowerCase().includes(query));
  }

  function renderPicker(current) {
    const entries = pickerEntries(current);
    if (!entries.some(file => file.path === current.pickerActive)) current.pickerActive = entries[0]?.path;
    paint(current.pickerList, entries.map((file, index) => fileOptionHTML(file, index, current.pickerActive, current.path, current.staged && file.staged || !hasWorkingChange(file))).join(""));
    const activeIndex = entries.findIndex(file => file.path === current.pickerActive);
    if (activeIndex >= 0) current.pickerSearch.setAttribute("aria-activedescendant", `git-choice-${activeIndex}`);
    else current.pickerSearch.removeAttribute("aria-activedescendant");
    current.element.querySelector(".git-picker-empty").hidden = entries.length > 0;
    text(current.element.querySelector(".git-picker-count"), `${entries.length} changed file${entries.length === 1 ? "" : "s"}`);
  }

  function setPickerOpen(current, open, restoreFocus = false) {
    current.pickerOpen = open;
    current.picker.setAttribute("aria-expanded", String(open));
    current.pickerSearch.setAttribute("aria-expanded", String(open));
    current.pickerMenu.inert = !open;
    if (open) {
      current.element.classList.add("choosing-file");
      current.pickerMenu.hidden = false;
      current.pickerSearch.value = "";
      current.pickerActive = current.path;
      renderPicker(current);
      animate(current.pickerMenu, enterFrames, 160);
      current.pickerSearch.focus();
      current.pickerList.querySelector(".active")?.scrollIntoView({ block: "nearest" });
    } else {
      animate(current.pickerMenu, [{ opacity: 1, transform: "none" }, { opacity: 0, transform: "translateY(-3px)" }], 110, () => {
        current.pickerMenu.hidden = true;
        current.element.classList.remove("choosing-file");
      });
      if (restoreFocus) current.picker.focus();
    }
  }

  function choosePickerFile(current, path) {
    const next = files().find(file => file.path === path);
    if (next) openDiff(next.path, current.staged && next.staged || !hasWorkingChange(next));
  }

  function mountPicker(current) {
    current.chooser = current.element.querySelector(".git-file-chooser");
    current.picker = current.chooser.querySelector(".git-file-picker");
    current.pickerMenu = current.chooser.querySelector(".git-picker-menu");
    current.pickerSearch = current.chooser.querySelector(".git-picker-search");
    current.pickerList = current.chooser.querySelector(".git-picker-list");
    current.picker.addEventListener("click", () => setPickerOpen(current, !current.pickerOpen));
    current.picker.addEventListener("keydown", (event) => {
      if (!["ArrowDown", "ArrowUp"].includes(event.key)) return;
      event.preventDefault();
      event.stopPropagation();
      setPickerOpen(current, true);
    });
    current.pickerSearch.addEventListener("input", () => renderPicker(current));
    current.pickerList.addEventListener("click", (event) => {
      const option = event.target.closest("[data-picker-path]");
      if (option) choosePickerFile(current, option.dataset.pickerPath);
    });
    current.pickerMenu.addEventListener("focusout", (event) => {
      if (current.pickerOpen && !current.chooser.contains(event.relatedTarget)) setPickerOpen(current, false);
    });
    current.pickerMenu.addEventListener("keydown", (event) => {
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopPropagation();
        setPickerOpen(current, false, true);
      } else if (event.key === "Enter") {
        event.preventDefault();
        event.stopPropagation();
        choosePickerFile(current, current.pickerActive);
      } else if (["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) {
        event.preventDefault();
        event.stopPropagation();
        const entries = pickerEntries(current);
        if (!entries.length) return;
        const index = entries.findIndex(file => file.path === current.pickerActive);
        const next = event.key === "Home" ? 0 : event.key === "End" ? entries.length - 1 : (index + (event.key === "ArrowDown" ? 1 : -1) + entries.length) % entries.length;
        current.pickerActive = entries[next].path;
        renderPicker(current);
        current.pickerList.querySelector(".active")?.scrollIntoView({ block: "nearest" });
      }
    });
  }

  function openDiff(path, staged) {
    if (!ready()) return;
    if (side?.tab !== "review") send({ t: "side", tab: "review" });
    setFeedback("");
    const current = openDialog("diff", path.split(/[\\/]/).pop(),
      `<div class="git-file-navigator"><div class="git-file-chooser"><button type="button" class="git-file-picker" aria-label="Choose changed file" aria-haspopup="listbox" aria-expanded="false" aria-controls="git-file-options"><span></span>${gitIcon("down")}</button><div class="git-picker-menu" hidden><label class="git-search-field">${gitIcon("search")}<input class="git-picker-search" role="combobox" aria-label="Search changed files" aria-expanded="false" aria-autocomplete="list" aria-controls="git-file-options" placeholder="Search changed files…" autocomplete="off" spellcheck="false"></label><div class="git-sort-label" title="${importanceHint}">Project priority <span>Most important first</span></div><div id="git-file-options" class="git-picker-list" role="listbox" aria-label="Changed files"></div><p class="git-picker-empty" hidden>No matching files</p><footer class="git-picker-footer"><span class="git-picker-count"></span><span>↑ ↓ navigate · ↵ open</span></footer></div></div><button type="button" data-diff-nav="-1" aria-label="Previous changed file">↑</button><button type="button" data-diff-nav="1" aria-label="Next changed file">↓</button></div>` +
      `<div class="git-review-tools"><div class="git-diff-tabs" role="tablist" aria-label="Change source"><button type="button" role="tab" data-diff-staged="false" aria-controls="git-diff-content">Working tree</button><button type="button" role="tab" data-diff-staged="true" aria-controls="git-diff-content">Staged</button></div><button class="git-wrap" type="button" aria-pressed="${wrapLines}" title="Wrap long lines">Wrap</button></div><p class="git-diff-note" role="status"></p><div id="git-diff-content" class="git-diff-content" role="tabpanel" tabindex="0" aria-label="File diff"></div>`,
      `<span class="git-diff-help"></span><button type="button" class="git-diff-action" data-git-mutation></button>`);
    current.path = path;
    current.staged = staged;
    current.focusOnShow = side?.tab !== "review";
    current.content = current.element.querySelector(".git-diff-content");
    current.note = current.element.querySelector(".git-diff-note");
    current.actionButton = current.element.querySelector(".git-diff-action");
    mountPicker(current);
    current.content.classList.toggle("wrap-lines", wrapLines);
    current.element.querySelector(".git-wrap").addEventListener("click", (event) => {
      wrapLines = !wrapLines;
      current.content.classList.toggle("wrap-lines", wrapLines);
      event.currentTarget.setAttribute("aria-pressed", String(wrapLines));
    });
    for (const button of current.element.querySelectorAll("[data-diff-nav]")) {
      button.addEventListener("click", () => {
        const entries = files();
        if (!entries.length) return;
        const index = entries.findIndex(file => file.path === current.path);
        const direction = Number(button.dataset.diffNav);
        const next = entries[index < 0 ? (direction > 0 ? 0 : entries.length - 1) : (index + direction + entries.length) % entries.length];
        openDiff(next.path, current.staged && next.staged || !hasWorkingChange(next));
      });
    }
    filterFiles();
    for (const tab of current.element.querySelectorAll("[data-diff-staged]")) {
      tab.addEventListener("click", () => {
        if (!tab.disabled && current.staged !== (tab.dataset.diffStaged === "true")) {
          current.staged = tab.dataset.diffStaged === "true";
          loadDiff(current);
        }
      });
      tab.addEventListener("keydown", (event) => {
        if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
        event.preventDefault();
        const tabs = [...current.element.querySelectorAll("[data-diff-staged]")].filter((item) => !item.disabled);
        const next = event.key === "Home" ? tabs[0] : event.key === "End" ? tabs[tabs.length - 1] : tabs.find((item) => item !== tab) || tab;
        next?.click();
        next?.focus();
      });
    }
    current.actionButton.addEventListener("click", () => {
      if (current.actionButton.disabled) return;
      request(current.staged ? "unstage" : "stage", { path }, (data) => {
        if (!data.ok || dialog !== current) return;
        const file = files().find((item) => item.path === path);
        if (file) current.staged = current.staged ? !!file.staged : !hasWorkingChange(file);
        loadDiff(current);
      });
    });
    loadDiff(current);
    current.content.focus();
  }

  function updateDiffControls() {
    const current = dialog;
    if (current?.type !== "diff") return;
    const file = files().find((item) => item.path === current.path);
    for (const tab of current.element.querySelectorAll("[data-diff-staged]")) {
      const staged = tab.dataset.diffStaged === "true";
      tab.disabled = staged ? !file?.staged : !file || !hasWorkingChange(file);
      tab.setAttribute("aria-selected", String(staged === current.staged));
      tab.tabIndex = staged === current.staged ? 0 : -1;
    }
    const available = current.staged ? file?.staged : file && hasWorkingChange(file);
    current.actionButton.disabled = !ready() || !!busy || !available || !!current.loading;
    text(current.actionButton, current.staged ? "Unstage file" : "Stage file");
    const entries = files();
    const index = entries.findIndex(file => file.path === current.path);
    text(current.picker.querySelector("span"), current.path);
    current.picker.title = current.path;
    if (current.pickerOpen) renderPicker(current);
    text(current.element.querySelector(".git-diff-help"), index < 0 ? "File review" : `${index + 1} of ${entries.length} files`);
    for (const button of current.element.querySelectorAll("[data-diff-nav]")) button.disabled = entries.length < 2;
    filterFiles();
  }

  function loadDiff(current) {
    if (dialog !== current) return;
    const version = (current.version || 0) + 1;
    current.version = version;
    current.loading = true;
    current.content.setAttribute("aria-busy", "true");
    text(current.note, "Loading diff…");
    updateDiffControls();
    request("diff", { path: current.path, staged: current.staged }, (data) => {
      if (dialog !== current || version !== current.version) return;
      current.loading = false;
      current.content.setAttribute("aria-busy", "false");
      if (data.ok) {
        paint(current.content, data.diff ? diffHTML(data.diff) : `<p class="git-diff-empty">No changes in this version of the file.</p>`);
        animate(current.content, enterFrames, 160);
        text(current.note, data.truncated ? "This diff is truncated. Use Git in a terminal to review the complete file." : current.staged ? "Staged changes to be included in the next commit" : "Working tree changes not yet staged");
        current.content.scrollTop = 0;
        current.content.scrollLeft = 0;
        const added = current.content.querySelectorAll(".is-add").length;
        const removed = current.content.querySelectorAll(".is-remove").length;
        current.note.innerHTML = `<span>${escapeHTML(current.note.textContent)}</span><span class="git-diff-stats"><b>+${added}</b><i>−${removed}</i></span>`;
      } else {
        paint(current.content, "");
        text(current.note, "Diff unavailable. Close this dialog and retry after resolving the error.");
      }
      updateDiffControls();
    });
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
    window.removeEventListener("pointerdown", outsidePicker);
    closeDialog(false);
    for (const entry of pending.values()) clearTimeout(entry.timer);
    pending.clear();
    drafts.clear();
    view?.panel.remove();
    reviewHome?.remove();
    reviewHome = null;
    view = null;
    host = null;
  }

  return { update, setContext, handleResult, openBranches, focus, destroy };
}
