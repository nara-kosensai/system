// ビルドの成果物（dist）の隣に、事前に圧縮した .zst・.gz を作る（SPEC-01 §7・19-NFR-06）。
// Go が SPA を配るとき（SPEC-02 の段1b）、要求ごとに圧縮せずにこの変種を返す。
// zstd は水準19・ウィンドウ 8MB 以下（ブラウザの上限）、gzip は水準9。元より小さくならない変種は作らない。
import { readdir, readFile, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { constants, gzipSync, zstdCompressSync } from 'node:zlib';

const MIN_SIZE = 1024;
const EXTENSIONS = new Set([
  '.js',
  '.mjs',
  '.css',
  '.html',
  '.svg',
  '.json',
  '.webmanifest',
  '.txt',
  '.xml',
  '.map',
]);

async function* walk(dir) {
  for (const e of await readdir(dir, { withFileTypes: true })) {
    const p = path.join(dir, e.name);
    if (e.isDirectory()) yield* walk(p);
    else if (e.isFile()) yield p;
  }
}

const dist = path.resolve(process.argv[2] ?? path.join(import.meta.dirname, '..', 'dist'));
let files = 0;
let before = 0;
let after = 0;
for await (const file of walk(dist)) {
  // index.html は Go が起動時に __SITE_URL__ を置き換えてから圧縮するので、ここでは作らない
  if (!EXTENSIONS.has(path.extname(file)) || file === path.join(dist, 'index.html')) continue;
  const src = await readFile(file);
  if (src.length < MIN_SIZE) continue;
  const zst = zstdCompressSync(src, {
    params: {
      [constants.ZSTD_c_compressionLevel]: 19,
      [constants.ZSTD_c_windowLog]: Math.min(23, Math.max(10, Math.ceil(Math.log2(src.length)))),
      [constants.ZSTD_c_checksumFlag]: 1,
    },
    pledgedSrcSize: src.length,
  });
  const gz = gzipSync(src, { level: 9 });
  if (zst.length < src.length) await writeFile(`${file}.zst`, zst);
  if (gz.length < src.length) await writeFile(`${file}.gz`, gz);
  files++;
  before += src.length;
  after += Math.min(zst.length, src.length);
}
console.log(
  `precompress: ${files} files, ${(before / 1024).toFixed(0)} KiB -> ${(after / 1024).toFixed(0)} KiB (zstd)`,
);
