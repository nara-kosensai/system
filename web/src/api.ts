import type { Ops } from '@/lib/map/campus';
import { adoptOwner, withSnapshot } from '@/lib/offline';
import { setSession } from '@/lib/impersonation';
import { TEXTS } from '@/lib/texts';

/** HTTP ステータス付きのエラー。401 はログイン画面へ、403 は権限エラー表示に使う */
export class ApiError extends Error {
  constructor(
    message: string,
    public status: number,
  ) {
    super(message);
  }
}

export type Me = {
  /** 旧 users の id（移行中の人）。旧 users の行がない人は、Kosensai ID の id（uuid）になる */
  id: number | string;
  email: string;
  name: string;
  isAdmin: boolean;
  /** 初回確認が済んでいるか（/api/me が一緒に返すので、確認のために別の通信は要らない） */
  confirmed: boolean;
  /**
   * 旧 users の行があるか。false は招待のリンクで登録した人（旧 URL の API は使えない。団体の画面だけ使える）。
   * 旧 users の行がある人は省略（true と同じ）。
   */
  legacy?: boolean;
  /** 代理操作のときだけ、元の管理者（操作しているのは、この人の名前になる）。ほかの値は代理される人のもの */
  impersonator?: { id: string; name: string };
};
export type Onboarding = {
  confirmed: boolean;
  roles: { departmentId: number; name: string; requiresAvailability: boolean }[];
};
/** 開発用ログインのテストアカウント */
export type DevUser = { email: string; name: string; isAdmin: boolean; labels?: string[] };

// 画面遷移では複数のローダーが同時に「ログイン中か」を確認するので、短時間は1回の通信を共有する
let meCache: { at: number; promise: Promise<Me | null> } | null = null;
const ME_TTL_MS = 3000;
export const forgetMe = () => {
  meCache = null;
};

/**
 * 代理操作のとき、初回確認は本人の代わりにできない（/welcome で行き止まりになる）ので、確認済みとして扱う。
 * 代理操作の印（画面の帯）も、ここで更新する。
 */
function asSession(me: Me | null): Me | null {
  setSession(me);
  return me?.impersonator ? { ...me, confirmed: true } : me;
}

export function fetchMe(): Promise<Me | null> {
  if (meCache && Date.now() - meCache.at < ME_TTL_MS) return meCache.promise;
  const promise = withSnapshot('me', async () => {
    const res = await fetch('/api/me');
    if (res.status === 401) {
      // 旧 users の行がない人（招待のリンクで登録した人）は、/api/me が 401 でも /api/v1/me で分かる
      const me = await fetchIdentityOnly();
      adoptOwner(me ? me.id : null);
      return me;
    }
    if (!res.ok) throw new ApiError(TEXTS.api.fetchUserFailed, res.status);
    const me = (await res.json()) as Me;
    adoptOwner(me.id);
    return me;
  }).then(asSession); // 圏外で控えを返すときも、代理操作の帯を出す
  meCache = { at: Date.now(), promise };
  // 失敗した結果は共有しない（次の操作でやり直せるように）
  promise.catch(forgetMe);
  return promise;
}

/**
 * 旧 users の行がない人の Me（/api/v1/me）。旧 users の行がある人は、/api/me の 401 が本当のログアウトなので null。
 */
async function fetchIdentityOnly(): Promise<Me | null> {
  const res = await fetch('/api/v1/me');
  // 通信やサーバーの失敗は、ログアウトとみなさない
  if (res.status === 401 || res.status === 404) return null;
  if (!res.ok) throw new ApiError(TEXTS.api.fetchUserFailed, res.status);
  const v = (await res.json()) as {
    id: string;
    legacyId?: number;
    email: string;
    name: string;
    isAdmin: boolean;
    impersonator?: { id: string; name: string };
  };
  if (v.legacyId !== undefined) return null;
  return {
    id: v.id,
    email: v.email,
    name: v.name,
    isAdmin: v.isAdmin,
    confirmed: true,
    legacy: false,
    ...(v.impersonator ? { impersonator: v.impersonator } : {}),
  };
}

export async function fetchOnboarding(): Promise<Onboarding> {
  const res = await fetch('/api/me/onboarding');
  if (!res.ok) throw new ApiError(TEXTS.api.fetchOnboardingFailed, res.status);
  return (await res.json()) as Onboarding;
}

export async function confirmOnboarding(): Promise<void> {
  forgetMe();
  const res = await fetch('/api/me/onboarding/confirm', { method: 'POST' });
  if (!res.ok) throw new ApiError(TEXTS.api.saveOnboardingFailed, res.status);
}

/** 一覧の最後に出す未登録ユーザー（ログインの失敗を試す用。サーバーの一覧には無いので、画面側で足す） */
const UNREGISTERED_DEV_USER: DevUser = {
  email: 'unregistered@example.test',
  name: TEXTS.api.unregisteredDevUserName,
  isAdmin: false,
};

// 開発用ログインが無効（本番）の場合は null を返す
export async function fetchDevUsers(): Promise<DevUser[] | null> {
  // 本番には開発用のテストアカウントはない（404）。JSON でない応答も無いものとして扱う
  const res = await fetch('/api/v1/auth/dev-users');
  if (!res.ok || !res.headers.get('content-type')?.includes('application/json')) return null;
  return [...((await res.json()) as DevUser[]), UNREGISTERED_DEV_USER];
}

export type Department = { id: number; name: string };
/** 部門の中の課・班 */
export type Unit = { id: number; departmentId: number; name: string };
/** 役職の区分。幹部は、組織図などで一般役職と区別する（シフトの扱いは同じ） */
export type RoleKind = 'general' | 'manager';
export type AdminUser = {
  id: number;
  /** 人の ID（アイコンの写真を引くのに使う） */
  personId?: string;
  email: string;
  name: string;
  isAdmin: boolean;
  targetMinutes: number | null;
  maxMinutes: number | null;
  /** 執行部・放送部の所属と役職（高実は部門の所属で決まるので含まない） */
  groups: { code: 'executive' | 'broadcast'; title: string }[];
  roles: {
    departmentId: number;
    requiresAvailability: boolean;
    kind: RoleKind;
    /** 幹部のポジション（部長など、任意のテキスト）。一般役職では null */
    position: string | null;
    /** 部門の中の課・班。null は部門の直下 */
    unitId: number | null;
  }[];
};
export type UserInput = Omit<AdminUser, 'id'>;
/** 取り込みの確認の1行（所属は CSV では変えないので含まない） */
export type UserImportRow = Omit<UserInput, 'groups'>;
export type CsvError = { line: number; message: string };

/** 代表者に直属する人（会計など）。title はその役目 */
export type DirectReport = { userId: number; title: string | null };

/** 組織の代表者・副代表者・直属を設定する（管理者）。代表者を null にすると、副代表者・直属も外れる */
export const orgApi = {
  setLeadership: (
    representativeId: number | null,
    deputyIds: number[],
    directReports: DirectReport[],
  ) =>
    adminFetch<{
      representativeId: number | null;
      deputyIds: number[];
      directReports: DirectReport[];
    }>('/org/leadership', 'PUT', { representativeId, deputyIds, directReports }),
};

export async function fetchOrgChart(): Promise<OrgChart> {
  const res = await fetch('/api/app/org-chart');
  if (!res.ok) throw new ApiError(TEXTS.api.fetchOrgChartFailed, res.status);
  return (await res.json()) as OrgChart;
}

export type MyProfile = {
  roles: {
    department: string;
    unit: string | null;
    kind: 'general' | 'manager';
    position: string | null;
  }[];
};
export async function fetchMyProfile(): Promise<MyProfile> {
  const res = await fetch('/api/app/me/profile');
  if (!res.ok) throw new ApiError(TEXTS.api.fetchMyProfileFailed, res.status);
  return (await res.json()) as MyProfile;
}

export type OrgMember = {
  id: number;
  /** 人の ID（アイコンの写真を引くのに使う） */
  personId?: string;
  name: string;
  alsoIn: string[];
  /** その部門での、幹部のポジション（部長など） */
  position: string | null;
};
/** 部門の中の課・班と、その所属者 */
export type OrgUnit = { id: number; name: string; managers: OrgMember[]; members: OrgMember[] };
export type OrgDepartment = {
  id: number;
  name: string;
  /** 課・班に属さない人 */
  managers: OrgMember[];
  members: OrgMember[];
  units?: OrgUnit[];
};
export type OrgChart = {
  /** 組織の代表者。未設定なら null */
  representative: OrgMember | null;
  /** 代表者の下の副代表者 */
  deputies: OrgMember[];
  /** 代表者に直属する人（会計など）。position にその役目が入る */
  directReports: OrgMember[];
  departments: OrgDepartment[];
  unassigned: OrgMember[];
  totals: { people: number; managers: number; general: number };
};

const ERROR_TEXT: Record<string, string> = {
  email_taken: TEXTS.api.errorTextEmailTaken,
  cannot_delete_self: TEXTS.api.errorTextCannotDeleteSelf,
  cannot_demote_self: TEXTS.api.errorTextCannotDemoteSelf,
  not_found: TEXTS.api.errorTextNotFound,
  representative_required: TEXTS.api.errorTextRepresentativeRequired,
  deputy_is_representative: TEXTS.api.errorTextDeputyIsRepresentative,
  direct_report_is_representative: TEXTS.api.errorTextDirectReportIsRepresentative,
  direct_report_is_deputy: TEXTS.api.errorTextDirectReportIsDeputy,
  unknown_user: TEXTS.api.errorTextUnknownUser,
  unknown_unit: TEXTS.api.errorTextUnknownUnit,
  forbidden: TEXTS.common.noPermission,
  catalog_unavailable: TEXTS.api.errorTextCatalogUnavailable,
  progress_unavailable: TEXTS.api.errorTextProgressUnavailable,
  invalid_delay: TEXTS.api.errorTextInvalidDelay,
  votes_unavailable: TEXTS.api.errorTextVotesUnavailable,
};

async function adminFetch<T>(
  path: string,
  method = 'GET',
  body?: unknown,
  extra: Record<string, string> = {},
): Promise<T> {
  const res = await fetch(`/api/admin${path}`, {
    method,
    headers: { ...(body === undefined ? {} : { 'content-type': 'application/json' }), ...extra },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (res.ok) return (await res.json()) as T;
  const data = (await res.json().catch(() => ({}))) as { error?: string; errors?: CsvError[] };
  if (data.errors) throw new CsvImportError(data.errors);
  throw new ApiError(
    ERROR_TEXT[data.error ?? ''] ?? TEXTS.api.adminErrorStatus(res.status),
    res.status,
  );
}

export class CsvImportError extends Error {
  constructor(public errors: CsvError[]) {
    super(TEXTS.api.csvHasErrors);
  }
}

export const adminApi = {
  departments: () => adminFetch<Department[]>('/departments'),
  users: () => adminFetch<AdminUser[]>('/users'),
  createUser: (u: UserInput) => adminFetch<AdminUser>('/users', 'POST', u),
  updateUser: (id: number, u: UserInput) => adminFetch<AdminUser>(`/users/${id}`, 'PUT', u),
  deleteUser: (id: number) => adminFetch<{ ok: true }>(`/users/${id}`, 'DELETE'),
  importCsv: (csv: string, dryRun: boolean) =>
    adminFetch<{ valid: number; preview: UserImportRow[] } | { created: number; updated: number }>(
      '/users/import',
      'POST',
      {
        csv,
        dryRun,
      },
    ),
};

export type Post = {
  id: number;
  departmentId: number;
  name: string;
  /** true の持ち場は memberIds の人だけ入れる。false なら部門（合同の部門を含む）の全員 */
  restricted: boolean;
  memberIds: number[];
  /** 合同の部門。持ち場の部門に加えて、これらの部門の人も入れる（複数部門の人が入るシフト） */
  sharedDepartmentIds: number[];
};
export type PostInput = Omit<Post, 'id' | 'departmentId'>;

export type Slot = {
  id: number;
  departmentId: number;
  postId: number;
  startsAt: string;
  endsAt: string;
  minPeople: number;
  maxPeople: number;
};
export type SlotEdit = { startsAt: string; endsAt: string; minPeople: number; maxPeople: number };
export type SlotGenerate = {
  postIds: number[];
  windows: { startsAt: string; endsAt: string }[];
  slotMinutes: number;
  minPeople: number;
  maxPeople: number;
};

Object.assign(ERROR_TEXT, {
  overlap: TEXTS.api.slotOverlap,
  unknown_department: TEXTS.api.departmentNotFound,
  unknown_post: TEXTS.api.postNotFound,
  name_taken: TEXTS.api.postNameTaken,
  has_slots: TEXTS.api.postHasSlots,
  member_not_in_department: TEXTS.api.memberNotInDepartment,
});

export const postApi = {
  list: () => adminFetch<Post[]>('/posts'),
  create: (departmentId: number, p: PostInput) =>
    adminFetch<Post>(`/departments/${departmentId}/posts`, 'POST', p),
  update: (id: number, p: PostInput) => adminFetch<Post>(`/posts/${id}`, 'PUT', p),
  remove: (id: number) => adminFetch<{ ok: true }>(`/posts/${id}`, 'DELETE'),
};

export const slotApi = {
  list: () => adminFetch<Slot[]>('/slots'),
  generate: (g: SlotGenerate) => adminFetch<Slot[]>('/slots/generate', 'POST', g),
  create: (postId: number, s: SlotEdit) => adminFetch<Slot>('/slots', 'POST', { postId, ...s }),
  update: (id: number, s: SlotEdit) => adminFetch<Slot>(`/slots/${id}`, 'PUT', s),
  remove: (id: number) => adminFetch<{ ok: true }>(`/slots/${id}`, 'DELETE'),
  removeAll: (departmentId: number) =>
    adminFetch<{ deleted: number }>(`/slots?dept=${departmentId}`, 'DELETE'),
};

export type Period = { opensAt: string | null; closesAt: string | null };
export type AvailabilityEntryDto = {
  type: 'want' | 'ok' | 'ng';
  departmentId: number | null;
  startsAt: string;
  endsAt: string;
};
export type AvailabilityDepartment = Department & {
  /** 本人が入れる持ち場のどれかが受付中か */
  open: boolean;
  opensAt: string | null;
  closesAt: string | null;
  /** 調整の対象日（YYYY-MM-DD） */
  days: string[];
};
export type AvailabilityData = {
  period: Period;
  /** どれかの部門が受付中 */
  open: boolean;
  /** 本人が希望を入れる部門すべての対象日 */
  days: string[];
  departments: AvailabilityDepartment[];
  slots: { departmentId: number; startsAt: string; endsAt: string }[];
  submittedAt: string | null;
  entries: AvailabilityEntryDto[];
};
export type InputStatus = {
  userId: number;
  name: string;
  email: string;
  required: boolean;
  submittedAt: string | null;
  entryCount: number;
};

Object.assign(ERROR_TEXT, { period_closed: TEXTS.api.periodClosedSave });

export const availabilityApi = {
  get: () =>
    withSnapshot('availability', async () => {
      const res = await fetch('/api/app/availability');
      if (!res.ok) throw new ApiError(TEXTS.api.availabilityFetchFailed(res.status), res.status);
      return (await res.json()) as AvailabilityData;
    }),
  save: async (entries: AvailabilityEntryDto[]) => {
    const res = await fetch('/api/app/availability', {
      method: 'PUT',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ entries }),
    });
    if (res.ok) return;
    const data = (await res.json().catch(() => ({}))) as { error?: string };
    throw new ApiError(
      ERROR_TEXT[data.error ?? ''] ?? TEXTS.api.availabilityApiSave(res.status),
      res.status,
    );
  },
};

export const periodApi = {
  get: () => adminFetch<Period>('/settings/availability-period'),
  put: (p: Period) => adminFetch<Period>('/settings/availability-period', 'PUT', p),
  status: () => adminFetch<InputStatus[]>('/availability/status'),
};

/** 希望をまだ出していない人のうち、受付中の人へ知らせる。department が null なら全部門 */
export async function remindAvailability(department: number | null): Promise<{ sent: number }> {
  const res = await fetch('/api/v1/admin/availability/remind', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify(department === null ? {} : { departmentId: department }),
  });
  if (!res.ok) throw new ApiError(TEXTS.api.remindFailed(res.status), res.status);
  return (await res.json()) as { sent: number };
}

export type RunStatus = 'running' | 'done' | 'failed';
export type AssignRun = {
  id: number;
  status: RunStatus;
  phase: string;
  startedAt: string;
  finishedAt: string | null;
  /** 対象の部門。全部門なら null */
  departmentId: number | null;
  result: {
    assigned: number;
    shortageSlots: number;
    shortagePeople: number;
    solverStatus: string;
    balanceHours?: boolean;
  } | null;
  error: string | null;
  /** 適用を待つ案。適用・破棄のあとは null */
  proposal: Proposal | null;
};
type UserSlot = { userId: number; slotId: number };
export type Proposal = { add: UserSlot[]; remove: UserSlot[] };
/** fill: 空きだけを埋める。rebuild: 公開済みと手で入れた人だけを残して作り直す */
export type RunMode = 'fill' | 'rebuild';
export type AssignmentRow = {
  userId: number;
  slotId: number;
  source: 'auto' | 'manual';
  locked: boolean;
  status: 'draft' | 'confirmed';
};
export type ViolationReason =
  'not_in_department' | 'post_restricted' | 'unavailable' | 'double_booked' | 'over_capacity';
export type Violation = { userId: number; slotId: number; reason: ViolationReason };
/** 本人に見せている公開版（公開した時点の時間と持ち場） */
export type PublishedShift = {
  userId: number;
  slotId: number;
  departmentId: number;
  postId: number;
  post: string;
  startsAt: string;
  endsAt: string;
};
export type AssignData = {
  assignments: AssignmentRow[];
  published: PublishedShift[];
  /** 調整の対象日でない枠（画面には出さない） */
  excludedSlotIds: number[];
  shortages: { slotId: number; missing: number }[];
  violations: Violation[];
};

export type BoardAvailability = {
  userId: number;
  type: 'want' | 'ng';
  departmentId: number | null;
  /** ミリ秒 */
  start: number;
  end: number;
};
/** シフト表の応答。versions は部門ごとの版 */
export type BoardData = Pick<AssignData, 'assignments' | 'published' | 'excludedSlotIds'> & {
  availabilities: BoardAvailability[];
  /** 公開後の変更を、まだ確認していない人 */
  unconfirmed: { userId: number; departmentId: number }[];
  versions: Record<string, string>;
};

Object.assign(ERROR_TEXT, {
  stale: TEXTS.api.staleChanged,
  proposal_stale: TEXTS.api.proposalStale,
  already_running: TEXTS.api.autoAssignRunning,
  exists: TEXTS.api.alreadyAssigned,
  double_booked: TEXTS.api.doubleBooked,
  unknown_user: TEXTS.api.errorTextUnknownUser,
  unknown_slot: TEXTS.api.slotNotFound,
});

export const assignApi = {
  data: () => adminFetch<AssignData>('/assign'),
  latestRun: (departmentId?: number) =>
    adminFetch<AssignRun | null>(
      `/assign/run${departmentId === undefined ? '' : `?departmentId=${departmentId}`}`,
    ),
  /** その部門の枠（合同の持ち場を含む）の案を作る。適用するまで、割り当ては変わらない */
  run: (body: {
    departmentId: number;
    mode: RunMode;
    balanceHours: boolean;
    timeLimitSeconds: number;
  }) => adminFetch<AssignRun>('/assign/run', 'POST', body),
  applyRun: (id: number) => adminFetch<{ ok: true }>(`/assign/run/${id}/apply`, 'POST'),
  discardRun: (id: number) => adminFetch<{ ok: true }>(`/assign/run/${id}/proposal`, 'DELETE'),
  board: () => adminFetch<BoardData>('/assign/board'),
  /** 書く操作は、画面が見ている部門の版を付ける。ほかの人が先に変えていれば 412。応答の版を次の操作に使う */
  add: (pair: { userId: number; slotId: number; fromSlotId?: number }, version: string) =>
    adminFetch<{ version: string }>('/assign/assignments', 'POST', pair, { 'if-match': version }),
  /** 公開済みの人も外せる（本人の画面は、次に公開するまで変わらない） */
  remove: (userId: number, slotId: number, version: string) =>
    adminFetch<{ version: string }>(
      `/assign/assignments/${userId}/${slotId}`,
      'DELETE',
      undefined,
      { 'if-match': version },
    ),
};

export const confirmApi = {
  confirm: (departmentId: number, version: string) =>
    adminFetch<{ changed: number }>(
      '/assign/confirm',
      'POST',
      { departmentId },
      {
        'if-match': version,
      },
    ),
  unconfirm: (departmentId: number) =>
    adminFetch<{ changed: number }>('/assign/unconfirm', 'POST', { departmentId }),
};

export type AuditRow = {
  id: number;
  actorId: number | null;
  actorName: string | null;
  action: string;
  target: string | null;
  before: unknown;
  after: unknown;
  createdAt: string;
};
export type AuditQuery = {
  before?: number;
  limit?: number;
  actor?: number;
  /** 操作名の先頭一致（例: assign.） */
  action?: string;
  from?: string;
  to?: string;
};
export const auditApi = {
  list: (opts: AuditQuery = {}) => {
    const params = new URLSearchParams({ limit: String(opts.limit ?? 50) });
    if (opts.before) params.set('before', String(opts.before));
    if (opts.actor) params.set('actor', String(opts.actor));
    if (opts.action) params.set('action', opts.action);
    if (opts.from) params.set('from', opts.from);
    if (opts.to) params.set('to', opts.to);
    return adminFetch<AuditRow[]>(`/audit?${params}`);
  },
};

/** 新しい操作履歴（Go の記録）の1件。actorPersonId は人の id（uuid） */
export type GoAuditEvent = {
  seq: number;
  id: string;
  at: string;
  actorPersonId?: string;
  /** 操作者の表示名（人が消えていれば省く） */
  actorName?: string;
  action: string;
  resourceKind?: string;
  resourceId?: string;
  result: 'success' | 'denied' | 'error';
  reason?: string;
  changes?: Record<string, unknown>;
};
export type GoAuditPage = { items: GoAuditEvent[]; nextBefore?: number };
/** 日次の改ざん検知の結果 */
export type GoAuditAnchor = {
  day: string;
  lastSeq: number;
  verifiedAt: string;
  ok: boolean;
  exportedAt?: string;
};
async function goAdminFetch<T>(path: string): Promise<T> {
  const res = await fetch(`/api/v1${path}`);
  if (!res.ok) throw new ApiError(TEXTS.api.auditFetchFailed(res.status), res.status);
  return (await res.json()) as T;
}
export const auditEventsApi = {
  list: (opts: { before?: number; limit?: number; action?: string } = {}) => {
    const params = new URLSearchParams({ limit: String(opts.limit ?? 50) });
    if (opts.before) params.set('before', String(opts.before));
    // 末尾が . の操作名は前方一致（例: assign.）
    if (opts.action) params.set('action', opts.action);
    return goAdminFetch<GoAuditPage>(`/admin/audit-events?${params}`);
  },
  anchors: () => goAdminFetch<GoAuditAnchor[]>('/admin/audit-anchors'),
};

export type MyShift = {
  slotId: number;
  startsAt: string;
  endsAt: string;
  department: string;
  postId: number;
  post: string;
};
export type ShiftChangeAt = Pick<MyShift, 'postId' | 'post' | 'startsAt' | 'endsAt'>;
/** 公開後に変わった予定。before がなければ追加、after がなければ取り消し */
export type MyShiftChange = { id: number; before?: ShiftChangeAt; after?: ShiftChangeAt };
export type MyShifts = {
  shifts: MyShift[];
  publishedAt: string | null;
  /** まだ確認していない変更。Go のサーバーだけが返す */
  changes?: MyShiftChange[];
};
export async function ackShiftChanges(ids: number[]): Promise<void> {
  const res = await fetch('/api/v1/shifts/changes/ack', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ ids }),
  });
  if (!res.ok) throw new ApiError(TEXTS.api.availabilityApiSave(res.status), res.status);
}
export const fetchMyShifts = (): Promise<MyShifts> =>
  withSnapshot('shifts', async () => {
    const res = await fetch('/api/app/shifts');
    if (!res.ok) throw new ApiError(TEXTS.api.shiftsFetchFailed(res.status), res.status);
    return (await res.json()) as MyShifts;
  });

Object.assign(ERROR_TEXT, { in_use: TEXTS.api.departmentInUse });

export const departmentApi = {
  create: (name: string) => adminFetch<Department>('/departments', 'POST', { name }),
  rename: (id: number, name: string) =>
    adminFetch<Department>(`/departments/${id}`, 'PUT', { name }),
  remove: (id: number) => adminFetch<{ ok: true }>(`/departments/${id}`, 'DELETE'),
};

// name_taken・in_use の文言は持ち場・部門向けなので、課・班の操作では言い換える
const UNIT_CONFLICT = {
  name_taken: TEXTS.api.unitConflictNameTaken,
  in_use: TEXTS.api.unitConflictInUse,
};
async function unitFetch<T>(
  path: string,
  method: string,
  conflict: keyof typeof UNIT_CONFLICT,
  body?: unknown,
) {
  try {
    return await adminFetch<T>(path, method, body);
  } catch (e) {
    if (e instanceof ApiError && e.status === 409) throw new ApiError(UNIT_CONFLICT[conflict], 409);
    throw e;
  }
}

export const unitApi = {
  list: () => adminFetch<Unit[]>('/units'),
  create: (departmentId: number, name: string) =>
    unitFetch<Unit>(`/departments/${departmentId}/units`, 'POST', 'name_taken', { name }),
  rename: (id: number, name: string) =>
    unitFetch<Unit>(`/units/${id}`, 'PUT', 'name_taken', { name }),
  remove: (id: number) => unitFetch<{ ok: true }>(`/units/${id}`, 'DELETE', 'in_use'),
};

export const slotCopyApi = {
  copy: (slotIds: number[], shiftDays: number[]) =>
    adminFetch<Slot[]>('/slots/copy', 'POST', { slotIds, shiftDays }),
};

export const adminAvailabilityApi = {
  get: (userId: number) => adminFetch<AvailabilityData>(`/users/${userId}/availability`),
  save: (userId: number, entries: AvailabilityEntryDto[]) =>
    adminFetch<{ ok: true }>(`/users/${userId}/availability`, 'PUT', { entries }),
};

export type ScopeType = 'department' | 'post';
export type ScopeSetting = {
  type: ScopeType;
  id: number;
  opensAt: string | null;
  closesAt: string | null;
  days: string[] | null;
};
export type ScopeLevel = 'global' | 'department' | 'post';
/** 引き継ぎを反映した、実際に使われる設定 */
export type ResolvedScope = {
  id: number;
  opensAt: string | null;
  closesAt: string | null;
  days: string[];
  periodFrom: ScopeLevel;
  daysFrom: ScopeLevel;
};
export type ScopesData = {
  eventDays: string[];
  eventDaysSaved: boolean;
  global: Period;
  scopes: ScopeSetting[];
  departments: ResolvedScope[];
  posts: (ResolvedScope & { departmentId: number })[];
};

Object.assign(ERROR_TEXT, {
  day_not_in_event: TEXTS.api.dayOutsideEvent,
});

export const scopeApi = {
  get: () => adminFetch<ScopesData>('/scopes'),
  setEventDays: (days: string[]) => adminFetch<{ days: string[] }>('/event-days', 'PUT', { days }),
  set: (type: ScopeType, id: number, s: Pick<ScopeSetting, 'opensAt' | 'closesAt' | 'days'>) =>
    adminFetch<{ ok: true }>(`/scopes/${type}/${id}`, 'PUT', s),
};

// ───────── Buddycom ─────────
export type MyBuddycom = {
  loginId: string;
  password: string;
  closesAt: string | null;
  viewedAt: string | null;
};

/** 本人のアカウント。配布期間外・アカウントなし・機能が無効のときは null */
export async function fetchMyBuddycom(): Promise<MyBuddycom | null> {
  const res = await fetch('/api/app/buddycom', { cache: 'no-store' });
  if (!res.ok) return null;
  return (await res.json()) as MyBuddycom;
}
export async function markBuddycomViewed(): Promise<void> {
  await fetch('/api/app/buddycom/viewed', { method: 'POST' });
}

export type BuddycomState = 'none' | 'unviewed' | 'viewed';
export type BuddycomStatus = {
  summary: { accounts: number; matched: number; viewed: number; unviewed: number };
  users: {
    userId: number;
    name: string;
    studentNo: string | null;
    departmentIds: number[];
    state: BuddycomState;
    firstViewedAt: string | null;
  }[];
};
export type BuddycomPreview = {
  accounts: number;
  matched: number;
  excluded: number;
  ignored: number;
  unmatched: { studentNo: string; displayName: string }[];
  emailMismatches: { studentNo: string; csvEmail: string; appEmail: string }[];
  withoutAccount: { userId: number; name: string }[];
  errors: CsvError[];
};
export type PeriodPhase = 'unset' | 'before' | 'open' | 'closed';
export type BuddycomPeriods = {
  global: Period & { state: PeriodPhase };
  departments: {
    departmentId: number;
    name: string;
    opensAt: string | null;
    closesAt: string | null;
    effective: Period & { from: 'global' | 'department'; state: PeriodPhase };
    target: number;
    viewed: number;
  }[];
};

Object.assign(ERROR_TEXT, {
  login_id_required: TEXTS.api.loginIdRequired,
  student_no_taken: TEXTS.api.studentNoTaken,
});

export const buddycomApi = {
  status: () => adminFetch<BuddycomStatus>('/buddycom/status'),
  periods: () => adminFetch<BuddycomPeriods>('/buddycom/periods'),
  preview: (csv: string) => adminFetch<BuddycomPreview>('/buddycom/preview', 'POST', { csv }),
  import: (csv: string) =>
    adminFetch<{ imported: number; matched: number }>('/buddycom/import', 'POST', { csv }),
  /** 1人分を個別に登録・上書きする（CSV を使わない） */
  saveAccount: (
    userId: number,
    body: { password: string; loginId?: string; displayName?: string },
  ) => adminFetch<{ ok: true; loginId: string }>(`/buddycom/users/${userId}`, 'PUT', body),
  /** 1人分のログインIDとパスワード。見るたびに操作履歴に残る */
  reveal: (userId: number) =>
    adminFetch<{ loginId: string; password: string }>(`/buddycom/users/${userId}`),
  setGlobalPeriod: (p: Period) => adminFetch<{ ok: true }>('/buddycom/periods', 'PUT', p),
  setDeptPeriod: (departmentId: number, p: Period) =>
    adminFetch<{ ok: true }>(`/buddycom/periods/${departmentId}`, 'PUT', p),
};

// ───────── 運営用マップ ─────────
export type MapMarker = {
  id: number;
  kind: 'post' | 'hq' | 'aid' | 'facility' | 'trash' | 'other';
  label: string;
  lng: number;
  lat: number;
  buildingId: string | null;
  level: number | null;
  color: string | null;
  postId: number | null;
  updatedAt: string;
};
export type MapMarkerInput = Omit<MapMarker, 'id' | 'updatedAt'>;

Object.assign(ERROR_TEXT, { unknown_post: TEXTS.api.postNotFound });

export const mapApi = {
  markers: (): Promise<MapMarker[]> =>
    withSnapshot('markers', async () => {
      const res = await fetch('/api/app/map/markers', { cache: 'no-store' });
      if (!res.ok) throw new ApiError(TEXTS.api.markersFetchFailed, res.status);
      return (await res.json()) as MapMarker[];
    }),
  // 運営データ（警備・車両・日程）。公開の JS には入れず、ログイン後に取る
  ops: (): Promise<Ops> =>
    withSnapshot('ops', async () => {
      const res = await fetch('/api/app/map/ops', { cache: 'no-store' });
      if (!res.ok) throw new ApiError(TEXTS.api.opsFetchFailed, res.status);
      return (await res.json()) as Ops;
    }),
  create: (m: MapMarkerInput) => adminFetch<MapMarker>('/map/markers', 'POST', m),
  update: (id: number, m: MapMarkerInput) => adminFetch<MapMarker>(`/map/markers/${id}`, 'PUT', m),
  remove: (id: number) => adminFetch<{ ok: true }>(`/map/markers/${id}`, 'DELETE'),
};

// ───────── アクティベート（アカウントの有効化） ─────────
export type ActivationStatus = 'active' | 'reserved' | 'inactive';
export type ActivationData = {
  now: string;
  departments: {
    departmentId: number;
    name: string;
    members: number;
    activatedAt: string | null;
    status: ActivationStatus;
  }[];
  users: {
    userId: number;
    /** 個人に設定した、有効になる日時 */
    activatedAt: string | null;
    status: ActivationStatus;
    via: 'admin' | 'manager' | 'user' | 'department' | null;
    at: string | null;
  }[];
};
export type ActivationMode = { mode: 'now' } | { mode: 'off' } | { mode: 'at'; at: string };

export const activationApi = {
  get: () => adminFetch<ActivationData>('/activation'),
  set: (target: 'users' | 'departments', ids: number[], m: ActivationMode) =>
    adminFetch<{ updated: number }>('/activation', 'PUT', { target, ids, ...m }),
};

// ───────── 高専祭来場者アプリの投票 ─────────

export type VoteRow = {
  id: string;
  name: string;
  org: string | null;
  location: string;
  votes: number;
  /** 同票は同順位。0票は null */
  rank: number | null;
};
export type VoteResults = {
  fetchedAt: string;
  shops: VoteRow[];
  exhibitions: VoteRow[];
  shopVoters: number;
  exhibitionVoters: number;
};

export const votesApi = {
  results: () => adminFetch<VoteResults>('/votes'),
};

// ───────── 高専祭来場者アプリの企画の遅延 ─────────

export type ProgressSlot = {
  key: string;
  date: string;
  dateLabel: string;
  venue: string;
  title: string;
  startTime: string;
  endTime: string;
  /** 0 なら遅れなし */
  delayMinutes: number;
};
export type ProgressData = { fetchedAt: string; slots: ProgressSlot[] };

export const progressApi = {
  get: () => adminFetch<ProgressData>('/progress'),
  set: (key: string, delayMinutes: number) =>
    adminFetch<{ ok: true }>(`/progress/${encodeURIComponent(key)}`, 'PUT', { delayMinutes }),
};

// ───────── 高専祭来場者アプリの模擬店・展示・メニュー ─────────

export type CatalogMenuItem = { id: string; name: string; price: number; description: string };
export type CatalogShop = {
  id: string;
  name: string;
  org: string;
  location: string;
  description: string;
  menu: CatalogMenuItem[];
};
export type CatalogExhibition = { id: string; name: string; location: string; summary: string };
export type Catalog = {
  fetchedAt: string;
  shops: CatalogShop[];
  exhibitions: CatalogExhibition[];
};

export async function fetchCatalog(): Promise<Catalog> {
  const res = await fetch('/api/app/catalog');
  if (res.ok) return (await res.json()) as Catalog;
  const data = (await res.json().catch(() => ({}))) as { error?: string };
  throw new ApiError(
    ERROR_TEXT[data.error ?? ''] ?? TEXTS.api.adminErrorStatus(res.status),
    res.status,
  );
}
