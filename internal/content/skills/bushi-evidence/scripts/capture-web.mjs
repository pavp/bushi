// Capture screens for a same criterion: node capture-web.mjs <flows.json> <out folder>, from the project.
import { readFileSync, mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { createRequire } from "node:module";

const [flowsFile, out] = process.argv.slice(2);
if (!flowsFile || !out) {
  console.error("usage: node capture-web.mjs <flows.json> <out folder>");
  process.exit(2);
}
let playwright;
try {
  playwright = createRequire(join(process.cwd(), "package.json"))("playwright");
} catch {
  console.error("playwright is not installed in this project; capture by hand and say so");
  process.exit(3);
}
const spec = JSON.parse(readFileSync(flowsFile, "utf8"));
const [width, height] = spec.viewport ?? [1440, 900];
const browser = await playwright.chromium.launch();
const context = await browser.newContext({ viewport: { width, height }, reducedMotion: "reduce", baseURL: spec.baseURL });
await context.addInitScript(() => {
  let seed = 42;
  Math.random = () => ((seed = (seed * 16807) % 2147483647) - 1) / 2147483646;
});
let failed = false;
for (const { flow, screens } of spec.flows) {
  mkdirSync(join(out, flow), { recursive: true });
  const shots = [];
  for (const screen of screens) {
    const page = await context.newPage();
    if (spec.time) await page.clock.install({ time: new Date(spec.time) });
    const requests = [];
    page.on("request", (r) => {
      const u = new URL(r.url());
      requests.push(r.method() + " " + u.origin + u.pathname);
    });
    await page.goto(screen.path);
    await page.addStyleTag({ content: "*,*::before,*::after{animation:none!important;transition:none!important;caret-color:transparent!important}" });
    for (const step of screen.steps ?? []) {
      if (step.click) await page.click(step.click);
      if (step.fill) await page.fill(step.fill[0], step.fill[1]);
      if (step.press) await page.keyboard.press(step.press);
    }
    await page.waitForLoadState("networkidle");
    const aria = await page.locator("body").ariaSnapshot();
    if (screen.present && !aria.includes(screen.present) && !(await page.content()).includes(screen.present)) {
      console.error("missing marker on " + flow + "/" + screen.name + ": " + screen.present);
      failed = true;
    }
    const base = join(out, flow, screen.name);
    writeFileSync(base + ".aria.txt", aria + "\n");
    writeFileSync(base + ".requests.txt", [...new Set(requests)].sort().join("\n") + "\n");
    await page.screenshot({ path: base + ".png" });
    shots.push(base + ".png");
    await page.close();
  }
  const sheet = await context.newPage();
  const tiles = shots.map((p) => '<figure><img src="file://' + p + '"><figcaption>' + p.split("/").pop() + "</figcaption></figure>").join("");
  await sheet.setContent('<style>body{display:grid;grid-template-columns:repeat(4,1fr);gap:8px;margin:8px;font:12px sans-serif}img{display:block;max-width:320px}</style>' + tiles);
  await sheet.screenshot({ path: join(out, flow + "-sheet.png"), fullPage: true });
  await sheet.close();
}
await browser.close();
process.exit(failed ? 2 : 0);
