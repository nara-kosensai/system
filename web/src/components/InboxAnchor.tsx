import type { ReactNode } from 'react';
import { Link } from 'react-router';
import { StatusBadge, cn } from '@kosensai/ui';
import { mdhm } from '@/lib/datetime';
import { inboxApi, refreshInboxCount, type InboxLink } from '@/lib/inbox';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.inboxAnchor;

/** 既読にして、件数の印を取り直す。失敗しても、開く操作は止めない */
export const markInboxRead = (id: string) =>
  inboxApi.read(id).then(
    () => void refreshInboxCount(true),
    () => undefined,
  );

/** 受信箱・やることの1行。行き先があればリンクにし、開いたときに既読にする */
export function InboxAnchor({
  link,
  inboxId,
  className,
  onOpen,
  children,
}: {
  link: InboxLink | null;
  inboxId?: string;
  className?: string;
  onOpen?: () => void;
  children: ReactNode;
}) {
  const open = () => {
    if (inboxId) void markInboxRead(inboxId);
    onOpen?.();
  };
  if (!link) return <div className={className}>{children}</div>;
  const cls = cn('hover:bg-accent/60', className);
  return link.kind === 'app' ? (
    <Link to={link.href} className={cls} onClick={open}>
      {children}
    </Link>
  ) : (
    <a href={link.href} target="_blank" rel="noopener" className={cls} onClick={open}>
      {children}
    </a>
  );
}

const DAY_MS = 24 * 60 * 60 * 1000;

/** 期限。過ぎたもの・1日以内のものは、色と文字で目立たせる */
export function DueBadge({ dueAt }: { dueAt?: string }) {
  if (!dueAt) return null;
  const left = new Date(dueAt).getTime() - Date.now();
  if (left < 0) return <StatusBadge tone="danger">{T.overdueBadge(mdhm(dueAt))}</StatusBadge>;
  return (
    <StatusBadge tone={left < DAY_MS ? 'attention' : 'pending'}>
      {T.deadlineBadge(mdhm(dueAt))}
    </StatusBadge>
  );
}
