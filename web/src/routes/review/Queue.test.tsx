// @vitest-environment jsdom
import { cleanup, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import type { ReviewItem } from '@/lib/reviews';
import { renderRoute } from '@/test/renderRoute';
import { ReviewQueue } from './Queue';
import { TEXTS } from '@/lib/texts';

const item = (id: string, requirementId: string, requirementName: string): ReviewItem => ({
  submissionId: id,
  requirementId,
  requirementName,
  participationId: 'p',
  participationName: `企画${id}`,
  participationKind: 'shop',
  organizationName: '団体X',
  status: 'submitted',
  late: false,
  submittedAt: '2026-01-01T00:00:00Z',
  stagePosition: 1,
  stageCount: 2,
  stageRole: 'officer',
  stageRoleName: '主事・主事補',
});

const items = [item('s1', 'r1', '団体の概要'), item('s2', 'r2', '予算')];

afterEach(cleanup);

describe('審査待ちの一覧', () => {
  it('一覧を出し、各行は審査の画面へ行く', async () => {
    renderRoute('/review', { path: '/review', element: <ReviewQueue />, loaderData: items });
    const link = await screen.findByRole('link', { name: /団体の概要/ });
    expect(link.getAttribute('href')).toBe('/review/submissions/s1');
  });

  it('要件で絞ると、URL の値の行だけ出す', async () => {
    renderRoute('/review?requirement=r2', {
      path: '/review',
      element: <ReviewQueue />,
      loaderData: items,
    });
    expect(await screen.findByRole('link', { name: /予算/ })).toBeTruthy();
    expect(screen.queryByRole('link', { name: /団体の概要/ })).toBeNull();
  });

  it('待ちがなければ空の表示。絞り込みで空なら、その旨を出す', async () => {
    renderRoute('/review', { path: '/review', element: <ReviewQueue />, loaderData: [] });
    expect(await screen.findByText(TEXTS.review.queueEmpty)).toBeTruthy();
    cleanup();
    renderRoute('/review?requirement=none', {
      path: '/review',
      element: <ReviewQueue />,
      loaderData: items,
    });
    expect(await screen.findByText(TEXTS.common.noMatch)).toBeTruthy();
  });
});
