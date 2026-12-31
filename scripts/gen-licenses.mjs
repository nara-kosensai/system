#!/usr/bin/env node
// 使用しているライブラリのライセンス情報を web/public/licenses.json に書き出す。
// 設定の「Copyright」ページが、このファイルを読んで表示する。
// licenses.json は誰でも読めるので、サーバー側のライブラリは Go の本体だけを載せる
// （名前と版から既知の脆弱性を探されないため）。載せないものも、ライセンスの検査はする。
// 依存を変えたら `pnpm gen:licenses` で作り直し、生成された licenses.json をコミットする。
// Node の標準ライブラリだけを使う（新しい依存は入れない）。

import { execFileSync } from 'node:child_process';
import {
  existsSync,
  readFileSync,
  readdirSync,
  realpathSync,
  statSync,
  writeFileSync,
} from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const OUT = path.join(ROOT, 'web', 'public', 'licenses.json');

/** 画面（npm）の配布物の根。ここから dependencies を再帰でたどる */
const NPM_ROOTS = ['web', 'packages/ui', 'packages/sso', 'packages/accounts-ui', 'packages/pos-ui'];
/** サーバー（Go）。配布するバイナリのコマンドごとに依存を集める */
const GO_SERVICES = [
  { dir: 'services/system', pkg: './cmd/hr' },
  { dir: 'services/accounts', pkg: './cmd/accounts' },
  { dir: 'services/pos', pkg: './cmd/pos' },
];
// go list の出力: モジュールのパス・版・置き場所（タブ区切り）
const GO_LIST_FORMAT =
  '{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}';
const GO_ENV = { GOWORK: 'off', GOOS: 'linux', GOARCH: 'amd64', CGO_ENABLED: '0' };

// 利用マニュアル（VitePress）の画面に入るのは vitepress と vue の一部だけ。
// vue のビルド用（SFC のコンパイラと SSR の描画）は配布物に入らないので、たどらない。
const VUE_BUILD_ONLY = new Set(['@vue/compiler-sfc', '@vue/server-renderer']);

/** HiGHS（最適化ソルバー。services/system の Dockerfile でビルドする）の MIT 全文 */
const HIGHS_VERSION_FILE = path.join(ROOT, 'services', 'system', 'Dockerfile');
const HIGHS_LICENSE_TEXT = `MIT License

Copyright (c) 2026 HiGHS

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
`;

/** 全文のファイル（見出しの語で選ぶ。NOTICE などは全文に入れるが、ライセンスの判定には使わない） */
const LICENSE_FILE = /^(licen[cs]e|copying|notice|unlicense)/i;
const LICENSE_TYPE_FILE = /^(licen[cs]e|copying|unlicense)/i;
/** コードのファイルは全文に入れない */
const CODE_FILE = /\.(?:[cm]?[jt]sx?|go|json|map|css|ya?ml)$/i;

const warnings = [];

/** 改行を \n にそろえ、末尾の空白を落とす */
function normalizeText(s) {
  return s
    .replace(/^\uFEFF/, '')
    .replace(/\r\n?/g, '\n')
    .trimEnd();
}

function isFile(p) {
  return statSync(p).isFile();
}

/** パッケージ直下の全文のファイル（ファイルだけ。コードは除く）。名前順 */
function licenseTextFiles(dir) {
  return readdirSync(dir)
    .filter((f) => LICENSE_FILE.test(f) && !CODE_FILE.test(f) && isFile(path.join(dir, f)))
    .sort(simpleCompare);
}

/** ライセンスの種類の判定に使うファイル（NOTICE は除く） */
function licenseTypeFiles(dir) {
  return licenseTextFiles(dir).filter((f) => LICENSE_TYPE_FILE.test(f));
}

function simpleCompare(a, b) {
  return a < b ? -1 : a > b ? 1 : 0;
}

/**
 * AGPL（GNU Affero General Public License）を含むものを止める。
 * 全文の見出しで判定する（GPL-3.0 の本文の第13条も Affero に触れるので、語の検索だけでは判定しない）。
 */
function assertNotAgplText(where, text) {
  // 見出し（最初の3行）だけを見る。GPL-3.0 の本文には Affero という語が出るため
  const title = text
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)
    .slice(0, 3)
    .join(' ');
  if (/GNU Affero General Public License/i.test(title)) {
    throw new Error(`AGPL のライセンスの全文を検出したので止めます: ${where}`);
  }
}

function assertNotAgplLicense(where, license) {
  if (/AGPL|Affero/i.test(license)) {
    throw new Error(`AGPL を含むライセンスを検出したので止めます: ${where}（${license}）`);
  }
}

// 全文からライセンスの種類を判定する。上にあるほど先に調べる（BSD-3 は BSD-2 より前）
const LICENSE_RULES = [
  ['Apache-2.0', /Apache License,? Version 2\.0/i],
  ['MPL-2.0', /Mozilla Public License,? Version 2\.0/i],
  ['GPL-3.0', /GNU GENERAL PUBLIC LICENSE,? Version 3/i],
  ['GPL-2.0', /GNU GENERAL PUBLIC LICENSE,? Version 2/i],
  ['BSD-3-Clause', /Redistribution and use in source and binary forms.*Neither the name/i],
  ['BSD-2-Clause', /Redistribution and use in source and binary forms/i],
  [
    'ISC',
    /Permission to use, copy, modify, and\/or distribute this software for any purpose with or without fee is hereby granted/i,
  ],
  ['MIT', /Permission is hereby granted, free of charge, to any person obtaining a copy/i],
  ['Unlicense', /free and unencumbered software released into the public domain/i],
];

/** 全文に含まれるすべての種類（1つのファイルに複数のライセンスが並ぶことがある）。判定できなければ空 */
function detectLicenses(where, text) {
  assertNotAgplText(where, text);
  const flat = text.replace(/\s+/g, ' ');
  const ids = LICENSE_RULES.filter(([, re]) => re.test(flat)).map(([id]) => id);
  // BSD-3-Clause の全文は BSD-2-Clause の条件も満たすので、BSD-3-Clause だけにする
  return ids.includes('BSD-3-Clause') ? ids.filter((id) => id !== 'BSD-2-Clause') : ids;
}

/** ライセンスの種類を全文から決める。複数なら " AND " で繋ぐ。1つでも判定できなければ止める */
function licenseFromFiles(where, files) {
  if (files.length === 0) throw new Error(`ライセンスの全文がなく、種類を判定できません: ${where}`);
  const ids = files.flatMap((f) => {
    const found = detectLicenses(`${where} ${path.basename(f)}`, readFileSync(f, 'utf8'));
    if (found.length === 0)
      throw new Error(`ライセンスの種類を判定できません（推測しません）: ${where} ${f}`);
    return found;
  });
  return [...new Set(ids)].sort(simpleCompare).join(' AND ');
}

/** package.json の homepage / repository を https の URL にできるときだけ返す */
function httpsUrl(raw) {
  const value = typeof raw === 'object' && raw !== null ? raw.url : raw;
  if (typeof value !== 'string') return undefined;
  let s = value.trim().replace(/^git\+/, '');
  s = s.replace(/^git@([^:]+):/, 'https://$1/').replace(/\.git$/, '');
  return /^https:\/\/\S+$/.test(s) ? s : undefined;
}

/** package.json の license（文字列・オブジェクト・旧 licenses 配列）。無ければ全文から判定する */
function npmLicense(pj, dir) {
  const where = `${pj.name}@${pj.version}`;
  let license;
  if (typeof pj.license === 'string' && pj.license.trim() && !/^see license/i.test(pj.license)) {
    license = pj.license.trim();
  } else if (pj.license && typeof pj.license === 'object' && typeof pj.license.type === 'string') {
    license = pj.license.type.trim();
  } else if (Array.isArray(pj.licenses) && pj.licenses.length > 0) {
    // 旧形式の licenses 配列は、どれか1つを選ぶ意味（OR）
    license = pj.licenses
      .map((l) => (typeof l === 'string' ? l : l?.type))
      .filter((t) => typeof t === 'string' && t.trim())
      .map((t) => t.trim())
      .join(' OR ');
  }
  if (!license)
    license = licenseFromFiles(
      where,
      licenseTypeFiles(dir).map((f) => path.join(dir, f)),
    );
  assertNotAgplLicense(where, license);
  return license;
}

// ---- npm（pnpm の node_modules を realpath から上へたどって解決する） ----

/** fromDir から上へ node_modules/<name>/package.json を探す（exports の制限を避けるため require.resolve は使わない） */
function resolveFrom(fromDir, name) {
  let d = fromDir;
  for (;;) {
    const cand = path.join(d, 'node_modules', name);
    if (existsSync(path.join(cand, 'package.json'))) return realpathSync(cand);
    const up = path.dirname(d);
    if (up === d) return null;
    d = up;
  }
}

const readPkgJson = (dir) => JSON.parse(readFileSync(path.join(dir, 'package.json'), 'utf8'));

/** 配布物に入らない（開発用・型定義）ものは除く */
const isExcludedNpm = (name) =>
  name === '@tailwindcss/vite' || name.startsWith('@kosensai/') || name.startsWith('@types/');

/** dir（realpath）→ { pj, recurse }。同じ場所は1回だけ */
const npmDirs = new Map();
const npmQueue = [];

/** name を fromDir から解決して登録する。登録した場所（realpath）を返す */
function addNpm(name, fromDir, { required, skip, recurse = true }) {
  if (isExcludedNpm(name) || skip?.has(name)) return null;
  const dir = resolveFrom(fromDir, name);
  if (!dir) {
    if (required) {
      throw new Error(`必須の依存が見つかりません: ${name}（${path.relative(ROOT, fromDir)}）`);
    }
    return null; // optional で未導入
  }
  if (!npmDirs.has(dir)) {
    npmDirs.set(dir, { pj: readPkgJson(dir), recurse });
    if (recurse) npmQueue.push(dir);
  }
  return dir;
}

function expandNpm(dir) {
  const { pj } = npmDirs.get(dir);
  const skip = pj.name === 'vue' ? VUE_BUILD_ONLY : undefined;
  for (const n of Object.keys(pj.dependencies ?? {})) {
    addNpm(n, dir, { required: true, skip });
  }
  for (const n of Object.keys(pj.optionalDependencies ?? {})) {
    addNpm(n, dir, { required: false, skip });
  }
}

function collectNpm() {
  // 画面の根（配布物の dependencies）
  for (const root of NPM_ROOTS) {
    const dir = realpathSync(path.join(ROOT, root));
    for (const n of Object.keys(readPkgJson(dir).dependencies ?? {})) {
      addNpm(n, dir, { required: true });
    }
  }
  // Service Worker に入る workbox-*（vite-plugin-pwa → workbox-build の workbox- 系と、workbox-window）
  const web = realpathSync(path.join(ROOT, 'web'));
  addNpm('workbox-window', web, { required: true });
  const pwaDir = resolveFrom(web, 'vite-plugin-pwa');
  if (!pwaDir)
    throw new Error('vite-plugin-pwa が見つかりません（pnpm install を実行してください）');
  const buildDir = resolveFrom(pwaDir, 'workbox-build');
  if (!buildDir) throw new Error('workbox-build が見つかりません（vite-plugin-pwa の依存）');
  for (const n of Object.keys(readPkgJson(buildDir).dependencies ?? {})) {
    if (n.startsWith('workbox-') && n !== 'workbox-build') addNpm(n, buildDir, { required: true });
  }
  // 利用マニュアル（VitePress）: vitepress は1件だけ（再帰しない）。その依存の vue は再帰する
  const manual = realpathSync(path.join(ROOT, 'docs', 'manual'));
  const vitepressDir = addNpm('vitepress', manual, { required: true, recurse: false });
  addNpm('vue', vitepressDir, { required: true });

  while (npmQueue.length > 0) expandNpm(npmQueue.shift());
  return [...npmDirs.entries()].map(([dir, { pj }]) => ({
    dir,
    name: pj.name,
    version: pj.version,
    license: npmLicense(pj, dir),
    url: httpsUrl(pj.homepage) ?? httpsUrl(pj.repository),
    files: licenseTextFiles(dir).map((f) => path.join(dir, f)),
  }));
}

// ---- Go ----

function goList(svc) {
  const cwd = path.join(ROOT, svc.dir);
  let out;
  try {
    out = execFileSync('go', ['list', '-deps', '-f', GO_LIST_FORMAT, svc.pkg], {
      cwd,
      env: { ...process.env, ...GO_ENV },
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'pipe'],
    });
  } catch (e) {
    throw new Error(
      `go list に失敗しました（${svc.dir}）。先に go mod download を実行してください。\n${e.stderr ?? e.message}`,
      { cause: e },
    );
  }
  return out
    .split('\n')
    .filter(Boolean)
    .map((line) => {
      const [p, v, d] = line.split('\t');
      return { path: p, version: v, dir: d, service: svc.dir };
    });
}

function collectGo() {
  const byKey = new Map();
  for (const svc of GO_SERVICES) {
    for (const m of goList(svc)) {
      if (!m.path || m.path.startsWith('github.com/fumikun/')) continue;
      if (!m.version || !m.dir || !existsSync(m.dir)) {
        throw new Error(
          `モジュールが見つかりません: ${m.path}@${m.version}（${svc.dir}）。先に go mod download を実行してください。`,
        );
      }
      const key = `${m.path}@${m.version}`;
      if (!byKey.has(key)) byKey.set(key, m);
    }
  }
  const out = [...byKey.values()].map((m) => {
    const where = `${m.path}@${m.version}`;
    const files = licenseTextFiles(m.dir).map((f) => path.join(m.dir, f));
    return {
      name: m.path,
      version: m.version,
      license: licenseFromFiles(
        where,
        licenseTypeFiles(m.dir).map((f) => path.join(m.dir, f)),
      ),
      url: `https://pkg.go.dev/${m.path}`,
      files,
    };
  });
  // Go の標準ライブラリ（版は services/system/go.mod の toolchain 行）
  const goMod = readFileSync(path.join(ROOT, 'services', 'system', 'go.mod'), 'utf8');
  const toolchain = /^toolchain\s+(\S+)/m.exec(goMod)?.[1];
  if (!toolchain) throw new Error('services/system/go.mod に toolchain 行がありません');
  const goroot = execFileSync('go', ['env', 'GOROOT'], {
    cwd: path.join(ROOT, 'services', 'system'),
    env: { ...process.env, ...GO_ENV },
    encoding: 'utf8',
  }).trim();
  const rootLicense = path.join(goroot, 'LICENSE');
  out.push({
    name: 'Go',
    version: toolchain,
    license: licenseFromFiles(`Go ${toolchain}`, [rootLicense]),
    files: [rootLicense],
  });
  return out;
}

// ---- その他 ----

function collectOther() {
  const dockerfile = readFileSync(HIGHS_VERSION_FILE, 'utf8');
  const version = /^ARG HIGHS_VERSION=(\S+)/m.exec(dockerfile)?.[1];
  if (!version) throw new Error('services/system/Dockerfile に ARG HIGHS_VERSION がありません');
  return [
    {
      name: 'HiGHS',
      version,
      license: 'MIT',
      url: 'https://github.com/ERGO-Code/HiGHS',
      files: [],
      texts: [HIGHS_LICENSE_TEXT],
    },
  ];
}

// ---- まとめ ----

const cmpStr = simpleCompare;

/** 公開する licenses.json に載せるか。画面（npm）と Go の本体だけ */
const isPublic = (e) => e.ecosystem === 'npm' || (e.ecosystem === 'go' && e.name === 'Go');

function main() {
  const entries = [
    ...collectNpm().map((e) => ({ ...e, ecosystem: 'npm' })),
    ...collectGo().map((e) => ({ ...e, ecosystem: 'go' })),
    ...collectOther().map((e) => ({ ...e, ecosystem: 'other' })),
  ];

  // name+version で重複を除き、名前順→版順に並べる（単純な比較）
  const unique = new Map();
  for (const e of entries) {
    const key = `${e.name}@${e.version}`;
    if (!unique.has(key)) unique.set(key, e);
  }
  const sorted = [...unique.values()].sort(
    (a, b) => cmpStr(a.name, b.name) || cmpStr(a.version, b.version),
  );

  const texts = [];
  const textIndex = new Map();
  const addText = (t) => {
    if (!textIndex.has(t)) {
      textIndex.set(t, texts.length);
      texts.push(t);
    }
    return textIndex.get(t);
  };

  const packages = sorted.flatMap((e) => {
    const where = `${e.name}@${e.version}`;
    const bodies = e.texts ?? e.files.map((f) => normalizeText(readFileSync(f, 'utf8')));
    const nonEmpty = bodies.filter((t) => t.length > 0);
    // 検査は、公開しないものにもかける
    assertNotAgplLicense(where, e.license);
    for (const t of nonEmpty) assertNotAgplText(where, t);
    if (nonEmpty.length === 0) warnings.push(where);
    if (!isPublic(e)) return [];
    const ids = [...new Set(nonEmpty.map(addText))].sort((a, b) => a - b);
    const pkg = { name: e.name, version: e.version, license: e.license, ecosystem: e.ecosystem };
    if (e.url) pkg.url = e.url;
    pkg.text = ids;
    return [pkg];
  });

  const json = `${JSON.stringify({ packages, texts }, null, 2)}\n`;
  writeFileSync(OUT, json);

  // 結果の表示（確認用）
  const byEco = {};
  const byLicense = {};
  for (const p of packages) {
    byEco[p.ecosystem] = (byEco[p.ecosystem] ?? 0) + 1;
    byLicense[p.license] = (byLicense[p.license] ?? 0) + 1;
  }
  console.log(
    `検査: ${sorted.length} 件・公開: ${packages.length} 件（npm ${byEco.npm ?? 0}・go ${byEco.go ?? 0}）`,
  );
  console.log(
    `texts: ${texts.length}・${Buffer.byteLength(json)} バイト → ${path.relative(ROOT, OUT)}`,
  );
  console.log(
    `licenses: ${Object.entries(byLicense)
      .sort((a, b) => b[1] - a[1] || cmpStr(a[0], b[0]))
      .map(([l, n]) => `${l} ${n}`)
      .join('、')}`,
  );
  console.log('AGPL の検査: 0 件（検出したら止めて、licenses.json は書かない）');
  if (warnings.length > 0) {
    console.error(`警告: 全文が見つからないパッケージ（${warnings.length} 件。text は空）`);
    for (const w of warnings) console.error(`  - ${w}`);
  }
}

try {
  main();
} catch (e) {
  console.error(`gen-licenses: ${e.message}`);
  process.exit(1);
}
