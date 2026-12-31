import { v1 } from './auth';
import { TEXTS } from './texts';

const T = TEXTS.settings;

/** 設定の画面（Push・自分のデータ・最近の操作・退会）の API */

export type AuditEvent = {
  seq: number;
  id: string;
  at: string;
  action: string;
  result: 'success' | 'denied' | 'error';
  reason?: string;
};
export type AuditPage = { items: AuditEvent[]; nextBefore?: number };

export type MyData = {
  exportedAt: string;
  person: { email: string; displayName: string; affiliation: string; status: string };
  terms: {
    fiscalYear: string;
    grade: number | null;
    className: string | null;
    department: string | null;
  }[];
  memberships: { participation: string; organization: string; role: string }[];
  submissions: {
    requirement: string;
    status: string;
    submittedAt?: string | null;
    revisions: unknown[];
  }[];
};

export const settingsApi = {
  /** Web Push の公開鍵。空なら Push は使えない */
  pushKey: () => v1<{ publicKey: string }>('/inbox/push-key'),
  subscribePush: (sub: { endpoint: string; p256dh: string; auth: string }) =>
    v1<void>('/inbox/push-subscriptions', 'POST', sub),
  unsubscribePush: (endpoint: string) =>
    v1<void>('/inbox/push-subscriptions/remove', 'POST', { endpoint }),
  myData: () => v1<MyData>('/me/data'),
  auditEvents: (before?: number) =>
    v1<AuditPage>(`/me/audit-events?limit=30${before ? `&before=${before}` : ''}`),
  withdraw: () => v1<void>('/me/withdraw', 'POST', { confirm: true }),
};

/** 退会の確認に使う文字。これを打たないと退会の依頼を送らない */
export const WITHDRAW_PHRASE = T.withdrawPhrase;

/** Base64URL（VAPID の公開鍵）を、購読に使う Uint8Array にする */
export function urlBase64ToUint8Array(base64: string): Uint8Array<ArrayBuffer> {
  const padding = '='.repeat((4 - (base64.length % 4)) % 4);
  const raw = atob((base64 + padding).replace(/-/g, '+').replace(/_/g, '/'));
  const out = new Uint8Array(new ArrayBuffer(raw.length));
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
  return out;
}

/** この端末で Push が使えるか（iPhone では、ホーム画面に追加したあとだけ使える） */
export function pushSupported(): boolean {
  return (
    typeof window !== 'undefined' &&
    'serviceWorker' in navigator &&
    'PushManager' in window &&
    'Notification' in window
  );
}

/** 自分のデータを JSON のファイルで保存する */
export function downloadMyData(data: MyData) {
  const blob = new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = 'my-data.json';
  a.click();
  URL.revokeObjectURL(url);
}
