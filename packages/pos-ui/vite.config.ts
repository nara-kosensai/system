/*
 * POS の Web アプリ（SPEC-21 §7・21-FR-80〜83）。2つの入口を1つのビルドで作る:
 *   - 店舗側（レジ・キッチン・呼び出し表示・管理）: index.html → dist/index.html
 *   - 来場者（モバイルオーダー）: m/index.html → dist/m/index.html（別の PWA。scope は /m/）
 *
 * サーバーの配り方（pos.nara-kosensai.com）:
 *   - /m/ で始まるパスで拡張子のないもの（/m/、/m/ABC、/m/orders）は dist/m/index.html を返す
 *   - それ以外で、ファイルのないパスは dist/index.html を返す（SPA の戻り。/api/ と /backchannel-logout は API へ）
 *   - /sw.js は dist/sw.js（scope /）、/m/sw.js は dist/m/sw.js（scope /m/）。キャッシュの見出しは sw.js と index.html だけ短く
 *
 * 開発: `pnpm --filter @kosensai/pos-ui dev`（port 3010）。/api と /backchannel-logout は POS_API_URL（既定 http://localhost:3003）へ送る。
 */
import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import path from 'node:path';
import { defineConfig, type Plugin } from 'vite';
import { minifyPublicJs } from '../ui/vite/minifyPublicJs.ts';

const apiTarget = process.env.POS_API_URL || 'http://localhost:3003';

/** /m/ の画面（拡張子のないパス）は m/index.html に送る。開発サーバーとプレビューで同じ規則 */
function mobileFallback(): Plugin {
  const rewrite = (req: { url?: string }) => {
    const url = req.url ?? '';
    const [pathname = '', query = ''] = url.split('?');
    const isPage =
      pathname === '/m' || (pathname.startsWith('/m/') && !path.posix.extname(pathname));
    if (isPage) req.url = `/m/index.html${query ? `?${query}` : ''}`;
  };
  return {
    name: 'pos-mobile-fallback',
    configureServer(server) {
      server.middlewares.use((req, _res, next) => {
        rewrite(req);
        next();
      });
    },
    configurePreviewServer(server) {
      server.middlewares.use((req, _res, next) => {
        rewrite(req);
        next();
      });
    },
  };
}

export default defineConfig({
  plugins: [mobileFallback(), react(), tailwindcss(), minifyPublicJs()],
  resolve: { alias: { '@': path.resolve(import.meta.dirname, 'src') } },
  server: {
    port: 3010,
    strictPort: true,
    proxy: {
      '/api': { target: apiTarget },
      '/backchannel-logout': { target: apiTarget },
    },
  },
  preview: { port: 3011 },
  build: {
    target: 'es2022',
    outDir: 'dist',
    emptyOutDir: true,
    sourcemap: false,
    // フォントは data: の URI にせず別ファイルにする（CSP の font-src は self。data: は通らない）
    assetsInlineLimit: (file) => (file.endsWith('.woff2') ? false : undefined),
    rollupOptions: {
      input: {
        index: path.resolve(import.meta.dirname, 'index.html'),
        m: path.resolve(import.meta.dirname, 'm/index.html'),
      },
    },
  },
});
