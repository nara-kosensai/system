// @vitest-environment jsdom
import { cleanup, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import type { ExportsData } from '@/lib/reviewExports';
import { renderRoute } from '@/test/renderRoute';
import { ReviewExports } from './Exports';
import { TEXTS } from '@/lib/texts';

const base = {
  years: [{ id: 'y1', name: '2026年度', isCurrent: true }],
  edition: 'y1',
  requirements: [
    { id: 'r1', name: '団体の概要', dueAt: null, required: true, approved: 0, targets: 1 },
  ],
} as Omit<ExportsData, 'me'>;

afterEach(cleanup);

describe('審査の出力の画面', () => {
  it('管理者には CSV と ZIP も出す', async () => {
    renderRoute('/review/exports', {
      path: '/review/exports',
      element: <ReviewExports />,
      loaderData: { ...base, me: { isAdmin: true } },
    });
    expect(await screen.findByText(TEXTS.review.documentZip)).toBeTruthy();
    expect(screen.getByRole('button', { name: TEXTS.reviewExports.createCsvButton })).toBeTruthy();
  });

  it('管理者でない人には、PDF の出力だけを出す', async () => {
    renderRoute('/review/exports', {
      path: '/review/exports',
      element: <ReviewExports />,
      loaderData: { ...base, me: { isAdmin: false } },
    });
    expect(await screen.findByText(TEXTS.review.exhibitorList)).toBeTruthy();
    expect(screen.getByText(TEXTS.review.nameTags)).toBeTruthy();
    expect(screen.getByRole('button', { name: TEXTS.reviewExports.createPdfButton })).toBeTruthy();
    expect(screen.queryByRole('button', { name: TEXTS.reviewExports.createCsvButton })).toBeNull();
    expect(screen.queryByText(TEXTS.review.documentZip)).toBeNull();
  });
});
