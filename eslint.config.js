import js from '@eslint/js';
import globals from 'globals';
import tseslint from 'typescript-eslint';
import reactHooks from 'eslint-plugin-react-hooks';
import prettier from 'eslint-config-prettier';

const NO_POPUP = [
  {
    selector: "NewExpression[callee.property.name='Popup'], NewExpression[callee.name='Popup']",
    message: 'maplibre の Popup は使わない（HTML の整形による XSS を避ける）',
  },
  {
    selector: 'CallExpression[callee.property.name=/^(setHTML|setDOMContent)$/]',
    message: 'setHTML / setDOMContent は使わない（XSS を避ける）',
  },
];

export default tseslint.config(
  {
    ignores: [
      '**/dist/**',
      '**/.vitepress/cache/**',
      // ビルドの間だけできる一時ファイル（並列に流すと、読む前に消えて lint が落ちる）
      '**/.vitepress/.temp/**',
      '**/*.timestamp-*.mjs',
      '**/coverage/**',
      '**/storybook-static/**',
      // @kosensai/accounts-ui がビルドした成果物（元のソースは packages/accounts-ui）
      'services/accounts/internal/webui/assets/**',
    ],
  },
  js.configs.recommended,
  ...tseslint.configs.recommendedTypeChecked,
  {
    languageOptions: {
      globals: { ...globals.node, ...globals.browser },
      parserOptions: { projectService: true, tsconfigRootDir: import.meta.dirname },
    },
    rules: {
      '@typescript-eslint/no-floating-promises': 'error',
      '@typescript-eslint/no-explicit-any': 'error',
      // React Router の loader は redirect() の Response を throw する
      '@typescript-eslint/only-throw-error': [
        'error',
        { allow: [{ from: 'lib', name: 'Response' }] },
      ],
      '@typescript-eslint/no-unused-vars': ['error', { argsIgnorePattern: '^_' }],
    },
  },
  {
    // 共通 UI（@kosensai/ui）・Kosensai ID の画面も、画面と同じ React の規則で検査する
    files: [
      'web/**/*.{ts,tsx}',
      'packages/ui/**/*.{ts,tsx}',
      'packages/accounts-ui/**/*.{ts,tsx}',
      'packages/pos-ui/**/*.{ts,tsx}',
    ],
    plugins: { 'react-hooks': reactHooks },
    // v7 の React Compiler 向けルール（purity / refs / set-state-in-effect など）は使わない。従来の 2 ルールのみ
    rules: {
      'react-hooks/rules-of-hooks': 'error',
      'react-hooks/exhaustive-deps': 'warn',
    },
  },
  {
    // 画面の部品は必ず @kosensai/ui から使う（packages/ui/README.md の規約）。
    // 生の操作要素（button・input・select・textarea・dialog）と、Base UI の直接の import は packages/ui の中だけにする。
    // 画面の移動のリンクは <Button render={<a href="…" />}> のように、Button の render で書く（ui の中の a は許す）
    files: ['packages/pos-ui/**/*.{ts,tsx}'],
    rules: {
      'no-restricted-imports': [
        'error',
        {
          patterns: [
            {
              group: ['@base-ui/react', '@base-ui/react/*', '@base-ui-components/*'],
              message: 'Base UI は packages/ui から使う（@kosensai/ui の部品を import する）',
            },
          ],
        },
      ],
      'no-restricted-syntax': [
        'error',
        {
          selector:
            "JSXOpeningElement[name.type='JSXIdentifier'][name.name=/^(button|input|select|textarea|dialog)$/]",
          message:
            '生の操作要素は使わない。@kosensai/ui の Button・Input・Select・Textarea・Dialog を使う（packages/ui/README.md）',
        },
      ],
    },
  },
  {
    // 地図のポップアップ（HTML を整形する処理）は使わない。過去に maplibre-gl のサニタイザーの回避（XSS）が見つかっている。
    // どうしても使うときは、表示する文字を必ず setText 相当で扱い、このルールを理由つきで外す
    files: ['web/**/*.{ts,tsx}'],
    rules: { 'no-restricted-syntax': ['error', ...NO_POPUP] },
  },
  {
    // 画面の文は web/src/lib/texts.ts にまとめる（部品や画面に直接書かない）
    files: ['web/src/**/*.{ts,tsx}'],
    ignores: [
      'web/src/lib/texts.ts',
      '**/*.test.{ts,tsx}',
      'web/src/**/fixtures.ts',
      'web/src/components/dev/**',
      'web/src/lib/api/schema.ts',
    ],
    rules: {
      'no-restricted-syntax': [
        'error',
        ...NO_POPUP,
        ...['Literal[value=JP]', 'JSXText[value=JP]', 'TemplateElement[value.raw=JP]'].map((s) => ({
          selector: s.replace('JP', '/[ぁ-んァ-ヶ一-龠]/'),
          message: '画面の文は web/src/lib/texts.ts に置き、TEXTS から使う',
        })),
      ],
    },
  },
  {
    files: [
      '*.js',
      '*.config.ts',
      'scripts/**/*.mjs',
      'web/scripts/**/*.mjs',
      'packages/pos-ui/scripts/**/*.mjs',
      'packages/accounts-ui/scripts/**/*.mjs',
      'docs/manual/**/*.{mjs,mts}',
      // 認証の画面（ブラウザの JavaScript。型の検査の対象外）
      'services/accounts/internal/webui/**/*.js',
      // 描画の前に読む外観の判定（ブラウザの JavaScript。ビルドを通さない）
      'web/public/**/*.js',
    ],
    ...tseslint.configs.disableTypeChecked,
  },
  {
    // 模擬店の Service Worker（ブラウザの JavaScript。ServiceWorker のグローバルを使う）
    files: ['packages/pos-ui/public/**/*.js'],
    languageOptions: { globals: { ...globals.serviceworker } },
    ...tseslint.configs.disableTypeChecked,
  },
  prettier,
);
