import { ditherPixels } from "/background-effects.js";

self.onmessage = async ({ data }) => {
  let picture;
  try {
    picture = await createImageBitmap(await (await fetch(data.source)).blob());
    const scale = Math.min(1, 1600 / Math.max(picture.width, picture.height));
    const canvas = new OffscreenCanvas(Math.max(1, Math.round(picture.width * scale)), Math.max(1, Math.round(picture.height * scale)));
    const context = canvas.getContext("2d", { willReadFrequently: true });
    context.drawImage(picture, 0, 0, canvas.width, canvas.height);
    const image = context.getImageData(0, 0, canvas.width, canvas.height);
    ditherPixels(image.data, image.width, image.height, data.amount, data.size);
    context.putImageData(image, 0, 0);
    self.postMessage({ id: data.id, blob: await canvas.convertToBlob({ type: "image/png" }) });
  } catch (error) { self.postMessage({ id: data.id, error: String(error) }); }
  finally { picture?.close(); }
};
