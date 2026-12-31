import { Link, useLoaderData, useParams } from 'react-router';
import { DueBadge } from '@/components/InboxAnchor';
import { Empty, Page, PageHeader, Section } from '@/components/Page';
import { StatusBadge } from '@kosensai/ui';
import { submissionStatusLabel, type SubmissionSummary } from '@/lib/orgs';
import { groupOf, type SubmissionStatus } from '@/lib/submissions';
import { mdhm } from '@/lib/datetime';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.orgsSubmissions;

const GROUPS = [T.groupNeedsAction, T.groupInReview, T.groupDone] as const;

const TONE: Record<
  SubmissionStatus,
  'neutral' | 'progress' | 'pending' | 'attention' | 'success' | 'danger'
> = {
  not_started: 'pending',
  draft: 'pending',
  submitted: 'progress',
  reviewing: 'progress',
  approved: 'success',
  returned: 'danger',
  rejected: 'danger',
};

/** フォームの一覧。対応が要るもの → 審査中 → 済みの順 */
export function OrgSubmissions() {
  const items = useLoaderData<SubmissionSummary[]>();
  const { participationId = '' } = useParams();
  const base = `/orgs/${participationId}`;

  const grouped = GROUPS.map((title, n) => ({
    title,
    rows: items.filter((s) => groupOf(s.status) === n),
  }));

  return (
    <Page width="mid">
      <PageHeader title={T.formsTitle} refresh back={{ to: base, label: T.overviewBackLabel }} />
      {items.length === 0 && <Empty>{T.noForms}</Empty>}
      {grouped.map((g) =>
        g.rows.length === 0 ? null : (
          <Section key={g.title} title={g.title} aside={T.countItems(g.rows.length)}>
            {
              <ul className="bg-card divide-y rounded-lg border">
                {g.rows.map((s) => (
                  <li key={s.id}>
                    <Link
                      to={`${base}/submissions/${s.requirementId}`}
                      className="hover:bg-accent/60 flex min-h-11 min-w-0 flex-col gap-1.5 px-3 py-3"
                    >
                      <span className="flex min-w-0 flex-wrap items-center gap-2">
                        <span className="min-w-0 text-sm font-bold break-words">{s.name}</span>
                        <span className="text-muted-foreground text-xs">
                          {s.required ? TEXTS.common.required : T.optionalBadge}
                        </span>
                      </span>
                      <span className="flex flex-wrap items-center gap-2">
                        <StatusBadge tone={TONE[s.status]}>
                          {submissionStatusLabel(s.status)}
                        </StatusBadge>
                        <DueBadge dueAt={s.dueAt} />
                        {s.late && <StatusBadge tone="attention">{T.lateBadge}</StatusBadge>}
                        {s.confirming && (
                          <StatusBadge tone="progress">{T.confirmingNow}</StatusBadge>
                        )}
                        {s.submittedAt && (
                          <span className="text-muted-foreground text-xs">
                            {T.submittedAt(mdhm(s.submittedAt))}
                          </span>
                        )}
                      </span>
                      {s.status === 'returned' && s.reason && (
                        <span className="text-destructive block text-sm break-words whitespace-pre-wrap">
                          {T.returnedReason(s.reason)}
                        </span>
                      )}
                    </Link>
                  </li>
                ))}
              </ul>
            }
          </Section>
        ),
      )}
    </Page>
  );
}
