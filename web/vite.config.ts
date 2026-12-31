import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import path from 'node:path';
import { defineConfig, type Plugin } from 'vite';
import { VitePWA } from 'vite-plugin-pwa';
import { minifyPublicJs } from '../packages/ui/vite/minifyPublicJs.ts';

// PDF の表示（pdf.js）に要る文字の対応表・標準のフォント・代わりの wasm を、dist/pdfjs/ と同じ口で配る。
// 本番は dist/pdfjs/ に出し、開発サーバーは同じパスを返す（ファイル名は一覧にあるものだけ）
const PDFJS_ROOT = path.resolve(import.meta.dirname, 'node_modules/pdfjs-dist');
const PDFJS_DIRS = ['cmaps', 'standard_fonts', 'wasm'] as const;
/** 配るファイル。wasm は JS の代わり（*_nowasm_fallback.js）だけ使う */
function pdfjsFiles(dir: (typeof PDFJS_DIRS)[number]): string[] {
  const all = readdirSync(path.join(PDFJS_ROOT, dir));
  return dir === 'wasm' ? all.filter((f) => f.endsWith('_nowasm_fallback.js')) : all;
}
const MIME: Record<string, string> = {
  '.js': 'text/javascript',
  '.wasm': 'application/wasm',
};

function pdfjsAssets(): Plugin {
  return {
    name: 'pdfjs-assets',
    generateBundle() {
      for (const dir of PDFJS_DIRS)
        for (const f of pdfjsFiles(dir))
          this.emitFile({
            type: 'asset',
            fileName: `pdfjs/${dir}/${f}`,
            source: readFileSync(path.join(PDFJS_ROOT, dir, f)),
          });
    },
    configureServer(server) {
      server.middlewares.use('/pdfjs', (req, res, next) => {
        // req.url は /cmaps/名前 の形（先頭の /pdfjs は外れている）
        const m = /^\/(cmaps|standard_fonts|wasm)\/([^/?#]+)$/.exec(req.url ?? '');
        const dir = m?.[1] as (typeof PDFJS_DIRS)[number] | undefined;
        const name = m?.[2];
        if (!dir || !name || !pdfjsFiles(dir).includes(decodeURIComponent(name))) return next();
        const file = path.join(PDFJS_ROOT, dir, decodeURIComponent(name));
        if (!statSync(file).isFile()) return next();
        res.setHeader('Content-Type', MIME[path.extname(file)] ?? 'application/octet-stream');
        res.end(readFileSync(file));
      });
    },
  };
}

export default defineConfig({
  plugins: [
    {
      // Vite は環境によって 127.0.0.1 の URL を表示するが、API は AUTH_URL（localhost）以外のオリジンを拒否し、
      // パスキーも localhost でしか使えない。開発サーバーの画面は localhost に寄せる
      name: 'redirect-loopback-to-localhost',
      configureServer(server) {
        server.middlewares.use((req, res, next) => {
          const host = req.headers.host ?? '';
          if (!host.startsWith('127.0.0.1:') || !req.headers.accept?.includes('text/html'))
            return next();
          res.writeHead(302, {
            Location: `http://${host.replace('127.0.0.1', 'localhost')}${req.url}`,
          });
          res.end();
        });
      },
    },
    react(),
    tailwindcss(),
    minifyPublicJs(),
    pdfjsAssets(),
    VitePWA({
      // 新しい版は自動で入れ替えず、画面に「更新があります」を出して本人が反映する
      registerType: 'prompt',
      injectRegister: false,
      manifest: {
        name: 'Kosensai Online System',
        short_name: '奈良高専祭運営',
        description: '奈良高専祭運営アプリ',
        lang: 'ja',
        id: '/',
        start_url: '/',
        scope: '/',
        display: 'standalone',
        theme_color: '#1f7a38',
        background_color: '#ffffff',
        icons: [
          { src: '/icon-192.png', sizes: '192x192', type: 'image/png' },
          { src: '/icon-512.png', sizes: '512x512', type: 'image/png' },
          // Android が丸などの形に切り抜く用（端まで塗り、絵は中央の安全な範囲に収める）
          {
            src: '/icon-maskable-192.png',
            sizes: '192x192',
            type: 'image/png',
            purpose: 'maskable',
          },
          {
            src: '/icon-maskable-512.png',
            sizes: '512x512',
            type: 'image/png',
            purpose: 'maskable',
          },
        ],
      },
      workbox: {
        // フォントは事前に入れない（和文の字体は全部で数MB。使う文字の範囲のものだけ、見たときに取って覚える）
        globPatterns: ['**/*.{js,css,html,svg,png}'],
        // PDF の表示の塊（pdf.js と worker）と、文字の対応表・フォント・wasm は、PDF を開いたときだけ取る
        // ロゴは画面で使うもの（components/Logo.tsx の3つと、上の帯の白いロゴ）だけを入れる
        globIgnores: [
          // 開発用の人の切り替え（本番では使わない）
          'assets/DevUserSwitcher-*.js',
          'og.png',
          'logos/png/**',
          'logos/*.png',
          'logos/svg/kos-mark*.svg',
          'logos/svg/kos-logo-mono-black.svg',
          'logos/svg/kos-icon-square.svg',
          // PDF の表示の塊（pdf.js と worker）と、文字の対応表・フォント・wasm は、PDF を開いたときだけ取る
          'pdfjs/**',
          'assets/pdf-*.js',
          // お知らせの「見たまま」の編集。書くときだけ取る
          'assets/MarkdownVisual-*.js',
          'assets/pdf.*',
        ],
        runtimeCaching: [
          {
            urlPattern: /\/assets\/.+\.woff2$/,
            handler: 'CacheFirst',
            options: {
              cacheName: 'fonts',
              expiration: { maxEntries: 200, maxAgeSeconds: 60 * 60 * 24 * 365 },
            },
          },
        ],
        // 画面遷移は index.html に落とす。API と認証は Service Worker を通さない（個人情報をキャッシュしない）
        navigateFallback: '/index.html',
        // マニュアル（/manual/ と /manual.pdf）は SPA の画面ではないので、サーバーから取る
        navigateFallbackDenylist: [
          /^\/api\//,
          /^\/\.well-known\//,
          /^\/mcp$/,
          /^\/oauth\/(?!authorize)/,
          /^\/manual(?:[/.?]|$)/,
        ],
        maximumFileSizeToCacheInBytes: 4 * 1024 * 1024,
        cleanupOutdatedCaches: true,
      },
    }),
  ],
  resolve: { alias: { '@': path.resolve(import.meta.dirname, 'src') } },
  build: {
    // フォントは data: の URI にせず別ファイルにする（CSP は font-src 'self'。data: は通らない）
    assetsInlineLimit: (file) => (file.endsWith('.woff2') ? false : undefined),
    rollupOptions: {
      output: {
        // 変わらない部品を別ファイルにして、再デプロイ後もブラウザのキャッシュを使えるようにする
        manualChunks(id) {
          if (!id.includes('node_modules')) return undefined;
          if (/[\\/](react|react-dom|scheduler)[\\/]/.test(id)) return 'react';
          if (id.includes('react-router')) return 'router';
          return undefined;
        },
      },
    },
  },
  server: { port: 3000, proxy: { '/api': 'http://localhost:3001' } },
});
