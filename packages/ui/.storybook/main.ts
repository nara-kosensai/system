import type { StorybookConfig } from '@storybook/react-vite';
import tailwindcss from '@tailwindcss/vite';

const config: StorybookConfig = {
  stories: ['../src/**/*.stories.@(ts|tsx)'],
  core: {
    disableTelemetry: true,
  },
  // _headers（Cloudflare Workers の静的配信の設定。検索結果に出さない）を出力に入れる
  staticDirs: ['./static'],
  addons: ['@storybook/addon-docs', '@storybook/addon-a11y'],
  framework: {
    name: '@storybook/react-vite',
    options: {},
  },
  viteFinal: (viteConfig) => {
    // Tailwind の class を、ストーリーでも本体と同じように生成する
    viteConfig.plugins = [...(viteConfig.plugins ?? []), tailwindcss()];
    // フォントは data: の URI にせず別ファイルにする（本体と同じ読み込みの仕方）
    viteConfig.build = {
      ...viteConfig.build,
      assetsInlineLimit: (file: string) => (file.endsWith('.woff2') ? false : undefined),
    };
    return viteConfig;
  },
};

export default config;
