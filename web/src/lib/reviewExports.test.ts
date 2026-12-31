import { describe, expect, it } from 'vitest';
import { applyJob, downloadHref, isPending, type ExportRequestRow } from './reviewExports';

const row: ExportRequestRow = { id: 'e1', label: '名札', state: 'queued' };

describe('出力の取り出しのリンク', () => {
  it('相対の path は /api/v1 の下に付け、/api/ で始まるものはそのまま使う', () => {
    expect(downloadHref('/exports/e1/content')).toBe('/api/v1/exports/e1/content');
    expect(downloadHref('/api/v1/exports/e1/content')).toBe('/api/v1/exports/e1/content');
  });
});

describe('依頼の一覧の行', () => {
  it('作り終えたら取り出しのリンクが付き、待ちの行は読み直す対象になる', () => {
    expect(isPending(row)).toBe(true);
    const done = applyJob(row, {
      id: 'e1',
      kind: 'name-tags',
      state: 'done',
      name: 'name-tags.csv',
      createdAt: '2026-12-24T00:00:00Z',
      expiresAt: '2026-12-25T00:00:00Z',
      downloadUrl: '/exports/e1/content',
    });
    expect(done.state).toBe('done');
    expect(done.downloadUrl).toBe('/api/v1/exports/e1/content');
    expect(isPending(done)).toBe(false);
  });
  it('失敗したときは理由を残す', () => {
    const failed = applyJob(row, {
      id: 'e1',
      kind: 'name-tags',
      state: 'failed',
      error: '作れませんでした',
      createdAt: '2026-12-24T00:00:00Z',
      expiresAt: '2026-12-25T00:00:00Z',
    });
    expect(failed.error).toBe('作れませんでした');
    expect(failed.downloadUrl).toBeUndefined();
  });
});
