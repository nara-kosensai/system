import fs from 'node:fs';
import path from 'node:path';

const pkgRoot = path.resolve(import.meta.dirname, '..');
const distDir = path.join(pkgRoot, 'dist');
const webuiDir = path.resolve(pkgRoot, '../../services/accounts/internal/webui');
const outPagesDir = path.join(webuiDir, 'pages');
const outAssetsDir = path.join(webuiDir, 'assets');

// HTML と資産を services/accounts/internal/webui/ へコピーする。
// webui.go の assetRef（/ui/NAME、./NAME）に合うファイル名（[a-z0-9-]+\.(js|css|woff2|svg|png)）であることを検査する。
const assetNameRe = /^[a-z0-9-]+\.(?:js|css|woff2|svg|png)$/;

fs.rmSync(outPagesDir, { recursive: true, force: true });
fs.rmSync(outAssetsDir, { recursive: true, force: true });
fs.mkdirSync(outPagesDir, { recursive: true });
fs.mkdirSync(outAssetsDir, { recursive: true });

// Vite が出力した HTML（dist/pages/*.html）をコピー（crossorigin は同一 origin のため不要、そのままでも動くが削って簡潔にする）
const distPagesDir = path.join(distDir, 'pages');
for (const entry of fs.readdirSync(distPagesDir)) {
  if (!entry.endsWith('.html')) continue;
  let html = fs.readFileSync(path.join(distPagesDir, entry), 'utf8');
  html = html.replace(/\scrossorigin(?=\s|>|\/)/g, '');
  fs.writeFileSync(path.join(outPagesDir, entry), html);
}

// dist 直下の .js / .css / .woff2（フォント）/ .svg・.png（public/ のアイコン）をコピー
for (const entry of fs.readdirSync(distDir)) {
  const full = path.join(distDir, entry);
  if (!fs.statSync(full).isFile()) continue;
  if (!['.js', '.css', '.woff2', '.svg', '.png'].some((ext) => entry.endsWith(ext))) continue;
  if (!assetNameRe.test(entry)) {
    throw new Error(`sync-webui: asset name does not match webui.go assetRef: ${entry}`);
  }
  fs.copyFileSync(full, path.join(outAssetsDir, entry));
}

console.log(
  `sync-webui: copied ${fs.readdirSync(outPagesDir).length} pages and ${fs.readdirSync(outAssetsDir).length} assets`,
);
