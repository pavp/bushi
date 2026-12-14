# Capturing web screens

Use this for a web surface, for a `same` or a `demo` criterion, when the project already has Playwright; never install it. Without it, capture by hand with the browser driver you found and say which.

## Capture

```
node <skill folder>/scripts/capture-web.mjs <flows.json> <out folder>
```

Run it from the project, once per side, against that side's running app, into `<evidence folder>/same/base` and `.../same/branch` for a `same` criterion, or into `demo/base` and `demo/branch` of the evidence folder for a `demo` one. `flows.json` lists what to capture, the same file for both sides, its `baseURL` pointing at whichever side is running:

```json
{"baseURL": "http://localhost:3000", "viewports": [[1440, 900], [375, 812]], "time": "2026-01-01T09:00:00Z",
 "flows": [{"flow": "teams", "screens": [
   {"name": "list", "path": "/teams", "present": "Teams"},
   {"name": "create", "path": "/teams", "steps": [{"click": "text=New team"}], "present": "Create team"}]}]}
```

Per screen it writes `<flow>/<screen>.aria.txt` (accessibility tree), `<flow>/<screen>.requests.txt` (method and path of every request, sorted, query strings dropped), `<flow>/<screen>.layout.txt` (`overflow <px>`, the page's horizontal overflow, then up to five elements past the right edge), and `<flow>/<screen>.png` (viewport). `viewports` lists the sizes, one browser context each, a width under 600 emulating a phone; the first keeps those names and every other adds its width, as `<screen>-<width>.png`; a single `viewport` still works. Overflow is recorded and never fails a capture, since the base may already overflow; it misses content clipped by `overflow: hidden` and inner containers that scroll on purpose. It freezes the clock and `Math.random`, turns animations off, and fails a screen whose `present` text is missing. For a `same` criterion, write `present.txt` from the same markers for `same-compare.sh --present`.

- **The marker** is text present on both sides, never the text that changes (a heading, a label the change leaves alone): one `flows.json` serves both sides, and a marker missing on one side fails that screen.
- **Size and crop**: the same `viewport` on both sides gives the same size and crop. A pair publishes each image at about half the width of one alone, so give a screen meant for a pair a narrower viewport.
- **A new screen** has no before: capture it on the branch side only, its marker text that screen shows, for `<name>-after.png` alone, which the card shows on its own line with no label.
- **A reference**: an image is copied as it is to `<name>-reference.png`; an HTML artifact is opened in the browser at the same `viewport` and screenshotted by hand. A reference is never compared with `scripts/same-pixels.mjs`: it is checked by its checklist, the one `bushi-ui` wrote while building.

## Into the card

Copy each screen the card shows to the evidence folder root, beside `pr-block.md`, as `<name>-before.png` from the base side and `<name>-after.png` from the branch side (`cp <evidence folder>/demo/base/<flow>/<screen>.png <evidence folder>/<name>-before.png`), for a `same` pair as for a `demo` one. A pair of screens goes in the `| Before | After |` table.

## Pixels, for a `same` criterion only

```
node <skill folder>/scripts/same-pixels.mjs <base folder> <branch folder> [--threshold <percent>]
```

Compares each pair of `.png` files with the project's `pixelmatch` and `pngjs`; a pair whose differing pixels exceed the threshold (default 1%) differs. Exit 0 all under, 1 some over, 2 not valid (different sizes or files), 3 no comparator in the project: the images stay "not compared" and the block says so. Calibrate the threshold on base against base first.
