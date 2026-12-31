import { v1 } from '@/lib/auth';
import type { ParticipationKind, ParticipationStatus } from '@/lib/orgs';
import { TEXTS } from './texts';

const T = TEXTS.participationsAdmin;

/** 管理の団体の画面（SPEC-10 10-FR-20・21）。団体は年度をまたぎ、参加は団体 × 年度 × 種類 */
export type AdminOrganization = {
  id: string;
  name: string;
  kind: 'class' | 'club' | 'circle' | 'committee' | 'department' | 'external';
};

/** GET /fiscal-years/{id}/participations の1行 */
export type AdminParticipation = {
  id: string;
  organizationId: string;
  organizationName: string;
  kind: ParticipationKind;
  name: string;
  status: ParticipationStatus;
  statusReason?: string;
  location: string;
  ownerDepartmentId?: string;
  ownerDepartmentName?: string;
  customerCode?: string;
  memberCount: number;
  advisorCount: number;
  version: number;
};

export const ORG_KIND_LABELS: Record<AdminOrganization['kind'], string> = {
  class: T.orgKindClass,
  club: T.orgKindClub,
  circle: T.orgKindCircle,
  committee: T.orgKindCommittee,
  department: T.orgKindDepartment,
  external: T.orgKindExternal,
};

export const adminOrgApi = {
  list: () => v1<AdminOrganization[]>('/organizations'),
  create: (body: { name: string; kind: AdminOrganization['kind'] }) =>
    v1<{ id: string }>('/organizations', 'POST', body),
};

export const adminParticipationApi = {
  listOfYear: (yearId: string) =>
    v1<AdminParticipation[]>(`/fiscal-years/${encodeURIComponent(yearId)}/participations`),
  /** 団体を年度に登録する（応募中として作る） */
  create: (body: {
    organizationId: string;
    fiscalYearId: string;
    kind: ParticipationKind;
    name: string;
  }) => v1<{ id: string }>('/participations', 'POST', body),
};

/** 種類の選択肢（管理の画面の表示順） */
export const PARTICIPATION_KIND_OPTIONS: { value: ParticipationKind; label: string }[] = [
  { value: 'exhibit', label: T.participationKindOptionsExhibit },
  { value: 'shop', label: T.participationKindOptionsShop },
  { value: 'stage', label: T.participationKindOptionsStage },
];

/** 次に変えられる状態（SPEC-10 §3-4。サーバーの遷移の表と同じ）。不採択・停止は理由が要る */
export const NEXT_STATUSES: Record<ParticipationStatus, ParticipationStatus[]> = {
  applied: ['reviewing'],
  reviewing: ['confirmed', 'rejected'],
  confirmed: ['preparing', 'suspended'],
  preparing: ['ready', 'suspended'],
  ready: ['ended', 'preparing', 'suspended'],
  suspended: [],
  ended: ['settled'],
  rejected: [],
  settled: [],
};

export const needsStatusReason = (s: ParticipationStatus) => s === 'rejected' || s === 'suspended';

/** 状態を変える（管理者。理由は不採択・停止のとき） */
export const adminStatusApi = {
  change: (id: string, status: ParticipationStatus, reason?: string) =>
    v1<void>(`/participations/${encodeURIComponent(id)}/status`, 'POST', {
      status,
      ...(reason ? { reason } : {}),
    }),
  /** 前の年度の参加を、指定の年度に応募中として複製する（10-FR-23） */
  copyTo: (id: string, fiscalYearId: string) =>
    v1<{ id: string }>(`/participations/${encodeURIComponent(id)}/copy`, 'POST', { fiscalYearId }),
};
