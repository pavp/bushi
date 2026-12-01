// Compare the PNG pairs of two capture folders: node same-pixels.mjs <base> <branch> [--threshold <percent>].
import { readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import { createRequire } from "node:module";

const args = process.argv.slice(2);
const at = args.indexOf("--threshold");
const threshold = at >= 0 ? Number(args[at + 1]) : 1;
const [base, branch] = at >= 0 ? [...args.slice(0, at), ...args.slice(at + 2)] : args;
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
const invalid = (message) => {
  console.error("not valid: " + message);
  process.exit(2);
};
let a, b;
try {
  a = pngs(base);
  b = pngs(branch);
} catch (e) {
  invalid("cannot read a side: " + e.message);
}
if (a.join("\n") !== b.join("\n") || a.length === 0) invalid("the two sides hold different or no images");
const read = (dir, f) => {
  try {
    return PNG.sync.read(readFileSync(join(dir, f)));
  } catch (e) {
    invalid("cannot read " + join(dir, f) + " as a PNG: " + e.message);
  }
};
let over = 0;
for (const f of a) {
  const x = read(base, f);
  const y = read(branch, f);
  if (x.width !== y.width || x.height !== y.height) invalid(f + " has different sizes");
  const diff = pixelmatch(x.data, y.data, null, x.width, x.height, { threshold: 0.1 });
  const percent = (diff / (x.width * x.height)) * 1e2;
  if (percent > threshold) {
    over++;
    console.log("differs: " + f + " (" + percent.toFixed(2) + "% of pixels)");
  }
}
console.log("compared " + a.length + " images: " + (a.length - over) + " under " + threshold + "%, " + over + " over");
process.exit(over ? 1 : 0);
