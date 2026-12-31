/** 団体ごとの締切の延長（11-FR-87。管理者だけ）の API と、画面の純粋な計算。 */
import type { components } from '@/lib/api/schema';
import { v1 } from '@/lib/auth';
import type { RequirementSubmissionRow } from '@/lib/reviews';

export type DueExtension = components['schemas']['DueExtension'];
export type DueExtensions = components['schemas']['DueExtensions'];

const base = (requirementId: string) =>
  `/requirements/${encodeURIComponent(requirementId)}/due-extensions`;

export const dueExtensionApi = {
  list: (requirementId: string) => v1<DueExtensions>(base(requirementId)),
  extend: (requirementId: string, body: components['schemas']['ExtendDueRequest']) =>
    v1<void>(base(requirementId), 'PUT', body),
  cancel: (requirementId: string, participationId: string) =>
    v1<void>(`${base(requirementId)}/${encodeURIComponent(participationId)}`, 'DELETE'),
};

export type DueCandidate = {
  participationId: string;
  organizationName: string;
  participationName: string;
  /** まだ出していない提出があるか */
  open: boolean;
};

const OPEN = ['not_started', 'draft', 'returned'];

/** 延ばせる団体。構成員ごとの回答は団体で一つにまとめ、まだ出していない団体を先に並べる */
export function candidatesOf(
  rows: Pick<
    RequirementSubmissionRow,
    'participationId' | 'organizationName' | 'participationName' | 'status'
  >[],
): DueCandidate[] {
  const byId = new Map<string, DueCandidate>();
  for (const r of rows) {
    const open = OPEN.includes(r.status);
    const c = byId.get(r.participationId);
    if (c) c.open ||= open;
    else
      byId.set(r.participationId, {
        participationId: r.participationId,
        organizationName: r.organizationName,
        participationName: r.participationName,
        open,
      });
  }
  return [...byId.values()].sort((a, b) => Number(b.open) - Number(a.open));
}

/** 新しい締切が使えるか（フォームの締切と今より後） */
export const validExtension = (iso: string | undefined, dueAt: string, now = Date.now()): boolean =>
  iso !== undefined && Date.parse(iso) > Math.max(Date.parse(dueAt), now);
