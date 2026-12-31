import {
  Alert,
  AlertDescription,
  AlertTitle,
  Badge,
  Button,
  Skeleton,
  Spinner,
  StatusBadge,
  type StatusTone,
} from '@kosensai/ui';
import { messageFor } from '../api/messages';
import type { OrderStatus } from '../api/client';

/** 読み込みの表示（骨組みと読み上げの文字） */
export function LoadingBlock({ label = '読み込み中' }: { label?: string }) {
  return (
    <div className="flex flex-col gap-3 p-4" aria-busy="true">
      <span className="flex items-center gap-2 text-sm text-text-2">
        <Spinner label={label} />
        {label}
      </span>
      <Skeleton className="h-10 w-full" />
      <Skeleton className="h-24 w-full" />
    </div>
  );
}

/** エラーの表示（何が起きたか・どうすればよいか + 再試行） */
export function ErrorBlock({
  error,
  onRetry,
  title = '読み込みに失敗しました',
}: {
  error: unknown;
  onRetry?: () => void;
  title?: string;
}) {
  return (
    <Alert variant="destructive" className="m-4">
      <AlertTitle>{title}</AlertTitle>
      <AlertDescription>
        <p>{messageFor(error)}</p>
        {onRetry && (
          <Button variant="outline" size="sm" onClick={onRetry} className="mt-2 w-fit">
            再読み込み
          </Button>
        )}
      </AlertDescription>
    </Alert>
  );
}

const orderTone: Record<OrderStatus, { tone: StatusTone; label: string }> = {
  received: { tone: 'pending', label: '受付' },
  cooking: { tone: 'progress', label: '調理中' },
  ready: { tone: 'success', label: 'できあがり' },
  served: { tone: 'neutral', label: '受渡し済み' },
  cancelled: { tone: 'danger', label: '取消' },
};

export const orderStatusLabel = (s: OrderStatus) => orderTone[s].label;

/** 注文の状態（色・アイコン・文字で表す。18-FR-40） */
export function OrderStatusBadge({ status }: { status: OrderStatus }) {
  return <StatusBadge tone={orderTone[status].tone}>{orderTone[status].label}</StatusBadge>;
}

/** 経路（レジ・モバイル）のラベル */
export function SourceBadge({ source }: { source: 'register' | 'mobile' }) {
  return <Badge variant="outline">{source === 'register' ? 'レジ' : 'モバイル'}</Badge>;
}

/** 空の表示のための文言の組（EmptyState に渡す） */
export const emptyText = {
  orders: { title: '注文はありません', description: 'レジで注文が確定すると、ここに出ます。' },
};
