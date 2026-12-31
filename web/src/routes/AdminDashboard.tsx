import { ChevronRight } from 'lucide-react';
import { Link, useLoaderData } from 'react-router';
import type {
  ActivationData,
  AdminUser,
  BuddycomPeriods,
  AssignData,
  AssignRun,
  Department,
  InputStatus,
  Period,
  ScopesData,
  Slot,
} from '../api';
import { Notice, Page, PageHeader } from '@/components/Page';
import { Badge, Card, CardContent, CardHeader, CardTitle } from '@kosensai/ui';
import { adminSteps } from '@/lib/adminSteps';
import { hoursLabel, minutesBetween } from '@/lib/datetime';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.adminDashboard;

export type DashboardData = {
  /** 承認待ちの件数（人の統合・非常時の CSV・保存期限の延長）。0 件なら行を出さない */
  pendingApprovals: number;
  period: Period;
  scopes: ScopesData;
  status: InputStatus[];
  slots: Slot[];
  departments: Department[];
  users: AdminUser[];
  assign: AssignData;
  run: AssignRun | null;
  activation: ActivationData;
  /** Buddycom の配布期間（機能が使えないときは null） */
  buddycom: BuddycomPeriods | null;
};

export function AdminDashboard() {
  const d = useLoaderData<DashboardData>();
  const next = adminSteps(d).find((s) => !s.done);
  // 人手の見込み: 必要な延べ時間（最低人数×枠の長さ）と、各部門の所属者の目標勤務時間の合計
  const needMin = d.slots.reduce(
    (n, s) => n + s.minPeople * minutesBetween(s.startsAt, s.endsAt),
    0,
  );
  const targetOf = (deptId?: number) =>
    d.users
      .filter((u) => deptId === undefined || u.roles.some((r) => r.departmentId === deptId))
      .reduce((n, u) => n + (u.targetMinutes ?? 0), 0);
  const capacity = d.departments
    .map((dept) => {
      const need = d.slots
        .filter((s) => s.departmentId === dept.id)
        .reduce((n, s) => n + s.minPeople * minutesBetween(s.startsAt, s.endsAt), 0);
      return { dept, need, have: targetOf(dept.id) };
    })
    .filter((c) => c.need > 0);
  const targetsMissing = d.users.some((u) => u.targetMinutes === null && !u.isAdmin);

  // 人手の見込みは、割り当て前で、大半の人に目標勤務時間があるときだけ出す（未設定だと全部門が不足に見えるため）
  const members = d.users.filter((u) => !u.isAdmin);
  const targetsSet = members.filter((u) => u.targetMinutes !== null).length;
  const showCapacity =
    d.slots.length > 0 && !d.run && members.length > 0 && targetsSet >= members.length / 2;

  return (
    <Page wide>
      <PageHeader title={T.dashboardTitle} />
      {d.pendingApprovals > 0 && (
        <Link
          to="/admin/approvals"
          className="bg-card hover:bg-accent/50 flex min-h-14 items-center gap-3 rounded-lg border px-4 py-3"
        >
          <span className="min-w-0 flex-1">
            <span className="block font-medium">{T.approvals}</span>
            <span className="text-muted-foreground block text-sm">
              {T.approvalsCount(d.pendingApprovals)}
            </span>
          </span>
          <ChevronRight className="text-muted-foreground size-4 shrink-0" aria-hidden />
        </Link>
      )}
      {next && (
        <Link
          to={next.to}
          className="bg-card hover:bg-accent/50 flex min-h-14 items-center gap-3 rounded-lg border px-4 py-3"
        >
          <span className="min-w-0 flex-1">
            <span className="block font-medium">{T.nextStepLabel(next.title)}</span>
            <span className="text-muted-foreground block text-sm">{next.detail}</span>
          </span>
          <ChevronRight className="text-muted-foreground size-4 shrink-0" aria-hidden />
        </Link>
      )}
      {d.assign.excludedSlotIds.length > 0 && (
        <Notice kind="warning">
          {T.outOfRangeSlotsPrefix} {d.assign.excludedSlotIds.length} {T.outOfRangeSlotsSuffix}
          <Link
            to="/admin/shifts/setup"
            className="ml-1 inline-flex min-h-10 items-center underline sm:min-h-0"
          >
            {T.prepLinkNotice}
          </Link>
        </Notice>
      )}

      {showCapacity && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">{T.staffingForecast}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-2 text-sm">
            <p>
              {T.requiredPrefix} <b>{hoursLabel(needMin)}</b> {T.targetTotalSeparator}{' '}
              <b>{hoursLabel(targetOf())}</b>
            </p>
            {targetsMissing && <Notice kind="warning">{T.excludesNoTarget}</Notice>}
            <ul className="divide-y">
              {capacity.map(({ dept, need, have }) => (
                <li key={dept.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2">
                  <span className="font-medium">{dept.name}</span>
                  <span className="text-muted-foreground">
                    {T.capacityHoursLabel(hoursLabel(need), hoursLabel(have))}
                  </span>
                  {have < need && (
                    <Badge variant="destructive" className="ml-auto">
                      {T.shortageRisk}
                    </Badge>
                  )}
                </li>
              ))}
            </ul>
          </CardContent>
        </Card>
      )}
    </Page>
  );
}
