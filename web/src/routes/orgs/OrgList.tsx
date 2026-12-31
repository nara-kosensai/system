import { Link, useLoaderData } from 'react-router';
import { Button } from '@kosensai/ui';
import { OrgRow } from '@/components/OrgRow';
import { Empty, Page, PageHeader, Section } from '@/components/Page';
import { type MyParticipation } from '@/lib/orgs';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.orgsOrgList;

export type OrgListData = { participations: MyParticipation[] };

/** 団体の一覧（自分の参加。今の年度が先、過去の年度は下にまとめる）。1つだけなら loader で概要へ移る */
export function OrgList() {
  const { participations } = useLoaderData<OrgListData>();
  const current = participations.filter((p) => p.isCurrent);
  const past = participations.filter((p) => !p.isCurrent);
  // 過去の年度は、年度ごとにまとめる（並びはサーバーの順）
  const years = [...new Set(past.map((p) => p.fiscalYearName))];

  return (
    <Page width="mid">
      <PageHeader
        title={TEXTS.common.backOrgs}
        refresh
        actions={
          <div className="flex flex-wrap gap-2">
            <Button asChild variant="outline">
              <Link to="/join/code">{TEXTS.join.enter}</Link>
            </Button>
            <Button asChild variant="outline">
              <Link to="/orgs/new">{TEXTS.orgCreate.link}</Link>
            </Button>
          </div>
        }
      />
      {participations.length === 0 ? (
        <Empty>{T.noOrgs}</Empty>
      ) : (
        <>
          {current.length > 0 && (
            <Section
              id="orgs-current"
              title={T.currentFiscalYear}
              aside={T.countItems(current.length)}
            >
              <ul className="bg-card divide-y rounded-lg border">
                {current.map((p) => (
                  <OrgRow key={p.id} p={p} />
                ))}
              </ul>
            </Section>
          )}
          {years.map((year) => (
            <Section key={year} id={`orgs-${year}`} title={year}>
              <ul className="bg-card divide-y rounded-lg border">
                {past
                  .filter((p) => p.fiscalYearName === year)
                  .map((p) => (
                    <OrgRow key={p.id} p={p} />
                  ))}
              </ul>
            </Section>
          ))}
        </>
      )}
    </Page>
  );
}
