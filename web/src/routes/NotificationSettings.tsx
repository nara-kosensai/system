import { useState } from 'react';
import { useLoaderData } from 'react-router';
import { ErrorAlert, Page, PageHeader } from '@/components/Page';
import { Label, Switch } from '@kosensai/ui';
import { inboxApi, type InboxPrefs } from '@/lib/inbox';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.notificationSettings;

/** 通知の設定（12-FR-10）。Push は、この画面から端末を登録できるようになるまで出さない */
export function NotificationSettings() {
  const loaded = useLoaderData<{ prefs: InboxPrefs }>().prefs;
  const [prefs, setPrefs] = useState(loaded);
  const { run, pending, error } = useAction();
  const change = (next: InboxPrefs) => {
    const before = prefs;
    setPrefs(next);
    void run(
      () =>
        inboxApi.setPrefs(next).catch((e: unknown) => {
          setPrefs(before);
          throw e;
        }),
      { success: T.settingsSavedToast },
    );
  };
  return (
    <Page width="mid">
      <PageHeader
        title={TEXTS.common.notifications}
        back={{ to: '/settings', label: T.settingsBackLabel }}
      />
      {error && <ErrorAlert>{error}</ErrorAlert>}
      <div className="bg-card flex min-h-14 items-center justify-between gap-4 rounded-lg border px-4 py-3">
        <div>
          <Label htmlFor="notify-email">{T.receiveByEmailLabel}</Label>
          <p className="text-muted-foreground text-xs">{T.importantAlwaysNotice}</p>
        </div>
        <Switch
          id="notify-email"
          checked={prefs.email}
          disabled={pending}
          onCheckedChange={(email) => change({ ...prefs, email })}
        />
      </div>
    </Page>
  );
}
