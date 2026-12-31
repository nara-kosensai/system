import { readdirSync, readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { defineConfig } from 'vitepress';

// 仕様書（docs/specs）は、コピーせずにそのまま /manual/specs/ に出す。サイドバーは「# SPEC-01 名前」の見出しから作る
const specsDir = new URL('../../specs/', import.meta.url);
const specItems = readdirSync(specsDir)
  .filter((f) => /^\d+-.*\.md$/.test(f))
  .sort()
  .map((f) => {
    const title = /^#\s+(.+)$/m.exec(readFileSync(new URL(f, specsDir), 'utf8'))?.[1] ?? f;
    return { text: title.replace(/^SPEC-(\d+)[\s:：]*/, '$1 '), link: `/specs/${f.slice(0, -3)}` };
  });

// docs/specs からは node_modules をたどれないので、vue は vitepress が使うものを指す
const vitepressRequire = createRequire(createRequire(import.meta.url).resolve('vitepress'));

// 仕様書のリンクはリポジトリの中の場所で書いてあるので、マニュアルの URL に合わせる。マニュアルに載せない文書へのリンクは null（文字だけにする）
function specHref(href: string): string | null {
  if (/^(?:[a-z][a-z\d+.-]*:|#|\/)/i.test(href)) return href;
  if (href.startsWith('../manual/')) return href.replace('../manual/', '../');
  if (href.startsWith('../')) return null;
  return href.replace(/^(\.\/)?README\.md/, 'index.md');
}

// 公開URLは /manual/。Go のサーバーが SPA と同じ web/dist/manual から配る（docs/manual/admin/deploy.md）。
export default defineConfig({
  lang: 'ja',
  title: 'Kosensai Online System マニュアル',
  description: '高専祭 運営システムの使い方と管理の手引き',
  base: '/manual/',
  cleanUrls: false,
  // docs/ を根にして、manual/ を / に、specs/ を /specs/ に置く
  srcDir: '..',
  rewrites: {
    'manual/:path(.*)': ':path',
    'specs/README.md': 'specs/index.md',
  },
  markdown: {
    config(md) {
      md.core.ruler.push('spec-links', (state) => {
        if (!state.env.relativePath?.startsWith('specs/')) return;
        for (const block of state.tokens) {
          let dropped = false;
          block.children = (block.children ?? []).filter((t) => {
            if (t.type === 'link_close' && dropped) {
              dropped = false;
              return false;
            }
            if (t.type !== 'link_open') return true;
            const href = specHref(t.attrGet('href') ?? '');
            if (href === null) {
              dropped = true;
              return false;
            }
            t.attrSet('href', href);
            return true;
          });
        }
      });
    },
  },
  // フォントは data: の URI にせず別ファイルにする（配信の CSP は font-src を self に限る）
  vite: {
    resolve: {
      alias: [
        {
          find: /^vue\/server-renderer$/,
          replacement: vitepressRequire.resolve('vue/server-renderer'),
        },
        {
          find: /^vue$/,
          replacement: vitepressRequire
            .resolve('vue')
            .replace(/index\.(?:js|mjs)$/, 'dist/vue.runtime.esm-bundler.js'),
        },
      ],
    },
    build: {
      assetsInlineLimit: (file: string) => (file.endsWith('.woff2') ? false : undefined),
    },
  },
  lastUpdated: false,
  // 配信のCSP（script-src 'self'）に合わせ、ビルド後に埋め込みスクリプトを外部ファイルへ出す（scripts/externalize-inline-scripts.mjs）
  head: [['meta', { name: 'robots', content: 'noindex' }]],
  themeConfig: {
    nav: [
      { text: '一般向け', link: '/guide/getting-started', activeMatch: '/guide/' },
      { text: 'システム管理者向け', link: '/admin/', activeMatch: '/admin/' },
      { text: '仕様書', link: '/specs/', activeMatch: '/specs/' },
    ],
    sidebar: {
      '/guide/': [
        {
          text: '一般向け（スタッフ・団体・来場者）',
          items: [
            { text: 'はじめに', link: '/guide/getting-started' },
            { text: 'ログインする', link: '/guide/login' },
            { text: 'ログインとセキュリティ', link: '/guide/account-security' },
            { text: 'シフト希望を入力する', link: '/guide/shift-request' },
            { text: '確定したシフトを見る', link: '/guide/my-shift' },
            { text: 'マップ・組織図・自分の情報', link: '/guide/map-org' },
            { text: 'Buddycom の使い方', link: '/guide/buddycom' },
            { text: '団体の画面', link: '/guide/org-workspace' },
            { text: '審査の画面', link: '/guide/review' },
            { text: '団体・来場者の方へ', link: '/guide/organizations-visitors' },
            { text: 'よくある質問', link: '/guide/faq' },
          ],
        },
      ],
      '/admin/': [
        {
          text: 'システム管理者向け',
          items: [
            { text: '概要と構成', link: '/admin/' },
            { text: 'デプロイ', link: '/admin/deploy' },
            { text: '環境変数・設定', link: '/admin/config' },
            { text: '認証とアカウント', link: '/admin/auth' },
            { text: '模擬店のレジ（POS）の設定', link: '/admin/pos' },
            { text: '添付ファイル（オブジェクティブストレージ）の設定', link: '/admin/files' },
            { text: '招待コード（管理画面）', link: '/admin/invitations' },
            { text: 'Buddycom のパスワードの配布', link: '/admin/licenses' },
            { text: 'FedCM（IdP）', link: '/admin/fedcm' },
            { text: '移行の記録', link: '/admin/migration' },
            { text: '運用と障害対応', link: '/admin/operations' },
            { text: 'シフト調整の流れ（管理画面）', link: '/admin/shift-operations' },
            { text: '年度の作成と切り替え（管理画面）', link: '/admin/editions' },
            { text: 'フォームの作成と集計（管理画面）', link: '/admin/forms' },
            { text: 'お知らせ（スタッフの画面）', link: '/admin/announcements' },
            { text: '資料（スタッフの画面）', link: '/admin/materials' },
            { text: 'AI アプリとの連携（MCP）', link: '/admin/mcp' },
            { text: 'ステージングに入れる人', link: '/admin/staging-access' },
            { text: 'フォームの JSON（上級者向け）', link: '/admin/forms-json' },
            { text: 'PDF の様式を AI で JSON にする', link: '/admin/forms-json-prompt' },
            { text: '開発・このマニュアルの更新', link: '/admin/development' },
          ],
        },
      ],
      '/specs/': [{ text: '仕様書', items: [{ text: '索引', link: '/specs/' }, ...specItems] }],
    },
    outline: { label: 'このページの内容', level: [2, 3] },
    docFooter: { prev: '前のページ', next: '次のページ' },
    returnToTopLabel: '先頭へ戻る',
    sidebarMenuLabel: 'メニュー',
    darkModeSwitchLabel: '外観',
    search: {
      provider: 'local',
      options: {
        // 仕様書は検索に出さない（使い方を探す人の結果が埋もれるため）
        _render: (src, env, md) =>
          env.relativePath.startsWith('specs/') ? '' : md.render(src, env),
        translations: {
          button: { buttonText: '検索' },
          modal: {
            noResultsText: '見つかりません',
            footer: { selectText: '選ぶ', navigateText: '移動', closeText: '閉じる' },
          },
        },
      },
    },
  },
});
