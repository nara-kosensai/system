import { describe, expect, it } from 'vitest';
import type { RequirementSubmissionRow } from './reviews';
import {
  bulkFailureText,
  cellTextOf,
  colsOf,
  columnKeysOf,
  selectableIds,
  sumOf,
  summarizeBulk,
  titleOfColumn,
} from './reviewRequirement';
import { TEXTS } from './texts';

const row = (
  id: string,
  data: Record<string, unknown>,
  reviewable = true,
): RequirementSubmissionRow => ({
  submissionId: id,
  participationId: 'p',
  organizationName: '団体',
  participationName: `企画${id}`,
  status: 'submitted',
  late: false,
  revisionNumber: 1,
  data,
  reviewable,
  readable: true,
});

describe('列', () => {
  it('data の最上位の項目を、最初に出てきた順に集める', () => {
    const rows = [row('a', { x: 1, y: 2 }), row('b', { y: 3, z: 4 })];
    expect(columnKeysOf(rows)).toEqual(['x', 'y', 'z']);
  });
  it('?cols= で選ぶ。指定がなければ全部、候補にない名前は捨てる', () => {
    expect(colsOf(null, ['x', 'y'])).toEqual(['x', 'y']);
    expect(colsOf('y,nope', ['x', 'y'])).toEqual(['y']);
  });
  it('見出しは様式の title、なければ鍵の名前', () => {
    const form = { schema: { properties: { people: { title: '人数' } } } } as never;
    expect(titleOfColumn(form, 'people')).toBe('人数');
    expect(titleOfColumn(form, 'other')).toBe('other');
  });
});

describe('値の表示と合計', () => {
  it('空は —、真偽は はい/いいえ、配列は「、」でつなぐ', () => {
    expect(cellTextOf(undefined)).toBe('—');
    expect(cellTextOf(true)).toBe('はい');
    expect(cellTextOf(['a', 'b'])).toBe('a、b');
  });
  it('数値だけの列は合計。文字が混じる列や空だけの列は出さない', () => {
    expect(sumOf([row('a', { n: 2 }), row('b', { n: 3 })], 'n')).toBe(5);
    expect(sumOf([row('a', { n: 2 }), row('b', { n: 'x' })], 'n')).toBeNull();
    expect(sumOf([row('a', {})], 'n')).toBeNull();
  });
});

describe('一括承認', () => {
  it('選べるのは審査できる行だけ', () => {
    const rows = [row('a', {}), row('b', {}, false)];
    expect(selectableIds(rows)).toEqual(['a']);
  });
  it('失敗の理由を日本語にし、結果を行の名前と合わせる', () => {
    expect(bulkFailureText('review-not-allowed')).toBe('今の段の担当ではありません');
    expect(bulkFailureText('version-mismatch')).toBe(TEXTS.review.decidedByOther);
    expect(bulkFailureText('review-drafts-exist')).toBe('共有の下書きあり。個別に審査してください');
    expect(bulkFailureText(undefined)).toBe('承認に失敗しました');
    const rows = [row('a', {}), row('b', {})];
    const s = summarizeBulk(
      {
        jobId: 'j',
        approved: 1,
        failed: 1,
        items: [
          { submissionId: 'a', ok: true },
          { submissionId: 'b', ok: false, error: 'version-mismatch' },
        ],
      },
      rows,
    );
    expect(s.failures).toEqual([
      { submissionId: 'b', name: '団体 企画b', reason: TEXTS.review.decidedByOther },
    ]);
  });
});
