// Ordered color reduction and a luminance-sensitive ink screen. This runs
// once when an image/texture changes, never while terminal output is painted.
export function ditherPixels(pixels, width, height, amount, size) {
  const bayer = [0, 8, 2, 10, 12, 4, 14, 6, 3, 11, 1, 9, 15, 7, 13, 5];
  const strength = Math.max(0, Math.min(1, amount / 100));
  const scale = Math.max(1, Math.round(size));
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      const at = (y * width + x) * 4;
      if (!pixels[at + 3]) continue;
      const threshold = (bayer[(Math.floor(y / scale) % 4) * 4 + Math.floor(x / scale) % 4] + .5) / 16;
      const luminance = (.2126 * pixels[at] + .7152 * pixels[at + 1] + .0722 * pixels[at + 2]) / 255;
      const ink = threshold < (.08 + (1 - luminance) * .4) * strength ? 1 - .95 * strength : 1;
      for (let channel = 0; channel < 3; channel++) {
        const original = pixels[at + channel];
        const quantized = Math.round(Math.max(0, Math.min(1, original / 255 + (threshold - .5) * .12 * strength)) * 7) * 255 / 7;
        pixels[at + channel] = (original + (quantized - original) * strength) * ink;
      }
    }
  }
}

export function createBackgroundEffects(onReady) {
  const cache = new Map(), pending = new Map(), clients = new Map();
  let worker, failed = false, sequence = 0, disposed = false;
  function trim() {
    const used = new Set(clients.values());
    for (const [key, entry] of cache) {
      if (cache.size <= 16) break;
      if (used.has(key) || entry.pending) continue;
      if (entry.processed) URL.revokeObjectURL(entry.source);
      cache.delete(key);
    }
  }
  async function fallback(source, profile) {
    const picture = new Image(); picture.src = source; await picture.decode();
    const scale = Math.min(1, 1600 / Math.max(picture.naturalWidth, picture.naturalHeight));
    const canvas = document.createElement("canvas");
    canvas.width = Math.max(1, Math.round(picture.naturalWidth * scale));
    canvas.height = Math.max(1, Math.round(picture.naturalHeight * scale));
    const context = canvas.getContext("2d", { willReadFrequently: true });
    context.drawImage(picture, 0, 0, canvas.width, canvas.height);
    const image = context.getImageData(0, 0, canvas.width, canvas.height);
    ditherPixels(image.data, image.width, image.height, profile.amount, profile.size);
    context.putImageData(image, 0, 0);
    return new Promise((resolve, reject) => canvas.toBlob(blob => blob ? resolve(blob) : reject(Error("Image encoding failed")), "image/png"));
  }
  async function process(source, profile) {
    if (typeof Worker === "undefined" || failed) return fallback(source, profile);
    if (!worker) {
      try { worker = new Worker("/background-worker.js", { type: "module" }); }
      catch { failed = true; return fallback(source, profile); }
      worker.onmessage = ({ data }) => {
        const job = pending.get(data.id); if (!job) return;
        pending.delete(data.id); data.error ? job.reject(Error(data.error)) : job.resolve(data.blob);
      };
      worker.onerror = () => {
        failed = true; worker.terminate(); worker = null;
        for (const job of pending.values()) job.reject(Error("Background worker unavailable"));
        pending.clear();
      };
    }
    try {
      return await new Promise((resolve, reject) => {
        const id = ++sequence; pending.set(id, { resolve, reject });
        worker.postMessage({ id, source: new URL(source, window.location.href).href, amount: profile.amount, size: profile.size });
      });
    } catch { return fallback(source, profile); }
  }
  return {
    get(source, profile, client) {
      if (!profile.halftone || profile.texture !== "dither" || !profile.amount) { clients.delete(client); trim(); return { source, processed: false }; }
      // The text-only runtime has no image decoder. Old webviews still use
      // the canvas fallback; current WebView2 runs image work off the UI thread.
      if (typeof Image === "undefined" || !Image.prototype.decode) return { source, processed: false };
      const key = JSON.stringify([source, profile.amount, profile.size]);
      clients.set(client, key);
      if (!cache.has(key)) {
        const entry = { source, processed: false, pending: true }; cache.set(key, entry);
        process(source, profile).then(blob => {
          if (disposed) return;
          entry.source = URL.createObjectURL(blob); entry.processed = true; entry.pending = false; trim(); onReady();
        }).catch(() => { entry.pending = false; trim(); /* The dot screen remains available. */ });
      }
      const entry = cache.get(key); cache.delete(key); cache.set(key, entry); trim(); return entry;
    },
    release(client) { clients.delete(client); trim(); },
    dispose() {
      disposed = true; worker?.terminate(); pending.clear(); clients.clear();
      for (const entry of cache.values()) if (entry.processed) URL.revokeObjectURL(entry.source);
      cache.clear();
    },
  };
}
