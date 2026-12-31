import { Input, Label } from '@kosensai/ui';
import { TEXTS } from '@/lib/texts';
import { yen, type AccountingSubmissionCandidate } from '@/lib/accounting';

const T = TEXTS.accounting;

/** 提出に入れる領収書を選ぶ一覧。選べないものは理由を出す。current は、いま提出に入っているもの（編集のとき） */
export function AccountingReceiptPicker({
  candidates,
  picked,
  current,
  onToggle,
  disabled,
}: {
  candidates: AccountingSubmissionCandidate[];
  picked: string[];
  current?: string[];
  onToggle: (id: string) => void;
  disabled?: boolean;
}) {
  if (candidates.length === 0) return <p className="text-muted-foreground text-sm">{T.subEmptyCandidates}</p>;
  const inCurrent = new Set(current ?? []);
  return (
    <ul className="divide-y rounded-md border">
      {candidates.map((c) => {
        const selectable = c.eligible || inCurrent.has(c.id);
        return (
          <li key={c.id} className="flex items-center gap-3 px-3 py-2 text-sm">
            <input
              type="checkbox"
              aria-label={c.payee}
              className="size-4 shrink-0"
              disabled={disabled || !selectable}
              checked={picked.includes(c.id)}
              onChange={() => onToggle(c.id)}
            />
            <div className="min-w-0 flex-1">
              <div className="truncate font-medium">{c.payee}</div>
              <div className="text-muted-foreground text-xs">
                {c.receiptNo ? `No.${c.receiptNo} ・ ` : ''}{c.payerName}{c.purchasedOn ? ` ・ ${c.purchasedOn}` : ''}
              </div>
            </div>
            <div className="shrink-0 text-right">
              <div>{T.subYen(yen(c.amount))}</div>
              {!selectable && <div className="text-muted-foreground text-xs">{c.reason}</div>}
            </div>
          </li>
        );
      })}
    </ul>
  );
}

/** 振込日の入力（空なら未定） */
export function PayOnField({ id, value, onChange }: { id: string; value: string; onChange: (v: string) => void }) {
  return (
    <div className="grid gap-2 sm:max-w-xs">
      <Label htmlFor={id}>{T.subPayOn}</Label>
      <Input id={id} type="date" value={value} onChange={(e) => onChange(e.target.value)} />
    </div>
  );
}

/** 振込日の 14 日前（提出の期限）。振込日がなければ空 */
export function dueOf(payOn: string): string {
  if (!payOn) return '';
  const d = new Date(`${payOn}T00:00:00Z`);
  d.setUTCDate(d.getUTCDate() - 14);
  return d.toISOString().slice(0, 10);
}
