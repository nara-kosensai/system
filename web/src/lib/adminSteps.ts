import type { DashboardData } from '../routes/AdminDashboard';
import { fmtDateTime } from './datetime';
import { peopleCount, publicationChanges } from './publication';
import { TEXTS } from './texts';

const T = TEXTS.adminSteps;

export type Step = {
  title: string;
  detail: string;
  to: string;
  link: string;
  done: boolean;
};

/** 作業の流れ。ダッシュボードの「次」に、最初の終わっていない手順を出す */
export function adminSteps(
  d: Pick<DashboardData, 'period' | 'scopes' | 'status' | 'slots' | 'users' | 'assign' | 'run'>,
): Step[] {
  const required = d.status.filter((s) => s.required);
  const missing = required.filter((s) => !s.submittedAt);
  const periodSet =
    d.scopes.departments.length > 0 && d.scopes.departments.every((x) => x.opensAt && x.closesAt);
  const overridden = d.scopes.scopes.filter((x) => x.opensAt || x.closesAt).length;
  const unpublished = peopleCount(publicationChanges(d.assign, d.slots));
  const published = d.assign.published.length;
  return [
    {
      title: T.stepRegisterUsers,
      detail: T.usersRegisteredCount(d.users.length),
      to: '/admin/people',
      link: T.usersLink,
      done: d.users.length > 1,
    },
    {
      title: T.stepCreatePostsSlots,
      detail: d.slots.length > 0 ? T.slotsCreatedCount(d.slots.length) : T.noSlotsYet,
      to: '/admin/shifts/setup',
      link: T.prepLink,
      done: d.slots.length > 0,
    },
    {
      title: T.stepSetAvailPeriod,
      detail: periodSet
        ? `${fmtDateTime(d.period.opensAt)} 〜 ${fmtDateTime(d.period.closesAt)}${
            overridden > 0 ? T.overriddenCount(overridden) : ''
          }`
        : T.periodUnsetDepartments,
      to: '/admin/shifts/setup',
      link: T.prepLink,
      done: periodSet,
    },
    {
      title: T.stepCollectAvailability,
      detail:
        required.length === 0
          ? T.noAvailabilityNeeded
          : missing.length === 0
            ? T.allSubmitted
            : T.pendingSubmissions(
                missing.length,
                required.length - missing.length,
                required.length,
              ),
      to: '/admin/shifts/requests',
      link: T.availabilityLink,
      done: periodSet && required.length > 0 && missing.length === 0,
    },
    {
      title: T.stepAutoAssign,
      detail: d.run
        ? T.lastRunDetail(
            fmtDateTime(d.run.finishedAt ?? d.run.startedAt),
            d.run.status === 'done'
              ? T.statusDone
              : d.run.status === 'running'
                ? T.statusRunning
                : T.statusFailed,
          )
        : T.statusNotRun,
      to: '/admin/shifts?panel=auto',
      link: T.stepAutoAssign,
      done: d.run?.status === 'done',
    },
    {
      title: T.stepFixAndPublish,
      detail:
        published > 0 && unpublished === 0
          ? T.publishedCount(published)
          : T.shortageUnpublished(d.assign.shortages.length, unpublished),
      to: '/admin/shifts',
      link: T.shiftTableLink,
      done: published > 0 && unpublished === 0 && d.assign.shortages.length === 0,
    },
    {
      title: T.stepPrintExport,
      detail: T.printExportDetail,
      to: '/admin/exports',
      link: T.stepPrintExport,
      done: false,
    },
  ];
}
