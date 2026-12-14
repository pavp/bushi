// Capture web screens for a same or demo criterion: node capture-web.mjs <flows.json> <out folder>, from the project.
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
const viewports = spec.viewports ?? [spec.viewport ?? [1440, 900]];
const browser = await playwright.chromium.launch();
let failed = false;
for (const [i, [width, height]] of viewports.entries()) {
  // The first viewport keeps the names one viewport always had; the others add their width.
  const suffix = i === 0 ? "" : "-" + width;
  const context = await browser.newContext({ viewport: { width, height }, isMobile: width < 600, reducedMotion: "reduce", baseURL: spec.baseURL });
  await context.addInitScript(() => {
    let seed = 42;
    Math.random = () => ((seed = (seed * 16807) % 2147483647) - 1) / 2147483646;
  });
  for (const { flow, screens } of spec.flows) {
    mkdirSync(join(out, flow), { recursive: true });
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
        console.error("missing marker on " + flow + "/" + screen.name + suffix + ": " + screen.present);
        failed = true;
      }
      // Overflow is recorded, never failed on: the base side may already overflow.
      const layout = await page.evaluate(() => {
        const root = document.documentElement;
        const overflow = Math.max(0, root.scrollWidth - root.clientWidth);
        const offenders = [];
        for (const el of overflow ? document.body.querySelectorAll("*") : []) {
          if (el.getBoundingClientRect().right > root.clientWidth + 0.5) {
            offenders.push(el.tagName.toLowerCase() + (el.id ? "#" + el.id : "") + [...el.classList].map((c) => "." + c).join(""));
            if (offenders.length === 5) break;
          }
        }
        return { overflow, offenders };
      });
      const base = join(out, flow, screen.name + suffix);
      writeFileSync(base + ".aria.txt", aria + "\n");
      writeFileSync(base + ".requests.txt", [...new Set(requests)].sort().join("\n") + "\n");
      writeFileSync(base + ".layout.txt", ["overflow " + layout.overflow, ...layout.offenders].join("\n") + "\n");
      await page.screenshot({ path: base + ".png" });
      await page.close();
    }
  }
  await context.close();
}
await browser.close();
process.exit(failed ? 2 : 0);
