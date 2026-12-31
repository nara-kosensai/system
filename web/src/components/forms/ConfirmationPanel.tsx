import { PersonAvatar } from '@/components/PersonAvatar';
import { StatusBadge } from '@kosensai/ui';
import { mdhm } from '@/lib/datetime';
import { confirmRoleLabel as roleLabel } from '@/lib/submissions';
import type { Confirmer, SubmissionConfirmation } from '@/lib/submissions';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.formsConfirmationPanel;

/** 宣誓が要る人の印（名前の後ろに出す。宣誓がなければ空） */
export const pledgeNoteOf = (c: Confirmer): string =>
  c.pledges.length > 0 ? TEXTS.submission.pledgeCount(c.pledges.length) : '';

/**
 * 提出前の確認の状況（11-FR-20 の確認）。確認前は、誰が確認するかを短く出す。確認中は、誰が確認したかを出す。
 */
export function ConfirmationPanel({
  confirmation,
  confirming,
}: {
  confirmation: SubmissionConfirmation | null;
  confirming: boolean;
}) {
  if (!confirmation) return null;
  const { confirmers, missingRoles } = confirmation;
  const missing = missingRoles.length > 0 && (
    <p role="alert" className="text-destructive text-sm break-words">
      {TEXTS.submission.rolesMissing(missingRoles.map(roleLabel).join(T.missingRolesSeparator))}
    </p>
  );

  if (!confirming) {
    return (
      <section aria-label={T.confirmerAria} className="space-y-1 rounded-lg border p-3 text-sm">
        <p className="font-medium">{T.confirmRequiredBeforeSubmit}</p>
        <p className="text-muted-foreground break-words">
          {confirmers.length === 0
            ? T.noConfirmersYet
            : TEXTS.submission.confirmersLine(
                confirmers
                  .map(
                    (c) =>
                      `${c.name}${pledgeNoteOf(c) && ` ${pledgeNoteOf(c)}`}（${c.roles.map(roleLabel).join(T.missingRolesSeparator)}）`,
                  )
                  .join('、'),
              )}
        </p>
        {missing}
      </section>
    );
  }

  const done = confirmers.filter((c) => c.confirmedAt).length;
  return (
    <section aria-label={T.confirmStatusAria} className="space-y-3 rounded-lg border p-3">
      <div className="space-y-1 text-sm">
        <p className="font-medium">
          {T.confirmingStatus}
          {confirmation.startedAt && (
            <span className="text-muted-foreground font-normal">
              （{TEXTS.submission.startedBy} {confirmation.startedByName ?? T.unknownStatus}{' '}
              {mdhm(confirmation.startedAt)}）
            </span>
          )}
        </p>
        <p>{TEXTS.submission.confirmedCount(confirmers.length, done)}</p>
      </div>
      <ul className="divide-y rounded-md border">
        {confirmers.map((c) => (
          <li
            key={c.personId}
            className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm"
          >
            <span className="flex min-w-0 flex-wrap items-center break-words">
              <PersonAvatar personId={c.personId} name={c.name} className="mr-2" />
              <span className="font-medium">{c.name}</span>
              {pledgeNoteOf(c) && (
                <span className="text-muted-foreground ml-2 text-xs">{pledgeNoteOf(c)}</span>
              )}
              <span className="text-muted-foreground ml-2 text-xs">
                {c.roles.map(roleLabel).join(T.missingRolesSeparator)}
              </span>
            </span>
            {c.confirmedAt ? (
              <StatusBadge tone="success">
                {TEXTS.common.confirmed} {mdhm(c.confirmedAt)}
              </StatusBadge>
            ) : (
              <StatusBadge tone="pending">{TEXTS.common.unconfirmed}</StatusBadge>
            )}
          </li>
        ))}
      </ul>
      {missing}
    </section>
  );
}
