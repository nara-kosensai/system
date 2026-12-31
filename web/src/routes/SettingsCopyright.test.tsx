// @vitest-environment jsdom
import { readFileSync } from 'node:fs';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import type { ThirdPartyLicenses } from '@/lib/thirdPartyLicenses';
import { renderRoute } from '@/test/renderRoute';
import { SettingsCopyright } from './SettingsCopyright';

const MIT_TEXT = 'MIT License\n\nCopyright (c) 2026 Example Author';

const licenses: ThirdPartyLicenses = {
  texts: [MIT_TEXT, 'Go license text (BSD-3-Clause)'],
  packages: [
    {
      name: 'react',
      version: '19.3.1',
      license: 'MIT',
      ecosystem: 'npm',
      url: 'https://github.com/facebook/react',
      text: [0],
    },
    {
      name: 'no-text-lib',
      version: '1.0.0',
      license: 'ISC',
      ecosystem: 'npm',
      text: [],
    },
    {
      name: 'github.com/example/go-lib',
      version: 'v1.2.3',
      license: 'BSD-3-Clause',
      ecosystem: 'go',
      url: 'javascript:alert(1)',
      text: [1],
    },
  ],
};

function renderPage() {
  return renderRoute('/settings/copyright', {
    path: '/settings/copyright',
    element: <SettingsCopyright />,
    loaderData: { licenses },
  });
}

describe('Copyright（使用しているライブラリのライセンス）', () => {
  it('画面・サーバーの節に分け、件数を出す', async () => {
    renderPage();
    const npm = await screen.findByRole('region', { name: 'Web app (npm)' });
    expect(within(npm).getByText('2 packages')).toBeTruthy();
    expect(within(npm).getByText('react')).toBeTruthy();
    expect(within(npm).getByText('no-text-lib')).toBeTruthy();
    const go = screen.getByRole('region', { name: 'Server (Go)' });
    expect(within(go).getByText('1 package')).toBeTruthy();
  });

  it('公開する一覧に、サーバー側のライブラリは Go の本体だけを載せる', () => {
    const file = JSON.parse(readFileSync('web/public/licenses.json', 'utf8')) as ThirdPartyLicenses;
    const server = file.packages.filter((p) => p.ecosystem !== 'npm');
    expect(server.map((p) => p.name)).toEqual(['Go']);
  });

  it('AGPL を使っていないことを、英語で書く', async () => {
    renderPage();
    expect(
      await screen.findByText(
        /None of the software listed on this page is licensed under the GNU Affero General Public License/,
      ),
    ).toBeTruthy();
    expect(screen.getByText('Copyright', { selector: 'h1' })).toBeTruthy();
  });

  it('開くまで全文を描かず、開くと全文と配布元へのリンクが出る', async () => {
    const user = userEvent.setup();
    renderPage();
    expect(screen.queryByText(/Copyright \(c\) 2026 Example Author/)).toBeNull();
    await user.click(await screen.findByText('react'));
    await waitFor(() =>
      expect(screen.getByText(/Copyright \(c\) 2026 Example Author/)).toBeTruthy(),
    );
    const link = screen.getAllByRole('link', { name: 'Source' })[0];
    expect(link?.getAttribute('href')).toBe('https://github.com/facebook/react');
    expect(link?.getAttribute('target')).toBe('_blank');
    expect(link?.getAttribute('rel')).toBe('noopener noreferrer');
  });

  it('https でない配布元は、リンクにしない', async () => {
    const user = userEvent.setup();
    renderPage();
    await user.click(await screen.findByText('github.com/example/go-lib'));
    await waitFor(() => expect(screen.getByText('Go license text (BSD-3-Clause)')).toBeTruthy());
    const go = screen.getByRole('region', { name: 'Server (Go)' });
    expect(within(go).queryByRole('link', { name: 'Source' })).toBeNull();
  });

  it('全文がないものは、その旨を出す', async () => {
    const user = userEvent.setup();
    renderPage();
    await user.click(await screen.findByText('no-text-lib'));
    await waitFor(() =>
      expect(
        screen.getByText('The full license text is not included in the package.'),
      ).toBeTruthy(),
    );
  });
});
