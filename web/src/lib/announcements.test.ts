// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import {
  ANNOUNCE_CHOICES,
  EMPTY_ANNOUNCE_FORM,
  NOTICE_BODY_MAX,
  announceKey,
  announceProblem,
  announceRequest,
  fieldsFor,
  isNoticeFileName,
  targetsFor,
  type AnnounceForm,
  type TargetField,
} from './announcements';
import { isoToJstInput, jstInputToIso } from './datetime';
import { TEXTS } from './texts';

const NOW = Date.parse('2026-12-27T00:00:00Z');
const base: AnnounceForm = { ...EMPTY_ANNOUNCE_FORM, choice: 'shop', title: '集合' };

const fields: TargetField[] = [
  {
    kind: 'shop',
    key: 'food',
    title: '食品',
    options: [
      { value: 'yes', label: 'あり' },
      { value: 'no', label: 'なし' },
    ],
  },
  { kind: 'exhibit', key: 'outdoor', title: '屋外', options: [{ value: 'true', label: '屋外' }] },
];

describe('お知らせの対象', () => {
  it('全体は all_staff、ほかは参加の種類ごとにする', () => {
    expect(targetsFor({ ...base, choice: 'all_staff' }, fields)).toEqual([{ kind: 'all_staff' }]);
    expect(targetsFor(base, fields)).toEqual([
      { kind: 'participation_kind', participationKind: 'shop' },
    ]);
  });

  it('条件は、選んだ値のある項目だけ、種類の項目から送る', () => {
    const f = { ...base, conditions: { food: ['yes'], outdoor: ['true'] } };
    expect(targetsFor(f, fields)).toEqual([
      {
        kind: 'participation_kind',
        participationKind: 'shop',
        conditions: [{ key: 'food', values: ['yes'] }],
      },
    ]);
  });

  it('団体を選ぶときは、代表者だけか全構成員かを選んだ団体の id と送る', () => {
    const f = { ...base, choice: 'picked' as const, participationIds: ['p1', 'p2'] };
    expect(targetsFor(f, fields)).toEqual([
      { kind: 'participation_representatives', participationIds: ['p1', 'p2'] },
    ]);
    expect(targetsFor({ ...f, pickedMembers: 'members' }, fields)).toEqual([
      { kind: 'participation_members', participationIds: ['p1', 'p2'] },
    ]);
  });

  it('全体だけが管理者向け', () => {
    expect(ANNOUNCE_CHOICES.filter((c) => c.adminOnly).map((c) => c.value)).toEqual(['all_staff']);
  });

  it('条件の項目は、選んだ種類のものだけ', () => {
    expect(fieldsFor(fields, 'shop').map((f) => f.key)).toEqual(['food']);
    expect(fieldsFor(fields, 'all_staff')).toEqual([]);
  });
});

describe('送る前の確かめ', () => {
  const P = TEXTS.staffAnnouncements.problem;

  it('相手を選んでいないと止める', () => {
    expect(announceProblem({ ...base, choice: null }, NOW)).toBe(P.chooseAudience);
  });

  it('タイトルが空なら止める（空白だけも）', () => {
    expect(announceProblem({ ...base, title: '   ' }, NOW)).toBe(P.enterTitle);
  });

  it('リンクは / から始まるものだけ', () => {
    expect(announceProblem({ ...base, link: 'https://example.test' }, NOW)).toBe(P.linkOutside);
    expect(announceProblem({ ...base, link: '/nowhere' }, NOW)).toBe(P.linkUnknown);
    expect(announceProblem({ ...base, link: `${window.location.origin}/inbox` }, NOW)).toBeNull();
    expect(announceProblem({ ...base, link: '/inbox' }, NOW)).toBeNull();
    expect(announceProblem({ ...base, link: '' }, NOW)).toBeNull();
  });

  it('団体を選ぶときは、団体が要り、500件を超えない', () => {
    const picked = { ...base, choice: 'picked' as const };
    expect(announceProblem(picked, NOW)).toBe(P.chooseOrg);
    const many = Array.from({ length: 501 }, (_, i) => `id-${i}`);
    expect(announceProblem({ ...picked, participationIds: many }, NOW)).toBe(P.tooManyOrgs(500));
  });

  it('予約は、日時がいり、過去は送れず、1年より先も送れない', () => {
    expect(announceProblem({ ...base, when: 'at', at: '' }, NOW)).toBe(P.enterSchedule);
    const past = isoToJstInput(new Date(NOW - 60_000).toISOString());
    expect(announceProblem({ ...base, when: 'at', at: past }, NOW)).toBe(P.past);
    const far = isoToJstInput(new Date(NOW + 366 * 24 * 60 * 60_000).toISOString());
    expect(announceProblem({ ...base, when: 'at', at: far }, NOW)).toBe(P.tooFar);
    const soon = isoToJstInput(new Date(NOW + 60 * 60_000).toISOString());
    expect(announceProblem({ ...base, when: 'at', at: soon }, NOW)).toBeNull();
  });
});

describe('件数を確かめた内容の印', () => {
  it('文を変えると印が変わる（確かめ直すまで送れない）', () => {
    expect(announceKey(base, fields)).not.toBe(announceKey({ ...base, title: '解散' }, fields));
    expect(announceKey(base, fields)).not.toBe(announceKey({ ...base, choice: 'stage' }, fields));
  });

  it('条件・団体・日時を変えても印が変わる', () => {
    const k = announceKey(base, fields);
    expect(announceKey({ ...base, conditions: { food: ['yes'] } }, fields)).not.toBe(k);
    expect(announceKey({ ...base, when: 'at', at: '2099-01-01T10:00' }, fields)).not.toBe(k);
    const picked = { ...base, choice: 'picked' as const, participationIds: ['p1'] };
    expect(announceKey(picked, fields)).not.toBe(
      announceKey({ ...picked, pickedMembers: 'members' }, fields),
    );
  });

  it('前後の空白だけなら同じ印', () => {
    expect(announceKey(base, fields)).toBe(announceKey({ ...base, title: ' 集合 ' }, fields));
  });
});

describe('API の本文', () => {
  it('空の本文とリンク、今すぐの送信は、予約の日時を送らない', () => {
    expect(announceRequest(base, 'y1', fields, true)).toEqual({
      fiscalYearId: 'y1',
      title: '集合',
      targets: [{ kind: 'participation_kind', participationKind: 'shop' }],
      dryRun: true,
    });
  });

  it('入力があれば本文とリンクも送る', () => {
    expect(
      announceRequest({ ...base, body: ' 8時 ', link: '/inbox' }, 'y1', fields, false),
    ).toEqual({
      fiscalYearId: 'y1',
      title: '集合',
      body: '8時',
      link: '/inbox',
      targets: [{ kind: 'participation_kind', participationKind: 'shop' }],
      dryRun: false,
    });
  });

  it('予約は、日本時間の入力を ISO にして送る', () => {
    const r = announceRequest({ ...base, when: 'at', at: '2026-12-28T10:00' }, 'y1', fields, true);
    expect(r.scheduledAt).toBe('2026-12-28T01:00:00.000Z');
  });
});

describe('日本時間の入力欄の変換', () => {
  it('入力（日本時間）と ISO を行き来できる', () => {
    expect(jstInputToIso('2026-12-28T10:00')).toBe('2026-12-28T01:00:00.000Z');
    expect(isoToJstInput('2026-12-28T01:00:00.000Z')).toBe('2026-12-28T10:00');
    expect(jstInputToIso('')).toBeUndefined();
    expect(isoToJstInput(null)).toBe('');
  });
});

describe('お知らせの本文と添付（12-FR-35・36）', () => {
  const att = (id: string) => ({ id, name: `${id}.pdf`, kind: 'pdf' as const, size: 10 });

  it('本文は5000字まで（超えたら確かめの文を出す）', () => {
    expect(announceProblem({ ...base, body: 'あ'.repeat(NOTICE_BODY_MAX) }, NOW)).toBeNull();
    expect(announceProblem({ ...base, body: 'あ'.repeat(NOTICE_BODY_MAX + 1) }, NOW)).toBe(
      TEXTS.staffAnnouncements.problem.bodyTooLong,
    );
  });

  it('添付の id を fileIds で送る。添付がなければ省く', () => {
    const withFiles = announceRequest(
      { ...base, files: [att('f1'), att('f2')] },
      'y1',
      fields,
      false,
    );
    expect(withFiles.fileIds).toEqual(['f1', 'f2']);
    expect('fileIds' in announceRequest(base, 'y1', fields, false)).toBe(false);
  });

  it('添付を変えると確かめの印が変わる', () => {
    const none = announceKey(base, fields);
    expect(announceKey({ ...base, files: [att('f1')] }, fields)).not.toBe(none);
    expect(announceKey({ ...base, files: [att('f1')] }, fields)).not.toBe(
      announceKey({ ...base, files: [att('f2')] }, fields),
    );
  });

  it('添付に選べる種類は11-FR-51の種類だけ', () => {
    expect(isNoticeFileName('案内.PDF')).toBe(true);
    expect(isNoticeFileName('写真.jpeg')).toBe(true);
    expect(isNoticeFileName('写真.heic')).toBe(true);
    expect(isNoticeFileName('実行.exe')).toBe(false);
  });
});
