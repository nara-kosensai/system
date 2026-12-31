import path from 'node:path';
import { defineConfig } from 'vitest/config';

export default defineConfig({
  resolve: { alias: { '@': path.resolve(import.meta.dirname, 'web/src') } },
  esbuild: { jsx: 'automatic' },
  test: {
    include: [
      'web/src/**/*.test.{ts,tsx}',
      'packages/*/src/**/*.test.ts',
      // 共通 UI（@kosensai/ui）。画面の部品のテストは jsdom で動かす
      'packages/ui/src/**/*.test.{ts,tsx}',
      // 模擬店のレジ・モバイルオーダー（SPEC-21）の Web アプリ。画面のテストは jsdom
      'packages/pos-ui/src/**/*.test.{ts,tsx}',
      // 認証の画面（services/accounts）の共通の部分。ブラウザの JavaScript を、ノードで試す
      'services/accounts/internal/webui/test/**/*.test.js',
    ],
    // 1件の上限。画面の描画を待つ上限（setup.ts の asyncUtilTimeout）より長くする
    testTimeout: 20_000,
    // 画面のテスト（*.test.tsx）は、ファイル先頭の `@vitest-environment jsdom` でブラウザ環境にする
    setupFiles: ['web/src/test/setup.ts'],
  },
});
