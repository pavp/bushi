// Compare the PNG pairs of two capture folders: node same-pixels.mjs <base> <branch> [--threshold <percent>].
import { readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import { createRequire } from "node:module";

const args = process.argv.slice(2);
const [base, branch] = args;
const at = args.indexOf("--threshold");
const threshold = at >= 0 ? Number(args[at + 1]) : 1;
if (!base || !branch || Number.isNaN(threshold)) {
  console.error("usage: node same-pixels.mjs <base> <branch> [--threshold <percent>]");
  process.exit(2);
}
let pixelmatch, PNG;
try {
  const req = createRequire(join(process.cwd(), "package.json"));
  pixelmatch = req("pixelmatch");
  pixelmatch = pixelmatch.default ?? pixelmatch;
  PNG = req("pngjs").PNG;
} catch {
  console.error("no pixel comparator in this project (pixelmatch and pngjs); the images stay not compared");
  process.exit(3);
}
const pngs = (dir) => {
  const found = [];
  const walk = (d) => {
    for (const name of readdirSync(d)) {
      const p = join(d, name);
      if (statSync(p).isDirectory()) walk(p);
      else if (name.endsWith(".png")) found.push(relative(dir, p));
    }
  };
  walk(dir);
  return found.sort();
};
const a = pngs(base), b = pngs(branch);
if (a.join("\n") !== b.join("\n") || a.length === 0) {
  console.error("not valid: the two sides hold different or no images");
  process.exit(2);
}
let over = 0;
for (const f of a) {
  const x = PNG.sync.read(readFileSync(join(base, f)));
  const y = PNG.sync.read(readFileSync(join(branch, f)));
  if (x.width !== y.width || x.height !== y.height) {
    console.error("not valid: " + f + " has different sizes");
    process.exit(2);
  }
  const diff = pixelmatch(x.data, y.data, null, x.width, x.height, { threshold: 0.1 });
  const percent = (diff / (x.width * x.height)) * 1e2;
  if (percent > threshold) {
    over++;
    console.log("differs: " + f + " (" + percent.toFixed(2) + "% of pixels)");
  }
}
console.log("compared " + a.length + " images: " + (a.length - over) + " under " + threshold + "%, " + over + " over");
process.exit(over ? 1 : 0);
