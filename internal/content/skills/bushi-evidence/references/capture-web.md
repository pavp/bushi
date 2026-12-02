# Capturing web screens for a `same` criterion

Use this for a web surface when the project already has Playwright; never install it. Without it, capture by hand with the browser driver you found and say which.

## Capture

```
node <skill folder>/scripts/capture-web.mjs <flows.json> <out folder>
```

Run it from the project, once per side, against that side's running app, into `<evidence folder>/same/base` and `.../same/branch`. `flows.json` lists what to capture, the same file for both sides:

```json
{"baseURL": "http://localhost:3000", "viewport": [1440, 900], "time": "2026-01-01T09:00:00Z",
 "flows": [{"flow": "teams", "screens": [
   {"name": "list", "path": "/teams", "present": "Teams"},
   {"name": "create", "path": "/teams", "steps": [{"click": "text=New team"}], "present": "Create team"}]}]}
```

Per screen it writes `<flow>/<screen>.aria.txt` (accessibility tree), `<flow>/<screen>.requests.txt` (method and path of every request, sorted, query strings dropped), `<flow>/<screen>.png` (viewport), and per flow `<flow>-sheet.png`, a contact sheet of its screens for the collapsed section of the block. It freezes the clock and `Math.random`, turns animations off, and fails a screen whose `present` text is missing. Write `present.txt` from the same markers for `same-compare.sh --present`.

## Pixels

```
node <skill folder>/scripts/same-pixels.mjs <base folder> <branch folder> [--threshold <percent>]
```

Compares each pair of `.png` files with the project's `pixelmatch` and `pngjs`; a pair whose differing pixels exceed the threshold (default 1%) differs. Exit 0 all under, 1 some over, 2 not valid (different sizes or files), 3 no comparator in the project: the images stay "not compared" and the block says so. Calibrate the threshold on base against base first.
