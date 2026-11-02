// The production App Lab code is inserted between this bootstrap and audit().
const appHost = document.querySelector("#app-host");
const overview = { active: false }, eventHandlers = new Map();
const Events = { On: (name, fn) => eventHandlers.set(name, fn) };
const payload = value => value;
const esc = value => String(value).replace(/[&<>"']/g, ch => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[ch]);
const paint = (element, html) => { if (element.innerHTML !== html) element.innerHTML = html; };
const setHidden = (element, hidden) => { element.hidden = hidden; };
const chromeIcon = () => '<svg class="ui-icon" viewBox="0 0 16 16"><rect x="2" y="2" width="12" height="12" fill="none" stroke="currentColor"/></svg>';
const focusedOwner = () => "audit";
const prefersReducedMotion = () => true;
const MODIFIER_KEYS = new Set(["Control", "Alt", "Shift", "Meta"]);
const cancelBrowserFrame = () => {}, scheduleBrowserFrame = () => {}, scheduleBrowserResize = () => {};
let state = CONFIG;
const replies = [];
function send(message) {
  if (message.t !== "appAction") return;
  fetch("/action", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(message) })
    .then(response => response.json()).then(reply => {
      state.sidebar.appInstances = reply.apps;
      syncAppSidebar(state);
      eventHandlers.get("feather:app")(reply);
      replies.push({ action: message.appRequest.action, error: reply.error });
    }).catch(error => { failures.push(String(error)); });
}
const failures = [];
window.addEventListener("error", event => failures.push(event.message));
window.addEventListener("unhandledrejection", event => failures.push(String(event.reason)));

// APP_LAB_SOURCE

async function waitFor(condition, label) {
  const deadline = performance.now() + 10000;
  while (!condition()) {
    if (performance.now() > deadline) throw new Error("Timed out: " + label);
    await new Promise(resolve => setTimeout(resolve, 30));
  }
}
function check(condition, label) { if (!condition) throw new Error(label); }
async function audit() {
  try {
    syncAppSidebar(state);
    await waitFor(() => appPaintedInfo.has(activeApp), "first decoded preview");
    check(!appCanvas.hidden && appCanvas.width > 0, "Preview canvas did not paint");
    const first = appPaintedInfo.get(activeApp);
    check(first.nativeWidth === 1000 && first.nativeHeight === 700, "Native dimensions lost");

    // Exercise actual CSS and browser layout at a narrow sidebar width.
    appHost.style.width = "320px";
    await waitFor(() => appCanvas.getBoundingClientRect().width <= appViewport.getBoundingClientRect().width, "fit after sidebar resize");
    let view = appViewport.getBoundingClientRect(), picture = appCanvas.getBoundingClientRect();
    check(picture.width > 0 && picture.width <= view.width, "Fit preview overflows a narrow sidebar");
    setAppZoom(400);
    check(appViewport.scrollWidth > appViewport.clientWidth, "Zoom does not expose panning space");
    setAppZoom("fit");
    check(appViewport.scrollLeft === 0 && appViewport.scrollTop === 0, "Fit did not reset pan position");

    // A paused picture must still permit an explicit desktop resolution change.
    appPreviewBtn.click();
    check(!appPreviewEnabled, "Pause did not take effect");
    appResolution.value = "1280x800";
    appResolution.dispatchEvent(new Event("change", { bubbles: true }));
    await waitFor(() => appById(activeApp).width === 1280, "paused resolution change");
    appPreviewBtn.click();
    await waitFor(() => appPaintedInfo.get(activeApp)?.nativeWidth === 1280, "resized preview");

    // A real browser input event travels through the production input queue.
    appInput.value = "Browser viewer text";
    appInput.dispatchEvent(new InputEvent("input", { bubbles: true, data: appInput.value, inputType: "insertText" }));
    await waitFor(() => replies.some(reply => reply.action === "type"), "viewer text delivery");
    check(!replies.some(reply => reply.error), "Backend rejected viewer input");

    // Decode failures must clear the revision and allow a later full image.
    resetAppFrame();
    appFrameTab = "decode-audit"; // Keep automatic captures out of this controlled decode check.
    const response = await fetch("/action", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({
      session: appSession, requestId: "decode-audit", appRequest: { action: "screenshot", app: activeApp, quality: 94, maxWidth: 720 }
    }) }).then(response => response.json());
    const full = response.value, cached = full.data;
    const info = { width: full.width, height: full.height, nativeWidth: full.nativeWidth, nativeHeight: full.nativeHeight, surface: full.surface, revision: full.revision };
    showAppFrame("data:image/png;base64,invalid", info);
    await waitFor(() => !appDecodeJob, "bad image decode recovery");
    check(appBaseRevision === "", "Bad image retained a patch base");
    showAppFrame(cached, info);
    await waitFor(() => appBaseRevision === info.revision, "full image after decode error");
    check(appBlank.hidden, "Recovered preview stayed blank");
    appFrameTab = "";
    scheduleAppFrame(0);
    appHost.style.width = "720px";
    syncAppZoom();
  } catch (error) { failures.push(String(error.stack || error) + "\n" + JSON.stringify({ replies, activeApp, width: appById(activeApp)?.width, pending: appControlPending?.request, route: appControlRoute({ action: "resize" }) })); }
  await fetch("/result", { method: "POST", body: JSON.stringify(failures) });
}
audit();
