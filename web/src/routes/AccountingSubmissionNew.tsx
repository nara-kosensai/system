import { useState } from 'react';
import { useLoaderData, useNavigate, useRevalidator } from 'react-router';
import { Button, Card, CardContent, CardHeader, CardTitle, Input, Label, toast } from '@kosensai/ui';
import { TEXTS } from '@/lib/texts';
import { ErrorAlert, Page, PageHeader } from '@/components/Page';
import { AccountingReceiptPicker, PayOnField } from '@/components/AccountingReceiptPicker';
import { submissionApi, yen, type AccountingSubmissionCandidate } from '@/lib/accounting';
import type { FiscalYearRef } from '@/lib/reviews';
import { useAction } from '@/lib/useAction';

const T = TEXTS.accounting;

export type AccountingSubmissionNewData = { fiscalYear: FiscalYearRef; candidates: AccountingSubmissionCandidate[] };

/** 領収書を選ぶ画面: 選んで、題と振込日を決めて、提出を作る（作成中） */
export function AccountingSubmissionNew() {
  const { fiscalYear, candidates } = useLoaderData<AccountingSubmissionNewData>();
  const navigate = useNavigate();
  const { revalidate } = useRevalidator();
  const { run, pending, error } = useAction();
  const [title, setTitle] = useState('');
  const [payOn, setPayOn] = useState('');
  const [picked, setPicked] = useState<string[]>([]);

  const toggle = (id: string) => setPicked((cur) => (cur.includes(id) ? cur.filter((x) => x !== id) : [...cur, id]));
  const sum = candidates.filter((c) => picked.includes(c.id)).reduce((n, c) => n + c.amount, 0);

  const create = () => {
    if (pending || picked.length === 0) return;
    void run(() => submissionApi.create(fiscalYear.id, { title, payOn, receiptIds: picked }), {
      onSuccess: (res) => {
        toast.success(T.subCreated);
        void revalidate();
        void navigate(`/accounting/submissions/${res.id}`);
      },
    });
  };

  return (
    <Page width="wide">
      <PageHeader title={T.subNew} intro={T.subNewIntro} back={{ to: '/accounting/submissions', label: T.subBack }} />
      {error && <div className="mb-4"><ErrorAlert>{error}</ErrorAlert></div>}
      <Card>
        <CardHeader><CardTitle>{T.subSelectReceipts}</CardTitle></CardHeader>
        <CardContent className="grid gap-4">
          <div className="grid gap-2 sm:max-w-sm">
            <Label htmlFor="sub-title">{T.subTitleLabel}</Label>
            <Input id="sub-title" value={title} maxLength={100} placeholder={T.subTitlePlaceholder} onChange={(e) => setTitle(e.target.value)} />
          </div>
          <PayOnField id="sub-payon" value={payOn} onChange={setPayOn} />
          <AccountingReceiptPicker candidates={candidates} picked={picked} onToggle={toggle} disabled={pending} />
          <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
            <span className="text-muted-foreground text-sm">{T.subPickedCount(picked.length, yen(sum))}</span>
            <Button onClick={create} disabled={pending || picked.length === 0}>{T.subCreate}</Button>
          </div>
        </CardContent>
      </Card>
    </Page>
  );
}
