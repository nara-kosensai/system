import { useEffect, useState } from 'react';
import { ErrorAlert, Notice, Page, PageHeader } from '@/components/Page';
import { Button, Label } from '@kosensai/ui';
import { inboxApi } from '@/lib/inbox';
import { useImpersonation } from '@/lib/impersonation';
import { ProblemError } from '@/lib/auth';
import { pushSupported, settingsApi, urlBase64ToUint8Array } from '@/lib/settings';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.settingsPush;

/** Push 通知。この端末の購読を「接続」「切る」で変える。届く通知の種類は、通知の設定で決める */
export function SettingsPush() {
  const [subscribed, setSubscribed] = useState<boolean | null>(null);
  const { run, pending, error } = useAction();
  const supported = pushSupported();
  // 代理操作の間は、この端末の購読を相手に結び付けない・切らない（ボタンを止める）
  const impersonating = useImpersonation() !== null;

  useEffect(() => {
    if (!supported) return;
    void navigator.serviceWorker.ready
      .then((reg) => reg.pushManager.getSubscription())
      .then((sub) => setSubscribed(sub !== null))
      .catch(() => setSubscribed(false));
  }, [supported]);

  const connect = () =>
    run(
      async () => {
        const perm = await Notification.requestPermission();
        if (perm !== 'granted') throw new Error(T.notificationDeniedBrowser);
        const { publicKey } = await settingsApi.pushKey();
        if (!publicKey) throw new Error(T.pushUnsupportedHere);
        const reg = await navigator.serviceWorker.ready;
        const sub = await reg.pushManager.subscribe({
          userVisibleOnly: true,
          applicationServerKey: urlBase64ToUint8Array(publicKey),
        });
        const json = sub.toJSON();
        await settingsApi.subscribePush({
          endpoint: json.endpoint ?? sub.endpoint,
          p256dh: json.keys?.p256dh ?? '',
          auth: json.keys?.auth ?? '',
        });
        const prefs = await inboxApi.prefs();
        await inboxApi.setPrefs({ ...prefs, push: true });
      },
      { success: T.pushConnectedToast, onSuccess: () => setSubscribed(true) },
    );

  const disconnect = () =>
    run(
      async () => {
        const reg = await navigator.serviceWorker.ready;
        const sub = await reg.pushManager.getSubscription();
        if (sub) {
          // サーバーに無くても、端末の購読は消す
          await settingsApi.unsubscribePush(sub.endpoint).catch((e: unknown) => {
            if (!(e instanceof ProblemError)) throw e;
          });
          await sub.unsubscribe();
        }
        const prefs = await inboxApi.prefs();
        await inboxApi.setPrefs({ ...prefs, push: false });
      },
      { success: T.pushDisconnectedToast, onSuccess: () => setSubscribed(false) },
    );

  return (
    <Page width="mid">
      <PageHeader title={T.pushTitle} back={{ to: '/settings', label: T.pushBackToSettings }} />
      {!supported && (
        <Notice kind="info" title={T.pushNotAvailableDeviceTitle}>
          <p>{T.iphoneHomeScreenNotice}</p>
        </Notice>
      )}
      {error && <ErrorAlert>{error}</ErrorAlert>}
      <div className="bg-card flex min-h-14 flex-wrap items-center justify-between gap-3 rounded-lg border px-4 py-3">
        <div>
          <Label>{T.receiveOnThisDevice}</Label>
          <p className="text-muted-foreground text-xs">
            {subscribed === null
              ? T.checkingStatus
              : subscribed
                ? T.connectedStatus
                : T.disconnectedStatus}
          </p>
        </div>
        {subscribed ? (
          <Button
            variant="outline"
            className="h-11 sm:h-9"
            disabled={pending || impersonating}
            onClick={() => void disconnect()}
          >
            {T.disconnectButton}
          </Button>
        ) : (
          <Button
            className="h-11 sm:h-9"
            disabled={pending || impersonating || !supported || subscribed === null}
            onClick={() => void connect()}
          >
            {T.connectButton}
          </Button>
        )}
      </div>
    </Page>
  );
}
