import { defineConfig } from 'vite-plus';

// Vite+ のタスク（`vp run`）の設定。使うのは `vp test` と結果のキャッシュで、画面のビルドは各パッケージの Vite のまま。
// Vitest の設定は vitest.config.ts にある
// ルートの package.json の `vite` は、vite-plus が使う版（`pnpm exec vp toolchain vite-plus-core`）と揃える。
// ずれると vitest が二重に入り、rejects.toThrow などの試験が落ちる
export default defineConfig({
  run: {
    tasks: {
      // package.json の script と同じ名前は付けられないので、`pnpm test` からこの名前で呼ぶ。
      // 読んだファイルは自動で記録され、どれも変わっていなければ前の結果を出す（失敗した結果は残らない）
      'test:unit': {
        command: 'vp test run',
        // 日時の試験の結果が変わるので、タイムゾーンが違えば流し直す
        cache: { env: ['TZ'] },
      },
    },
  },
});
