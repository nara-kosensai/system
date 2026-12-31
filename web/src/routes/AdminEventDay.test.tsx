// @vitest-environment jsdom
import { screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { TEXTS } from '@/lib/texts';
import { renderRoute } from '../test/renderRoute';
import { AdminEventDay, type AdminEventDayData } from './AdminEventDay';

const data: AdminEventDayData = {
  progress: null,
  results: {
    fetchedAt: '2026-11-07T05:30:00Z',
    shops: [
      { id: 'm-03', name: '焼き鳥', org: '硬式野球部', location: 'M-03', votes: 6, rank: 1 },
      {
        id: 'm-01',
        name: 'フランクフルト',
        org: 'バレーボール部',
        location: 'M-01',
        votes: 2,
        rank: 2,
      },
      { id: 'm-02', name: '水餃子', org: '硬式テニス部', location: 'M-02', votes: 2, rank: 2 },
      { id: 'm-04', name: 'らぁ麺', org: '剣道部', location: 'M-04', votes: 0, rank: null },
    ],
    exhibitions: [
      { id: 'art', name: '美術部', org: null, location: '本館 2F', votes: 0, rank: null },
    ],
    shopVoters: 10,
    exhibitionVoters: 0,
  },
};

describe('AdminEventDay', () => {
  it('全候補の得票数・同順位・得票率を表示する', async () => {
    renderRoute('/admin/event-day', {
      path: '/admin/event-day',
      element: <AdminEventDay />,
      loaderData: data,
    });
    const yakitori = (await screen.findByText('焼き鳥')).closest('tr')!;
    expect(within(yakitori).getByText('6')).toBeTruthy();
    expect(within(yakitori).getByText('60.0%')).toBeTruthy();
    const gyoza = screen.getByText('水餃子').closest('tr')!;
    expect(
      within(gyoza).getByText('2', { selector: `td[data-label="${TEXTS.adminVotes.rank}"]` }),
    ).toBeTruthy();
    // 0票の候補も出し、順位は空にする
    const ramen = screen.getByText('らぁ麺').closest('tr')!;
    expect(
      within(ramen).getByText('–', { selector: `td[data-label="${TEXTS.adminVotes.rank}"]` }),
    ).toBeTruthy();
    expect(screen.getByText(TEXTS.adminVotes.voterCount(10))).toBeTruthy();
    // 展示は票が無いので得票率は出さない
    const art = screen.getByText('美術部').closest('tr')!;
    expect(
      within(art).getByText('–', { selector: `td[data-label="${TEXTS.adminVotes.voteRate}"]` }),
    ).toBeTruthy();
  });
});
