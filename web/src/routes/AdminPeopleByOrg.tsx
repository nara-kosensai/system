import { Empty, ErrorAlert } from '@/components/Page';
import { PersonAvatar } from '@/components/PersonAvatar';
import { type PeopleGroup, personApi } from '@/lib/adminPeople';
import { csvCell } from '@/lib/csv';
import { downloadText } from '@/lib/ics';
import { roleLabel } from '@/lib/orgs';
import { fetchFiscalYears, type FiscalYearRef } from '@/lib/reviews';
import { Badge, Button, Card, CardContent, CardHeader, CardTitle } from '@kosensai/ui';
import { useEffect, useState } from 'react';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.adminPeopleByOrg;

/** 団体の種類の名前（組織の kind） */
const ORG_KIND: Record<string, string> = {
  class: T.orgKindClass,
  club: T.orgKindClub,
  circle: T.orgKindCircle,
  committee: T.orgKindCommittee,
  department: T.orgKindDepartment,
  external: T.orgKindExternal,
};

const UNAFFILIATED = T.unaffiliatedGroup;

/** 一覧の行（人と、その団体での参加・役割）を CSV に出す。学籍番号は含めない（画面の一覧と同じ内容） */
function toCsv(groups: PeopleGroup[], unaffiliated: PeopleGroup[]): string {
  const header = [
    TEXTS.common.backOrgs,
    T.orgTypeHeader,
    T.nameHeader,
    T.kanaHeader,
    T.gradeHeader,
    T.orgKindClass,
    T.participationHeader,
    T.roleHeader,
  ];
  const rows: string[][] = [];
  for (const g of [...groups, ...unaffiliated]) {
    for (const m of g.members) {
      const base = [
        g.organization?.name ?? UNAFFILIATED,
        g.organization ? (ORG_KIND[g.organization.kind] ?? g.organization.kind) : '',
        m.displayName,
        m.kana,
        m.grade == null ? '' : String(m.grade),
        m.className ?? '',
      ];
      if (m.participations.length === 0) {
        rows.push([...base, '', '']);
        continue;
      }
      for (const p of m.participations) {
        rows.push([...base, p.kind, roleLabel(p.role)]);
      }
    }
  }
  return [header, ...rows].map((r) => r.map(csvCell).join(',')).join('\r\n') + '\r\n';
}

/**
 * ユーザー > 団体ごと（今の年度）。団体ごとの人と、団体に入っていない学生を並べ、CSV で受け取れる。
 */
export function PeopleByOrg() {
  const [year, setYear] = useState<FiscalYearRef | null>(null);
  const [groups, setGroups] = useState<PeopleGroup[] | null>(null);
  const [unaffiliated, setUnaffiliated] = useState<PeopleGroup[]>([]);
  const [error, setError] = useState('');

  useEffect(() => {
    let alive = true;
    void (async () => {
      try {
        const years = await fetchFiscalYears();
        const y = years.find((v) => v.isCurrent) ?? years[0] ?? null;
        if (!alive) return;
        setYear(y);
        if (!y) {
          setGroups([]);
          return;
        }
        const [all, none] = await Promise.all([
          personApi.byOrganization(y.id),
          personApi.byOrganization(y.id, true),
        ]);
        if (!alive) return;
        setGroups(all.filter((g) => g.organization !== null));
        setUnaffiliated(none.filter((g) => g.organization === null));
      } catch (e) {
        if (alive) setError(e instanceof Error ? e.message : String(e));
      }
    })();
    return () => {
      alive = false;
    };
  }, []);

  if (error) return <ErrorAlert>{error}</ErrorAlert>;
  if (groups === null) return <p className="text-muted-foreground text-sm">{T.loadingLabel}</p>;
  if (!year) return <Empty>{T.noEditionEmpty}</Empty>;

  const people = unaffiliated.flatMap((g) => g.members);
  const download = () =>
    downloadText(T.csvFileName(year.number), '\uFEFF' + toCsv(groups, unaffiliated), 'text/csv');

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-muted-foreground text-sm">{T.groupUsersTitle(year.number)}</p>
        <Button variant="outline" className="h-11 sm:h-9" onClick={download}>
          CSV
        </Button>
      </div>

      {groups.length === 0 && <Empty>{T.noGroupsEmpty}</Empty>}
      {groups.map((g) => (
        <Card key={g.organization?.id}>
          <CardHeader>
            <CardTitle className="flex flex-wrap items-center gap-2 text-base">
              {g.organization?.name}
              {g.organization && (
                <Badge variant="secondary">
                  {ORG_KIND[g.organization.kind] ?? g.organization.kind}
                </Badge>
              )}
              <span className="text-muted-foreground text-sm font-normal">
                {T.personCountBadge(g.members.length)}
              </span>
            </CardTitle>
          </CardHeader>
          <CardContent>
            <PeopleList members={g.members} />
          </CardContent>
        </Card>
      ))}

      <Card>
        <CardHeader>
          <CardTitle className="flex flex-wrap items-center gap-2 text-base">
            {UNAFFILIATED}
            <span className="text-muted-foreground text-sm font-normal">
              {T.personCountBadge(people.length)}
            </span>
          </CardTitle>
        </CardHeader>
        <CardContent>
          {people.length === 0 ? (
            <p className="text-muted-foreground text-sm">{T.noMembersNote}</p>
          ) : (
            <PeopleList members={people} />
          )}
        </CardContent>
      </Card>
    </div>
  );
}

function PeopleList({ members }: { members: PeopleGroup['members'] }) {
  return (
    <ul className="divide-y">
      {members.map((m) => (
        <li key={m.personId} className="flex flex-wrap items-center gap-y-1 py-2 text-sm">
          <PersonAvatar personId={m.personId} name={m.displayName} className="mr-2" />
          <span className="font-medium">{m.displayName}</span>
          {(m.grade != null || m.className) && (
            <span className="text-muted-foreground ml-2">
              {m.grade != null && T.gradeLabel(m.grade)}
              {m.className && ` ${m.className}`}
            </span>
          )}
          {m.participations.length > 0 && (
            <span className="text-muted-foreground ml-2">
              {m.participations.map((p) => roleLabel(p.role)).join(T.separatorDot)}
            </span>
          )}
        </li>
      ))}
    </ul>
  );
}
