import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import path from 'node:path';
import { defineConfig } from 'vite';

const pagesDir = path.resolve(import.meta.dirname, 'pages');

export default defineConfig({
  base: '/ui/',
  plugins: [react(), tailwindcss()],
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    cssCodeSplit: false,
    // フォントは data: の URI にせず別ファイルにする（webui は /ui/ の資産として配る）
    assetsInlineLimit: (file) => (file.endsWith('.woff2') ? false : undefined),
    modulePreload: false,
    rollupOptions: {
      preserveEntrySignatures: 'exports-only',
      input: {
        lib: path.resolve(import.meta.dirname, 'src/lib.ts'),
        login: path.resolve(pagesDir, 'login.html'),
        'second-factor': path.resolve(pagesDir, 'second-factor.html'),
        consent: path.resolve(pagesDir, 'consent.html'),
        'logged-out': path.resolve(pagesDir, 'logged-out.html'),
        saml: path.resolve(pagesDir, 'saml-continue.html'),
        settings: path.resolve(pagesDir, 'settings.html'),
        admin: path.resolve(pagesDir, 'admin.html'),
      },
      output: {
        entryFileNames: '[name].js',
        chunkFileNames: '[name].js',
        assetFileNames(info) {
          const name = info.names?.[0] ?? info.name ?? '';
          if (name.endsWith('.css')) return 'app.css';
          // フォントは名前を小文字と - だけにする（webui.go と sync-webui.mjs の名前の規則に合わせる）
          if (name.endsWith('.woff2')) {
            const slug = name
              .slice(0, -'.woff2'.length)
              .toLowerCase()
              .replace(/[^a-z0-9]+/g, '-');
            return `font-${slug}.woff2`;
          }
          return '[name][extname]';
        },
        manualChunks(id) {
          const normalized = id.replace(/\\/g, '/');
          if (normalized.endsWith('/packages/accounts-ui/src/lib.ts')) return 'lib';
          if (
            normalized.includes('/node_modules/') ||
            normalized.includes('/packages/ui/') ||
            normalized.includes('/packages/accounts-ui/src/components/') ||
            normalized.endsWith('/packages/accounts-ui/src/mount.tsx')
          ) {
            return 'ui';
          }
          return undefined;
        },
      },
    },
  },
});
