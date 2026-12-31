/**
 * 団体のワークスペース（参加ごとの画面。SPEC-10・11・17）の型・取得・文言。
 * 型は services/system/openapi.yaml（/api/v1）の形を手で書いたもの。画面と書類の両方（lib/submissions.ts）から使う。
 */
import { v1 } from '@/lib/auth';
import type { components } from '@/lib/api/schema';
import { TEXTS } from './texts';

const T = TEXTS.orgs;

export type Role =
  'representative' | 'cook' | 'seller' | 'ingredient_manager' | 'performer' | 'member';

export type ParticipationKind = 'exhibit' | 'shop' | 'stage';

export type ParticipationStatus =
  | 'applied'
  | 'reviewing'
  | 'rejected'
  | 'confirmed'
  | 'preparing'
  | 'ready'
  | 'suspended'
  | 'ended'
  | 'settled';

/** GET /me/participations の1行（自分が構成員か担当教員の参加。1参加1行） */
export type MyParticipation = {
  id: string;
  name: string;
  kind: ParticipationKind;
  status: ParticipationStatus;
  organizationId: string;
  organizationName: string;
  fiscalYearId: string;
  fiscalYearName: string;
  isCurrent: boolean;
  memberships: { id: string; role: Role }[];
  advisor: boolean;
};

/** GET /participations/{id}/members の1行（権限は membership:read） */
export type ParticipationMember = {
  membershipId: string;
  personId: string;
  displayName: string;
  email: string;
  role: Role;
};

export type SubmissionStatus =
  'not_started' | 'draft' | 'submitted' | 'reviewing' | 'approved' | 'returned' | 'rejected';

/** GET /participations/{id}/submission-summaries の1行（読める提出だけ） */
export type SubmissionSummary = {
  id: string;
  requirementId: string;
  name: string;
  required: boolean;
  dueAt?: string;
  latePolicy: string;
  status: SubmissionStatus;
  reason?: string;
  late: boolean;
  canEdit: boolean;
  submittedAt?: string;
  updatedAt: string;
  /** 確認の途中（確認を始めて、提出前） */
  confirming: boolean;
};

export const ROLES: Role[] = [
  'representative',
  'cook',
  'seller',
  'ingredient_manager',
  'performer',
  'member',
];

/** 参加の種類ごとに使える役職（10-FR-81。サーバーの kindRoles と同じ） */
const KIND_ROLES: Record<ParticipationKind, Role[]> = {
  exhibit: ['representative', 'member'],
  shop: ['representative', 'cook', 'seller', 'ingredient_manager', 'member'],
  stage: ['representative', 'performer', 'member'],
};
export const rolesFor = (kind: ParticipationKind): Role[] => KIND_ROLES[kind];

const ROLE_LABELS: Record<Role, string> = {
  representative: T.roleRepresentative,
  cook: T.roleCook,
  seller: T.roleSeller,
  ingredient_manager: T.roleIngredientManager,
  performer: T.rolePerformer,
  member: T.roleMember,
};

const KIND_LABELS: Record<ParticipationKind, string> = {
  exhibit: T.kindExhibit,
  shop: T.kindShop,
  stage: T.kindStage,
};

const STATUS_LABELS: Record<ParticipationStatus, string> = {
  applied: T.statusApplied,
  reviewing: T.statusReviewing,
  rejected: T.statusRejected,
  confirmed: T.statusConfirmed,
  preparing: T.statusPreparing,
  ready: T.statusReady,
  suspended: T.statusSuspended,
  ended: T.statusEnded,
  settled: T.statusSettled,
};

const SUBMISSION_STATUS_LABELS: Record<SubmissionStatus, string> = {
  not_started: T.submissionStatusNotStarted,
  draft: T.submissionStatusDraft,
  submitted: T.submissionStatusSubmitted,
  reviewing: T.statusReviewing,
  approved: T.submissionStatusApproved,
  returned: T.submissionStatusReturned,
  rejected: TEXTS.common.reject,
};

/** 役割の日本語の名前。知らない値はそのまま返す */
export const roleLabel = (role: string): string =>
  (ROLE_LABELS as Record<string, string>)[role] ?? role;

export const kindLabel = (kind: string): string =>
  (KIND_LABELS as Record<string, string>)[kind] ?? kind;

export const statusLabel = (status: string): string =>
  (STATUS_LABELS as Record<string, string>)[status] ?? status;

export const submissionStatusLabel = (status: string): string =>
  (SUBMISSION_STATUS_LABELS as Record<string, string>)[status] ?? status;

/** 参加の構成員を管理できる役割（管理者は別に管理できる）（役割の変更・解除・参加の申請の承認・名簿 CSV） */
export const canManageMembers = (p: Pick<MyParticipation, 'memberships'>): boolean =>
  p.memberships.some((m) => m.role === 'representative');

/** 対応が要るフォーム（未着手・下書き・差し戻し）。概要の「対応が要るフォーム」と並びに使う */
export const needsAction = (s: Pick<SubmissionSummary, 'status'>): boolean =>
  s.status === 'not_started' || s.status === 'draft' || s.status === 'returned';

/** 締切の早い順（なしは最後）、同じなら名前順。サーバーの並びと同じ */
export function bySubmissionOrder(a: SubmissionSummary, b: SubmissionSummary): number {
  if (a.dueAt && b.dueAt && a.dueAt !== b.dueAt) return a.dueAt < b.dueAt ? -1 : 1;
  if (a.dueAt && !b.dueAt) return -1;
  if (!a.dueAt && b.dueAt) return 1;
  return a.name.localeCompare(b.name, 'ja');
}

export const fetchMyParticipations = (): Promise<MyParticipation[]> =>
  v1<MyParticipation[]>('/me/participations');

/** 団体を作るときの入力（10-FR-79）。団体の種類と団体名、区分、企画名・店名 */
export type CreateMyParticipationBody = {
  kind: ParticipationKind;
  organizationKind: string;
  organizationName: string;
  name: string;
};

/** 学生が団体と参加を自分で作る（代表者になる）。学校の Microsoft アカウントの学生だけ（10-FR-79） */
export const myParticipationApi = {
  create: (body: CreateMyParticipationBody) =>
    v1<{ id: string }>('/me/participations', 'POST', body),
  /** 代表者が自分の参加を消す（構成員がいれば 409 members-remain）（10-FR-79） */
  remove: (id: string) => v1<void>(`/me/participations/${encodeURIComponent(id)}`, 'DELETE'),
};

/** 今年度に団体（構成員）がある区分。担当教員は数えない（10-FR-40） */
export const takenKinds = (participations: MyParticipation[]): ParticipationKind[] =>
  participations.filter((p) => p.isCurrent && p.memberships.length > 0).map((p) => p.kind);

/** GET /participations/{id}（参加を見られる人。管理者が URL を直接開くときに使う。名前の一覧は持たない） */
export type ParticipationView = {
  id: string;
  organizationId: string;
  fiscalYearId: string;
  kind: ParticipationKind;
  name: string;
  status: ParticipationStatus;
  statusReason?: string;
  location: string;
  /** 所管部門（未設定なら省く） */
  ownerDepartmentId?: string;
  customerCode?: string;
  extra: Record<string, unknown>;
  version: number;
};

export const fetchParticipation = (id: string): Promise<ParticipationView> =>
  v1<ParticipationView>(`/participations/${encodeURIComponent(id)}`);

/** 参加の状態を変える（管理者・所管部門）。acceptShortage は、足りないものがあっても出展可にするとき */
export const changeParticipationStatus = (
  id: string,
  status: ParticipationStatus,
  acceptShortage = false,
): Promise<void> =>
  v1<void>(`/participations/${encodeURIComponent(id)}/status`, 'POST', {
    status,
    ...(acceptShortage ? { acceptShortage } : {}),
  });

export const fetchParticipationMembers = (id: string): Promise<ParticipationMember[]> =>
  v1<ParticipationMember[]>(`/participations/${encodeURIComponent(id)}/members`);

/** 参加の追加項目（定義と答え。読めない人には取れない） */
export type ParticipationExtra = components['schemas']['ParticipationExtra'];

/** 参加の追加項目の答え。書くときは読んだ版を If-Match にする（違えば 412） */
export const participationExtraApi = {
  get: (id: string) => v1<ParticipationExtra>(`/participations/${encodeURIComponent(id)}/extra`),
  save: (id: string, version: number, data: Record<string, unknown>) =>
    v1<ParticipationExtra>(
      `/participations/${encodeURIComponent(id)}/extra`,
      'PUT',
      { data },
      { 'If-Match': `"${version}"` },
    ),
};

export const fetchSubmissionSummaries = (id: string): Promise<SubmissionSummary[]> =>
  v1<SubmissionSummary[]>(`/participations/${encodeURIComponent(id)}/submission-summaries`);

export type AdvisorPerson = { personId: string; displayName: string; email: string };

/** 担当教員の名前とメール（構成員の名簿を見られる人だけ。一般の構成員は 403） */
export const fetchAdvisorPeople = (id: string): Promise<AdvisorPerson[]> =>
  v1<AdvisorPerson[]>(`/participations/${encodeURIComponent(id)}/advisor-people`);

/** 担当教員を置き換える（管理者。最大10人） */
export const advisorApi = {
  set: (pid: string, personIds: string[]) =>
    v1<void>(`/participations/${encodeURIComponent(pid)}/advisors`, 'PUT', { personIds }),
};

// ───────── 構成員の操作（代表者・管理者。抜けるのは本人） ─────────

export type MembershipRequest = {
  id: string;
  personId: string;
  displayName: string;
  email: string;
  requestedAt: string;
};

/** 構成員に足す人の検索の結果（名字だけ） */
export type MemberHit = components['schemas']['MemberHit'];

const enc = encodeURIComponent;

export const memberApi = {
  /** システムを使っている人を探す（名字の先頭か、氏名・メールの全部） */
  search: (pid: string, q: string) =>
    v1<MemberHit[]>(
      `/participations/${enc(pid)}/people-search?${new URLSearchParams({ q }).toString()}`,
    ),
  add: (pid: string, personId: string, role: Role) =>
    v1<{ id: string }>(`/participations/${enc(pid)}/memberships`, 'POST', { personId, role }),
  changeRole: (pid: string, mid: string, role: Role) =>
    v1<void>(`/participations/${enc(pid)}/memberships/${enc(mid)}/role`, 'PUT', { role }),
  /** 管理者・代表者が外す（代表者を外せるのは管理者だけ） */
  remove: (pid: string, mid: string) =>
    v1<void>(`/participations/${enc(pid)}/memberships/${enc(mid)}`, 'DELETE'),
  /** 自分が抜ける */
  leave: (pid: string, mid: string) =>
    v1<void>(`/me/participations/${enc(pid)}/memberships/${enc(mid)}`, 'DELETE'),
  requests: (pid: string) =>
    v1<MembershipRequest[]>(`/participations/${enc(pid)}/membership-requests`),
  approve: (pid: string, rid: string, role: Role) =>
    v1<{ id: string }>(
      `/participations/${enc(pid)}/membership-requests/${enc(rid)}/approve`,
      'POST',
      {
        role,
      },
    ),
  rejectRequest: (pid: string, rid: string) =>
    v1<void>(`/participations/${enc(pid)}/membership-requests/${enc(rid)}`, 'DELETE'),
};

/** 名簿の CSV（管理者だけ）。ダウンロードのリンクに使う */
export const rosterCsvUrl = (orgId: string, yearId: string) =>
  `/api/v1/organizations/${enc(orgId)}/roster.csv?edition=${enc(yearId)}`;

/** 409 rule-violation の決まりを、画面の日本語にする。知らない決まりは一般の文言にする */
export function ruleMessage(rule: string | undefined): string {
  if (!rule) return T.ruleViolation;
  const hc = rule.match(/^headcount-([a-z_]+)-(min|max)$/);
  if (hc) {
    const role = roleLabel(hc[1]!);
    return hc[2] === 'min' ? T.roleTooFew(role) : T.roleTooMany(role);
  }
  const known: Record<string, string> = {
    'duplicate-role': T.duplicateRole,
    'exclusive-role': T.cookingRoleExclusive,
    'grade-required': T.gradeRequired,
    'shop-representative-grade': T.shopRepresentativeGrade,
    'role-kind': T.roleKind,
    'representative-admin-only': T.representativeAdminOnly,
    'representative-required': T.representativeRequired,
    'one-organization-per-kind': T.oneOrganizationPerKind,
    'duplicate-participation': T.duplicateParticipation,
    'advisor-not-teacher': T.advisorNotTeacher,
    'advisor-unique': T.advisorUniquePerEdition,
    'already-member': T.alreadyMember,
    'members-remain': T.membersRemain,
    'pos-shop-exists': T.posShopExists,
    'invalid-role': T.invalidRole,
  };
  return known[rule] ?? T.ruleViolation;
}

// ───────── 画面で使う参加の形（管理者が URL を直接開いた参加も含む） ─────────

/** 団体の画面の見出しに必要なこと。自分の参加なら役割つき、管理者が直接開いた参加なら役割はない */
export type OrgHead = {
  id: string;
  name: string;
  kind: ParticipationKind;
  status: ParticipationStatus;
  organizationId: string;
  organizationName: string | null;
  fiscalYearId: string;
  fiscalYearName: string | null;
  memberships: { id: string; role: Role }[];
  advisor: boolean;
  /** 自分の参加（構成員か担当教員）か */
  mine: boolean;
};

export const headOf = (p: MyParticipation): OrgHead => ({ ...p, mine: true });

export const headOfView = (v: ParticipationView): OrgHead => ({
  id: v.id,
  name: v.name,
  kind: v.kind,
  status: v.status,
  organizationId: v.organizationId,
  organizationName: null,
  fiscalYearId: v.fiscalYearId,
  fiscalYearName: null,
  memberships: [],
  advisor: false,
  mine: false,
});

/** 自分の役割の文言（構成員の役割と担当教員）。何もなければ空 */
export const myRoleText = (p: Pick<MyParticipation, 'memberships' | 'advisor'>): string =>
  [...p.memberships.map((m) => roleLabel(m.role)), ...(p.advisor ? [T.advisorRole] : [])].join(
    T.listSeparator,
  );

/** 管理者が参加の項目を変える（名前・場所・所管部門）。版（If-Match）は読んだ版で、違えば 412 */
export const orgEditApi = {
  update: (
    id: string,
    version: number,
    body: { name?: string; location?: string; ownerDepartmentId?: string },
  ) =>
    v1<ParticipationView>(`/participations/${encodeURIComponent(id)}`, 'PATCH', body, {
      'If-Match': `"${version}"`,
    }),
  /** 年度の部門（所管部門の選択に使う。無効な部門は出さない） */
  departments: (yearId: string) =>
    v1<{ id: string; name: string; parentId?: string; active: boolean }[]>(
      `/departments?fiscalYearId=${encodeURIComponent(yearId)}`,
    ).then((l) => l.filter((d) => d.active)),
};

/** 人数のルールの例外を、理由つきで認める（管理者。10-FR-49。対象は人数のルールだけ） */
export const orgExceptionApi = {
  grant: (participationId: string, rule: string, reason: string) =>
    v1<void>(`/participations/${encodeURIComponent(participationId)}/rule-exceptions`, 'POST', {
      rule,
      reason,
    }),
};
