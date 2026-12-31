import { useState } from 'react';
import { useLoaderData } from 'react-router';
import { ErrorAlert, Empty, Page, PageHeader } from '@/components/Page';
import { Button } from '@kosensai/ui';
import { mdhm } from '@/lib/datetime';
import { settingsApi, type AuditEvent, type AuditPage } from '@/lib/settings';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.settingsActivity;

const RESULT: Record<AuditEvent['result'], string> = {
  success: T.resultSuccess,
  denied: T.resultDenied,
  error: T.resultError,
};

/** 自分に関する最近の操作（09-FR-45）。新しい順に、続きを読める */
export function SettingsActivity() {
  const first = useLoaderData<{ page: AuditPage }>().page;
  const [items, setItems] = useState<AuditEvent[]>(first.items);
  const [next, setNext] = useState<number | undefined>(first.nextBefore);
  const { run, pending, error } = useAction();
  const more = () =>
    run(() => settingsApi.auditEvents(next), {
      onSuccess: (p) => {
        setItems((cur) => [...cur, ...p.items]);
        setNext(p.nextBefore);
      },
    });
  return (
    <Page width="mid">
      <PageHeader
        title={T.recentActivityTitle}
        back={{ to: '/settings', label: T.activityBackToSettings }}
      />
      {error && <ErrorAlert>{error}</ErrorAlert>}
      {items.length === 0 ? (
        <Empty>{T.noActivityRecords}</Empty>
      ) : (
        <ul className="bg-card divide-y rounded-lg border">
          {items.map((e) => (
            <li key={e.id} className="px-4 py-3 text-sm">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-medium break-all">{e.action}</span>
                <span className="text-muted-foreground text-xs">
                  {T.activityItemLine(RESULT[e.result], mdhm(e.at))}
                </span>
              </div>
              {e.reason && <p className="text-muted-foreground text-xs break-all">{e.reason}</p>}
            </li>
          ))}
        </ul>
      )}
      {next !== undefined && (
        <Button
          variant="outline"
          className="h-11 w-full sm:w-auto"
          disabled={pending}
          onClick={() => void more()}
        >
          {T.showMoreButton}
        </Button>
      )}
    </Page>
  );
}
