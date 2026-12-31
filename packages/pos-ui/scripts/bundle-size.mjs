/*
 * 入口の初回の読み込みの大きさ（JavaScript と CSS の gzip）。dist/ のビルド後に実行する。
 * 対象: dist/m/index.html（来場者。21-FR-82 の目安 100KB gz）と dist/index.html（店舗側）。
 * HTML の <script type="module">・<link rel="modulepreload">・<link rel="stylesheet"> を読み、その中身を数える（遅延の読み込みは含まない）。
 */
import { readFileSync, existsSync } from 'node:fs';
import { gzipSync } from 'node:zlib';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const dist = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..', 'dist');

function initialAssets(htmlPath) {
  const html = readFileSync(htmlPath, 'utf8');
  const refs = [
    ...html.matchAll(/<(?:script|link)[^>]*?(?:src|href)="(\/[^"]+\.(?:js|css))"/g),
  ].map((m) => m[1]);
  return [...new Set(refs)].map((ref) => path.join(dist, ref));
}

function measure(label, files) {
  let raw = 0;
  let gz = 0;
  const rows = [];
  for (const f of files) {
    if (!existsSync(f)) continue;
    const buf = readFileSync(f);
    raw += buf.length;
    const z = gzipSync(buf, { level: 9 }).length;
    gz += z;
    rows.push(
      `  ${path.relative(dist, f).padEnd(36)} ${(buf.length / 1024).toFixed(1).padStart(8)} KB  gz ${(z / 1024).toFixed(1).padStart(6)} KB`,
    );
  }
  console.log(`${label}`);
  console.log(rows.join('\n'));
  const jsGz = files
    .filter((f) => f.endsWith('.js') && existsSync(f))
    .reduce((s, f) => s + gzipSync(readFileSync(f), { level: 9 }).length, 0);
  console.log(
    `  total: ${(raw / 1024).toFixed(1)} KB raw, ${(gz / 1024).toFixed(1)} KB gz (JS only: ${(jsGz / 1024).toFixed(1)} KB gz)\n`,
  );
  return jsGz;
}

const visitor = measure(
  '来場者の入口（dist/m/index.html）',
  initialAssets(path.join(dist, 'm/index.html')),
);
const staff = measure(
  '店舗側の入口（dist/index.html。遅延の画面は含まない）',
  initialAssets(path.join(dist, 'index.html')),
);
const budget = 100 * 1024;
console.log(
  `来場者の JavaScript: ${(visitor / 1024).toFixed(1)} KB gz（目安 100 KB gz: ${visitor <= budget ? '満たす' : '超過'}）`,
);
console.log(`店舗側の JavaScript（初回）: ${(staff / 1024).toFixed(1)} KB gz`);
