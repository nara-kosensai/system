import { useState } from 'react';
import { useLoaderData, useNavigate } from 'react-router';
import { Button, Tabs, TabsList, TabsTrigger } from '@kosensai/ui';
import { BudgetTotalsForm } from '@/components/BudgetTotalsForm';
import { Empty, Page, PageHeader, Section } from '@/components/Page';
import { TEXTS } from '@/lib/texts';
import { sourceName, type AccountingSource } from '@/lib/accounting';
import { AllocateForm, DeptList, DeptTable, ReduceForm, TransferForm, type AccountingBudgetData } from './AccountingBudget';

const T = TEXTS.accounting;

type OpenForm = 'totals' | 'allocate' | 'reduce' | 'transfer';

/** 予算の設定（年度の初めに使う）。財源の総額・部署ごとの割当・融通・会計の担当。ひとつ奥の画面（予算の画面から行く） */
export function AccountingBudgetSettings() {
  const { fiscalYear, budget, access, requests } = useLoaderData<AccountingBudgetData>();
  const navigate = useNavigate();
  const [source, setSource] = useState<AccountingSource>('committee_fee');
  const [open, setOpen] = useState<OpenForm | null>(null);
  const toggle = (k: OpenForm) => setOpen((v) => (v === k ? null : k));
  const label = (id: string) => sourceName(access.sources, id);
  const current = budget.sources.find((s) => s.source === source) ?? budget.sources[0];
  // 配る先・受け取る先は、全部の部署から選べる（一覧が取れなければ、割当のある部署だけ）
  const allDepts = requests
    ? requests.departments.map((d) => ({ deptId: d.id, deptName: d.name }))
    : (current?.departments ?? []).map((d) => ({ deptId: d.deptId, deptName: d.deptName }));

  if (!access.canManage) {
    return (
      <Page width="wide">
        <PageHeader title={T.settingsTitle} intro={T.settingsIntro(fiscalYear.name)} />
        <Empty>{T.settingsNoPermission}</Empty>
      </Page>
    );
  }

  const unallocated = current?.unallocatedYen ?? 0;

  return (
    <Page width="wide">
      <PageHeader
        title={T.settingsTitle}
        intro={T.settingsIntro(fiscalYear.name)}
        actions={
          <Button variant="outline" onClick={() => void navigate('/accounting/budget')}>
            {T.settingsBack}
          </Button>
        }
      />

      <Section
        title={T.settingsTotals}
        aside={
          <Button variant="outline" onClick={() => toggle('totals')} aria-expanded={open === 'totals'}>
            {T.setTotals}
          </Button>
        }
      >
        {open === 'totals' && (
          <BudgetTotalsForm fiscalYearId={fiscalYear.id} sources={budget.sources} onDone={() => setOpen(null)} />
        )}
      </Section>

      {/* 財源の切り替え。この画面には財源のカードがないので、PC でも出す */}
      <div>
        <Tabs value={source} onValueChange={(v) => setSource(v)}>
          <TabsList className="flex w-full justify-start overflow-x-auto">
            {budget.sources.map((s) => (
              <TabsTrigger key={s.source} value={s.source} className="shrink-0">
                {label(s.source)}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      </div>

      {current && (
        <Section
          title={`${T.settingsAllocation}（${label(current.source)}）`}
          aside={
            <div className="flex flex-wrap gap-2">
              {unallocated > 0 && (
                <Button variant="outline" onClick={() => toggle('allocate')} aria-expanded={open === 'allocate'}>
                  {T.allocate}
                </Button>
              )}
              <Button variant="outline" onClick={() => toggle('reduce')} aria-expanded={open === 'reduce'}>
                {T.editAllocation}
              </Button>
              <Button onClick={() => toggle('transfer')} aria-expanded={open === 'transfer'}>
                {T.transfer}
              </Button>
            </div>
          }
        >
          {open === 'allocate' && (
            <AllocateForm
              fiscalYearId={fiscalYear.id}
              source={current.source}
              departments={allDepts}
              unallocated={unallocated}
              onDone={() => setOpen(null)}
            />
          )}
          {open === 'reduce' && (
            <ReduceForm
              fiscalYearId={fiscalYear.id}
              source={current.source}
              departments={current.departments.filter((d) => d.allocatedYen > 0)}
              onDone={() => setOpen(null)}
            />
          )}
          {open === 'transfer' && (
            <TransferForm
              fiscalYearId={fiscalYear.id}
              source={current.source}
              fromDepartments={current.departments.map((d) => ({ deptId: d.deptId, deptName: d.deptName }))}
              toDepartments={allDepts}
              onDone={() => setOpen(null)}
            />
          )}
          <div className="hidden md:block">
            <DeptTable source={current} />
          </div>
          <div className="md:hidden">
            <DeptList source={current} />
          </div>
        </Section>
      )}

      <Section
        title={T.settingsStaff}
        aside={
          <Button variant="outline" onClick={() => void navigate('/accounting/staff')}>
            {T.staffGo}
          </Button>
        }
      >
        <p className="text-muted-foreground text-sm">{T.staffNote}</p>
      </Section>
    </Page>
  );
}
