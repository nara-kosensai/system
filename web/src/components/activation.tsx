import { Check, X } from 'lucide-react';
import { useState } from 'react';
import type { ActivationStatus } from '../api';
import { ErrorAlert } from '@/components/Page';
import {
  Badge,
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
  cn,
} from '@kosensai/ui';
import { mdhm, pad } from '@/lib/datetime';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.activation;

export const ACTIVATION_STATUS: Record<
  ActivationStatus,
  { label: string; variant: 'default' | 'secondary' | 'outline' }
> = {
  active: { label: TEXTS.common.enabled, variant: 'default' },
  reserved: { label: TEXTS.activation.scheduled, variant: 'secondary' },
  inactive: { label: TEXTS.common.disabled, variant: 'outline' },
};
const VIA = {
  admin: T.viaAdmin,
  manager: T.viaManager,
  user: T.viaUser,
  department: T.viaDepartment,
} as const;

export type ActivationRow = {
  status: ActivationStatus;
  via?: 'admin' | 'manager' | 'user' | 'department' | null;
  at: string | null;
};

/** 一覧用の ✓（有効）・✗（無効。予約中も、まだログインできないので ✗） */
export function ActivationMark({ status }: { status: ActivationStatus }) {
  const on = status === 'active';
  const Icon = on ? Check : X;
  return (
    <span
      role="img"
      aria-label={ACTIVATION_STATUS[status].label}
      title={ACTIVATION_STATUS[status].label}
      className={cn('inline-flex', on ? 'text-text-success' : 'text-text-assertive')}
    >
      <Icon className="size-5" aria-hidden />
    </span>
  );
}

/** 有効・予約中・無効の表示。有効なら元（個人／部門／管理者／幹部）、予約中なら日時も出す */
export function ActivationBadge({ row }: { row: ActivationRow }) {
  return (
    <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
      <Badge variant={ACTIVATION_STATUS[row.status].variant}>
        {ACTIVATION_STATUS[row.status].label}
      </Badge>
      {row.status === 'active' && row.via && (
        <span className="text-muted-foreground text-xs">{VIA[row.via]}</span>
      )}
      {row.status !== 'inactive' && row.at && (
        <span className="text-muted-foreground text-xs tabular-nums">{mdhm(row.at)}</span>
      )}
    </span>
  );
}

const inOneHour = () => {
  const d = new Date(Date.now() + 3_600_000);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:00`;
};

/** 日時を選んで、アクティベートを予約する */
export function ReserveDialog({
  open,
  title,
  pending,
  error,
  onClose,
  onSubmit,
}: {
  open: boolean;
  title: string;
  pending: boolean;
  error: string;
  onClose: () => void;
  onSubmit: (at: string) => void;
}) {
  const [value, setValue] = useState(inOneHour);
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
        </DialogHeader>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (value) onSubmit(new Date(value).toISOString());
          }}
        >
          <div className="grid gap-1.5">
            <Label htmlFor="act-at">{TEXTS.activation.activeAt}</Label>
            <Input
              id="act-at"
              type="datetime-local"
              className="h-11"
              required
              value={value}
              onChange={(e) => setValue(e.target.value)}
            />
          </div>
          {error && <ErrorAlert>{error}</ErrorAlert>}
          <DialogFooter>
            <Button type="submit" className="h-11 sm:h-9" disabled={pending || !value}>
              {TEXTS.activation.schedule}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
