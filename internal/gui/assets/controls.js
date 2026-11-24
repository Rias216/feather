import { afterHidden } from "/motion.js";

// Shared chrome for browser controls that would otherwise open OS/WebView UI.
const svg = path => `<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${path}</svg>`;
const clamp = (value, min, max) => Math.max(min, Math.min(max, value));

function hsv(hex) {
  const rgb = hex.slice(1).match(/../g).map(part => parseInt(part, 16) / 255);
  const [r, g, b] = rgb, max = Math.max(...rgb), min = Math.min(...rgb), d = max - min;
  return { h: d ? ((max === r ? (g - b) / d : max === g ? (b - r) / d + 2 : (r - g) / d + 4) * 60 + 360) % 360 : 0, s: max ? d / max : 0, v: max };
}

function rgb({ h, s, v }) {
  const c = v * s, x = c * (1 - Math.abs((h / 60) % 2 - 1)), m = v - c;
  const parts = h < 60 ? [c, x, 0] : h < 120 ? [x, c, 0] : h < 180 ? [0, c, x] : h < 240 ? [0, x, c] : h < 300 ? [x, 0, c] : [c, 0, x];
  return "#" + parts.map(part => Math.round((part + m) * 255).toString(16).padStart(2, "0")).join("");
}

export function installChromeControls(animate) {
  const colors = new WeakMap(), preparedRanges = new WeakSet(), hints = new WeakSet(), hintLabels = new WeakSet();
  const nativeValue = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value");
  let color = null, hintTarget = null, hintTimer = 0;
  const tooltip = document.createElement("div");
  tooltip.id = "feather-tooltip"; tooltip.className = "feather-tooltip";
  tooltip.setAttribute("role", "tooltip"); tooltip.hidden = true;
  document.body.appendChild(tooltip);

  function position(node, anchor, gap = 4) {
    const box = anchor.getBoundingClientRect(), width = node.offsetWidth, height = node.offsetHeight;
    node.style.left = `${clamp(box.right > innerWidth / 2 ? box.right - width : box.left, 8, Math.max(8, innerWidth - width - 8))}px`;
    node.style.top = `${clamp(box.bottom + gap + height <= innerHeight - 8 ? box.bottom + gap : box.top - height - gap, 8, Math.max(8, innerHeight - height - 8))}px`;
  }

  function hideHint() {
    clearTimeout(hintTimer);
    if (hintTarget) {
      const ids = (hintTarget.getAttribute("aria-describedby") || "").split(/\s+/).filter(id => id && id !== tooltip.id);
      if (ids.length) hintTarget.setAttribute("aria-describedby", ids.join(" "));
      else hintTarget.removeAttribute("aria-describedby");
    }
    hintTarget = null; tooltip.hidden = true;
  }

  function showHint(target) {
    if (target === hintTarget) return;
    hideHint();
    if (!target?.dataset.featherTip || target.closest("[inert], [hidden]")) return;
    hintTarget = target;
    hintTimer = setTimeout(() => {
      if (!hintTarget?.isConnected || !hintTarget.getClientRects().length) return hideHint();
      tooltip.textContent = hintTarget.dataset.featherTip;
      tooltip.inert = false;
      tooltip.hidden = false;
      const ids = (hintTarget.getAttribute("aria-describedby") || "").split(/\s+/).filter(Boolean);
      hintTarget.setAttribute("aria-describedby", [...new Set([...ids, tooltip.id])].join(" "));
      position(tooltip, hintTarget, 6);
    }, 500);
  }

  function prepareHint(node) {
    const title = node.getAttribute("title");
    if (title == null) return;
    node.dataset.featherTip = title;
    node.removeAttribute("title");
    if (node.matches('button,[role="button"],a,input,select') && !node.hasAttribute("aria-label") && !node.hasAttribute("aria-labelledby") && !node.textContent.trim() && !node.labels?.length) {
      node.setAttribute("aria-label", title);
      hintLabels.add(node);
    }
    if (!hints.has(node) && node instanceof HTMLElement) {
      hints.add(node);
      Object.defineProperty(node, "title", {
        configurable: true,
        get() { return this.dataset.featherTip || ""; },
        set(value) {
          const next = String(value ?? "");
          if (this.dataset.featherTip === next) return;
          this.dataset.featherTip = next;
          if (hintLabels.has(this)) this.setAttribute("aria-label", next);
          if (hintTarget === this) hideHint();
        },
      });
    }
  }

  function hookValue(input, update) {
    Object.defineProperty(input, "value", {
      configurable: true,
      get() { return nativeValue.get.call(this); },
      set(value) { nativeValue.set.call(this, value); update(); },
    });
    input.addEventListener("input", update);
  }

  function prepareRange(input) {
    if (preparedRanges.has(input)) return;
    preparedRanges.add(input);
    const update = () => {
      const min = Number(input.min) || 0, max = Number(input.max || 100);
      input.style.setProperty("--range-position", `${clamp((Number(input.value) - min) / Math.max(1, max - min) * 100, 0, 100)}%`);
    };
    hookValue(input, update); update();
  }

  function closeColor(restore = true) {
    if (!color) return;
    const previous = color; color = null;
    previous.node.inert = true;
    previous.node.removeAttribute("id");
    animate(previous.node, [{ opacity: getComputedStyle(previous.node).opacity }, { opacity: 0 }], 120, () => previous.node.remove());
    previous.trigger.setAttribute("aria-expanded", "false");
    previous.trigger.removeAttribute("aria-controls");
    if (restore && previous.trigger.isConnected && !previous.trigger.disabled) previous.trigger.focus({ preventScroll: true });
  }

  function renderColor() {
    if (!color) return;
    const { node, value } = color;
    node.style.setProperty("--color-hue", value.h);
    node.style.setProperty("--color-saturation", `${value.s * 100}%`);
    node.style.setProperty("--color-brightness", `${(1 - value.v) * 100}%`);
    node.querySelector(".feather-hue").value = String(Math.round(value.h));
    const square = node.querySelector(".feather-color-square");
    square.setAttribute("aria-valuenow", String(Math.round(value.s * 100)));
    square.setAttribute("aria-valuetext", `${Math.round(value.s * 100)}% saturation, ${Math.round(value.v * 100)}% brightness`);
    const hex = node.querySelector(".feather-color-hex");
    if (document.activeElement !== hex) hex.value = color.hex;
    node.querySelector(".feather-color-preview").style.backgroundColor = color.hex;
    for (const button of node.querySelectorAll("[data-color]")) button.setAttribute("aria-pressed", String(button.dataset.color === color.hex));
  }

  function commitColor(hex) {
    if (!color || color.input.disabled) return;
    color.hex = hex.toLowerCase();
    color.input.value = color.hex;
    color.input.dispatchEvent(new Event("input", { bubbles: true }));
    color.input.dispatchEvent(new Event("change", { bubbles: true }));
    renderColor();
  }

  function openColor(input, trigger) {
    if (input.disabled) return;
    if (color?.input === input) { closeColor(); return; }
    closeColor(false); hideHint();
    const node = document.createElement("section");
    node.id = "feather-color-picker"; node.className = "feather-color-picker";
    node.setAttribute("role", "dialog"); node.setAttribute("aria-label", trigger.getAttribute("aria-label"));
    node.setAttribute("popover", "manual");
    const swatches = ["#b4d4c4", "#4aa5eb", "#9890d9", "#65bd92", "#e2b86b", "#d895b7", "#e09292", "#e5e7e8", "#85898f", "#1b1c1e"];
    node.innerHTML = `<div class="feather-color-square" role="slider" tabindex="0" aria-label="Saturation and brightness; use arrow keys" aria-valuemin="0" aria-valuemax="100"><i></i></div>` +
      `<input class="feather-hue" type="range" min="0" max="360" step="1" aria-label="Hue">` +
      `<div class="feather-color-value"><span class="feather-color-preview" aria-hidden="true"></span><input class="feather-color-hex" aria-label="Hex color" maxlength="7" autocomplete="off" spellcheck="false"></div>` +
      `<div class="feather-color-swatches" role="group" aria-label="Color presets">${swatches.map(hex => `<button type="button" data-color="${hex}" style="--swatch:${hex}" aria-label="${hex}" aria-pressed="false"></button>`).join("")}</div>` +
      `<p class="feather-color-error" role="status" hidden>Use six hex digits, such as #18181b.</p>`;
    color = { input, trigger, node, value: hsv(input.value), hex: input.value };
    document.body.appendChild(node);
    trigger.setAttribute("aria-expanded", "true"); trigger.setAttribute("aria-controls", node.id);
    if (node.showPopover) node.showPopover();
    renderColor(); position(node, trigger);
    animate(node, [{ opacity: 0, translate: "0 -3px" }, { opacity: 1, translate: "0 0" }], 180);
    const square = node.querySelector(".feather-color-square");
    const pick = event => {
      const box = square.getBoundingClientRect();
      color.value.s = clamp((event.clientX - box.left) / box.width, 0, 1);
      color.value.v = 1 - clamp((event.clientY - box.top) / box.height, 0, 1);
      commitColor(rgb(color.value));
    };
    square.addEventListener("pointerdown", event => {
      if (event.button !== 0) return;
      event.preventDefault(); square.focus(); square.setPointerCapture(event.pointerId); pick(event);
    });
    square.addEventListener("pointermove", event => { if (square.hasPointerCapture(event.pointerId)) pick(event); });
    square.addEventListener("keydown", event => {
      if (!["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown"].includes(event.key)) return;
      event.preventDefault();
      const step = event.shiftKey ? .1 : .01;
      if (event.key === "ArrowLeft") color.value.s = clamp(color.value.s - step, 0, 1);
      if (event.key === "ArrowRight") color.value.s = clamp(color.value.s + step, 0, 1);
      if (event.key === "ArrowUp") color.value.v = clamp(color.value.v + step, 0, 1);
      if (event.key === "ArrowDown") color.value.v = clamp(color.value.v - step, 0, 1);
      commitColor(rgb(color.value));
    });
    node.querySelector(".feather-hue").addEventListener("input", event => { color.value.h = Number(event.target.value); commitColor(rgb(color.value)); });
    const hex = node.querySelector(".feather-color-hex");
    hex.addEventListener("input", () => {
      const valid = /^#?[\da-f]{6}$/i.test(hex.value);
      hex.setAttribute("aria-invalid", String(!valid));
      node.querySelector(".feather-color-error").hidden = valid;
      if (valid) { color.value = hsv("#" + hex.value.replace(/^#/, "")); commitColor(rgb(color.value)); }
    });
    hex.addEventListener("keydown", event => {
      if (event.key !== "Enter") return;
      event.preventDefault();
      if (/^#?[\da-f]{6}$/i.test(hex.value)) closeColor();
    });
    node.addEventListener("click", event => {
      const hex = event.target.closest("[data-color]")?.dataset.color;
      if (hex) { color.value = hsv(hex); commitColor(hex); }
    });
    square.focus({ preventScroll: true });
  }

  function prepareColor(input) {
    if (colors.has(input)) return;
    const trigger = document.createElement("button");
    trigger.type = "button"; trigger.id = `${input.id}-picker`;
    trigger.className = "feather-control feather-color-trigger";
    trigger.setAttribute("aria-label", input.getAttribute("aria-label") || "Choose color");
    trigger.setAttribute("aria-haspopup", "dialog"); trigger.setAttribute("aria-expanded", "false");
    input.hidden = true; input.tabIndex = -1;
    input.insertAdjacentElement("afterend", trigger);
    const update = () => {
      trigger.disabled = input.disabled;
      trigger.style.setProperty("--selected-color", input.value);
      if (color?.input === input && color.hex !== input.value) {
        color.hex = input.value; color.value = hsv(input.value); renderColor();
      }
    };
    colors.set(input, { trigger, update });
    hookValue(input, update); update();
    trigger.addEventListener("click", () => openColor(input, trigger));
    input.addEventListener("click", event => { event.preventDefault(); openColor(input, trigger); });
    input.focus = options => trigger.focus(options);
    input.showPicker = () => openColor(input, trigger);
  }

  function prepare(root) {
    if (!(root instanceof Element) && root !== document) return;
    const nodes = root.matches?.("[title],input,textarea,form") ? [root] : [];
    nodes.push(...root.querySelectorAll("[title],input,textarea,form"));
    for (const node of nodes) {
      if (node.hasAttribute("title")) prepareHint(node);
      if (node.matches("form,input,textarea")) node.setAttribute("autocomplete", "off");
      if (node.matches("input,textarea")) { node.spellcheck = false; node.setAttribute("autocapitalize", "off"); }
      if (node.matches('input[type="color"]')) prepareColor(node);
      if (node.matches('input[type="range"]')) prepareRange(node);
    }
  }

  const observer = new MutationObserver(records => {
    for (const record of records) {
      if (record.type === "childList") for (const node of record.addedNodes) prepare(node);
      else if (record.attributeName === "title") prepareHint(record.target);
      else if (colors.has(record.target)) colors.get(record.target).update();
    }
    if (hintTarget && (!hintTarget.isConnected || hintTarget.closest("[hidden],[inert]"))) hideHint();
    if (color && (color.input.disabled || !color.trigger.isConnected || color.trigger.closest("[hidden],[inert]"))) closeColor(false);
  });
  prepare(document);
  observer.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ["title", "disabled", "hidden", "inert"] });
  document.addEventListener("pointerover", event => showHint(event.target.closest?.("[data-feather-tip]")));
  document.addEventListener("pointerout", event => { if (hintTarget && !hintTarget.contains(event.relatedTarget)) hideHint(); });
  document.addEventListener("focusin", event => {
    if (!event.target.matches("input,textarea,select")) showHint(event.target.closest?.("[data-feather-tip]"));
  });
  document.addEventListener("focusout", hideHint);
  document.addEventListener("pointerdown", event => {
    hideHint();
    if (color && !color.node.contains(event.target) && !color.trigger.contains(event.target)) closeColor(false);
  }, true);
  document.addEventListener("scroll", () => { hideHint(); if (color) position(color.node, color.trigger); }, true);
  window.addEventListener("resize", () => { hideHint(); if (color) position(color.node, color.trigger); });
  window.addEventListener("blur", () => { hideHint(); closeColor(false); });
  document.addEventListener("invalid", event => {
    event.preventDefault();
    const field = event.target;
    field.setAttribute("aria-invalid", "true");
    let message = field.parentElement.querySelector(".feather-field-error");
    if (!message) {
      message = document.createElement("span"); message.className = "feather-field-error";
      message.setAttribute("role", "alert"); field.insertAdjacentElement("afterend", message);
    }
    message.hidden = false;
    message.textContent = field.validity.valueMissing ? "Fill in this field." : "Check this value.";
    field.focus();
  }, true);
  document.addEventListener("input", event => {
    const field = event.target;
    if (field.validity?.valid && field.parentElement.querySelector(".feather-field-error")) {
      field.removeAttribute("aria-invalid");
      const message = field.parentElement.querySelector(".feather-field-error");
      message.hidden = true;
      afterHidden(message, () => message.remove());
    }
  });

  return {
    key(event) {
      hideHint();
      // Let a select's themed picker handle its own keys before a parent
      // panel interprets Escape or Tab as leaving the whole panel.
      if (CSS.supports("selector(select:open)") && document.querySelector("select:open")) {
        event.stopPropagation();
        return true;
      }
      if (!color || !color.node.contains(event.target)) return false;
      if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); closeColor(); }
      else if (event.key === "Tab") closeColor();
      return true;
    },
  };
}
