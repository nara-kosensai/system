/// <reference types="vite/client" />
import * as React from 'react';
import type { Preview } from '@storybook/react-vite';
import '../src/styles.css';

/**
 * ツールバーの「テーマ」で、明るい／暗い の表示を切り替える。
 * 暗い表示は html に .dark を付ける（トークンは :root と .dark で切り替わる）。
 * Portal（ダイアログ・メニューなど）は body の直下に出るため、html に付けて全体に効かせる。
 */
function ThemeSync({ theme, children }: { theme: 'light' | 'dark'; children: React.ReactNode }) {
  React.useEffect(() => {
    document.documentElement.classList.toggle('dark', theme === 'dark');
    document.documentElement.style.colorScheme = theme;
  }, [theme]);
  return (
    <div className="min-h-full bg-surface-2 p-6 text-foreground" data-theme={theme}>
      {children}
    </div>
  );
}

const preview: Preview = {
  parameters: {
    layout: 'fullscreen',
    controls: {
      matchers: { color: /(background|color)$/i, date: /Date$/i },
    },
    a11y: {
      // 違反は画面に表示する（テストでは落とさない）
      test: 'todo',
    },
    docs: {
      description: {
        component:
          'システムの共通 UI 部品（@kosensai/ui）。使い方と規約は packages/ui/README.md を参照。',
      },
    },
  },
  globalTypes: {
    theme: {
      description: '表示のテーマ',
      toolbar: {
        title: 'テーマ',
        icon: 'mirror',
        items: [
          { value: 'light', title: '明るい' },
          { value: 'dark', title: '暗い' },
        ],
        dynamicTitle: true,
      },
    },
  },
  initialGlobals: {
    theme: 'light',
  },
  decorators: [
    (Story, context) => (
      <ThemeSync theme={context.globals.theme === 'dark' ? 'dark' : 'light'}>
        <Story />
      </ThemeSync>
    ),
  ],
  tags: ['autodocs'],
};

export default preview;
