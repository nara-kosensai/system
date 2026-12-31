// @vitest-environment jsdom
import { TEXTS } from '@/lib/texts';
import { StrictMode } from 'react';
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ConflictError } from '@/lib/draftSaver';
import { reviewDraftApi, type ReviewDraft } from '@/lib/reviewDrafts';
import type { ReviewPage } from '@/lib/reviewScreen';
import type { ReviewContext, ReviewItem } from '@/lib/reviews';
import type { Submission, SubmissionForm, SubmissionComment } from '@/lib/submissions';
import { renderRoute } from '@/test/renderRoute';
import { ReviewSubmission } from './Submission';

vi.mock('@/lib/reviewScreen', async (orig) => ({
  ...(await orig<typeof import('@/lib/reviewScreen')>()),
  fetchReviewPage: vi.fn(),
  reviewApi: {
    start: vi.fn(),
    decide: vi.fn(),
    saveReviewerData: vi.fn(),
    resolveComment: vi.fn(),
  },
}));

vi.mock('@/lib/reviewDrafts', async (orig) => ({
  ...(await orig<typeof import('@/lib/reviewDrafts')>()),
  reviewDraftApi: {
    list: vi.fn(() => Promise.resolve({ canEdit: true, stagePosition: 1, items: [] })),
    create: vi.fn(),
    update: vi.fn(),
    remove: vi.fn(),
    publish: vi.fn(),
  },
}));

vi.mock('@/lib/submissions', async (orig) => ({
  ...(await orig<typeof import('@/lib/submissions')>()),
  submissionApi: {
    get: vi.fn(),
    form: vi.fn(),
    revisions: vi.fn(),
    diff: vi.fn(),
    comments: vi.fn(() => Promise.resolve([] as SubmissionComment[])),
    previousComments: vi.fn(() => Promise.resolve([] as SubmissionComment[])),
    addComment: vi.fn(),
    file: vi.fn(),
  },
}));

import { fetchReviewPage, reviewApi } from '@/lib/reviewScreen';
import { submissionApi } from '@/lib/submissions';

// jsdom にはない
Element.prototype.scrollIntoView = vi.fn();

const api = vi.mocked(reviewApi);
const fetchPage = vi.mocked(fetchReviewPage);
const subApi = vi.mocked(submissionApi);

const schema = {
  type: 'object',
  properties: {
    name: { type: 'string', title: '団体名' },
    score: { type: 'integer', title: '評価', 'x-editableBy': 'reviewer' },
  },
};

const form: SubmissionForm = {
  submissionId: 's1',
  requirementId: 'r1',
  participationId: 'p1',
  name: '団体の概要',
  formKind: 'form',
  required: true,
  latePolicy: 'accept_late',
  respondentScope: 'participation',
  formVersionId: 'fv1',
  schema,
  uiSchema: {},
  canEdit: false,
  stageCount: 2,
  confirmRoles: [],
};

function ctxOf(over: Partial<ReviewContext> = {}): ReviewContext {
  return {
    submissionId: 's1',
    participation: {
      id: 'p1',
      name: '企画A',
      kind: 'shop',
      status: 'reviewing',
      organizationName: '団体X',
      location: '体育館',
    },
    requirementId: 'r1',
    requirementName: '団体の概要',
    stages: [
      {
        position: 1,
        role: 'officer',
        roleName: '主事・主事補',
        passRule: 'one',
        deadlineBusinessDays: 5,
      },
    ],
    currentStage: 1,
    canReview: true,
    approvedByMe: false,
    reviewerData: {},
    reviews: [],
    ...over,
  };
}

function subOf(over: Partial<Submission> = {}): Submission {
  return {
    id: 's1',
    participationId: 'p1',
    requirementId: 'r1',
    formVersionId: 'fv1',
    confirming: false,
    status: 'reviewing',
    currentStage: 1,
    late: false,
    version: 1,
    // 団体が直しかけの下書き（審査の画面には出さない）
    data: { name: '下書きの値' },
    fileIds: [],
    updatedAt: '2026-01-01T00:00:00Z',
    ...over,
  };
}

function pageOf(over: Partial<ReviewPage> = {}): ReviewPage {
  return {
    ctx: ctxOf(),
    form,
    sub: subOf(),
    revisions: [
      {
        number: 1,
        data: { name: '提出の値' },
        fileIds: [],
        submittedBy: 'u1',
        submittedAt: '2026-01-01T00:00:00Z',
        confirmations: [],
      },
    ],
    queue: [],
    ...over,
  };
}

const item = (id: string): ReviewItem => ({
  submissionId: id,
  requirementId: 'r1',
  requirementName: '団体の概要',
  participationId: 'p1',
  participationName: `企画${id}`,
  participationKind: 'shop',
  organizationName: '団体X',
  status: 'reviewing',
  late: false,
  submittedAt: '2026-01-01T00:00:00Z',
  stagePosition: 1,
  stageCount: 1,
  stageRole: 'officer',
  stageRoleName: '主事・主事補',
});

const ROUTE = {
  path: '/review/submissions/:submissionId',
  element: <ReviewSubmission />,
  loaderData: null,
};

function open(
  page: ReviewPage,
  path = '/review/submissions/s1',
  extra?: Parameters<typeof renderRoute>[2],
) {
  return renderRoute(path, { ...ROUTE, loaderData: page }, extra);
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe('審査の画面', () => {
  it('審査を開くのは1回だけ（StrictMode の二重の実行でも送らない）', async () => {
    api.start.mockResolvedValue(subOf({ status: 'reviewing', version: 2 }));
    subApi.get.mockResolvedValue(subOf());
    renderRoute('/review/submissions/s1', {
      ...ROUTE,
      element: (
        <StrictMode>
          <ReviewSubmission />
        </StrictMode>
      ),
      loaderData: pageOf({ sub: subOf({ status: 'submitted', version: 1 }) }),
    });
    await waitFor(() => expect(api.start).toHaveBeenCalled());
    await new Promise((r) => setTimeout(r, 20));
    expect(api.start).toHaveBeenCalledTimes(1);
    expect(api.start).toHaveBeenCalledWith('s1', 1);
  });

  it('審査の担当でなければ、審査を開かず判断のボタンも出さない', async () => {
    open(pageOf({ ctx: ctxOf({ canReview: false }), sub: subOf({ status: 'submitted' }) }));
    expect(await screen.findByText(TEXTS.review.outOfCharge)).toBeTruthy();
    expect(api.start).not.toHaveBeenCalled();
    expect(screen.queryByRole('button', { name: TEXTS.common.approve })).toBeNull();
  });

  it('再提出で変わった項目があれば、変わったところの欄を出す（差分は本物の応答の形）', async () => {
    subApi.diff.mockResolvedValue([
      { pointer: '/name', kind: 'changed', old: '提出の値', new: '直した値' },
    ]);
    const first = {
      number: 1,
      data: { name: '提出の値' },
      fileIds: [] as string[],
      submittedBy: 'u1',
      submittedAt: '2026-01-01T00:00:00Z',
      confirmations: [],
    };
    open(
      pageOf({
        revisions: [first, { ...first, number: 2, data: { name: '直した値' } }],
      }),
    );
    expect(
      await screen.findByRole('tab', { name: TEXTS.reviewSubmission.tabChanged(1) }),
    ).toBeTruthy();
  });

  it('中身は最後の版を出し、団体の下書きは出さない', async () => {
    open(pageOf());
    expect(await screen.findByText('提出の値')).toBeTruthy();
    expect(screen.queryByText('下書きの値')).toBeNull();
  });

  it('審査者の項目だけ入力でき、その値は審査者の項目の保存で送る', async () => {
    api.saveReviewerData.mockResolvedValue(subOf({ version: 2 }));
    const { container } = open(pageOf());
    await screen.findByText('提出の値');
    expect(container.querySelector('[data-pointer="/name"] input')).toBeNull();
    const score = container.querySelector<HTMLInputElement>('[data-pointer="/score"] input');
    expect(score).not.toBeNull();
    fireEvent.change(score!, { target: { value: '3' } });
    await waitFor(() => expect(api.saveReviewerData).toHaveBeenCalled());
    expect(api.saveReviewerData).toHaveBeenCalledWith('s1', 1, { score: 3 });
  });

  it('差し戻しは理由が要る。空のまま送らない', async () => {
    open(pageOf());
    await screen.findByText('提出の値');
    fireEvent.click(screen.getByRole('button', { name: TEXTS.review.sendBack }));
    const dialog = await screen.findByRole('alertdialog');
    fireEvent.click(within(dialog).getByRole('button', { name: TEXTS.review.sendBack }));
    expect(await within(dialog).findByText(TEXTS.common.enterReason)).toBeTruthy();
    expect(api.decide).not.toHaveBeenCalled();
  });

  it('ほかの人が先に判断していたら、その旨を出して取り直す', async () => {
    api.decide.mockRejectedValue(new ConflictError());
    fetchPage.mockResolvedValue(pageOf({ sub: subOf({ status: 'approved' }) }));
    open(pageOf());
    await screen.findByText('提出の値');
    fireEvent.click(screen.getByRole('button', { name: TEXTS.common.approve }));
    const confirmDialog = await screen.findByRole('alertdialog');
    fireEvent.click(within(confirmDialog).getByRole('button', { name: TEXTS.common.approve }));
    expect(await screen.findByText(TEXTS.review.actedByOther)).toBeTruthy();
    expect(fetchPage).toHaveBeenCalledWith('s1');
  });

  it('戻る先は、審査待ちを開ける人は審査待ち、開けない人は提出の状況', async () => {
    open(pageOf(), '/review/submissions/s1?requirement=r1');
    expect(
      (await screen.findByRole('link', { name: TEXTS.review.queue })).getAttribute('href'),
    ).toBe('/review?requirement=r1');
    cleanup();
    open({ ...pageOf(), canOpenQueue: false } as ReviewPage);
    expect(
      (await screen.findByRole('link', { name: TEXTS.review.submissionStatus })).getAttribute(
        'href',
      ),
    ).toBe('/review/status');
    expect(document.querySelector('a[href^="/review?"], a[href="/review"]')).toBeNull();
  });

  it('状況の表から開いたら、絞り込みを保ったまま表へ戻る', async () => {
    const { router } = open(pageOf());
    await screen.findByText('提出の値');
    await router.navigate('/review/submissions/s1', {
      state: { back: { to: '/review/status?kind=shop', label: TEXTS.review.submissionStatus } },
    });
    expect(
      (await screen.findByRole('link', { name: TEXTS.review.submissionStatus })).getAttribute(
        'href',
      ),
    ).toBe('/review/status?kind=shop');
  });

  it('j で次の審査待ちへ移る', async () => {
    const { router } = open(pageOf({ queue: [item('s1'), item('s2')] }), '/review/submissions/s1', [
      {
        path: '/review/submissions/s2',
        element: <p>次の提出</p>,
      },
    ]);
    await screen.findByText('提出の値');
    fireEvent.keyDown(window, { key: 'j' });
    expect(await screen.findByText('次の提出')).toBeTruthy();
    expect(router.state.location.pathname).toBe('/review/submissions/s2');
  });
});

describe('審査の下書き（判断の前の件数）', () => {
  const comment = (id: string): ReviewDraft => ({
    id,
    kind: 'comment',
    pointer: '/score',
    body: `下書き${id}`,
    version: 1,
    segments: [{ text: `下書き${id}`, personId: 'p1', name: '山田', mine: false }],
    editors: [{ personId: 'p1', name: '山田', mine: false, at: '2026-01-01T00:00:00Z' }],
    createdAt: '2026-01-01T00:00:00Z',
    updatedAt: '2026-01-01T00:00:00Z',
  });

  it('承認の確認に、公開される下書きのコメントの件数を出す', async () => {
    vi.mocked(reviewDraftApi.list).mockResolvedValue({
      canEdit: true,
      stagePosition: 1,
      items: [comment('d1'), comment('d2')],
    });
    api.decide.mockResolvedValue(subOf({ status: 'approved' }));
    open(pageOf());
    await screen.findByText('提出の値');
    fireEvent.click(screen.getByRole('button', { name: TEXTS.common.approve }));
    const confirmDialog = await screen.findByRole('alertdialog');
    expect(
      within(confirmDialog).getByText(TEXTS.review.draftsWillPublish(2), { exact: false }),
    ).toBeTruthy();
    vi.mocked(reviewDraftApi.list).mockResolvedValue({
      canEdit: true,
      stagePosition: 1,
      items: [],
    });
  });

  it('足していない文があれば、判断を止める', async () => {
    open(pageOf());
    const box = await screen.findByRole('textbox', { name: TEXTS.reviewDrafts.draftContent });
    fireEvent.change(box, { target: { value: '書きかけ' } });
    fireEvent.click(screen.getByRole('button', { name: TEXTS.common.approve }));
    expect(await screen.findByText(TEXTS.review.unsavedDraft)).toBeTruthy();
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(api.decide).not.toHaveBeenCalled();
  });

  it('全員の承認が要る段でも、差し戻しの案内には「段が終わると」と出さない', async () => {
    vi.mocked(reviewDraftApi.list).mockResolvedValue({
      canEdit: true,
      stagePosition: 1,
      items: [comment('d1')],
    });
    const stage = { ...ctxOf().stages[0]!, passRule: 'all' as const };
    open(pageOf({ ctx: ctxOf({ stages: [stage] }) }));
    await screen.findByText('提出の値');
    fireEvent.click(screen.getByRole('button', { name: TEXTS.review.sendBack }));
    const dialog = await screen.findByRole('alertdialog');
    expect(
      within(dialog).getByText((t) => t.endsWith(TEXTS.review.draftsWillPublish(1))),
    ).toBeTruthy();
  });

  it('審査者の項目が食い違ったとき、自分の内容を選んでも、相手がほかの項目に入れた変更は残す', async () => {
    api.saveReviewerData.mockRejectedValueOnce(new ConflictError());
    api.saveReviewerData.mockResolvedValue(subOf({ version: 3 }));
    fetchPage.mockResolvedValue(
      pageOf({
        ctx: ctxOf({ reviewerData: { score: 5, note: '相手' } }),
        sub: subOf({ version: 2 }),
      }),
    );
    const { container } = open(pageOf());
    await screen.findByText('提出の値');
    const score = container.querySelector<HTMLInputElement>('[data-pointer="/score"] input');
    fireEvent.change(score!, { target: { value: '3' } });
    fireEvent.click(
      await screen.findByRole('button', { name: TEXTS.reviewDrafts.overwriteWithMine }),
    );
    await waitFor(() =>
      expect(api.saveReviewerData).toHaveBeenLastCalledWith('s1', 2, { score: 3, note: '相手' }),
    );
  });
});
