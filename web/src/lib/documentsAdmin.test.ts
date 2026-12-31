// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { TEXTS } from './texts';
import {
  confirmPledgeErrors,
  keepKnownStageRoles,
  reviewerRoleNameOf,
  fromLocalInput,
  parseSchemaText,
  pickEdition,
  pledgeCountOf,
  previousYearOf,
  requirementBody,
  requirementErrors,
  requirementToForm,
  emptyRequirementForm,
  shiftDaysBetween,
  stageError,
  stagesErrors,
  toLocalInput,
  toReviewStages,
  type AdminFiscalYear,
} from './documentsAdmin';

const year = (over: Partial<AdminFiscalYear>): AdminFiscalYear => ({
  id: 'y',
  number: 1,
  name: '',
  status: 'closed',
  isCurrent: false,
  days: [],
  ...over,
});

describe('審査の段の期限（11-FR-11）', () => {
  it('担当教員の段も、ほかの担当と同じく1営業日から', () => {
    expect(
      stageError({ role: 'supervising_teacher', passRule: 'all', deadlineBusinessDays: 1 }),
    ).toBeNull();
    expect(stageError({ role: 'officer', passRule: 'one', deadlineBusinessDays: 1 })).toBeNull();
  });

  it('役職・期限の空や不正は文を出す', () => {
    expect(stageError({ role: '', passRule: 'one', deadlineBusinessDays: 3 })).toMatch('役職');
    expect(stageError({ role: 'officer', passRule: 'one', deadlineBusinessDays: '' })).toMatch(
      '整数',
    );
    expect(stageError({ role: 'officer', passRule: 'one', deadlineBusinessDays: 0 })).toMatch(
      '1営業日以上',
    );
    expect(stageError({ role: 'officer', passRule: 'one', deadlineBusinessDays: 2.5 })).toMatch(
      '整数',
    );
  });

  it('段の並びは、段ごとの文と全体の正しさを返す。送る形は空の期限を既定の3日にする', () => {
    const r = stagesErrors([
      { role: 'department_staff', passRule: 'one', deadlineBusinessDays: 3 },
      { role: 'supervising_teacher', passRule: 'all', deadlineBusinessDays: 0 },
    ]);
    expect(r.valid).toBe(false);
    expect(r.rows[0]).toBeNull();
    expect(r.rows[1]).toMatch('1営業日以上');
    expect(
      toReviewStages([{ role: 'committee_chair', passRule: 'one', deadlineBusinessDays: '' }]),
    ).toEqual([{ role: 'committee_chair', passRule: 'one', deadlineBusinessDays: 3 }]);
  });
});

describe('要件の入力（11-FR-10）', () => {
  it('名前・対象・締切の順・提出できる役職を確かめる', () => {
    const f = { ...emptyRequirementForm(''), name: ' ', targetKinds: [] };
    expect(requirementErrors(f).name).toBeTruthy();
    expect(requirementErrors(f).targetKinds).toBeTruthy();
    const late = {
      ...emptyRequirementForm('v1'),
      name: '販売届',
      opensAt: '2026-12-10T10:00',
      dueAt: '2026-12-09T10:00',
    };
    expect(requirementErrors(late).dueAt).toMatch('受付開始より後');
    expect(requirementErrors({ ...late, dueAt: '2026-12-11T10:00' })).toEqual({});
    expect(
      requirementErrors({ ...late, dueAt: '2026-12-11T10:00', submitterRoles: [] }).submitterRoles,
    ).toBeTruthy();
  });

  it('送る本文は空の日時を省き、名前の前後の空白を取る', () => {
    const body = requirementBody({ ...emptyRequirementForm('v1'), name: ' 販売届 ' });
    expect(body.name).toBe('販売届');
    expect(body.targetKinds).toEqual(['shop', 'exhibit', 'stage']);
    expect(body).not.toHaveProperty('dueAt');
    const dated = requirementBody({
      ...emptyRequirementForm('v1'),
      name: 'x',
      targetKinds: ['shop'],
      dueAt: '2026-12-01T09:00',
    });
    expect(dated.targetKinds).toEqual(['shop']);
    expect(dated.dueAt).toBe(fromLocalInput('2026-12-01T09:00'));
  });

  it('日時の入力と ISO の往復（今の時刻帯）', () => {
    expect(toLocalInput(null)).toBe('');
    expect(toLocalInput('not a date')).toBe('');
    const iso = fromLocalInput('2026-12-01T09:30');
    expect(toLocalInput(iso)).toBe('2026-12-01T09:30');
  });
});

describe('様式の定義（11-FR-05・06）', () => {
  it('JSON の形を確かめる（オブジェクトだけ通す）', () => {
    expect(parseSchemaText('{"type":"object"}')).toEqual({ ok: true, value: { type: 'object' } });
    expect(parseSchemaText('{"type":')).toMatchObject({ ok: false });
    expect(parseSchemaText('[]')).toMatchObject({ ok: false });
    expect(parseSchemaText('null')).toMatchObject({ ok: false });
  });
});

describe('年度（20-FR-04・11-FR-12）', () => {
  const years = [
    year({ id: 'y1', number: 1, isCurrent: false, days: ['2025-12-06', '2025-12-07'] }),
    year({ id: 'y2', number: 2, isCurrent: true, days: ['2026-12-05'] }),
    year({ id: 'y3', number: 3, days: [] }),
  ];

  it('?edition= が優先し、なければ今の年度、最後は一番新しい年度', () => {
    expect(pickEdition(years, 'y1')?.id).toBe('y1');
    expect(pickEdition(years, 'missing')?.id).toBe('y2');
    expect(pickEdition(years, null)?.id).toBe('y2');
    expect(pickEdition([years[2]!], null)?.id).toBe('y3');
    expect(pickEdition([], null)).toBeNull();
  });

  it('前の年度は回の番号が一つ前（なければ最も近い前）。日付のずれは会期の初日の差', () => {
    expect(previousYearOf(years, years[1]!)?.id).toBe('y1');
    expect(previousYearOf(years, years[0]!)).toBeNull();
    expect(shiftDaysBetween(years[0]!, years[1]!)).toBe(364); // 12月6日から翌年の12月5日まで
    expect(shiftDaysBetween(years[2]!, years[1]!)).toBe(365); // 会期がない
  });
});

const requirement0 = () => ({
  id: 'r1',
  fiscalYearId: 'y1',
  name: '販売届',
  formVersionId: 'v1',
  required: true,
  status: 'draft' as const,
});

describe('宣誓の設定（11-FR-85）', () => {
  const base = {
    ...emptyRequirementForm('v1'),
    name: '販売届',
    confirmRoles: ['representative' as const],
  };

  it('送る宣誓は前後の空白を除き、空の文と空になった役職を送らない', () => {
    const body = requirementBody({
      ...base,
      confirmRoles: ['representative', 'cook'],
      confirmPledges: [
        { role: 'representative', statements: ['  説明をしました。 ', '   ', '指示に従います。'] },
        { role: 'cook', statements: ['', ' '] },
      ],
    });
    expect(body.confirmPledges).toEqual([
      { role: 'representative', statements: ['説明をしました。', '指示に従います。'] },
    ]);
  });

  it('確認しない役職の宣誓と、構成員ごとの回答の宣誓は送らない', () => {
    const pledges = [{ role: 'cook' as const, statements: ['守ります。'] }];
    expect(
      requirementBody({ ...base, confirmRoles: [], confirmPledges: pledges }).confirmPledges,
    ).toEqual([]);
    expect(
      requirementBody({
        ...base,
        respondentScope: 'member',
        confirmPledges: [{ role: 'representative', statements: ['守ります。'] }],
      }).confirmPledges,
    ).toEqual([]);
  });

  it('宣誓の文は1000字まで。同じ役職の中の重複と、空の文は止めない', () => {
    const long = 'あ'.repeat(1001);
    expect(
      confirmPledgeErrors([
        { role: 'representative', statements: ['同じ', ' 同じ ', '', long, 'ほかの'] },
      ]),
    ).toEqual([[null, TEXTS.adminForm.duplicatePledge, null, TEXTS.adminForm.tooLong(1000), null]]);
    // 役割が違えば同じ文でもよい
    expect(
      confirmPledgeErrors([
        { role: 'representative', statements: ['同じ'] },
        { role: 'cook', statements: ['同じ'] },
      ]),
    ).toEqual([[null], [null]]);
  });

  it('宣誓の個数と役職の数で、数えの文を作る', () => {
    const form = {
      ...base,
      confirmPledges: [{ role: 'representative' as const, statements: ['a', 'b', ''] }],
    };
    expect(pledgeCountOf(form, 'representative')).toBe(2);
    expect(pledgeCountOf(form, 'cook')).toBe(0);
  });

  it('画面の初めの値に宣誓がなければ、空として読む', () => {
    expect(requirementToForm({ ...requirement0(), confirmRoles: ['cook'] }).confirmPledges).toEqual(
      [],
    );
  });
});

describe('審査の担当（ReviewerRole）の名前と段の担当', () => {
  const roles = [
    { key: 'officer', name: '主事・主事補', builtin: true, assignable: true, inUse: false },
    { key: 'uuid-1', name: '模擬店担当者', builtin: false, assignable: true, inUse: true },
  ];

  it('段の担当の名前は一覧から引く（一覧にないものは空）', () => {
    expect(reviewerRoleNameOf(roles, 'uuid-1')).toBe('模擬店担当者');
    expect(reviewerRoleNameOf(roles, 'gone')).toBe('');
  });

  it('端末に残した段が、もう無い担当を指すときは未選択に直す', () => {
    const kept = keepKnownStageRoles(
      [
        { role: 'uuid-1', passRule: 'one', deadlineBusinessDays: 3 },
        { role: 'gone', passRule: 'all', deadlineBusinessDays: 2 },
        { role: '', passRule: 'one', deadlineBusinessDays: '' },
      ],
      roles,
    );
    expect(kept.map((s) => s.role)).toEqual(['uuid-1', '', '']);
  });
});
