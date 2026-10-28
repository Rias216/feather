# Visual settings

Open the **Settings** gear in the top bar. The **Appearance** tab combines
Feather's theme, accent, interface font, corners, contrast, motion and terminal backgrounds.
Changes apply immediately and are remembered on this device. **From config**
uses the configured palette; **Reset visuals** restores the interface defaults.
**Paper** is a warm light palette. **Paper dark** pairs near-black panels with
neutral white text, gray selections, and stronger separators on a black workspace.
**Carbon** is neutral charcoal, and **Slate** is a muted blue gray.
Each theme covers the interface, status and identity
colors, diff syntax, and terminal foreground, cursor, selection and ANSI colors.
Terminal fonts keep their own configuration. Applications still choose explicit
true-color text and cell backgrounds; the renderer adjusts low-contrast text
for readability against its background.

In **Settings → Appearance → Terminal background**, choose **Workspace default**,
**This session**, or **This terminal** under **Apply to**. The current target's
name appears below the selector.

**Base color** sets the solid terminal background and the color beneath an image.
Use the color picker or enter a six-digit hex color. It follows the selected
workspace, session or terminal scope and applies immediately, including to open
terminals. **Use theme** restores that scope's theme color. A custom base color
stays selected when switching themes. Choose **Plain** to see only the base color.

A terminal override takes precedence over its session background; a session
override takes precedence over the workspace default. **Use session background**
and **Use workspace default** remove the respective override. Overrides follow
session identities through switching and renaming, and terminal identities through
process restarts. They last for the lifetime of the open session. Workspace
defaults, interface preferences and the custom image library survive app restarts.
Preferences use a committed device-local backup as well as the startup cache,
including when WebView2 is terminated before its cache is flushed.

When two or more terminals in a session select the same image, Feather positions
one image across their combined area and clips it into the terminals. The image,
texture and fade line up across horizontal and vertical splits, including during
resizing. Terminals with a different image get their own background. Zooming a
terminal shows the full image in that terminal.

**Choose your own…** accepts one or more JPG, PNG, WebP or AVIF files, up to 20 MB
each. Images are resized, compressed and stored locally in the image library.
Importing the same image again selects the existing image. Images are never
uploaded or fetched from external services. A storage failure still allows use
for the current window and is shown next to the picker.

**Reference** combines ordered dithering, reduced colors, an edge shadow and a
strong bottom fade. **Subtle** uses lighter halftone dots. **Clean** removes the
texture. **Customize effect** exposes pattern, texture size and strength, fade,
shadow, saturation, contrast, image fit and vertical position. These settings use
the selected scope. **Plain** uses the solid terminal base color.

Image processing runs in a worker where supported, with a canvas fallback.
Processed images are cached and shared. Adjusting visual settings leaves terminal
buffers, input routing, selections and scrollback in place. ANSI cell backgrounds
and application highlights retain their colors above the image.

Rendering and local input/menu checks were run with the installed Claude Code,
Antigravity CLI (agy), and Codex interfaces in real ConPTY terminals. Additional
checks cover custom image persistence, inheritance, session switching and renaming,
shared image alignment, a 900 px window and 1.25 display scale. These checks do not
submit model prompts.
