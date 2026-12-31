/**
 * 人の管理（Go の API・/api/v1）。承認待ち・人の停止・統合・団体ごとの一覧で使う。
 * 画面の user（旧 users の id）と、Go の人の id（uuid）は別なので、メールで結び付ける（personApi.findByEmail）。
 */
import { ProblemError, v1 } from '@/lib/auth';
import type { PersonHit } from '@/lib/documentsAdmin';
import { TEXTS } from './texts';

const T = TEXTS.adminPeople;

const enc = encodeURIComponent;

/** 統合できない理由（問題の名前 → 画面の文） */
const MERGE_ERROR: Record<string, string> = {
  self: T.mergeErrorSelf,
  'merge-same': T.mergeErrorMergeSame,
  'merge-legacy': T.mergeErrorMergeLegacy,
  'merge-conflict': T.mergeErrorMergeConflict,
};

/** 二者承認の申請（人の統合・非常時の CSV）。承認するのは申請した人以外の管理者（人の統合は申請した人もできる） */
export type DualRequest = {
  id: string;
  action: 'people.merge' | 'buddycom.emergency_csv';
  /** 人の統合で残す人 */
  keep?: string;
  /** 人の統合で消す人（keep に付け替えて消す） */
  drop?: string;
  /** 申請の時点の名前とメール（古い申請にはない） */
  keepName?: string;
  keepEmail?: string;
  dropName?: string;
  dropEmail?: string;
  note?: string;
  status: 'pending' | 'approved' | 'rejected' | 'expired';
  requestedBy: string;
  requestedAt: string;
  approvedBy?: string;
  decidedAt?: string;
};

/** 保存期限の延長の申請（別の管理者が承認して初めて延びる） */
export type RetentionExtension = {
  id: string;
  fiscalYearId: string;
  /** 新しい保存期限（YYYY-MM-DD） */
  until: string;
  reason: string;
  status: 'pending' | 'approved' | 'rejected';
  requestedBy: string;
  requestedAt: string;
  approvedBy?: string | null;
  decidedAt?: string | null;
};

/** 団体ごとの人の一覧（所属のない学生の一組は organization が null） */
export type PeopleGroup = {
  organization: { id: string; name: string; kind: string } | null;
  members: {
    personId: string;
    displayName: string;
    kana: string;
    grade?: number | null;
    className?: string | null;
    participations: { participationId: string; kind: string; role: string }[];
  }[];
};

export const dualLabel = (action: DualRequest['action']): string =>
  action === 'people.merge' ? T.mergePeople : T.emergencyCsv;

export const approvalApi = {
  dualControl: () => v1<DualRequest[]>('/admin/dual-control'),
  approveDual: (id: string) => v1<void>(`/admin/dual-control/${enc(id)}/approve`, 'POST'),
  rejectDual: (id: string) => v1<void>(`/admin/dual-control/${enc(id)}/reject`, 'POST'),
  retention: () => v1<RetentionExtension[]>('/admin/retention/extensions'),
  approveRetention: (id: string) =>
    v1<void>(`/admin/retention/extensions/${enc(id)}/approve`, 'POST'),
  rejectRetention: (id: string) =>
    v1<void>(`/admin/retention/extensions/${enc(id)}/reject`, 'POST'),
};

export const personApi = {
  search: (q: string) => v1<PersonHit[]>(`/people/search?q=${enc(q)}&limit=20`),
  /** メールが一致する人（Go の人の id）。見つからなければ null */
  // メールが完全に一致する人が1人だけのときに限って返す。0人・2人以上は null（別の人を操作しないため）
  findByEmail: async (email: string): Promise<PersonHit | null> => {
    const hits = await v1<PersonHit[]>(`/people/search?q=${enc(email)}&limit=20`);
    const lower = email.trim().toLowerCase();
    const exact = hits.filter((h) => h.email.trim().toLowerCase() === lower);
    return exact.length === 1 ? (exact[0] ?? null) : null;
  },
  /** この人として操作を始める（代理操作。管理者だけ） */
  impersonate: async (id: string) => {
    try {
      await v1<void>(`/admin/people/${enc(id)}/impersonate`, 'POST');
    } catch (e) {
      if (e instanceof ProblemError && e.problem === 'person-inactive')
        throw new Error(TEXTS.impersonation.inactive, { cause: e });
      throw e;
    }
  },
  suspend: (id: string) => v1<unknown>(`/admin/people/${enc(id)}/suspend`, 'POST'),
  activate: (id: string) => v1<void>(`/admin/people/${enc(id)}/activate`, 'POST'),
  revokeSessions: (id: string) => v1<void>(`/admin/people/${enc(id)}/revoke-sessions`, 'POST'),
  /** 人を統合する（管理者一人で行える）。drop を keep に付け替えて、すぐに消す */
  merge: (keep: string, drop: string) =>
    v1<DualRequest>('/admin/people:merge', 'POST', { keep, drop }).catch((e: unknown) => {
      const text = e instanceof ProblemError ? MERGE_ERROR[e.problem] : undefined;
      throw text && e instanceof ProblemError ? new ProblemError(text, e.status, e.problem) : e;
    }),
  /** 年度の団体ごとの人。unaffiliated のときは所属のない学生だけ */
  byOrganization: (yearId: string, unaffiliated = false) =>
    v1<PeopleGroup[]>(
      `/fiscal-years/${enc(yearId)}/people-by-organization${unaffiliated ? '?unaffiliatedStudents=true' : ''}`,
    ),
};
