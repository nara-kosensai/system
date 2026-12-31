// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  DRAFT_VERSION,
  clearDraft,
  draftKey,
  readDraft,
  writeDraft,
  type FormDraft,
} from './formEditorDraft';

const draft = (over: Partial<FormDraft> = {}): FormDraft => ({
  v: DRAFT_VERSION,
  savedAt: '2026-12-20T01:02:03.000Z',
  snapshot: null,
  form: {
    name: '販売届',
    formVersionId: '',
    targetKinds: ['shop'],
    targetConditions: [],
    required: true,
    opensAt: '',
    dueAt: '',
    submitterRoles: ['representative'],
    confirmRoles: [],
    confirmPledges: [],
    latePolicy: 'reject',
    resubmitFromReturnedStage: false,
    respondentScope: 'participation',
    respondentRoles: [],
  },
  stages: [],
  base: { schema: {}, uiSchema: {} },
  items: [
    {
      key: 'q1',
      type: 'short',
      title: '搬入',
      description: '',
      required: false,
      options: [],
      other: false,
      columns: [],
      columnKeys: [],
      summary: [],
      section: '',
      reviewerOnly: false,
      prefill: '',
      templateFileId: '',
    },
  ],
  sections: [],
  type: 'form',
  source: '__blank__',
  step: 'items',
  ...over,
});

describe('フォームの作成の控え（ブラウザ）', () => {
  const KEY = draftKey('p1', 'y2', null);

  beforeEach(() => localStorage.clear());
  afterEach(() => vi.restoreAllMocks());

  it('鍵は人・年度・要件（新しい）ごとに分かれる', () => {
    expect(KEY).toContain('p1');
    expect(draftKey('p1', 'y2', 'r1')).not.toBe(KEY);
    expect(draftKey('p2', 'y2', null)).not.toBe(KEY);
  });

  it('書いたものを読み、消すと読めない', () => {
    expect(writeDraft(KEY, draft())).toBe(true);
    expect(readDraft(KEY)).toEqual(draft());
    clearDraft(KEY);
    expect(readDraft(KEY)).toBeNull();
  });

  it('壊れた JSON や形の違う控えは捨てる', () => {
    localStorage.setItem(KEY, '{壊れ');
    expect(readDraft(KEY)).toBeNull();
    expect(localStorage.getItem(KEY)).toBeNull();
    localStorage.setItem(KEY, JSON.stringify({ ...draft(), items: [{ key: 1 }] }));
    expect(readDraft(KEY)).toBeNull();
    localStorage.setItem(KEY, JSON.stringify({ ...draft(), v: 0 }));
    expect(readDraft(KEY)).toBeNull();
  });

  it('宣誓のない古い控えは捨てず、宣誓を空として読む', () => {
    // undefined は JSON にならないので、宣誓の欄のない古い控えと同じ
    const form = { ...draft().form, confirmPledges: undefined };
    localStorage.setItem(KEY, JSON.stringify({ ...draft(), form }));
    expect(readDraft(KEY)).toEqual(draft());
  });

  it('宣誓の形が違う控えは捨てる', () => {
    const form = { ...draft().form, confirmPledges: [{ role: 'representative', statements: 1 }] };
    localStorage.setItem(KEY, JSON.stringify({ ...draft(), form }));
    expect(readDraft(KEY)).toBeNull();
  });

  it('ストレージが使えなくても、落ちずに false や null を返す', () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('quota');
    });
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('denied');
    });
    expect(writeDraft(KEY, draft())).toBe(false);
    expect(readDraft(KEY)).toBeNull();
  });
});
