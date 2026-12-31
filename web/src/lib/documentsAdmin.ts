/**
 * 管理者のフォームの画面（SPEC-11 §7・11-FR-05・10・11・12・33）の型・通信・検査。
 * KOS の API（/api/v1）の形を手で書いたもの（services/system/api/openapi.yaml の契約）。
 * 画面（routes/AdminForms・AdminForm・AdminFormResults・AdminFormRoles）から使う。
 */
import { TEXTS } from './texts';
import { ProblemError, v1 } from '@/lib/auth';
import { templateHref, submissionApi } from '@/lib/submissions';
import { kindLabel, roleLabel } from '@/lib/orgs';
import { announcementApi, type AnnouncementTargetOptions } from '@/lib/announcements';
import type { components } from '@/lib/api/schema';

const T = TEXTS.documentsAdmin;

export { templateHref, submissionApi };

const enc = encodeURIComponent;

// ───────── 型 ─────────

/**
 * 様式の型（11-FR-01）。form は入力フォーム型（既定）、file は学校の雛形のファイルを添付する型、
 * custom は専用画面の型（JSON のオブジェクトを持ち、そのスキーマで検査する）
 */
export type FormType = 'form' | 'file' | 'custom';

export type FormVersionRef = { id: string; number: number; published: boolean };

export type FormTemplateSummary = {
  id: string;
  name: string;
  type: FormType;
  /** 版の番号の順 */
  versions: FormVersionRef[];
};

/** GET /form-versions/{id}（定義つき） */
export type FormVersionDetail = {
  id: string;
  templateId: string;
  number: number;
  schema: Record<string, unknown>;
  uiSchema?: Record<string, unknown>;
  published: boolean;
};

export type TargetKind = 'exhibit' | 'shop' | 'stage';
export type TargetCondition = components['schemas']['TargetCondition'];
export type TargetField = components['schemas']['TargetField'];
export type SubmitterRole =
  'representative' | 'cook' | 'seller' | 'ingredient_manager' | 'performer' | 'member';
export type LatePolicy = 'reject' | 'accept_late';
export type RespondentScope = 'participation' | 'member';
/**
 * 審査の担当（ReviewerRole）。年度をまたいで共通。key は決まったもの（supervising_teacher・officer）か uuid。
 * builtin は名前を変えられず消せない。assignable は役割表で人を割り当てられる（担当教員は参加ごとなので false）。
 */
export type ReviewerRole = {
  key: string;
  name: string;
  builtin: boolean;
  assignable: boolean;
  /** どれかの審査の段で使っている（消せない） */
  inUse: boolean;
};
export type PassRule = 'one' | 'all';
/** 提出前の確認の役割（担当教員を含む。空なら確認なし。participation のときだけ設定できる） */
export type ConfirmRole = SubmitterRole | 'supervising_teacher';

/** GET /fiscal-years/{id}/requirements の一件（様式の名前と版の番号つき） */
export type Requirement = {
  id: string;
  fiscalYearId: string;
  name: string;
  formVersionId: string;
  formName?: string;
  formVersionNumber?: number;
  /** 回答を求める参加の種類。空・省略なら問わない */
  targetKinds?: TargetKind[];
  /** 対象の条件（11-FR-10）。種類が1つのときだけ。公開した後は、外す（空にする）ことだけできる */
  targetConditions?: TargetCondition[];
  required: boolean;
  opensAt?: string | null;
  dueAt?: string | null;
  status: 'draft' | 'published';
  submitterRoles?: SubmitterRole[];
  /** 提出前に確認する役割（空なら確認なし） */
  confirmRoles?: ConfirmRole[];
  /** 確認する役割ごとの宣誓 */
  confirmPledges?: ConfirmPledge[];
  latePolicy?: LatePolicy;
  resubmitFromReturnedStage?: boolean;
  respondentScope?: RespondentScope;
  respondentRoles?: SubmitterRole[];
};

/** 要件の作成・変更の本文（POST・PUT /requirements。省いた項目は既定） */
export type RequirementInput = {
  name: string;
  formVersionId: string;
  /** 回答を求める参加の種類。空・省略なら問わない */
  targetKinds?: TargetKind[];
  /** 対象の条件（種類が1つのときだけ。空・省略なら条件なし） */
  targetConditions?: TargetCondition[];
  required: boolean;
  opensAt?: string;
  dueAt?: string;
  submitterRoles: SubmitterRole[];
  /** 提出前に確認する役割（空・省略なら確認なし） */
  confirmRoles?: ConfirmRole[];
  /** 宣誓（空・省略なら宣誓なし。送る文は前後の空白を除いたもの） */
  confirmPledges?: ConfirmPledge[];
  latePolicy: LatePolicy;
  resubmitFromReturnedStage: boolean;
  respondentScope: RespondentScope;
  /** 構成員ごとのときの対象の役割（空・省略なら構成員全員。11-FR-72） */
  respondentRoles?: SubmitterRole[];
};

/** 審査の段（11-FR-11）。入力の途中は期限が空のことがあるので number | '' */
export type ReviewStage = {
  /** 審査の担当の key（ReviewerRole） */
  role: string;
  passRule: PassRule;
  deadlineBusinessDays: number;
};
export type ReviewStageDraft = {
  /** 担当の key。空は未選択（「担当を選択」） */
  role: string;
  passRule: PassRule;
  deadlineBusinessDays: number | '';
};

/** 年度（管理者の画面で使う項目。会期の日で前年との日付のずれを出す） */
export type AdminFiscalYear = {
  id: string;
  number: number;
  name: string;
  status: 'prep' | 'session' | 'closed' | 'archived';
  isCurrent: boolean;
  days: string[];
  /** 準備期間の始まり（会期の初日より前） */
  prepFrom?: string;
};

export const EDITION_STATUS_LABELS: Record<AdminFiscalYear['status'], string> = {
  prep: T.editionStatusPrep,
  session: T.editionStatusSession,
  closed: T.editionStatusClosed,
  archived: T.editionStatusArchived,
};

export type PersonHit = {
  id: string;
  displayName: string;
  email: string;
  affiliation: 'student' | 'teacher' | 'external';
  studentNo?: string;
};

/** 役割表の担当（GET .../role-assignments/{role}/list） */
export type RoleAssignmentList = { personIds: string[]; people: PersonHit[] };

// ───────── 選択肢と名前 ─────────

/** 段の担当の名前（一覧にない key は空。画面は key をそのまま出さない） */
export const reviewerRoleNameOf = (roles: ReviewerRole[], key: string): string =>
  roles.find((r) => r.key === key)?.name ?? '';

/** 端末に残した段の担当を、今の担当の一覧に合わせる（もう無い担当を指すものは未選択に直す） */
export const keepKnownStageRoles = (
  stages: ReviewStageDraft[],
  roles: ReviewerRole[],
): ReviewStageDraft[] =>
  stages.map((s) =>
    s.role === '' || roles.some((r) => r.key === s.role) ? s : { ...s, role: '' },
  );

export const SUBMITTER_ROLES: SubmitterRole[] = [
  'representative',
  'cook',
  'seller',
  'ingredient_manager',
  'performer',
  'member',
];

/** 提出前の確認の役割の選択肢（提出の役割に担当教員を足す） */
export const CONFIRM_ROLE_OPTIONS: ConfirmRole[] = [...SUBMITTER_ROLES, 'supervising_teacher'];

/** 宣誓（11-FR-85）。役割ごとに、確認する人が同意する文の一覧 */
export type ConfirmPledge = { role: ConfirmRole; statements: string[] };
/** 宣誓の文は役割ごとに 10 個まで、一つは 1000 字まで */
export const PLEDGE_MAX_STATEMENTS = 10;
export const PLEDGE_MAX_LENGTH = 1000;

export const TARGET_KIND_OPTIONS: { value: TargetKind; label: string }[] = [
  { value: 'exhibit', label: kindLabel('exhibit') },
  { value: 'shop', label: kindLabel('shop') },
  { value: 'stage', label: kindLabel('stage') },
];

/** 回答を求める団体の表示（空・すべてなら「すべての団体」）。条件があれば、その印を付ける */
export function targetsLabel(
  kinds: TargetKind[] | undefined,
  conditions?: TargetCondition[],
): string {
  const base =
    !kinds?.length || TARGET_KIND_OPTIONS.every((o) => kinds.includes(o.value))
      ? T.allOrganizations
      : kinds.map(kindLabel).join(T.kindSeparator);
  return conditions?.length ? T.conditionalTargets(base) : base;
}

export const PASS_RULE_LABELS: Record<PassRule, string> = {
  one: T.passRuleOne,
  all: T.passRuleAll,
};

export const LATE_POLICY_LABELS: Record<LatePolicy, string> = {
  reject: T.latePolicyReject,
  accept_late: T.latePolicyAcceptLate,
};

export const SCOPE_LABELS: Record<RespondentScope, string> = {
  participation: T.scopeParticipation,
  member: T.scopeMember,
};

/** 期限の既定（提出から3営業日。11-FR-11） */
export const DEFAULT_STAGE_DAYS = 3;

export const roleName = (role: string): string => roleLabel(role);

// ───────── 検査（画面で先に止める。最終の判断はサーバー） ─────────

/** 審査の段の一行を確かめる。直す文を返す（正しければ null）。期限は1営業日以上 */
export function stageError(s: ReviewStageDraft): string | null {
  if (s.role === '') return T.selectRoleRequired;
  if (s.deadlineBusinessDays === '' || !Number.isInteger(s.deadlineBusinessDays))
    return T.deadlineIntegerInput;
  if (s.deadlineBusinessDays < 1) return TEXTS.adminForm.minDeadline;
  return null;
}

/** 段の並びの確かめ。段ごとの文（正しければ null）と、全部正しいか */
export function stagesErrors(stages: ReviewStageDraft[]): {
  rows: (string | null)[];
  valid: boolean;
} {
  const rows = stages.map(stageError);
  return { rows, valid: rows.every((r) => r === null) };
}

/** 段の画面の入力を、送る形にする（確かめたあとに使う） */
export function toReviewStages(stages: ReviewStageDraft[]): ReviewStage[] {
  return stages.map((s) => ({
    role: s.role,
    passRule: s.passRule,
    deadlineBusinessDays:
      s.deadlineBusinessDays === '' ? DEFAULT_STAGE_DAYS : s.deadlineBusinessDays,
  }));
}

export type RequirementForm = {
  name: string;
  formVersionId: string;
  /** 回答を求める参加の種類（画面では1つ以上選ぶ） */
  targetKinds: TargetKind[];
  /** 対象の条件（種類が1つのときだけ。API の形のまま） */
  targetConditions: TargetCondition[];
  required: boolean;
  /** datetime-local の値（空は未設定） */
  opensAt: string;
  dueAt: string;
  submitterRoles: SubmitterRole[];
  /** 提出前に確認する役割（空なら確認なし。participation のときだけ意味がある） */
  confirmRoles: ConfirmRole[];
  /** 確認する役割ごとの宣誓（画面の入力のまま。空の文は送らない） */
  confirmPledges: ConfirmPledge[];
  latePolicy: LatePolicy;
  resubmitFromReturnedStage: boolean;
  respondentScope: RespondentScope;
  /** 構成員ごとのときの対象の役割（空なら構成員全員） */
  respondentRoles: SubmitterRole[];
};

/** 要件の画面の既定（新しい要件） */
export const emptyRequirementForm = (formVersionId = ''): RequirementForm => ({
  name: '',
  formVersionId,
  targetKinds: ['shop', 'exhibit', 'stage'],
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
});

/**
 * 宣誓の送る形（前後の空白を除き、空の文と空になった役割は除く）。
 * 確認しない役割と、構成員ごとの回答は送らない（空）。
 */
export function confirmPledgesBody(
  f: Pick<RequirementForm, 'respondentScope' | 'confirmRoles' | 'confirmPledges'>,
): ConfirmPledge[] {
  if (f.respondentScope !== 'participation') return [];
  return f.confirmRoles.flatMap((role) => {
    const statements = (f.confirmPledges.find((p) => p.role === role)?.statements ?? [])
      .map((s) => s.trim())
      .filter((s) => s !== '');
    return statements.length > 0 ? [{ role, statements }] : [];
  });
}

/** 役割ごとの宣誓の数（送る文の数。公開の確認などに出す） */
export const pledgeCountOf = (f: RequirementForm, role: ConfirmRole): number =>
  confirmPledgesBody(f).find((p) => p.role === role)?.statements.length ?? 0;

/**
 * 宣誓の文の確かめ（役割の順・文の順）。直す文を返す（正しければ null）。
 * 空の文はエラーにしない（送らない）。1000 字超えと、同じ役割の中の重複を出す。
 */
export function confirmPledgeErrors(pledges: ConfirmPledge[]): (string | null)[][] {
  return pledges.map((p) => {
    const seen = new Set<string>();
    return p.statements.map((raw) => {
      const t = raw.trim();
      if (t === '') return null;
      if ([...t].length > PLEDGE_MAX_LENGTH) return TEXTS.adminForm.tooLong(PLEDGE_MAX_LENGTH);
      if (seen.has(t)) return TEXTS.adminForm.duplicatePledge;
      seen.add(t);
      return null;
    });
  });
}

/** 要件の画面の入力を、送る本文にする。条件は種類が1つのときだけ送る */
export function requirementBody(f: RequirementForm): RequirementInput {
  return {
    name: f.name.trim(),
    formVersionId: f.formVersionId,
    targetKinds: f.targetKinds,
    targetConditions: f.targetKinds.length === 1 ? f.targetConditions : [],
    required: f.required,
    ...(f.opensAt ? { opensAt: fromLocalInput(f.opensAt) } : {}),
    ...(f.dueAt ? { dueAt: fromLocalInput(f.dueAt) } : {}),
    submitterRoles: f.submitterRoles,
    // 構成員ごとの回答には、確認の設定を持たせない（サーバーは 400）
    confirmRoles: f.respondentScope === 'participation' ? f.confirmRoles : [],
    confirmPledges: confirmPledgesBody(f),
    latePolicy: f.latePolicy,
    resubmitFromReturnedStage: f.resubmitFromReturnedStage,
    respondentScope: f.respondentScope,
    ...(f.respondentScope === 'member' && f.respondentRoles.length > 0
      ? { respondentRoles: f.respondentRoles }
      : {}),
  };
}

/** 要件の画面の入力の初期値（サーバーの要件から） */
export function requirementToForm(r: Requirement): RequirementForm {
  return {
    name: r.name,
    formVersionId: r.formVersionId,
    // 空（問わない）は、すべてを選んだ形で見せる
    targetKinds: r.targetKinds?.length ? r.targetKinds : TARGET_KIND_OPTIONS.map((o) => o.value),
    targetConditions: r.targetConditions ?? [],
    required: r.required,
    opensAt: toLocalInput(r.opensAt),
    dueAt: toLocalInput(r.dueAt),
    submitterRoles: r.submitterRoles ?? ['representative'],
    confirmRoles: r.confirmRoles ?? [],
    confirmPledges: r.confirmPledges ?? [],
    latePolicy: r.latePolicy ?? 'reject',
    resubmitFromReturnedStage: r.resubmitFromReturnedStage ?? false,
    respondentScope: r.respondentScope ?? 'participation',
    respondentRoles: r.respondentRoles ?? [],
  };
}

/** 要件の入力の確かめ。項目ごとの文（直すものだけ） */
export function requirementErrors(
  f: RequirementForm,
): Partial<Record<keyof RequirementForm, string>> {
  const out: Partial<Record<keyof RequirementForm, string>> = {};
  if (f.name.trim() === '') out.name = TEXTS.adminForm.enterName;
  if (f.targetKinds.length === 0) out.targetKinds = TEXTS.adminForm.needTarget;
  if (
    f.opensAt &&
    f.dueAt &&
    Date.parse(fromLocalInput(f.dueAt)!) < Date.parse(fromLocalInput(f.opensAt)!)
  )
    out.dueAt = T.deadlineAfterOpen;
  if (f.submitterRoles.length === 0) out.submitterRoles = T.submitRoleRequired;
  return out;
}

// ───────── 様式の定義（JSON Schema と雛形のファイル） ─────────

/** JSON の文字を、定義（オブジェクト）にする。形が違えば文を返す */
export function parseSchemaText(
  text: string,
): { ok: true; value: Record<string, unknown> } | { ok: false; error: string } {
  let v: unknown;
  try {
    v = JSON.parse(text);
  } catch {
    return { ok: false, error: TEXTS.adminForm.invalidJson };
  }
  if (typeof v !== 'object' || v === null || Array.isArray(v))
    return { ok: false, error: T.schemaObjectRequired };
  return { ok: true, value: v as Record<string, unknown> };
}

const isObj = (v: unknown): v is Record<string, unknown> =>
  typeof v === 'object' && v !== null && !Array.isArray(v);

/** 定義の中のすべての雛形のファイル（templateFileId）の id */
export function templateFileIdsOf(node: unknown, out: string[] = []): string[] {
  if (Array.isArray(node)) {
    for (const x of node) templateFileIdsOf(x, out);
  } else if (isObj(node)) {
    for (const [k, v] of Object.entries(node)) {
      if (k === 'templateFileId' && typeof v === 'string') out.push(v);
      else templateFileIdsOf(v, out);
    }
  }
  return out;
}

// ───────── 日時と年度 ─────────

const pad = (n: number) => String(n).padStart(2, '0');

/** ISO の時刻を datetime-local の値（今の時刻帯）にする */
export function toLocalInput(iso: string | null | undefined): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

/** datetime-local の値を ISO の時刻にする（空・不正は undefined） */
export function fromLocalInput(v: string): string | undefined {
  if (!v) return undefined;
  const d = new Date(v);
  return Number.isNaN(d.getTime()) ? undefined : d.toISOString();
}

/** 新しい順に並んだ年度から、今の画面の年度を決める（?edition= が優先。なければ今の年度） */
export function pickEdition(
  years: AdminFiscalYear[],
  edition: string | null,
): AdminFiscalYear | null {
  return years.find((y) => y.id === edition) ?? years.find((y) => y.isCurrent) ?? years[0] ?? null;
}

/** その日の年度（4月始まり）の西暦 */
export const fiscalYearOf = (d: Date) => d.getFullYear() - (d.getMonth() < 3 ? 1 : 0);

/** 年度の入力の誤り（サーバーの Normalize と同じ規則）。なければ null。others は、ほかの年度 */
export function editionProblem(
  v: { number: number; days: string[]; prepFrom: string },
  others: AdminFiscalYear[],
): string | null {
  if (!Number.isInteger(v.number) || v.number < 2000 || v.number > 2100)
    return TEXTS.adminEditions.yearInvalid;
  if (others.some((y) => y.number === v.number)) return TEXTS.adminEditions.numberTaken(v.number);
  const first = [...v.days].sort()[0];
  if (v.prepFrom && first && v.prepFrom >= first) return TEXTS.adminEditions.prepareBeforeFirst;
  return null;
}

/** 前の年度（一つ前の西暦。なければ最も近い前の年度） */
export function previousYearOf(
  years: AdminFiscalYear[],
  cur: AdminFiscalYear,
): AdminFiscalYear | null {
  return years.filter((y) => y.number < cur.number).sort((a, b) => b.number - a.number)[0] ?? null;
}

/** 前の年度から複製するときに日付をずらす日数（会期の初日の差。分からなければ365） */
export function shiftDaysBetween(prev: AdminFiscalYear, cur: AdminFiscalYear): number {
  const a = prev.days[0];
  const b = cur.days[0];
  if (!a || !b) return 365;
  const n = Math.round((Date.parse(b) - Date.parse(a)) / 86_400_000);
  return Number.isFinite(n) && n !== 0 ? n : 365;
}

// ───────── 通信 ─────────

export const formApi = {
  list: () => v1<FormTemplateSummary[]>('/form-templates'),
  create: (name: string, schema: Record<string, unknown>, kind: FormType = 'form') =>
    v1<{ id: string; versionId: string }>('/form-templates', 'POST', { name, kind, schema }),
  version: (id: string) => v1<FormVersionDetail>(`/form-versions/${enc(id)}`),
  saveDraft: (id: string, schema: Record<string, unknown>, uiSchema?: Record<string, unknown>) =>
    v1<void>(`/form-versions/${enc(id)}`, 'PUT', { schema, ...(uiSchema ? { uiSchema } : {}) }),
  /** 雛形のファイルを上げる（検査を通るまで本人だけ見られる。送り先は submissionApi.uploadFile と同じ） */
  uploadTemplate: submissionApi.uploadFile,
  file: submissionApi.file,
};

export type EditionInput = { days: string[]; prepFrom?: string };

/** 年度（10-FR-01）。作る・変える・今の年度にするのは管理者だけ */
export const editionApi = {
  list: () => v1<AdminFiscalYear[]>('/fiscal-years'),
  /** current なら、作った年度を続けて今の年度にする */
  create: async (body: EditionInput & { number: number }, current: boolean) => {
    const year = await v1<AdminFiscalYear>('/fiscal-years', 'POST', body);
    if (!current) return;
    await editionApi.makeCurrent(year.id).catch(() => {
      throw new Error(T.editionCreatedNotCurrent);
    });
  },
  update: async (id: string, body: EditionInput) => {
    await v1<AdminFiscalYear>(`/fiscal-years/${enc(id)}`, 'PATCH', body);
  },
  makeCurrent: (id: string) => v1<void>(`/fiscal-years/${enc(id)}/current`, 'POST'),
};

/** 公開後の編集の結果（dryRun なら影響だけ。何も書かない） */
export type ReviseBody = {
  requirement: RequirementInput;
  baseFormVersionId: string;
  schema: Record<string, unknown>;
  uiSchema: Record<string, unknown>;
  notify: boolean;
  message?: string;
  dryRun?: boolean;
};
export type ReviseResult = {
  formVersionId: string;
  added: { key: string; title: string }[];
  removed: { key: string; title: string; answers: number; drafts: number }[];
  changedDrafts: number;
};

/** 公開後の編集で、サーバーの問題を画面の短い文にする（409・422 の意味を分けて伝える） */
export function reviseErrorMessage(e: unknown): string {
  if (e instanceof ProblemError) {
    if (e.problem === 'requirement-changed') return TEXTS.adminForm.changedByOther;
    if (e.problem === 'item-incompatible') return T.answerTypeChanged;
    if (e.problem === 'requirement-locked-field') return T.lockedAfterPublish;
  }
  return e instanceof Error ? e.message : String(e);
}

export const requirementApi = {
  listYears: () => v1<AdminFiscalYear[]>('/fiscal-years'),
  list: (fiscalYearId: string) =>
    v1<Requirement[]>(`/fiscal-years/${enc(fiscalYearId)}/requirements`),
  get: (id: string) => v1<Requirement>(`/requirements/${enc(id)}`),
  create: (fiscalYearId: string, body: RequirementInput) =>
    v1<{ id: string }>(`/fiscal-years/${enc(fiscalYearId)}/requirements`, 'POST', body),
  update: (id: string, body: RequirementInput) => v1<void>(`/requirements/${enc(id)}`, 'PUT', body),
  publish: (id: string) => v1<void>(`/requirements/${enc(id)}/publish`, 'POST'),
  copy: (id: string, fiscalYearId: string, shiftDays: number) =>
    v1<{ id: string }>(`/requirements/${enc(id)}/copy`, 'POST', { fiscalYearId, shiftDays }),
  stages: (id: string) => v1<ReviewStage[]>(`/requirements/${enc(id)}/stages`),
  replaceStages: (id: string, stages: ReviewStage[]) =>
    v1<void>(`/requirements/${enc(id)}/stages`, 'PUT', { stages }),
  /** 公開した要件の編集。dryRun なら影響だけ返す（何も書かない） */
  revise: (id: string, body: ReviseBody) =>
    v1<ReviseResult>(`/requirements/${enc(id)}/revise`, 'POST', body),
};

/** 担当の操作の失敗を、画面の日本語にする（知らないものは、そのまま投げる） */
const roleFailure = (e: unknown): never => {
  const text: Record<string, string> = {
    'reviewer-role-name-taken': T.reviewerRoleNameTaken,
    'reviewer-role-in-use': T.reviewerRoleInUse,
    'reviewer-role-builtin': T.reviewerRoleBuiltin,
    'invalid-role-name': T.roleNameLength,
  };
  if (e instanceof ProblemError && text[e.problem])
    throw new ProblemError(text[e.problem]!, e.status, e.problem);
  throw e;
};

/** 審査の担当（11-FR-11）。作る・名前を変える・消すのは管理者だけ */
export const reviewerRoleApi = {
  list: () => v1<ReviewerRole[]>('/reviewer-roles'),
  create: (name: string) =>
    v1<ReviewerRole>('/reviewer-roles', 'POST', { name }).catch(roleFailure),
  rename: (key: string, name: string) =>
    v1<ReviewerRole>(`/reviewer-roles/${enc(key)}`, 'PUT', { name }).catch(roleFailure),
  remove: (key: string) => v1<void>(`/reviewer-roles/${enc(key)}`, 'DELETE').catch(roleFailure),
};

export const roleApi = {
  list: (fiscalYearId: string, role: string) =>
    v1<RoleAssignmentList>(`/fiscal-years/${enc(fiscalYearId)}/role-assignments/${enc(role)}/list`),
  set: (fiscalYearId: string, role: string, personIds: string[]) =>
    v1<void>(`/fiscal-years/${enc(fiscalYearId)}/role-assignments/${enc(role)}`, 'PUT', {
      personIds,
    }),
};

export const personApi = {
  search: (q: string) => v1<PersonHit[]>(`/people/search?q=${enc(q)}&limit=20`),
};

/**
 * 対象の条件の選択肢（年度の追加項目）。年度がなければ空。取れないときも、フォームの画面は止めない（条件は出ないだけ）
 */
export async function targetFieldsOf(
  fiscalYearId: string | null | undefined,
): Promise<TargetField[]> {
  if (!fiscalYearId) return [];
  const options: AnnouncementTargetOptions | null = await announcementApi
    .targetOptions(fiscalYearId)
    .catch(() => null);
  return options?.fields ?? [];
}
