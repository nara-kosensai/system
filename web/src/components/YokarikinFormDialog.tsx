import { useState, type FormEvent } from 'react';
import { Button, Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, Input, Label } from '@kosensai/ui';
import { TEXTS } from '@/lib/texts';
import { yokarikinApi } from '@/lib/accounting';

const T = TEXTS.accounting;

export type YokarikinFormKind = 'transfer' | 'cashfund' | 'invoice';

type Props = {
  kind: YokarikinFormKind;
  fiscalYearId: string;
  /** 様式2 の部署と、受け取った額（内訳の合計と合わせる） */
  deptId?: string;
  receivedYen?: number;
  open: boolean;
  onOpenChange: (open: boolean) => void;
};

const today = () => new Date().toISOString().slice(0, 10);
const MAX_ITEMS = 5;

/** 出した Excel を、利用者の端末に保存する */
function saveBlob(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

/** 様式1〜3を出す前に、日付・件名・金額・支払先・払い方を確かめて直す。系にある値は最初から入れておく */
export function YokarikinFormDialog({ kind, fiscalYearId, deptId, receivedYen, open, onOpenChange }: Props) {
  const [date, setDate] = useState(today());
  const [count, setCount] = useState('1');
  const [amount, setAmount] = useState(receivedYen ? String(receivedYen) : '');
  const [title, setTitle] = useState('');
  const [billed, setBilled] = useState('');
  const [fee, setFee] = useState('0');
  const [payee, setPayee] = useState('');
  const [byTransfer, setByTransfer] = useState(true);
  const [mode, setMode] = useState<'estimate' | 'settle'>('estimate');
  const [payeeName, setPayeeName] = useState('');
  const [items, setItems] = useState<{ name: string; amount: string }[]>([{ name: T.yfEstimateDefault, amount: receivedYen ? String(receivedYen) : '' }]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const itemSum = items.reduce((sum, it) => sum + (Number(it.amount) || 0), 0);
  const heading = kind === 'transfer' ? T.yfTitleTransfer : kind === 'cashfund' ? T.yfTitleCashFund : T.yfTitleInvoice;

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError('');
    try {
      if (kind === 'transfer') {
        const blob = await yokarikinApi.transfer(fiscalYearId, { date, count: Number(count), amountYen: Number(amount) });
        saveBlob(blob, 'yokarikin-transfer.xlsx');
      } else if (kind === 'invoice') {
        const blob = await yokarikinApi.invoice(fiscalYearId, {
          date,
          title,
          billedYen: Number(billed),
          feeYen: Number(fee),
          payee,
          byTransfer,
        });
        saveBlob(blob, 'yokarikin-invoice.xlsx');
      } else {
        const estimates = mode === 'estimate' ? items.filter((it) => it.name.trim() !== '' || it.amount !== '').map((it) => ({ name: it.name, amountYen: Number(it.amount) })) : [];
        const blob = await yokarikinApi.cashFund(fiscalYearId, deptId ?? '', { mode, date, title, payeeName, estimates });
        saveBlob(blob, mode === 'settle' ? 'yokarikin-cashfund-settle.xlsx' : 'yokarikin-cashfund-estimate.xlsx');
      }
    } catch {
      setError(T.yfFailed);
    } finally {
      setBusy(false);
    }
  }

  const setItem = (i: number, patch: Partial<{ name: string; amount: string }>) =>
    setItems((list) => list.map((it, j) => (j === i ? { ...it, ...patch } : it)));

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{heading}</DialogTitle>
          <DialogDescription>{T.yfIntro}</DialogDescription>
        </DialogHeader>
        <form onSubmit={(e) => void submit(e)} className="grid gap-3">
          <div className="grid gap-1.5">
            <Label htmlFor="yf-date">{T.yfDate}</Label>
            <Input id="yf-date" type="date" value={date} onChange={(e) => setDate(e.target.value)} required />
          </div>

          {kind === 'transfer' && (
            <>
              <div className="grid gap-1.5">
                <Label htmlFor="yf-count">{T.yfCount}</Label>
                <Input id="yf-count" type="number" min={1} max={99} value={count} onChange={(e) => setCount(e.target.value)} required />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="yf-amount">{T.yfAmount}</Label>
                <Input id="yf-amount" type="number" min={1} value={amount} onChange={(e) => setAmount(e.target.value)} required />
              </div>
            </>
          )}

          {kind === 'cashfund' && (
            <>
              <div className="grid gap-1.5">
                <span className="text-sm font-medium">{T.yfMode}</span>
                <div className="grid grid-cols-2 gap-2">
                  <Button type="button" variant={mode === 'estimate' ? 'default' : 'outline'} aria-pressed={mode === 'estimate'} onClick={() => setMode('estimate')}>
                    {T.yfModeEstimate}
                  </Button>
                  <Button type="button" variant={mode === 'settle' ? 'default' : 'outline'} aria-pressed={mode === 'settle'} onClick={() => setMode('settle')}>
                    {T.yfModeSettle}
                  </Button>
                </div>
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="yf-title">{T.yfTitleLabel}</Label>
                <Input id="yf-title" value={title} maxLength={200} onChange={(e) => setTitle(e.target.value)} />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="yf-payee-name">{T.yfPayeeName}</Label>
                <Input id="yf-payee-name" value={payeeName} maxLength={200} onChange={(e) => setPayeeName(e.target.value)} />
              </div>
              {mode === 'settle' ? (
                <p className="text-muted-foreground text-xs">{T.yfSettleNote}</p>
              ) : (
              <div className="grid gap-2">
                <span className="text-sm font-medium">{T.yfEstimates}</span>
                {items.map((it, i) => (
                  <div key={i} className="grid grid-cols-[1fr_8rem] gap-2">
                    <Input aria-label={T.yfEstimateName} value={it.name} maxLength={200} onChange={(e) => setItem(i, { name: e.target.value })} />
                    <Input aria-label={T.yfEstimateAmount} type="number" min={1} value={it.amount} onChange={(e) => setItem(i, { amount: e.target.value })} />
                  </div>
                ))}
                {items.length < MAX_ITEMS && (
                  <Button type="button" variant="outline" size="sm" className="justify-self-start" onClick={() => setItems((list) => [...list, { name: '', amount: '' }])}>
                    {T.yfAddRow}
                  </Button>
                )}
                <p className="text-muted-foreground text-xs">{T.yfEstimateSum(itemSum, receivedYen ?? 0)}</p>
              </div>
              )}
            </>
          )}

          {kind === 'invoice' && (
            <>
              <div className="grid gap-1.5">
                <Label htmlFor="yf-title">{T.yfTitleLabel}</Label>
                <Input id="yf-title" value={title} maxLength={200} onChange={(e) => setTitle(e.target.value)} required />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="yf-billed">{T.yfBilled}</Label>
                <Input id="yf-billed" type="number" min={1} value={billed} onChange={(e) => setBilled(e.target.value)} required />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="yf-fee">{T.yfFee}</Label>
                <Input id="yf-fee" type="number" min={0} value={fee} onChange={(e) => setFee(e.target.value)} required />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="yf-payee">{T.yfPayee}</Label>
                <Input id="yf-payee" value={payee} maxLength={200} onChange={(e) => setPayee(e.target.value)} required />
              </div>
              <div className="grid gap-1.5">
                <span className="text-sm font-medium">{T.yfPayMethod}</span>
                <div className="grid grid-cols-2 gap-2">
                  <Button type="button" variant={byTransfer ? 'default' : 'outline'} aria-pressed={byTransfer} onClick={() => setByTransfer(true)}>
                    {T.yfByTransfer}
                  </Button>
                  <Button type="button" variant={byTransfer ? 'outline' : 'default'} aria-pressed={!byTransfer} onClick={() => setByTransfer(false)}>
                    {T.yfCash}
                  </Button>
                </div>
              </div>
            </>
          )}

          {error && <p role="alert" className="text-destructive text-sm">{error}</p>}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              {T.yfClose}
            </Button>
            <Button type="submit" disabled={busy}>
              {T.yfSubmit}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
