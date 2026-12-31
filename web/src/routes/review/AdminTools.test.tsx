// @vitest-environment jsdom
import { cleanup, fireEvent, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { reviewApi } from '@/lib/reviewScreen';
import type { ReviewContext } from '@/lib/reviews';
import type { Submission } from '@/lib/submissions';
import { renderRoute } from '@/test/renderRoute';
import { ReviewAdminTools } from './AdminTools';
import { TEXTS } from '@/lib/texts';

vi.mock('@/lib/reviewScreen', async (orig) => {
  const actual = await orig<typeof import('@/lib/reviewScreen')>();
  return {
    ...actual,
    reviewApi: { ...actual.reviewApi, revokeApproval: vi.fn() },
  };
});

const sub = (status: string) => ({ id: 's1', status, version: 3 }) as unknown as Submission;
const ctx = (revokeRequest?: ReviewContext['revokeRequest']) =>
  ({ submissionId: 's1', revokeRequest }) as unknown as ReviewContext;
function show(props: Partial<Parameters<typeof ReviewAdminTools>[0]>) {
  const base = {
    submission: sub('approved'),
    ctx: ctx(),
    isAdmin: true,
    onChanged: vi.fn(() => Promise.resolve(undefined)),
    ...props,
  };
  return renderRoute('/review/submissions/s1', {
    path: '/review/submissions/:submissionId',
    element: <ReviewAdminTools {...base} />,
    loaderData: null,
  });
}

describe('ReviewAdminTools（管理者の操作・11-FR-25）', () => {
  afterEach(() => cleanup());
  beforeEach(() => {
    vi.mocked(reviewApi.revokeApproval).mockReset();
  });

  it('管理者でなければ何も出さない', async () => {
    const { container, router } = show({ isAdmin: false });
    await vi.waitFor(() => {
      expect(router.state.initialized).toBe(true);
    });
    expect(container.querySelector('button')).toBeNull();
  });

  it('承認済みの提出は、取り消しの理由が要る（空のままは依頼できない）', async () => {
    show({});
    expect(await screen.findByRole('heading', { name: TEXTS.review.revokeApproval })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: TEXTS.review.requestRevoke }));
    expect(await screen.findByText(TEXTS.common.enterReason)).toBeTruthy();
    expect(reviewApi.revokeApproval).not.toHaveBeenCalled();
  });

  it('一人目の依頼があるときは、承認して取り消すボタンと理由を出す', async () => {
    show({ ctx: ctx({ requestedBy: 'p1', reason: '金額の誤り', at: '2026-12-22T10:00:00Z' }) });
    expect(await screen.findByText('金額の誤り')).toBeTruthy();
    expect(screen.getByRole('button', { name: TEXTS.review.approveAndRevoke })).toBeTruthy();
    expect(screen.queryByRole('button', { name: TEXTS.review.requestRevoke })).toBeNull();
  });
});
