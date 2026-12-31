import { useMemo, useState } from 'react';
import { Link, useLoaderData, useRevalidator } from 'react-router';
import { Button, Card, CardContent, CardHeader, CardTitle, Input, Label, toast } from '@kosensai/ui';
import { TEXTS } from '@/lib/texts';
import { ErrorAlert, Page, PageHeader } from '@/components/Page';
import { AccountingReceiptPicker, PayOnField, dueOf } from '@/components/AccountingReceiptPicker';
import { submissionApi, yen, type AccountingSubmissionCandidate, type AccountingSubmissionDetail, type AccountingSubmissionList } from '@/lib/accounting';
import type { FiscalYearRef } from '@/lib/reviews';
import { useAction } from '@/lib/useAction';

const T = TEXTS.accounting;

export type AccountingSubmissionDetailData = {
  fiscalYear: FiscalYearRef;
  detail: AccountingSubmissionDetail;
  candidates: AccountingSubmissionCandidate[];
  list: AccountingSubmissionList;
};

/** 提出の詳細: 立替えた人ごとの金額（領収書番号つき）、書類、振込日と期限。作成中は編集と記録ができる */
export function AccountingSubmissionDetail() {
  const { fiscalYear, detail, candidates, list } = useLoaderData<AccountingSubmissionDetailData>();
  const { revalidate } = useRevalidator();
  const { run, pending, error } = useAction();
  const [editing, setEditing] = useState(false);
  const currentIds = useMemo(() => detail.receipts.map((r) => r.id), [detail.receipts]);
  const [title, setTitle] = useState(detail.title);
  const [payOn, setPayOn] = useState(detail.payOn);
  const [picked, setPicked] = useState<string[]>(currentIds);
  const due = dueOf(detail.payOn);
  const status = detail.recorded ? T.subStatusRecorded : T.subStatusDraft;

  // 立替えた人ごとに、領収書番号をまとめる
  const numbersByPayer = useMemo(() => {
    const m = new Map<string, number[]>();
    for (const r of detail.receipts) {
      const list = m.get(r.payerName) ?? [];
      if (r.receiptNo) list.push(r.receiptNo);
      m.set(r.payerName, list);
    }
    return m;
  }, [detail.receipts]);

  const toggle = (id: string) => setPicked((cur) => (cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id]));

  const save = () => {
    if (pending || picked.length === 0) return;
    void run(() => submissionApi.update(fiscalYear.id, detail.id, { title, payOn, receiptIds: picked }), {
      onSuccess: () => {
        toast.success(T.subSaved);
        setEditing(false);
        void revalidate();
      },
    });
  };

  const record = () => {
    if (pending) return;
    void run(() => submissionApi.record(fiscalYear.id, detail.id), {
      onSuccess: () => {
        toast.success(T.subRecorded);
        void revalidate();
      },
    });
  };

  return (
    <Page width="wide">
      <div className="lg:grid lg:grid-cols-[18rem_minmax(0,1fr)] lg:items-start lg:gap-6">
      {/* PC は左に提出の一覧を並べる（スマホは一覧から詳細へ移る） */}
      <aside className="hidden lg:block">
        <ul className="divide-y overflow-hidden rounded-xl border bg-card">
          {list.items.map((s) => (
            <li key={s.id}>
              <Link
                to={`/accounting/submissions/${s.id}`}
                aria-current={s.id === detail.id ? 'page' : undefined}
                className={`flex items-center justify-between gap-3 px-4 py-3 hover:bg-muted/50 ${s.id === detail.id ? 'bg-muted/60' : ''}`}
              >
                <span className="min-w-0">
                  <span className="block truncate font-medium">{s.title || s.createdOn}</span>
                  <span className="text-muted-foreground block text-xs">{s.payOn ? `${T.subPayOn} ${s.payOn}` : `${T.subPayOn} ${T.subPayOnNone}`}</span>
                </span>
                <span className="shrink-0 text-right text-sm font-medium">{T.subYen(yen(s.amountYen))}</span>
              </Link>
            </li>
          ))}
        </ul>
      </aside>
      <div className="min-w-0">
      <PageHeader
        title={detail.title || detail.createdOn}
        badges={<span className="text-muted-foreground text-sm">{status}</span>}
        intro={T.subSummary(status, detail.receiptCount, yen(detail.amountYen))}
        back={{ to: '/accounting/submissions', label: T.subBack }}
        actions={!detail.recorded && !editing ? <Button variant="outline" onClick={() => setEditing(true)}>{T.subEdit}</Button> : undefined}
      />
      {error && <div className="mb-4"><ErrorAlert>{error}</ErrorAlert></div>}

      {editing && (
        <Card className="mb-6">
          <CardHeader><CardTitle>{T.subEdit}</CardTitle></CardHeader>
          <CardContent className="grid gap-4">
            <div className="grid gap-2 sm:max-w-sm">
              <Label htmlFor="sub-edit-title">{T.subTitleLabel}</Label>
              <Input id="sub-edit-title" value={title} maxLength={100} onChange={(e) => setTitle(e.target.value)} />
            </div>
            <PayOnField id="sub-edit-payon" value={payOn} onChange={setPayOn} />
            <AccountingReceiptPicker candidates={candidates} picked={picked} current={currentIds} onToggle={toggle} disabled={pending} />
            <div className="flex flex-col gap-3 sm:flex-row sm:justify-end">
              <Button variant="outline" onClick={() => { setEditing(false); setPicked(currentIds); setTitle(detail.title); setPayOn(detail.payOn); }}>{T.subCancel}</Button>
              <Button onClick={save} disabled={pending || picked.length === 0}>{T.subSave}</Button>
            </div>
          </CardContent>
        </Card>
      )}

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,22rem)] lg:items-start">
        <Card>
          <CardHeader><CardTitle>{T.subPayees}</CardTitle></CardHeader>
          <CardContent className="grid gap-4">
            <ul className="grid gap-3">
              {detail.payees.map((p) => (
                <li key={p.payerName} className="flex items-start justify-between gap-3 border-b pb-3 last:border-0">
                  <div className="min-w-0">
                    <div className="font-medium">{p.payerName}</div>
                    <div className="text-muted-foreground text-xs">
                      {(numbersByPayer.get(p.payerName) ?? []).length > 0
                        ? T.subNumbers((numbersByPayer.get(p.payerName) ?? []).join('・'))
                        : T.subNoNumber}
                    </div>
                  </div>
                  <div className="shrink-0 font-medium">{T.subYen(yen(p.amountYen))}</div>
                </li>
              ))}
            </ul>
            <div className="flex items-baseline justify-between border-t pt-3">
              <span className="font-medium">{T.subTotal}</span>
              <span className="text-xl font-semibold">{T.subYen(yen(detail.amountYen))}</span>
            </div>
          </CardContent>
        </Card>

        <div className="grid gap-6">
          <Card>
            <CardHeader><CardTitle>{T.subPayDates}</CardTitle></CardHeader>
            <CardContent className="grid gap-2 text-sm">
              <div className="flex justify-between"><span>{T.subPayOn}</span><span>{detail.payOn || T.subPayOnNone}</span></div>
              {due ? (
                <div className="flex justify-between"><span>{T.subDue}</span><span>{due}（{T.subDueHint}）</span></div>
              ) : (
                <p className="text-muted-foreground text-xs">{T.subNoPayOn}</p>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader><CardTitle>{T.subDocs}</CardTitle></CardHeader>
            <CardContent className="grid gap-3">
              <div className="flex items-center justify-between gap-3 rounded-md border px-4 py-3">
                <div>
                  <div className="font-medium">{T.subStatement}</div>
                  <div className="text-muted-foreground text-xs">{T.subStatementNote}</div>
                </div>
                <a className="inline-flex h-8 items-center whitespace-nowrap rounded-md border px-3 text-sm hover:bg-muted/50" href={submissionApi.statementUrl(fiscalYear.id, detail.id)} target="_blank" rel="noopener noreferrer">{T.subOutput}</a>
              </div>
              <div className="flex items-center justify-between gap-3 rounded-md border px-4 py-3">
                <div>
                  <div className="font-medium">{T.subPayeeAmounts}</div>
                  <div className="text-muted-foreground text-xs">{T.subPayeeAmountsNote}</div>
                </div>
                <a className="inline-flex h-8 items-center whitespace-nowrap rounded-md border px-3 text-sm hover:bg-muted/50" href={submissionApi.payeeAmountsUrl(fiscalYear.id, detail.id)} target="_blank" rel="noopener noreferrer">{T.subOutput}</a>
              </div>
              {detail.slipCopy && (
              <div className="flex items-center justify-between gap-3 rounded-md border px-4 py-3">
                  <div>
                    <div className="font-medium">{T.subSlipCopy}</div>
                    <div className="text-muted-foreground text-xs">{T.subSlipCopyNote}</div>
                  </div>
                  <a className="inline-flex h-8 items-center whitespace-nowrap rounded-md border px-3 text-sm hover:bg-muted/50" href={submissionApi.slipCopyUrl(fiscalYear.id, detail.id)} target="_blank" rel="noopener noreferrer">{T.subOutput}</a>
                </div>
              )}
              <div className="flex items-center justify-between gap-3 rounded-md border px-4 py-3">
                <div>
                  <div className="font-medium">{T.subNumberedReceipts}</div>
                  <div className="text-muted-foreground text-xs">{T.subNumberedReceiptsNote}</div>
                </div>
                <a className="inline-flex h-8 items-center whitespace-nowrap rounded-md border px-3 text-sm hover:bg-muted/50" href={submissionApi.numberedReceiptsUrl(fiscalYear.id, detail.id)} target="_blank" rel="noopener noreferrer">{T.subOutput}</a>
              </div>
              {!detail.recorded && (
                <div className="grid gap-2 border-t pt-3">
                  <p className="text-muted-foreground text-xs">{T.subRecordHint}</p>
                  <Button className="w-full" onClick={record} disabled={pending || editing}>{T.subRecord}</Button>
                </div>
              )}
            </CardContent>
          </Card>
        </div>
      </div>
      </div>
      </div>
    </Page>
  );
}
