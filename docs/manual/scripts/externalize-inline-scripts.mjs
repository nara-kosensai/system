// VitePress が各ページに埋め込む <script>（ダークモードの判定・ハッシュ表など）を外部ファイルに出す。
// 配信側の CSP が script-src 'self'（埋め込みスクリプト不可）のため。
// 使い方: node scripts/externalize-inline-scripts.mjs <dist>
import { createHash } from 'node:crypto';
import { mkdir, readdir, readFile, writeFile } from 'node:fs/promises';
import path from 'node:path';

const dist = path.resolve(process.argv[2] ?? '.vitepress/dist');
const base = '/manual/';
const outDir = path.join(dist, 'assets', 'inline');
await mkdir(outDir, { recursive: true });

async function* walk(dir) {
  for (const e of await readdir(dir, { withFileTypes: true })) {
    const p = path.join(dir, e.name);
    if (e.isDirectory()) yield* walk(p);
    else if (e.isFile() && p.endsWith('.html')) yield p;
  }
}

// src のない <script ...>本文</script> だけを対象にする（JSON のデータ用 type は除く）
const inline = /<script((?:\s[^>]*)?)>([\s\S]*?)<\/script>/g;
let pages = 0;
let moved = 0;
for await (const file of walk(dist)) {
  const html = await readFile(file, 'utf8');
  const next = [];
  let last = 0;
  for (const m of html.matchAll(inline)) {
    const [whole, attrs, body] = m;
    if (/\ssrc\s*=/.test(attrs) || !body.trim()) continue;
    if (
      /type\s*=\s*["']?(application\/json|application\/ld\+json|importmap|speculationrules)/i.test(
        attrs,
      )
    )
      continue;
    const name = createHash('sha256').update(body).digest('base64url').slice(0, 16) + '.js';
    await writeFile(path.join(outDir, name), body);
    const keep = attrs;
    next.push(
      html.slice(last, m.index),
      `<script${keep} src="${base}assets/inline/${name}"></script>`,
    );
    last = m.index + whole.length;
    moved++;
  }
  if (last > 0) {
    next.push(html.slice(last));
    await writeFile(file, next.join(''));
    pages++;
  }
}
console.log(
  `externalize-inline-scripts: ${pages} ページ・${moved} 個のスクリプトを外部ファイルにしました`,
);
