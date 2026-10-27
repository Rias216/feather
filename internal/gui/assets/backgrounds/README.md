# Terminal background images

These images are bundled locally; the terminal makes no remote image requests.
All files were resized (maximum 1920 px) and converted to WebP. Feather crops
them using the selected fit and position. Terminal backgrounds support adjustable
darkening, ordered dithering or halftone dots, color controls, a bottom fade and
an edge shadow. Matching images share coordinates across terminal boundaries.

- **Tokyo after dark** (`tokyo.webp`): mos design, Shinjuku, Tokyo.
  [Original](https://unsplash.com/photos/a-city-street-filled-with-lots-of-neon-signs-QX9kO8vO35Q),
  [Unsplash License](https://unsplash.com/license).
  Download: https://images.unsplash.com/photo-1701839339718-52a8792a2e4e?w=1920&q=88&fit=max&fm=jpg
- **Red Fuji** (`fuji.webp`): Katsushika Hokusai, *South Wind, Clear Sky*,
  ca. 1830–32. The Metropolitan Museum of Art, object JP2568 (57007).
  [Original and public domain record](https://www.metmuseum.org/art/collection/search/57007).
  [Open Access / CC0](https://www.metmuseum.org/about-the-met/policies-and-documents/open-access).
  Download: https://images.metmuseum.org/CRDImages/as/original/DP140971.jpg
- **Carina nebula** (`carina.webp`): credit **ESO**.
  [Original](https://www.eso.org/public/images/eso1208dc/),
  [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/),
  [ESO usage terms](https://www.eso.org/public/outreach/copyright/).
  Download: https://cdn.eso.org/images/wallpaper4/eso1208dc.jpg

Custom images are resized to at most 1920 px, compressed to WebP, deduplicated
by content, and kept as blobs in this device's IndexedDB library. They are never
uploaded. Small visual preferences use a localStorage startup cache and a separate
IndexedDB backup so selections also survive forced WebView2 restarts.
