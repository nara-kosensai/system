import { useState, type FormEvent } from 'react';
import { useLoaderData, useRevalidator } from 'react-router';
import { Button, Input, Label } from '@kosensai/ui';
import { TEXTS } from '@/lib/texts';
import { Empty, ErrorAlert, Page, PageHeader, Section } from '@/components/Page';
import { accountingApi, type AccountingStaffList } from '@/lib/accounting';
import { personApi } from '@/lib/adminPeople';
import type { PersonHit } from '@/lib/documentsAdmin';
import type { FiscalYearRef } from '@/lib/reviews';
import { useAction } from '@/lib/useAction';

const T = TEXTS.accounting;

export type AccountingStaffData = { fiscalYear: FiscalYearRef; staff: AccountingStaffList };

/** 会計の担当を決める画面（管理者だけ）。担当は、予算の全部を見て、動かせる */
export function AccountingStaff() {
  const { fiscalYear, staff } = useLoaderData<AccountingStaffData>();
  const { revalidate } = useRevalidator();
  const { run, pending, error } = useAction();
  const [q, setQ] = useState('');
  const [hits, setHits] = useState<PersonHit[] | null>(null);

  const search = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => {
      setHits(await personApi.search(q.trim()));
    });
  };
  const add = (personId: string) =>
    void run(() => accountingApi.addStaff(fiscalYear.id, personId), {
      success: T.staffAdded,
      onSuccess: () => {
        setHits(null);
        setQ('');
        void revalidate();
      },
    });
  const remove = (personId: string) =>
    void run(() => accountingApi.removeStaff(fiscalYear.id, personId), {
      success: T.staffRemoved,
      onSuccess: () => void revalidate(),
    });

  return (
    <Page width="wide">
      <PageHeader title={T.staffTitle} intro={T.staffIntro} refresh />
      <Section title={T.staffAdd}>
        <form onSubmit={search} className="flex flex-wrap items-end gap-2" aria-label={T.staffPersonLabel}>
          <div className="grid min-w-0 flex-1 gap-1.5">
            <Label htmlFor="staff-q">{T.staffPersonLabel}</Label>
            <Input id="staff-q" value={q} onChange={(e) => setQ(e.target.value)} placeholder={T.staffSearchPlaceholder} />
          </div>
          <Button type="submit" variant="outline" disabled={pending || q.trim() === ''}>
            {T.staffSearch}
          </Button>
        </form>
        {error && <div className="mt-3"><ErrorAlert>{error}</ErrorAlert></div>}
        {hits && (
          <ul className="mt-3 divide-y rounded-lg border">
            {hits.map((h) => (
              <li key={h.id} className="flex items-center justify-between gap-3 px-4 py-3">
                <span className="min-w-0">
                  <span className="font-medium">{h.displayName}</span>
                  <span className="text-muted-foreground ml-2 text-xs break-all">{h.email}</span>
                </span>
                <Button size="sm" disabled={pending} onClick={() => add(h.id)}>
                  {T.staffAdd}
                </Button>
              </li>
            ))}
          </ul>
        )}
      </Section>
      <Section title={T.staffListTitle(fiscalYear.name)}>
        {staff.items.length === 0 ? (
          <Empty>{T.staffEmpty}</Empty>
        ) : (
          <ul className="divide-y rounded-lg border">
            {staff.items.map((p) => (
              <li key={p.personId} className="flex items-center justify-between gap-3 px-4 py-3">
                <span className="font-medium">{p.displayName}</span>
                <Button size="sm" variant="outline" disabled={pending} onClick={() => remove(p.personId)}>
                  {T.staffRemove}
                </Button>
              </li>
            ))}
          </ul>
        )}
      </Section>
    </Page>
  );
}
