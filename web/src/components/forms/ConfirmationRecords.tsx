import { PersonAvatar } from '@/components/PersonAvatar';
import { mdhm } from '@/lib/datetime';
import { confirmRoleLabel } from '@/lib/submissions';
import type { RevisionConfirmation } from '@/lib/submissions';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.formsConfirmationRecords;

/**
 * 提出の前の確認の記録（11-FR-85）。提出した版と一緒に残る。名前・役割・日時と、同意した宣誓の文。
 * 審査と団体の画面で、最新の版の記録を出す。記録がなければ何も出さない。
 */
export function ConfirmationRecords({ confirmations }: { confirmations: RevisionConfirmation[] }) {
  if (confirmations.length === 0) return null;
  return (
    <ul className="divide-y rounded-lg border">
      {confirmations.map((c) => (
        <li key={c.personId} className="space-y-2 px-3 py-2 text-sm">
          <p className="flex flex-wrap items-center break-words">
            <PersonAvatar personId={c.personId} name={c.name} className="mr-2" />
            <span className="font-medium">{c.name}</span>
            <span className="text-muted-foreground ml-2 text-xs">
              {c.roles.map(confirmRoleLabel).join(T.recordRolesSeparator)}
            </span>
          </p>
          <p className="text-muted-foreground text-xs">
            {TEXTS.common.confirmedAt(mdhm(c.confirmedAt))}
          </p>
          {c.pledges.length > 0 && (
            <ul className="list-disc space-y-1 pl-5">
              {c.pledges.map((text, i) => (
                <li key={i} className="whitespace-pre-wrap break-words">
                  {text}
                </li>
              ))}
            </ul>
          )}
        </li>
      ))}
    </ul>
  );
}
