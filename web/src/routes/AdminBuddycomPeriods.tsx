import { useState } from 'react';
import { useLoaderData, useRevalidator } from 'react-router';
import { buddycomApi, type BuddycomPeriods, type PeriodPhase } from '../api';
import { BuddycomTabs } from '@/components/BuddycomTabs';
import { ErrorAlert, Page, PageHeader, Section } from '@/components/Page';
import {
  Badge,
  Button,
  Card,
  CardContent,
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
  cn,
} from '@kosensai/ui';
import { mdhm, pad } from '@/lib/datetime';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.adminBuddycomPeriods;

export type AdminBuddycomPeriodsData = { periods: BuddycomPeriods };

const PHASE: Record<PeriodPhase, { label: string; variant: 'default' | 'secondary' | 'outline' }> =
  {
    unset: { label: TEXTS.common.unset, variant: 'outline' },
    before: { label: TEXTS.buddycomPeriod.notStarted, variant: 'secondary' },
    open: { label: TEXTS.buddycomPeriod.distributing, variant: 'default' },
    closed: { label: T.phaseClosed, variant: 'secondary' },
  };
const toLocal = (iso: string | null) => {
  if (!iso) return '';
  const d = new Date(iso);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
};
const fromLocal = (v: string) => (v ? new Date(v).toISOString() : null);
const range = (p: { opensAt: string | null; closesAt: string | null }) =>
  p.opensAt && p.closesAt ? `${mdhm(p.opensAt)} – ${mdhm(p.closesAt)}` : TEXTS.common.unset;

// ───────── 配布期間 ─────────

type PeriodTarget = {
  /** null なら全体 */
  departmentId: number | null;
  name: string;
  opensAt: string | null;
  closesAt: string | null;
  /** 部門のとき、個別設定をやめたときに引き継ぐ内容 */
  inherited?: { opensAt: string | null; closesAt: string | null };
};

function PeriodForm({ target, onDone }: { target: PeriodTarget; onDone: () => void }) {
  const [opens, setOpens] = useState(toLocal(target.opensAt));
  const [closes, setCloses] = useState(toLocal(target.closesAt));
  const [localError, setLocalError] = useState('');
  const { run, pending, error } = useAction();
  const save = (period: { opensAt: string | null; closesAt: string | null }) =>
    target.departmentId === null
      ? buddycomApi.setGlobalPeriod(period)
      : buddycomApi.setDeptPeriod(target.departmentId, period);

  function submit(e: React.FormEvent) {
    e.preventDefault();
    if (!opens || !closes) return setLocalError(T.startEndRequired);
    if (closes <= opens) return setLocalError(T.endAfterStart);
    setLocalError('');
    void run(() => save({ opensAt: fromLocal(opens), closesAt: fromLocal(closes) }), {
      success: T.savedPeriodToast,
      onSuccess: onDone,
    });
  }

  return (
    <form className="space-y-4" onSubmit={submit}>
      <div className="grid gap-1.5">
        <Label htmlFor="bc-opens">{TEXTS.common.start}</Label>
        <Input
          id="bc-opens"
          type="datetime-local"
          value={opens}
          onChange={(e) => setOpens(e.target.value)}
        />
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor="bc-closes">{T.phaseClosed}</Label>
        <Input
          id="bc-closes"
          type="datetime-local"
          value={closes}
          onChange={(e) => setCloses(e.target.value)}
        />
      </div>
      {(localError || error) && <ErrorAlert>{localError || error}</ErrorAlert>}
      <div className="flex flex-col gap-2 sm:flex-row-reverse">
        <Button type="submit" disabled={pending} className="h-11 sm:h-9">
          {TEXTS.common.save}
        </Button>
        {target.departmentId !== null && (
          <Button
            type="button"
            variant="outline"
            disabled={pending}
            className="h-11 sm:h-9"
            onClick={() =>
              void run(() => save({ opensAt: null, closesAt: null }), {
                success: T.resetToDefaultToast,
                onSuccess: onDone,
              })
            }
          >
            {T.resetToDefault}
          </Button>
        )}
      </div>
    </form>
  );
}

function PeriodsSection({ periods }: { periods: BuddycomPeriods }) {
  const [target, setTarget] = useState<PeriodTarget | null>(null);
  const { revalidate } = useRevalidator();
  const g = periods.global;
  return (
    <Section id="bc-periods" title={TEXTS.buddycomPeriod.period}>
      <Card>
        <CardContent className="flex items-center justify-between gap-3">
          <div className="min-w-0 space-y-1">
            <p className="flex items-center gap-2 font-medium">
              {T.defaultLabel}
              <Badge variant={PHASE[g.state].variant}>{PHASE[g.state].label}</Badge>
            </p>
            <p className="text-muted-foreground text-sm">{range(g)}</p>
          </div>
          <Button
            variant="outline"
            className="h-11 shrink-0 sm:h-9"
            onClick={() =>
              setTarget({
                departmentId: null,
                name: T.defaultLabel,
                opensAt: g.opensAt,
                closesAt: g.closesAt,
              })
            }
          >
            {TEXTS.common.change}
          </Button>
        </CardContent>
      </Card>
      <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {periods.departments.map((d) => {
          const inherited = d.effective.from === 'global';
          return (
            <li key={d.departmentId}>
              <Card className="h-full">
                <CardContent className="flex items-center justify-between gap-3">
                  <div className="min-w-0 space-y-1">
                    <p className="flex flex-wrap items-center gap-2 font-medium">
                      {d.name}
                      <Badge variant={PHASE[d.effective.state].variant}>
                        {PHASE[d.effective.state].label}
                      </Badge>
                    </p>
                    <p className={cn('text-sm', inherited && 'text-muted-foreground/60')}>
                      {range(d.effective)}
                    </p>
                    <p className="text-muted-foreground text-xs tabular-nums">
                      {TEXTS.buddycomPeriod.viewedCount(d.viewed, d.target)}
                    </p>
                  </div>
                  <Button
                    variant="outline"
                    className="h-11 shrink-0 sm:h-9"
                    onClick={() =>
                      setTarget({
                        departmentId: d.departmentId,
                        name: d.name,
                        opensAt: d.opensAt ?? d.effective.opensAt,
                        closesAt: d.closesAt ?? d.effective.closesAt,
                      })
                    }
                  >
                    {TEXTS.common.change}
                  </Button>
                </CardContent>
              </Card>
            </li>
          );
        })}
      </ul>
      <Dialog open={!!target} onOpenChange={(o) => !o && setTarget(null)}>
        <DialogContent aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle>
              {target?.name}
              {T.distributionPeriodSuffix}
            </DialogTitle>
          </DialogHeader>
          {target && (
            <PeriodForm
              key={target.departmentId ?? 'global'}
              target={target}
              onDone={() => {
                setTarget(null);
                void revalidate();
              }}
            />
          )}
        </DialogContent>
      </Dialog>
    </Section>
  );
}

export function AdminBuddycomPeriods() {
  const { periods } = useLoaderData<AdminBuddycomPeriodsData>();
  return (
    <Page wide>
      <PageHeader title="Buddycom" />
      <BuddycomTabs />
      <PeriodsSection periods={periods} />
    </Page>
  );
}
