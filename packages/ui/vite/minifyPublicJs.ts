import { readdir, readFile, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { minify, type Plugin, type ResolvedConfig } from 'vite';

/**
 * public の .js を、ビルドの出力の中で圧縮する（コメント・改行・空白を消し、関数の中の名前を短くする）。
 * Vite は public のファイルをそのまま写すだけで、圧縮しない。元のファイルは書き換えない。
 * writeBundle で行うのは、Service Worker の一覧（vite-plugin-pwa。closeBundle）に圧縮後の内容を載せるため。
 */
export function minifyPublicJs(): Plugin {
  let config: ResolvedConfig;
  return {
    name: 'kosensai-minify-public-js',
    apply: 'build',
    configResolved(resolved) {
      config = resolved;
    },
    async writeBundle() {
      const { publicDir } = config;
      if (!publicDir || !config.build.copyPublicDir) return;
      const outDir = path.resolve(config.root, config.build.outDir);
      const files = (await readdir(publicDir, { recursive: true })).filter((f) =>
        f.endsWith('.js'),
      );
      await Promise.all(
        files.map(async (file) => {
          const source = await readFile(path.join(publicDir, file), 'utf8');
          // <script> や Service Worker で読む素の JS なので、モジュールとして扱わない（グローバルの名前を変えない）
          const { code, errors } = await minify(file, source, { module: false });
          if (errors.length > 0)
            throw new Error(
              `public/${file} を圧縮できません: ${errors.map((e) => e.message).join(' / ')}`,
            );
          await writeFile(path.join(outDir, file), code);
        }),
      );
    },
  };
}
