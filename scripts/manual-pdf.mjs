// docs/manual/README.md から web/public/manual.pdf を作る。
// 実行: 別の場所で `npm i marked playwright-core` してから
//   NODE_PATH=<その場所>/node_modules node scripts/manual-pdf.mjs
// Chromium は Playwright が入れたものを使う（CHROMIUM_PATH で指定可）。
import { readFileSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { createRequire } from 'node:module';

// ESM の import は NODE_PATH を見ないので、require 経由で読む
const require = createRequire(import.meta.url);
const { marked } = require('marked');
const { chromium } = require('playwright-core');

const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const dir = resolve(root, 'docs/manual');
const body = marked.parse(readFileSync(resolve(dir, 'README.md'), 'utf8'));
const css = `
  body { font-family: 'Noto Sans JP', sans-serif; font-size: 10.5pt; line-height: 1.7; color: #1a1a1a; }
  h1 { font-size: 20pt; border-bottom: 3px solid #2563eb; padding-bottom: 6px; }
  h2 { font-size: 15pt; margin-top: 28px; border-left: 5px solid #2563eb; padding-left: 8px; break-after: avoid; }
  h3 { font-size: 12pt; margin-top: 20px; break-after: avoid; }
  table { border-collapse: collapse; width: 100%; margin: 10px 0; font-size: 9.5pt; break-inside: avoid; }
  th, td { border: 1px solid #ccc; padding: 4px 8px; vertical-align: top; }
  th { background: #f1f5f9; }
  td table, table table { border: 0; }
  img { max-width: 100%; height: auto; border-radius: 6px; }
  blockquote { margin: 10px 0; padding: 4px 12px; background: #f1f5f9; border-left: 4px solid #94a3b8; }
  code { background: #f1f5f9; padding: 0 3px; border-radius: 3px; }
  hr { border: 0; border-top: 1px solid #ddd; margin: 20px 0; }
  a { color: #2563eb; text-decoration: none; }
`;
const html = `<!doctype html><html lang="ja"><head><meta charset="utf-8"><title>Kosensai Online System 利用マニュアル</title><style>${css}</style></head><body>${body}</body></html>`;

const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH ?? undefined,
});
const page = await browser.newPage();
// 画像を相対パスで読むため、いったん docs/manual に置いて開く
const tmp = resolve(dir, '.build.html');
writeFileSync(tmp, html);
await page.goto(pathToFileURL(tmp).href, { waitUntil: 'load' });
rmSync(tmp);
await page.pdf({
  path: resolve(root, 'web/public/manual.pdf'),
  format: 'A4',
  margin: { top: '18mm', bottom: '18mm', left: '16mm', right: '16mm' },
  printBackground: true,
  displayHeaderFooter: true,
  headerTemplate: '<span></span>',
  footerTemplate:
    '<div style="width:100%;font-size:8px;text-align:center;color:#666"><span class="pageNumber"></span> / <span class="totalPages"></span></div>',
});
await browser.close();
