import { afterEach, describe, expect, it, vi } from 'vitest';
import { ConflictError } from './draftSaver';
import {
  canDecide,
  displayData,
  filterQueue,
  lastTwoRevisions,
  loadReview,
  queueNeighbors,
  reasonError,
  reviewApi,
  reviewerEditable,
} from './reviewScreen';
import type { ReviewContext, ReviewItem } from './reviews';

const item = (id: string, over: Partial<ReviewItem> = {}): ReviewItem => ({
  submissionId: id,
  requirementId: over.requirementId ?? 'r1',
  requirementName: '要件',
  participationId: 'p',
  participationName: '企画',
  participationKind: 'shop',
  organizationName: '団体',
  status: 'submitted',
  late: false,
  submittedAt: '2026-01-01T00:00:00Z',
  stagePosition: 1,
  stageCount: 1,
  stageRole: 'officer',
  stageRoleName: '主事・主事補',
  ...over,
});

const ctx = (over: Partial<ReviewContext> = {}) =>
  ({ canReview: true, approvedByMe: false, ...over }) as ReviewContext;

describe('審査待ちの絞り込み', () => {
  const items = [
    item('a', { requirementId: 'r1' }),
    item('b', { requirementId: 'r2' }),
    item('c', { requirementId: 'r1' }),
  ];
  it('フォームで絞る。空は全部', () => {
    expect(filterQueue(items, {}).map((i) => i.submissionId)).toEqual(['a', 'b', 'c']);
    expect(filterQueue(items, { requirement: 'r1' }).map((i) => i.submissionId)).toEqual([
      'a',
      'c',
    ]);
  });
});

describe('前後の提出（j・k と、判断のあとの移り先）', () => {
  const items = [item('a'), item('b'), item('c')];
  it('隣を返す。端は null', () => {
    expect(queueNeighbors(items, 'b')).toMatchObject({
      prev: { submissionId: 'a' },
      next: { submissionId: 'c' },
    });
    expect(queueNeighbors(items, 'a').prev).toBeNull();
    expect(queueNeighbors(items, 'c').next).toBeNull();
  });
  it('判断のあとは、後ろの提出を先に選ぶ。なければ前、なければ null', () => {
    expect(queueNeighbors(items, 'a').after?.submissionId).toBe('b');
    expect(queueNeighbors(items, 'c').after?.submissionId).toBe('a');
    expect(queueNeighbors([item('x')], 'x').after).toBeNull();
  });
  it('一覧にない提出は、先頭を移り先にする', () => {
    expect(queueNeighbors(items, 'zz')).toMatchObject({
      prev: null,
      next: null,
      after: { submissionId: 'a' },
    });
  });
});

describe('判断できるか・審査者の項目を書けるか', () => {
  it('担当で、提出中か審査中で、まだ承認していないときだけ判断できる', () => {
    expect(canDecide(ctx(), 'submitted')).toBe(true);
    expect(canDecide(ctx(), 'reviewing')).toBe(true);
    expect(canDecide(ctx(), 'approved')).toBe(false);
    expect(canDecide(ctx({ canReview: false }), 'reviewing')).toBe(false);
    expect(canDecide(ctx({ approvedByMe: true }), 'reviewing')).toBe(false);
  });
  it('審査者の項目は、審査中の間だけ書ける', () => {
    expect(reviewerEditable(ctx(), 'reviewing')).toBe(true);
    expect(reviewerEditable(ctx(), 'submitted')).toBe(false);
    expect(reviewerEditable(ctx({ approvedByMe: true }), 'reviewing')).toBe(false);
  });
});

describe('差し戻し・却下の理由', () => {
  it('空（空白だけ）は送らない。2000 字を超えても送らない', () => {
    expect(reasonError('')).not.toBeNull();
    expect(reasonError('   \n ')).not.toBeNull();
    expect(reasonError('a'.repeat(2001))).not.toBeNull();
    expect(reasonError('直してください')).toBeNull();
  });
});

describe('画面に出す中身', () => {
  it('最後の版に、審査者の書きかけを重ねる（団体の下書きは使わない）', () => {
    expect(
      displayData(
        {
          number: 2,
          data: { name: '提出', score: 1 },
          fileIds: [],
          submittedBy: 'u',
          submittedAt: 't',
          confirmations: [],
        },
        { score: 3 },
      ),
    ).toEqual({ name: '提出', score: 3 });
    expect(displayData(null, { score: 3 })).toEqual({ score: 3 });
  });
  it('差分は最後の2版。1版だけなら出さない', () => {
    const rev = (n: number) => ({
      number: n,
      data: {},
      fileIds: [],
      submittedBy: 'u',
      submittedAt: 't',
      confirmations: [],
    });
    expect(lastTwoRevisions([rev(1), rev(2), rev(3)])).toEqual({ from: 2, to: 3 });
    expect(lastTwoRevisions([rev(1)])).toBeNull();
    expect(lastTwoRevisions([])).toBeNull();
  });
});

describe('審査の画面の取得', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('段の担当でない人（404）には Not Found を返す', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ type: '/problems/not-found', title: 'Not Found' }), {
            status: 404,
            headers: { 'Content-Type': 'application/problem+json' },
          }),
        ),
      ),
    );
    await expect(loadReview('s1')).rejects.toMatchObject({ status: 404 });
  });

  it('判断の版が違うと ConflictError になる（画面が取り直す）', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ title: 'conflict' }), {
            status: 412,
            headers: { 'Content-Type': 'application/problem+json' },
          }),
        ),
      ),
    );
    await expect(reviewApi.decide('s1', 1, 'approve')).rejects.toBeInstanceOf(ConflictError);
  });
});
