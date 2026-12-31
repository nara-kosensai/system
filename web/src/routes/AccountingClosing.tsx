import { useState } from 'react';
import { useLoaderData } from 'react-router';
import { TEXTS } from '@/lib/texts';
import { Page, PageHeader } from '@/components/Page';
import { closingApi, yen, type AccountingClosing as ClosingData } from '@/lib/accounting';
import type { FiscalYearRef } from '@/lib/reviews';

const T = TEXTS.accounting;

export type AccountingClosingData = { fiscalYear: FiscalYearRef; closing: ClosingData };

const LINK_BTN = 'inline-flex h-9 flex-1 items-center justify-center whitespace-nowrap rounded-md border px-3 text-sm hover:bg-muted/50 md:flex-none';
const LINK_BTN_DARK = 'inline-flex h-9 flex-1 items-center justify-center whitespace-nowrap rounded-md bg-primary px-3 text-sm text-primary-foreground hover:opacity-90 md:flex-none';

/** 決算: 財源と部署ごとの予算・実績・差。まだ終わっていない会計は注意に出す */
export function AccountingClosing() {
  const { fiscalYear, closing } = useLoaderData<AccountingClosingData>();
  const [tab, setTab] = useState(0);
  const { pending, returned, unsettledPayers } = closing;
  const open = pending + returned + unsettledPayers > 0;
  const src = closing.sources[tab] ?? closing.sources[0];
  const total = closing.sources.reduce(
    (a, s) => ({ budgetYen: a.budgetYen + s.budgetYen, actualYen: a.actualYen + s.actualYen, diffYen: a.diffYen + s.diffYen }),
    { budgetYen: 0, actualYen: 0, diffYen: 0 },
  );

  return (
    <Page width="wide">
      <PageHeader
        title={T.clTitle}
        intro={T.clIntro}
        actions={
          <>
            <a className={LINK_BTN} href={closingApi.spendsUrl(fiscalYear.id)} target="_blank" rel="noopener noreferrer">{T.clExcel}</a>
            <a className={LINK_BTN_DARK} href={closingApi.pdfUrl(fiscalYear.id)} target="_blank" rel="noopener noreferrer">{T.clPdf}</a>
          </>
        }
      />

      {open && (
        <div className="mb-6 rounded-xl border border-amber-300 bg-amber-50 px-4 py-3 text-sm text-amber-900">
          <p className="font-medium">{T.clOpen}</p>
          <p>{T.clOpenNote(pending, returned, unsettledPayers)}</p>
        </div>
      )}

      <div className="mb-6 rounded-xl border bg-card px-4 py-4 md:hidden">
        <div className="font-medium">{T.clAll}</div>
        <dl className="mt-2 grid grid-cols-[1fr_auto] gap-y-1 text-sm">
          <dt>{T.clBudget}</dt><dd>{T.subYen(yen(total.budgetYen))}</dd>
          <dt>{T.clActual}</dt><dd>{T.subYen(yen(total.actualYen))}</dd>
        </dl>
        <div className="mt-2 flex items-baseline justify-between border-t pt-2"><span>{T.clDiff}</span><span className="text-2xl font-semibold">{T.subYen(yen(total.diffYen))}</span></div>
      </div>

      <h2 className="mb-2 hidden text-base font-semibold md:block">{T.clBySource}</h2>
      <div className="mb-6 hidden overflow-hidden rounded-xl border bg-card md:block">
        <table className="w-full text-sm">
          <thead className="bg-muted/40 text-left">
            <tr>
              <th className="px-4 py-2 font-medium">{T.clBySource}</th>
              <th className="px-4 py-2 text-right font-medium">{T.clBudget}</th>
              <th className="px-4 py-2 text-right font-medium">{T.clActual}</th>
              <th className="px-4 py-2 text-right font-medium">{T.clDiff}</th>
            </tr>
          </thead>
          <tbody>
            {closing.sources.map((s) => (
              <tr key={s.source} className="border-t">
                <td className="px-4 py-3 font-medium">{s.label}</td>
                <td className="px-4 py-3 text-right">{yen(s.budgetYen)}</td>
                <td className="px-4 py-3 text-right">{yen(s.actualYen)}</td>
                <td className="px-4 py-3 text-right font-semibold">{yen(s.diffYen)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {src && (
        <>
          <div role="tablist" className="mb-2 flex gap-2">
            {closing.sources.map((s, i) => (
              <button
                key={s.source}
                type="button"
                aria-pressed={i === tab}
                onClick={() => setTab(i)}
                className={`rounded-md px-3 py-1.5 text-sm ${i === tab ? 'bg-foreground text-background' : 'border hover:bg-muted/50'}`}
              >
                {s.label}
              </button>
            ))}
          </div>
          <h2 className="mb-2 text-base font-semibold">{T.clByDept}</h2>

          <div className="mb-6 hidden overflow-hidden rounded-xl border bg-card md:block">
            <table className="w-full text-sm">
              <thead className="bg-muted/40 text-left">
                <tr>
                  <th className="px-4 py-2 font-medium">{src.label}</th>
                  <th className="px-4 py-2 text-right font-medium">{T.clBudget}</th>
                  <th className="px-4 py-2 text-right font-medium">{T.clActual}</th>
                  <th className="px-4 py-2 text-right font-medium">{T.clDiff}</th>
                </tr>
              </thead>
              <tbody>
                {src.depts.map((d) => (
                  <tr key={d.deptId || 'unallocated'} className="border-t">
                    <td className="px-4 py-2">{d.deptId ? d.name : T.clUnallocated}</td>
                    <td className="px-4 py-2 text-right">{yen(d.budgetYen)}</td>
                    <td className="px-4 py-2 text-right">{yen(d.actualYen)}</td>
                    <td className="px-4 py-2 text-right font-semibold">{yen(d.diffYen)}</td>
                  </tr>
                ))}
                <tr className="border-t bg-muted/30 font-semibold">
                  <td className="px-4 py-2">{src.label}{T.clTotal}</td>
                  <td className="px-4 py-2 text-right">{yen(src.budgetYen)}</td>
                  <td className="px-4 py-2 text-right">{yen(src.actualYen)}</td>
                  <td className="px-4 py-2 text-right">{yen(src.diffYen)}</td>
                </tr>
              </tbody>
            </table>
          </div>

          <ul className="mb-6 divide-y overflow-hidden rounded-xl border bg-card md:hidden">
            {src.depts.map((d) => (
              <li key={d.deptId || 'unallocated'} className="flex items-center justify-between gap-3 px-4 py-3">
                <span className="min-w-0">
                  <span className="block font-medium">{d.deptId ? d.name : T.clUnallocated}</span>
                  <span className="text-muted-foreground block text-xs">
                    {T.clBudget} {yen(d.budgetYen)}{T.clSep}{T.clActual} {yen(d.actualYen)}
                  </span>
                </span>
                <span className="shrink-0 text-right font-semibold">{yen(d.diffYen)}</span>
              </li>
            ))}
          </ul>
        </>
      )}

      <div className="flex items-center justify-between gap-3 rounded-xl border bg-card px-4 py-3">
        <div className="min-w-0">
          <div className="font-medium">{T.clSpends}</div>
          <div className="text-muted-foreground text-sm">{T.clSpendsNote(closing.confirmedCount)}</div>
        </div>
        <a className={LINK_BTN + ' md:flex-none'} href={closingApi.spendsUrl(fiscalYear.id)} target="_blank" rel="noopener noreferrer">{T.clExcel}</a>
      </div>
    </Page>
  );
}
