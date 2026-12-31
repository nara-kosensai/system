import { useEffect, useRef, useState } from 'react';
import { LoaderCircle } from 'lucide-react';
import { useLoaderData, useLocation, useNavigate, useRevalidator } from 'react-router';
import {
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Input,
  Label,
  toast,
} from '@kosensai/ui';
import { toBase64 } from '@/components/forms/FileField';
import { uploadAttachment } from '@/lib/attachmentUpload';
import { submissionApi } from '@/lib/submissions';
import { TEXTS } from '@/lib/texts';
import { ErrorAlert, Page, PageHeader } from '@/components/Page';
import { PdfPreview } from '@/components/PdfPreview';
import { ReceiptDeleteButton } from '@/components/ReceiptDeleteButton';
import {
  receiptApi,
  yen,
  type AccountingBudget,
  type AccountingMe,
  type AccountingReceipt,
  type AccountingSource,
} from '@/lib/accounting';
import { personApi } from '@/lib/adminPeople';
import { ProblemError } from '@/lib/auth';
import type { PersonHit } from '@/lib/documentsAdmin';
import type { FiscalYearRef } from '@/lib/reviews';
import { useAction } from '@/lib/useAction';

const T = TEXTS.accounting;
type Kind = 'item' | 'shipping' | 'discount' | 'point' | 'tax';
type DocKind = 'receipt' | 'invoice' | 'other';

type Line = { kind: Kind; name: string; qty: string; unit: string; amount: string };
const blankLine = (kind: Kind = 'item'): Line => ({
  kind,
  name: '',
  qty: '',
  unit: '',
  amount: '',
});
const selectClass = 'border-input bg-background h-9 w-full rounded-md border px-3 text-sm';
// 明細の1行: スマホは品名を1行、数量・単価・金額を次の1行（×は右端）。PC は1行に並べる
const LINE_GRID =
  'flex flex-wrap items-center gap-2 md:grid md:grid-cols-[minmax(0,1fr)_5rem_7rem_7rem_auto]';
const CELL = 'min-w-0 flex-1 md:flex-none';

/** 読み取りの失敗を、次にすることが分かる文にする */
function readError(e: unknown): Error {
  if (e instanceof ProblemError) {
    if (e.problem === 'receipt-reader-unavailable') return new Error(T.receiptReadUnavailable);
    if (e.problem === 'receipt-read-invalid') return new Error(T.receiptReadFailed);
  }
  return e instanceof Error ? e : new Error(T.receiptReadFailed);
}

/** 保存する。開いている間に（別の画面などで）提出されていたら、直せない理由を出す */
const update: typeof receiptApi.update = (fy, id, body) =>
  receiptApi.update(fy, id, body).catch((e: unknown) => {
    throw e instanceof ProblemError && e.problem === 'receipt-not-editable'
      ? new Error(T.receiptEditSubmitted)
      : e;
  });

export type AccountingReceiptEditData = {
  fiscalYear: FiscalYearRef;
  receipt: AccountingReceipt;
  budget: AccountingBudget;
  access: AccountingMe;
};

/**
 * 読み取りの確認: 領収書の中身を入れて、確かめたら提出する。
 * 下書きと差し戻しだけ直せる。提出すると確認待ちになり、ここでは変えられない。
 */
export function AccountingReceiptEdit() {
  const { fiscalYear, receipt, budget, access } = useLoaderData<AccountingReceiptEditData>();
  const { revalidate } = useRevalidator();
  const navigate = useNavigate();
  const { run, pending, error } = useAction();
  const locked = receipt.status === 'submitted' || receipt.status === 'confirmed';
  const location = useLocation();
  const readWithAI =
    (location.state as { readWithAI?: boolean } | null)?.readWithAI === true && !locked;
  // 自動で読み取るときは、最初の表示から読み取り中にする（空欄の不足を一瞬でも出さない）
  const [reading, setReading] = useState(readWithAI);
  const [readFailed, setReadFailed] = useState('');
  // 読み取り中は、入れても結果で上書きされるので、入力を止める
  const frozen = locked || reading;

  const [payee, setPayee] = useState(receipt.payee ?? '');
  const [addressee, setAddressee] = useState(receipt.addressee ?? '');
  const [docKind, setDocKind] = useState<DocKind>((receipt.documentKind as DocKind) ?? 'receipt');
  const [purchasedOn, setPurchasedOn] = useState(receipt.purchasedOn ?? '');
  const [total, setTotal] = useState(receipt.amountYen ? String(receipt.amountYen) : '');
  const [lines, setLines] = useState<Line[]>(
    (receipt.lines ?? []).length > 0
      ? (receipt.lines ?? []).map((l) => ({
          kind: l.kind,
          name: l.name,
          qty: l.quantity ?? '',
          unit: l.unitPriceYen != null ? String(l.unitPriceYen) : '',
          amount: String(l.amountYen),
        }))
      : [blankLine()],
  );
  const [source, setSource] = useState<AccountingSource>(receipt.source);
  const [deptId, setDeptId] = useState(receipt.deptId);
  const [payer, setPayer] = useState<{ id: string; name: string }>({
    id: receipt.payerPersonId,
    name: receipt.payerName,
  });
  const [changingPayer, setChangingPayer] = useState(false);
  const [q, setQ] = useState('');
  const [hits, setHits] = useState<PersonHit[] | null>(null);
  const [pdfOpen, setPdfOpen] = useState(false);

  const totalNum = Number(total) || 0;
  const linesSum = lines.reduce((n, l) => n + (Number(l.amount) || 0), 0);
  const diff = totalNum - linesSum;
  const depts = budget.sources.find((s) => s.source === source)?.departments ?? [];
  const dept = depts.find((d) => d.deptId === deptId);

  const setLine = (i: number, patch: Partial<Line>) =>
    setLines((ls) =>
      ls.map((l, j) => {
        if (j !== i) return l;
        const next = { ...l, ...patch };
        if (next.kind === 'item' && (patch.qty !== undefined || patch.unit !== undefined)) {
          const qn = Number(next.qty);
          const u = Number(next.unit);
          next.amount =
            next.qty && next.unit && qn > 0 && Number.isInteger(u)
              ? String(Math.round(qn * u))
              : '';
        }
        return next;
      }),
    );

  // 読み取った候補で入力欄を埋める
  const fill = (res: Awaited<ReturnType<typeof receiptApi.read>>) => {
    setPayee(res.payee);
    setPurchasedOn(res.purchasedOn ?? '');
    setTotal(String(res.amountYen));
    setLines(
      res.lines.map((l) => ({
        kind: l.kind as Kind,
        name: l.name,
        qty: l.quantity ?? '',
        unit: l.unitPriceYen != null ? String(l.unitPriceYen) : '',
        amount: String(l.amountYen),
      })),
    );
    toast.success(T.receiptReadDone);
  };

  // PDF を読み取り、候補で入力欄を埋める（保存はしない。人が確かめてから保存する）
  // 失敗は、読み取り中の表示と同じ所（入力欄の上）に出す
  const read = () => {
    setReading(true);
    setReadFailed('');
    void run(() =>
      receiptApi
        .read(fiscalYear.id, receipt.id)
        .then(fill, (e: unknown) => setReadFailed(readError(e).message)),
    ).finally(() => setReading(false));
  };

  // 登録の画面で「AI で読み取る」を押して来たときは、開いたらすぐ読み取る（1回だけ。開き直しでは読まない）
  const autoRead = useRef(false);
  useEffect(() => {
    if (!readWithAI || autoRead.current) return;
    autoRead.current = true;
    void navigate(`${location.pathname}${location.search}`, { replace: true, state: null });
    read();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- 開いたときに1回だけ
  }, [readWithAI]);

  const body = () => ({
    fiscalYearId: fiscalYear.id,
    source,
    deptId,
    payerPersonId: payer.id,
    payee: payee.trim(),
    addressee: addressee.trim(),
    documentKind: docKind,
    purchasedOn: purchasedOn || null,
    paymentKind: receipt.paymentKind,
    amountYen: totalNum,
    originalKind: receipt.originalKind,
    paperReceived: receipt.paperReceived,
    fileId: receipt.fileId,
    lines: lines.map((l, i) => ({
      seq: i + 1,
      kind: l.kind,
      name: l.name.trim(),
      ...(l.kind === 'item' ? { quantity: l.qty, unitPriceYen: Number(l.unit) } : {}),
      amountYen: Number(l.amount),
    })),
  });

  const save = () =>
    void run(() => update(fiscalYear.id, receipt.id, body()), {
      success: T.receiptSaved,
      onSuccess: () => {
        void revalidate();
      },
    });

  // PDF のない下書きに、PDF を付けて保存する（登録した本人だけ）
  const attachPdf = (file: File) =>
    void run(
      async () => {
        const f = await uploadAttachment(file, submissionApi, toBase64);
        return update(fiscalYear.id, receipt.id, { ...body(), fileId: f.id });
      },
      {
        success: T.receiptPdfAttached,
        onSuccess: () => {
          void revalidate();
        },
      },
    );

  // 提出: 保存してから提出する。必要な項目がそろっていて、二重登録がなければ確認待ちになる
  const submit = () =>
    void run(
      async () => {
        await update(fiscalYear.id, receipt.id, body());
        return receiptApi.submit(fiscalYear.id, receipt.id);
      },
      {
        onSuccess: () => {
          toast.success(T.receiptSubmitDone);
          void revalidate();
          void navigate(`/accounting/receipts/${receipt.id}`);
        },
      },
    );

  const search = () =>
    void run(async () => {
      setHits(await personApi.search(q.trim()));
    });

  // 直す項目（提出の条件と同じ）
  const problems: string[] = [];
  if (payee.trim() === '') problems.push(T.receiptPayeeMissing);
  if (purchasedOn === '') problems.push(T.receiptDateMissing);
  if (totalNum <= 0) problems.push(T.receiptTotalMissing);
  if (lines.length === 0) problems.push(T.receiptLinesMissing);
  if (lines.length > 0 && diff !== 0)
    problems.push(T.receiptSumMismatch(yen(linesSum), yen(totalNum)));
  if (deptId === '') problems.push(T.receiptDeptMissing);
  if (!receipt.fileId) problems.push(T.receiptPdfNone);
  const canSubmit = !pending && problems.length === 0;

  const actionButtons = (
    <div className="flex flex-wrap gap-2">
      <ReceiptDeleteButton
        fiscalYearId={fiscalYear.id}
        receipt={receipt}
        run={run}
        pending={pending}
      />
      <Button variant="outline" disabled={pending || !receipt.fileId} onClick={read}>
        {reading ? T.receiptReading : T.receiptRead}
      </Button>
      <Button variant="outline" disabled={pending} onClick={save}>
        {T.receiptSaveDraft}
      </Button>
      <Button disabled={!canSubmit} onClick={submit}>
        {T.receiptSubmitAction}
      </Button>
    </div>
  );

  return (
    <Page width="wide">
      <button
        type="button"
        className="text-muted-foreground hover:text-foreground mb-2 text-sm"
        onClick={() => void navigate('/accounting/receipts')}
      >
        {T.receiptBackToDraft}
      </button>
      <PageHeader
        title={T.receiptReadConfirmTitle}
        intro={locked ? T.receiptSubmittedLocked : T.receiptReadConfirmIntro}
        actions={locked ? undefined : <div className="hidden md:block">{actionButtons}</div>}
      />
      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)] lg:items-start">
        <Card>
          <CardHeader>
            <CardTitle>{T.receiptCardPdf}</CardTitle>
          </CardHeader>
          <CardContent>
            {receipt.fileId ? (
              <>
                <PdfPreview
                  key={receipt.fileId}
                  title={T.receiptCardPdf}
                  src={receiptApi.pdfUrl(fiscalYear.id, receipt.id)}
                  className={`${pdfOpen ? 'h-[75vh]' : 'h-48'} md:h-[75vh]`}
                />
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="md:hidden"
                  onClick={() => setPdfOpen((v) => !v)}
                >
                  {pdfOpen ? T.receiptPdfClose : T.receiptPdfOpen}
                </Button>
              </>
            ) : (
              <div className="grid gap-2">
                <p className="text-muted-foreground text-sm">{T.receiptPdfNone}</p>
                {!locked && (
                  <Label className="grid gap-1 text-sm">
                    {T.receiptPdfAttach}
                    <Input
                      type="file"
                      accept="application/pdf"
                      disabled={pending}
                      onChange={(e) => {
                        const f = e.currentTarget.files?.[0];
                        if (f) attachPdf(f);
                      }}
                    />
                  </Label>
                )}
              </div>
            )}
          </CardContent>
        </Card>
        <div className="grid gap-6">
          {reading && (
            <div
              role="status"
              className="border-primary bg-primary/5 flex items-center gap-3 rounded-lg border p-4"
            >
              <LoaderCircle aria-hidden className="text-primary size-6 shrink-0 animate-spin" />
              <div className="grid gap-0.5">
                <p className="font-medium">{T.receiptReading}</p>
                <p className="text-muted-foreground text-sm">{T.receiptReadingNote}</p>
              </div>
            </div>
          )}
          {readFailed && <ErrorAlert>{readFailed}</ErrorAlert>}
          {!frozen && problems.length > 0 && (
            <div
              role="alert"
              className="grid gap-1 rounded-lg border border-amber-300 bg-amber-50 p-4 text-sm text-amber-900"
            >
              <p className="font-medium">{T.receiptProblemsTitle(problems.length)}</p>
              {problems.map((m) => (
                <p key={m}>{m}</p>
              ))}
            </div>
          )}
          <Card>
            <CardHeader>
              <CardTitle>{T.receiptCardBasic}</CardTitle>
            </CardHeader>
            <CardContent className="grid gap-4">
              <div className="grid gap-4 sm:grid-cols-3">
                <div className="grid gap-1.5">
                  <Label htmlFor="re-payee">{T.receiptPayee}</Label>
                  <Input
                    id="re-payee"
                    value={payee}
                    disabled={frozen}
                    onChange={(e) => setPayee(e.target.value)}
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="re-date">{T.receiptPurchasedOn}</Label>
                  <Input
                    id="re-date"
                    type="date"
                    value={purchasedOn}
                    disabled={frozen}
                    onChange={(e) => setPurchasedOn(e.target.value)}
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="re-total">{T.receiptAmount}</Label>
                  <Input
                    id="re-total"
                    inputMode="numeric"
                    value={total}
                    disabled={frozen}
                    onChange={(e) => setTotal(e.target.value.replace(/[^0-9]/g, ''))}
                  />
                </div>
              </div>
              <div className="grid gap-4 sm:grid-cols-2">
                <div className="grid gap-1.5">
                  <Label htmlFor="re-addressee">{T.receiptAddressee}</Label>
                  <Input
                    id="re-addressee"
                    value={addressee}
                    disabled={frozen}
                    onChange={(e) => setAddressee(e.target.value)}
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="re-doc-kind">{T.receiptDocumentKind}</Label>
                  <select
                    id="re-doc-kind"
                    className={selectClass}
                    value={docKind}
                    disabled={frozen}
                    onChange={(e) => setDocKind(e.target.value as DocKind)}
                  >
                    {(Object.keys(T.receiptDocKinds) as DocKind[]).map((k) => (
                      <option key={k} value={k}>
                        {T.receiptDocKinds[k]}
                      </option>
                    ))}
                  </select>
                </div>
              </div>
            </CardContent>
          </Card>
          <Card>
            <CardHeader>
              <CardTitle>{T.receiptCardLines}</CardTitle>
            </CardHeader>
            <CardContent className="grid gap-3">
              <div className={`${LINE_GRID} hidden text-muted-foreground text-xs md:grid`}>
                <span>{T.receiptHeadName}</span>
                <span>{T.receiptHeadQty}</span>
                <span>{T.receiptHeadUnit}</span>
                <span>{T.receiptHeadAmount}</span>
                <span />
              </div>
              {lines.map((l, i) => (
                <div key={i} className={LINE_GRID}>
                  <div className="basis-full min-w-0 md:basis-auto">
                    <Input
                      aria-label={T.receiptLineName}
                      placeholder={T.receiptLineName}
                      value={l.name}
                      disabled={frozen}
                      onChange={(e) => setLine(i, { name: e.target.value })}
                    />
                  </div>
                  {l.kind === 'item' ? (
                    <>
                      <div className={CELL}>
                        <Input
                          aria-label={T.receiptLineQty}
                          inputMode="decimal"
                          value={l.qty}
                          disabled={frozen}
                          onChange={(e) => setLine(i, { qty: e.target.value })}
                        />
                      </div>
                      <div className={CELL}>
                        <Input
                          aria-label={T.receiptLineUnit}
                          inputMode="numeric"
                          value={l.unit}
                          disabled={frozen}
                          onChange={(e) =>
                            setLine(i, { unit: e.target.value.replace(/[^0-9]/g, '') })
                          }
                        />
                      </div>
                    </>
                  ) : (
                    <>
                      <span className={`${CELL} text-muted-foreground text-sm`}>
                        {T.receiptLineKinds[l.kind]}
                      </span>
                      <span className="hidden md:block" />
                    </>
                  )}
                  <div className={CELL}>
                    <Input
                      aria-label={T.receiptLineAmount}
                      inputMode="numeric"
                      value={l.amount}
                      disabled={frozen}
                      onChange={(e) =>
                        setLine(i, { amount: e.target.value.replace(/[^0-9-]/g, '') })
                      }
                    />
                  </div>
                  {!frozen && (
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      aria-label={T.receiptLineRemove}
                      disabled={lines.length === 1}
                      onClick={() => setLines((ls) => ls.filter((_, j) => j !== i))}
                    >
                      ×
                    </Button>
                  )}
                </div>
              ))}
              {!frozen && (
                <div className="flex flex-wrap gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => setLines((ls) => [...ls, blankLine('shipping')])}
                  >
                    {T.receiptAddShipping}
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => setLines((ls) => [...ls, blankLine()])}
                  >
                    {T.receiptLineAdd}
                  </Button>
                </div>
              )}
              <dl className="grid grid-cols-[1fr_auto] gap-y-1 border-t pt-3 text-sm">
                <dt>{T.receiptLinesSum}</dt>
                <dd>{T.receiptAmountValue(yen(linesSum))}</dd>
                <dt>{T.receiptTotalOfReceipt}</dt>
                <dd>{T.receiptAmountValue(yen(totalNum))}</dd>
                <dt className="font-medium">{T.receiptDiff}</dt>
                <dd className={`font-medium ${diff === 0 ? '' : 'text-destructive'}`}>
                  {T.receiptAmountValue(yen(diff))}
                </dd>
              </dl>
            </CardContent>
          </Card>
          <Card>
            <CardHeader>
              <CardTitle>{T.receiptCardSource}</CardTitle>
            </CardHeader>
            <CardContent className="grid gap-4">
              <div className="grid gap-2">
                <span className="text-sm font-medium">{T.receiptPayer}</span>
                <div className="flex items-center gap-3 text-sm">
                  <span>{payer.name}</span>
                  {!frozen && (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      onClick={() => setChangingPayer((v) => !v)}
                    >
                      {T.receiptChangePayer}
                    </Button>
                  )}
                </div>
                {changingPayer && (
                  <div className="grid gap-2">
                    <div className="flex gap-2">
                      <input
                        className={selectClass}
                        value={q}
                        onChange={(e) => setQ(e.target.value)}
                        placeholder={T.receiptPayerSearch}
                        aria-label={T.receiptPayerSearch}
                      />
                      <Button
                        type="button"
                        variant="outline"
                        disabled={pending || q.trim() === ''}
                        onClick={search}
                      >
                        {T.receiptPayerSearch}
                      </Button>
                    </div>
                    {hits && (
                      <ul className="divide-y rounded-lg border">
                        {hits.map((h) => (
                          <li
                            key={h.id}
                            className="flex items-center justify-between gap-3 px-3 py-2"
                          >
                            <span className="min-w-0 text-sm">{h.displayName}</span>
                            <Button
                              size="sm"
                              type="button"
                              variant="outline"
                              onClick={() => {
                                setPayer({ id: h.id, name: h.displayName });
                                setHits(null);
                                setChangingPayer(false);
                              }}
                            >
                              {T.receiptPayer}
                            </Button>
                          </li>
                        ))}
                      </ul>
                    )}
                  </div>
                )}
              </div>
              <div className="grid gap-2 sm:grid-cols-2">
                <div className="grid gap-1.5">
                  <Label htmlFor="re-source">{T.receiptSource}</Label>
                  <select
                    id="re-source"
                    className={selectClass}
                    value={source}
                    disabled={frozen}
                    onChange={(e) => {
                      setSource(e.target.value);
                      setDeptId('');
                    }}
                  >
                    {access.sources.map((s) => (
                      <option key={s.source} value={s.source}>
                        {s.name}
                      </option>
                    ))}
                  </select>
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="re-dept">{T.receiptDept}</Label>
                  <select
                    id="re-dept"
                    className={selectClass}
                    value={deptId}
                    disabled={frozen}
                    onChange={(e) => setDeptId(e.target.value)}
                  >
                    <option value="">{T.receiptDeptPick}</option>
                    {depts.map((d) => (
                      <option key={d.deptId} value={d.deptId}>
                        {d.deptName}
                      </option>
                    ))}
                  </select>
                </div>
              </div>
              {dept && (
                <p className="text-muted-foreground text-sm">
                  {T.receiptRemainingLine(dept.deptName, yen(dept.remainingYen))}
                </p>
              )}
              <p className="text-muted-foreground text-xs">
                {locked ? T.receiptSubmittedLocked : T.receiptRelatedDept}
              </p>
            </CardContent>
          </Card>
          {error && <ErrorAlert>{error}</ErrorAlert>}
        </div>
      </div>
      {!locked && (
        <div className="bg-background sticky bottom-0 -mx-4 mt-6 border-t p-3 md:hidden">
          {actionButtons}
        </div>
      )}
    </Page>
  );
}
