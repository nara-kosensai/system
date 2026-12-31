/**
 * 年度の詳細の設定（SPEC-10 10-FR-01・10・33・45・47・49・04、SPEC-12 12-FR-22）の型・通信・検査。
 * 画面（routes/AdminEditionDetail）から使う。API は services/system/api/openapi.yaml の契約どおり。
 */
import { v1 } from '@/lib/auth';
import {
  type AdminFiscalYear,
  type PersonHit,
  type TargetKind,
  TARGET_KIND_OPTIONS,
  parseSchemaText,
} from '@/lib/documentsAdmin';
import { TEXTS } from './texts';

const T = TEXTS.editionSettings;

const enc = encodeURIComponent;

// ───────── 型 ─────────

/** GET /fiscal-years/{id}（応募の締切つき） */
export type EditionDetail = AdminFiscalYear & {
  /** 応募の締切（ISO の時刻。空なら締切なし） */
  applicationDeadline?: string | null;
};

/** 人数の規則の役割（参加の中で人数を決められる役割） */
export const HEADCOUNT_ROLES = [
  'representative',
  'cook',
  'seller',
  'ingredient_manager',
  'performer',
  'member',
] as const;
export type HeadcountRole = (typeof HEADCOUNT_ROLES)[number];

export type HeadcountRule = { role: HeadcountRole; min: number; max: number };

/** 人数の画面の一行。決めない役割は enabled が偽 */
export type HeadcountRow = {
  role: HeadcountRole;
  enabled: boolean;
  min: number | '';
  max: number | '';
};

export type BusinessCalendarDay = { day: string; isHoliday: boolean; note: string };

/** 年度の人のルールの例外（取り消したものを含む） */
export type RuleException = {
  id: string;
  personId: string;
  /** 担当教員の表示名（付与の結果では空のことがある） */
  displayName?: string;
  reason: string;
  grantedAt: string;
  revokedAt?: string | null;
};

export type RolloverResult = {
  copied: number;
  graduated: number;
  inactive: number;
  existing: number;
};

export type DormancyResult = {
  count: number;
  people: { personId: string; displayName: string }[];
};

export const KIND_OPTIONS = TARGET_KIND_OPTIONS;

// ───────── 人数の規則 ─────────

/** 人数の画面の初期値（役割ごと。規則があれば値を入れ、なければ決めない） */
export function headcountRows(rules: HeadcountRule[]): HeadcountRow[] {
  return HEADCOUNT_ROLES.map((role) => {
    const r = rules.find((x) => x.role === role);
    return r
      ? { role, enabled: true, min: r.min, max: r.max }
      : { role, enabled: false, min: '', max: '' };
  });
}

/** 人数の入力の確かめ。役割ごとの文（正しければ null）と、全部正しいか */
export function headcountErrors(rows: HeadcountRow[]): {
  rows: (string | null)[];
  valid: boolean;
} {
  const out = rows.map((r) => {
    if (!r.enabled) return null;
    if (r.min === '' || !Number.isInteger(r.min) || r.min < 0 || r.min > 999)
      return T.minRangeError;
    if (r.max === '' || !Number.isInteger(r.max) || r.max < 0 || r.max > 999)
      return T.maxRangeError;
    if (r.max !== 0 && r.max < r.min) return T.maxBelowMinError;
    return null;
  });
  return { rows: out, valid: out.every((x) => x === null) };
}

/** 決めた役割だけを送る本文にする（確かめたあとに使う）。空の一覧は既定に戻す */
export function toHeadcountRules(rows: HeadcountRow[]): HeadcountRule[] {
  return rows
    .filter((r) => r.enabled)
    .map((r) => ({ role: r.role, min: Number(r.min), max: Number(r.max) }));
}

// ───────── 参加の追加項目 ─────────

/** 参加の追加項目の定義（API の本文と同じ。schema は JSON Schema 2020-12、uiSchema は画面の定義） */
export type ExtraDefinition = {
  schema: Record<string, unknown>;
  uiSchema: Record<string, unknown>;
};

/** 追加項目（JSON Schema）の文字を検査する。定義はオブジェクトでなければならない */
export function extraSchemaError(text: string): string | null {
  const r = parseSchemaText(text);
  return r.ok ? null : r.error;
}

// ───────── 休業日 ─────────

const pad = (n: number) => String(n).padStart(2, '0');

/** 「2026-12-05」に日数を足す（時刻を持たない日付なので UTC で計算する） */
export function addDays(iso: string, n: number): string {
  const [y = 1970, m = 1, d = 1] = iso.split('-').map(Number);
  const t = new Date(Date.UTC(y, m - 1, d + n));
  return `${t.getUTCFullYear()}-${pad(t.getUTCMonth() + 1)}-${pad(t.getUTCDate())}`;
}

/**
 * 年度の休業日を書く範囲（準備の開始から、会期の最終日の次の日まで。to は含まない）。
 * 準備も会期の日もなければ null
 */
export function holidayRange(year: EditionDetail): { from: string; to: string } | null {
  const sorted = [...year.days].sort();
  const from = year.prepFrom ?? sorted[0];
  if (!from) return null;
  const last = sorted[sorted.length - 1] ?? from;
  return { from, to: addDays(last > from ? last : from, 1) };
}

/** 次の年度（回の番号が一つ後。なければ最も近い後の回）。休眠の確認は次の年度の id で数える */
export function nextYearOf(years: AdminFiscalYear[], cur: AdminFiscalYear): AdminFiscalYear | null {
  return years.filter((y) => y.number > cur.number).sort((a, b) => a.number - b.number)[0] ?? null;
}

/** 休業日の入力の確かめ。日付は必須、同じ日の重複は不可 */
export function holidayError(day: string, existing: BusinessCalendarDay[]): string | null {
  if (!day) return T.dateRequired;
  if (existing.some((d) => d.day === day && d.isHoliday)) return T.holidayDuplicate;
  return null;
}

// ───────── 通信 ─────────

export const editionSettingsApi = {
  get: (id: string) => v1<EditionDetail>(`/fiscal-years/${enc(id)}`),

  changeStatus: (id: string, to: AdminFiscalYear['status']) =>
    v1<EditionDetail>(`/fiscal-years/${enc(id)}/status`, 'POST', { to }),

  /** 締切を決める。null で締切をなくす */
  setDeadline: (id: string, deadline: string | null) =>
    v1<void>(`/fiscal-years/${enc(id)}/application-deadline`, 'PUT', { deadline }),

  headcountRules: (id: string, kind: TargetKind) =>
    v1<HeadcountRule[]>(`/fiscal-years/${enc(id)}/headcount-rules/${kind}`),
  setHeadcountRules: (id: string, kind: TargetKind, rules: HeadcountRule[]) =>
    v1<void>(`/fiscal-years/${enc(id)}/headcount-rules/${kind}`, 'PUT', rules),

  /** 設定がなければ空の定義（{}）が返るので、空の schema と uiSchema にそろえる */
  extraSchema: (id: string, kind: TargetKind) =>
    v1<Partial<ExtraDefinition>>(
      `/fiscal-years/${enc(id)}/participation-extra-schemas/${kind}`,
    ).then((d) => ({ schema: d.schema ?? {}, uiSchema: d.uiSchema ?? {} })),
  setExtraSchema: (id: string, kind: TargetKind, def: ExtraDefinition) =>
    v1<void>(`/fiscal-years/${enc(id)}/participation-extra-schemas/${kind}`, 'PUT', {
      schema: def.schema,
      uiSchema: def.uiSchema,
    }),

  holidays: (from: string, to: string) =>
    v1<{ days: BusinessCalendarDay[] }>(
      `/admin/business-calendar?from=${enc(from)}&to=${enc(to)}`,
    ).then((r) => r.days),
  /** 休業日を書く。isHoliday を偽にすると、その日は営業日に戻る */
  setHolidays: (days: BusinessCalendarDay[]) =>
    v1<void>('/admin/business-calendar', 'PUT', { days }),

  exceptions: (id: string) => v1<RuleException[]>(`/fiscal-years/${enc(id)}/rule-exceptions`),
  grantException: (id: string, personId: string, reason: string) =>
    v1<{ id: string }>(`/fiscal-years/${enc(id)}/rule-exceptions`, 'POST', {
      rule: 'advisor-unique',
      personId,
      reason,
    }),
  revokeException: (id: string) => v1<void>(`/rule-exceptions/${enc(id)}`, 'DELETE'),

  searchPeople: (q: string) => v1<PersonHit[]>(`/people/search?q=${enc(q)}&limit=10`),

  /** 前年のスタッフの所属を、この年度へ写す（何度やってもよい） */
  rollover: (id: string, fromFiscalYearId: string) =>
    v1<RolloverResult>(`/fiscal-years/${enc(id)}/staff-rollover`, 'POST', {
      fromFiscalYearId,
    }),

  /** 年度末の休眠の対象を数える。何も変えない（id は次の年度） */
  dormancyCount: (nextId: string) =>
    v1<DormancyResult>(`/fiscal-years/${enc(nextId)}/dormancy`, 'POST', { dryRun: true }),
};

/** 例外の一覧の状態の文 */
export const exceptionStatus = (e: RuleException): string =>
  e.revokedAt ? T.cancelledStatus : TEXTS.common.enabled;

/** 年度の詳細の画面が最初に読むもの（年度・回の一覧・人数・追加項目・休業日・例外） */
export async function loadEditionDetail(id: string) {
  const [edition, years, exceptions] = await Promise.all([
    editionSettingsApi.get(id),
    v1<AdminFiscalYear[]>('/fiscal-years'),
    editionSettingsApi.exceptions(id),
  ]);
  const kinds = KIND_OPTIONS.map((o) => o.value);
  const range = holidayRange(edition);
  const [headcounts, schemas] = await Promise.all([
    Promise.all(kinds.map((k) => editionSettingsApi.headcountRules(id, k))),
    Promise.all(kinds.map((k) => editionSettingsApi.extraSchema(id, k))),
  ]);
  const holidays = range ? await editionSettingsApi.holidays(range.from, range.to) : [];
  return {
    edition,
    years,
    exceptions,
    range,
    holidays,
    headcount: Object.fromEntries(kinds.map((k, i) => [k, headcounts[i]])) as Record<
      TargetKind,
      HeadcountRule[]
    >,
    extras: Object.fromEntries(kinds.map((k, i) => [k, schemas[i]])) as Record<
      TargetKind,
      ExtraDefinition
    >,
  };
}

export type EditionDetailData = Awaited<ReturnType<typeof loadEditionDetail>>;
