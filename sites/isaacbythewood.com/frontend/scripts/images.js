// Turns frontend/images/ (committed sources) into frontend/public/images/
// (generated, gitignored), which Vite copies into dist/. Go has no next/image,
// so every width a browser might pick has to exist as a real file.
//
// The width ladder lives in ../../images.json so this and images.go read the
// same numbers.

import { mkdir, readdir, rm, copyFile, stat, readFile, writeFile } from "node:fs/promises";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import sharp from "sharp";

const HERE = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const SRC = join(HERE, "images");
const DST = join(HERE, "public/images");

const spec = JSON.parse(await readFile(resolve(HERE, "..", "images.json"), "utf8"));

// libvips effort, 0 to 9. Higher is slower for very little extra saving, and 4
// keeps a full regeneration down to a couple of minutes.
const EFFORT = 4;

const widthsFor = (name) => {
  const w = [...spec.cardWidths, spec.lightboxWidth, spec.zoomWidth];
  if (name === spec.hero) w.push(spec.heroWidth);
  return w;
};

const qualityFor = (width) => {
  const q = spec.quality[String(width)];
  if (q === undefined) throw new Error(`images.json has no quality for width ${width}`);
  return q;
};

const encode = (pipeline, quality) => {
  switch (spec.format) {
    case "avif":
      return pipeline.avif({ quality, effort: EFFORT });
    case "webp":
      return pipeline.webp({ quality, effort: 6 });
    case "jpeg":
      return pipeline.jpeg({ quality, mozjpeg: true, chromaSubsampling: "4:4:4" });
    default:
      throw new Error(`unsupported format in images.json: ${spec.format}`);
  }
};

const kb = (n) => `${(n / 1000).toFixed(0)}kB`.padStart(7);

const poursSrc = join(SRC, "art/acrylic-pours");
const poursDst = join(DST, "art/acrylic-pours");

// Cleared first, so a source that was deleted cannot leave an orphan behind
// that a template still links to.
await rm(poursDst, { recursive: true, force: true });
await mkdir(poursDst, { recursive: true });

const originals = (await readdir(poursSrc)).filter((f) => f.endsWith(".webp")).sort();
if (originals.length === 0) throw new Error(`no sources in ${poursSrc}`);

// The main colours of a pour, biggest first. Pixels are bucketed on a coarse
// grid, and a bucket too close to one already kept is skipped so the key shows
// distinct colours instead of six browns.
const paletteOf = async (file, n = 6) => {
  const { data } = await sharp(file).resize({ width: 120 }).removeAlpha().raw().toBuffer({ resolveWithObject: true });
  const buckets = new Map();
  for (let i = 0; i < data.length; i += 3) {
    const key = (data[i] >> 5) * 64 + (data[i + 1] >> 5) * 8 + (data[i + 2] >> 5);
    const b = buckets.get(key) || { r: 0, g: 0, b: 0, n: 0 };
    b.r += data[i];
    b.g += data[i + 1];
    b.b += data[i + 2];
    b.n += 1;
    buckets.set(key, b);
  }
  const all = [...buckets.values()].map((b) => ({ r: b.r / b.n, g: b.g / b.n, b: b.b / b.n, n: b.n })).sort((a, b) => b.n - a.n);
  const kept = [];
  for (const c of all) {
    if (kept.length === n) break;
    if (kept.every((k) => Math.abs(k.r - c.r) + Math.abs(k.g - c.g) + Math.abs(k.b - c.b) > 70)) kept.push(c);
  }
  // Every pixel then counts toward its nearest kept colour, so a share is how
  // much of the pour looks like that colour and not one bucket's size.
  const counts = kept.map(() => 0);
  for (let i = 0; i < data.length; i += 3) {
    let best = 0;
    let bestD = Infinity;
    kept.forEach((k, j) => {
      const d = (k.r - data[i]) ** 2 + (k.g - data[i + 1]) ** 2 + (k.b - data[i + 2]) ** 2;
      if (d < bestD) {
        bestD = d;
        best = j;
      }
    });
    counts[best] += 1;
  }
  const total = data.length / 3;
  const hex = (v) => Math.round(v).toString(16).padStart(2, "0");
  return kept
    .map((c, j) => ({ hex: "#" + hex(c.r) + hex(c.g) + hex(c.b), share: Math.round((counts[j] / total) * 1000) / 1000 }))
    .sort((a, b) => b.share - a.share);
};

const meta = {};
const started = Date.now();
let total = 0;
let count = 0;

for (const file of originals) {
  const name = file.replace(/\.webp$/, "");
  let line = `  ${file.padEnd(10)}`;
  for (const width of widthsFor(name)) {
    const dest = join(poursDst, `${name}-${width}.${spec.format}`);
    // withoutEnlargement, or a source smaller than the target is upscaled into
    // a bigger and blurrier file.
    const { size } = await encode(
      sharp(join(poursSrc, file)).resize({ width, withoutEnlargement: true }),
      qualityFor(width),
    ).toFile(dest);
    total += size;
    count += 1;
    line += ` ${width}w ${kb(size)}`;
  }
  if (name === spec.hero) {
    // The home page shows the hero under a dark layer, so its lightbox width
    // gets a second copy at the hero's quality.
    const { size } = await encode(
      sharp(join(poursSrc, file)).resize({ width: spec.lightboxWidth, withoutEnlargement: true }),
      qualityFor(spec.heroWidth),
    ).toFile(join(poursDst, `${name}-hero-${spec.lightboxWidth}.${spec.format}`));
    total += size;
    count += 1;
    line += ` hero ${spec.lightboxWidth}w ${kb(size)}`;
  }
  const { width: w, height: h } = await sharp(join(poursSrc, file)).metadata();
  meta[name] = { w, h, palette: await paletteOf(join(poursSrc, file)) };
  console.log(line);
}

// The page prints each pour's scan size and colour key from this.
await writeFile(join(poursDst, "pours.json"), JSON.stringify(meta));

const { size: avatarSize } = await encode(
  sharp(join(SRC, "avatar.webp")).resize({ width: spec.avatar.width, withoutEnlargement: true }),
  spec.avatar.quality,
).toFile(join(DST, `avatar.${spec.format}`));
total += avatarSize;
count += 1;
console.log(`  ${"avatar".padEnd(10)} ${spec.avatar.width}w ${kb(avatarSize)}`);

// Referenced at 512x512 by the web manifest, so it passes through as PNG.
await copyFile(join(SRC, "favicon.png"), join(DST, "favicon.png"));
total += (await stat(join(DST, "favicon.png"))).size;

console.log(
  `\n${count} variants in ${spec.format}, ${(total / 1e6).toFixed(1)}MB, ` +
    `in ${((Date.now() - started) / 1000).toFixed(1)}s`,
);
