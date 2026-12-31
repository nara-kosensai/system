import { useState } from 'react';
import {
  Badge,
  Button,
  Checkbox,
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  IconButton,
  Input,
  Label,
} from '@kosensai/ui';
import { XIcon } from 'lucide-react';
import {
  periodApi,
  scopeApi,
  type Department,
  type Period,
  type Post,
  type ScopeSetting,
  type ScopesData,
  type ScopeType,
} from '../../api';
import { ErrorAlert } from '@/components/Page';
import { fmtDateTime, md, pad } from '@/lib/datetime';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.shiftsetupScope;

const toLocal = (iso: string | null) => {
  if (!iso) return '';
  const d = new Date(iso);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
};
const fromLocal = (v: string) => (v ? new Date(v).toISOString() : null);

type Phase = 'unset' | 'before' | 'open' | 'closed';
const phaseOf = (p: Period): Phase => {
  if (!p.opensAt || !p.closesAt) return 'unset';
  const now = Date.now();
  if (now < Date.parse(p.opensAt)) return 'before';
  return now < Date.parse(p.closesAt) ? 'open' : 'closed';
};
const PHASE_LABEL: Record<Phase, string> = {
  unset: TEXTS.common.unset,
  before: T.phaseBefore,
  open: T.phaseOpen,
  closed: T.phaseClosed,
};
export function PhaseBadge({ period }: { period: Period }) {
  const phase = phaseOf(period);
  return (
    <Badge variant={phase === 'open' ? 'default' : phase === 'unset' ? 'warning' : 'secondary'}>
      {PHASE_LABEL[phase]}
    </Badge>
  );
}

export const periodText = (p: Period) =>
  p.opensAt || p.closesAt
    ? `${fmtDateTime(p.opensAt)} 〜 ${fmtDateTime(p.closesAt)}`
    : TEXTS.common.unset;
/** 対象日を文字で示す。すべての日なら「全日」 */
export const daysText = (eventDays: string[], days: string[]) => {
  const on = eventDays.filter((d) => days.includes(d));
  if (on.length === 0) return TEXTS.common.none;
  return on.length === eventDays.length ? T.allDays : on.map(md).join(T.separatorDot);
};

const samePeriod = (a: Period, b: Period) => a.opensAt === b.opensAt && a.closesAt === b.closesAt;

/**
 * 受付期間と対象日のうち、全体と違うものだけを文字にする（22-FR-51）。違いがなければ null。
 * 持ち場は、部門の設定との違いを見る。
 */
export function scopeDifference(data: ScopesData, type: ScopeType, id: number): string | null {
  const dept = data.departments.find((d) => d.id === id);
  const post = data.posts.find((p) => p.id === id);
  const own = type === 'department' ? dept : post;
  if (!own) return null;
  const parent =
    type === 'department'
      ? { ...data.global, days: data.eventDays }
      : (data.departments.find((d) => d.id === post!.departmentId) ?? {
          ...data.global,
          days: data.eventDays,
        });
  const out = [];
  if (!samePeriod(own, parent)) out.push(periodText(own));
  const days = daysText(data.eventDays, own.days);
  if (days !== daysText(data.eventDays, parent.days)) out.push(T.targetDaysDiff(days));
  return out.length > 0 ? out.join('、') : null;
}

export function departmentTarget(data: ScopesData, d: Department): Target {
  return {
    type: 'department',
    id: d.id,
    name: d.name,
    parent: { label: T.wholeScopeOption, ...data.global, days: data.eventDays },
  };
}
export function postTarget(data: ScopesData, p: Post): Target {
  const dept = data.departments.find((d) => d.id === p.departmentId);
  return {
    type: 'post',
    id: p.id,
    name: p.name,
    parent: {
      label: T.departmentScopeOption,
      opensAt: dept?.opensAt ?? null,
      closesAt: dept?.closesAt ?? null,
      days: dept?.days ?? data.eventDays,
    },
  };
}

export type Target = {
  type: ScopeType;
  id: number;
  name: string;
  /** ひとつ上の設定（個別設定をやめたときに使われる内容） */
  parent: { label: string; opensAt: string | null; closesAt: string | null; days: string[] };
};

export function ScopeDialog({
  target,
  data,
  onClose,
  onSaved,
}: {
  target: Target | null;
  data: ScopesData;
  onClose: () => void;
  onSaved: () => void;
}) {
  return (
    <Dialog open={!!target} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto" aria-describedby={undefined}>
        {target && (
          <ScopeForm
            key={`${target.type}-${target.id}`}
            target={target}
            setting={data.scopes.find((s) => s.type === target.type && s.id === target.id)}
            eventDays={data.eventDays}
            onClose={onClose}
            onSaved={onSaved}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}

function ScopeForm({
  target,
  setting,
  eventDays,
  onClose,
  onSaved,
}: {
  target: Target;
  setting: ScopeSetting | undefined;
  eventDays: string[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const [ownPeriod, setOwnPeriod] = useState(!!(setting?.opensAt || setting?.closesAt));
  const [opens, setOpens] = useState(toLocal(setting?.opensAt ?? target.parent.opensAt));
  const [closes, setCloses] = useState(toLocal(setting?.closesAt ?? target.parent.closesAt));
  const [ownDays, setOwnDays] = useState(!!setting?.days);
  const [days, setDays] = useState<string[]>(setting?.days ?? target.parent.days);
  const [localError, setLocalError] = useState('');
  const { run, pending, error } = useAction();

  function submit(e: React.FormEvent) {
    e.preventDefault();
    if (ownPeriod && (!opens || !closes)) return setLocalError(T.startDeadlineRequired);
    if (ownPeriod && closes <= opens) return setLocalError(T.deadlineAfterStart);
    if (ownDays && days.length === 0) return setLocalError(T.selectDayRequired);
    setLocalError('');
    void run(
      () =>
        scopeApi.set(target.type, target.id, {
          opensAt: ownPeriod ? fromLocal(opens) : null,
          closesAt: ownPeriod ? fromLocal(closes) : null,
          days: ownDays ? days : null,
        }),
      { success: T.scopeSavedToast, onSuccess: onSaved },
    );
  }

  const toggleDay = (d: string, on: boolean) =>
    setDays(on ? [...days, d].sort() : days.filter((x) => x !== d));

  return (
    <form className="space-y-5" onSubmit={submit}>
      <DialogHeader>
        <DialogTitle>{T.receptionDialogTitle(target.name)}</DialogTitle>
      </DialogHeader>

      <fieldset className="space-y-2">
        <legend className="mb-1 text-sm font-medium">{T.receptionPeriodLegend}</legend>
        <div className="grid grid-cols-2 gap-2">
          <Button
            type="button"
            variant={ownPeriod ? 'outline' : 'default'}
            onClick={() => setOwnPeriod(false)}
          >
            {T.sameAsLabel(target.parent.label)}
          </Button>
          <Button
            type="button"
            variant={ownPeriod ? 'default' : 'outline'}
            onClick={() => setOwnPeriod(true)}
          >
            {T.individualOption}
          </Button>
        </div>
        {ownPeriod ? (
          <PeriodFields opens={opens} closes={closes} setOpens={setOpens} setCloses={setCloses} />
        ) : (
          <p className="text-muted-foreground text-sm">{periodText(target.parent)}</p>
        )}
      </fieldset>

      <fieldset className="space-y-2">
        <legend className="mb-1 text-sm font-medium">{T.targetDaysLegend}</legend>
        <div className="grid grid-cols-2 gap-2">
          <Button
            type="button"
            variant={ownDays ? 'outline' : 'default'}
            onClick={() => setOwnDays(false)}
          >
            {T.sameAsLabel(target.parent.label)}
          </Button>
          <Button
            type="button"
            variant={ownDays ? 'default' : 'outline'}
            onClick={() => setOwnDays(true)}
          >
            {TEXTS.shiftSetup.chooseDay}
          </Button>
        </div>
        {ownDays ? (
          <ul className="flex flex-wrap gap-x-5">
            {eventDays.map((d) => (
              <li key={d}>
                <Label className="min-h-11 font-normal">
                  <Checkbox
                    checked={days.includes(d)}
                    onCheckedChange={(v) => toggleDay(d, v === true)}
                  />
                  {md(d)}
                </Label>
              </li>
            ))}
          </ul>
        ) : (
          <p className="text-muted-foreground text-sm">{daysText(eventDays, target.parent.days)}</p>
        )}
      </fieldset>

      {(localError || error) && <ErrorAlert>{localError || error}</ErrorAlert>}
      <Footer onClose={onClose} disabled={pending} />
    </form>
  );
}

function PeriodFields({
  opens,
  closes,
  setOpens,
  setCloses,
}: {
  opens: string;
  closes: string;
  setOpens: (v: string) => void;
  setCloses: (v: string) => void;
}) {
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      <div className="grid gap-1.5">
        <Label htmlFor="sc-opens">{TEXTS.common.start}</Label>
        <Input
          id="sc-opens"
          type="datetime-local"
          value={opens}
          onChange={(e) => setOpens(e.target.value)}
        />
      </div>
      <div className="grid gap-1.5">
        <Label htmlFor="sc-closes">{T.deadlineLabel}</Label>
        <Input
          id="sc-closes"
          type="datetime-local"
          value={closes}
          onChange={(e) => setCloses(e.target.value)}
        />
      </div>
    </div>
  );
}

function Footer({ onClose, disabled }: { onClose: () => void; disabled: boolean }) {
  return (
    <div className="flex justify-end gap-2">
      <Button type="button" variant="outline" onClick={onClose}>
        {T.cancelButton}
      </Button>
      <Button type="submit" disabled={disabled}>
        {TEXTS.common.save}
      </Button>
    </div>
  );
}

/** 全体の受付期間 */
export function PeriodForm({
  period,
  onClose,
  onSaved,
}: {
  period: Period;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [opens, setOpens] = useState(toLocal(period.opensAt));
  const [closes, setCloses] = useState(toLocal(period.closesAt));
  const [localError, setLocalError] = useState('');
  const { run, pending, error } = useAction();
  return (
    <form
      className="space-y-5"
      onSubmit={(e) => {
        e.preventDefault();
        if (opens && closes && closes <= opens) return setLocalError(T.deadlineAfterStart);
        setLocalError('');
        void run(() => periodApi.put({ opensAt: fromLocal(opens), closesAt: fromLocal(closes) }), {
          success: T.periodSavedToast,
          onSuccess: onSaved,
        });
      }}
    >
      <PeriodFields opens={opens} closes={closes} setOpens={setOpens} setCloses={setCloses} />
      {(localError || error) && <ErrorAlert>{localError || error}</ErrorAlert>}
      <Footer onClose={onClose} disabled={pending} />
    </form>
  );
}

/** イベントの日程（調整の対象にできる日） */
export function EventDaysForm({
  days,
  onClose,
  onSaved,
}: {
  days: string[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const [list, setList] = useState(days);
  const [pick, setPick] = useState('');
  const { run, pending, error } = useAction();
  return (
    <form
      className="space-y-5"
      onSubmit={(e) => {
        e.preventDefault();
        void run(() => scopeApi.setEventDays(list), {
          success: T.eventDaysSavedToast,
          onSuccess: onSaved,
        });
      }}
    >
      <ul className="flex flex-wrap gap-2">
        {list.map((d) => (
          <li key={d} className="flex items-center rounded-md border pl-3 text-sm">
            {md(d)}
            <IconButton
              type="button"
              variant="ghost"
              aria-label={T.removeDayAria(md(d))}
              disabled={list.length <= 1}
              onClick={() => setList(list.filter((x) => x !== d))}
            >
              <XIcon aria-hidden />
            </IconButton>
          </li>
        ))}
      </ul>
      <div className="flex gap-2">
        <Input
          type="date"
          aria-label={TEXTS.shiftSetup.addDays}
          value={pick}
          onChange={(e) => setPick(e.target.value)}
        />
        <Button
          type="button"
          variant="outline"
          disabled={!pick || list.includes(pick)}
          onClick={() => {
            setList([...list, pick].sort());
            setPick('');
          }}
        >
          {TEXTS.common.add}
        </Button>
      </div>
      {error && <ErrorAlert>{error}</ErrorAlert>}
      <Footer onClose={onClose} disabled={pending || list.length === 0} />
    </form>
  );
}
