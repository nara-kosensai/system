// 承認待ち。ほかの管理者が申請した操作を承認または却下する（申請した本人は承認できない）。
// 認証アプリの解除は、ここから申請する（対象の人は名前かメールで探して選ぶ）。
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Button,
  Field,
  FieldDescription,
  FieldLabel,
  Spinner,
  Textarea,
} from '@kosensai/ui';
import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { StatusAlert, type StatusMessage } from '../AuthLayout';
import { api, dateJa, errorText } from '../../lib';
import { PersonPicker } from './PersonPicker';
import {
  ACTION_LABEL,
  DECIDED_TEXT,
  SELF_TEXT,
  VERIFICATION_LABEL,
  type DualRequest,
  type PersonHit,
  type Verification,
} from './types';

const AUTH_LABEL: Record<string, string> = {
  client_secret_basic: 'Client Secret',
  private_key_jwt: 'Private Key JWT',
  none: 'なし（Public）',
};

/** 申請の中身を、判断できる形の行にする。秘密は API の応答に入らない */
function detailRows(r: DualRequest): [string, string][] {
  const rows: [string, string][] = [];
  if (r.action === 'people.totp_reset') {
    rows.push(['対象の人', r.personName || '（名前が見つかりません）']);
    if (r.verification) rows.push(['本人確認', VERIFICATION_LABEL[r.verification]]);
  }
  if (r.client) {
    const c = r.client;
    rows.push(['アプリ', c.name]);
    rows.push(['Client ID', r.clientId ?? c.id ?? '']);
    rows.push(['種類', c.kind === 'confidential' ? 'Confidential' : 'Public']);
    if (c.authMethod) rows.push(['認証', AUTH_LABEL[c.authMethod] ?? c.authMethod]);
    rows.push(['公式アプリ', c.firstParty ? 'はい（同意の画面に印を出す）' : 'いいえ']);
    if (c.redirectUris?.length) rows.push(['Callback URL', c.redirectUris.join('\n')]);
    if (c.allowedScopes?.length) rows.push(['Scopes', c.allowedScopes.join(' ')]);
    if (c.accessTokenTtlSeconds)
      rows.push(['Access Token の有効時間', `${c.accessTokenTtlSeconds} 秒`]);
    if (c.disabled) rows.push(['状態', '無効にする']);
  } else if (r.clientId) {
    rows.push(['Client ID', r.clientId]);
  }
  if (r.sp) {
    const sp = r.sp;
    rows.push(['接続先', sp.name]);
    rows.push(['Entity ID', sp.entityId]);
    rows.push(['ACS URL', sp.acsUrl]);
    rows.push([
      '署名',
      `Response ${sp.signResponse ? 'する' : 'しない'}・Assertion ${sp.signAssertion ? 'する' : 'しない'}`,
    ]);
    rows.push(['SP の証明書', sp.spCertPem ? 'あり' : 'なし']);
    if (sp.disabled) rows.push(['状態', '無効にする']);
  }
  if (r.keyId) rows.push(['署名鍵', `${r.keyId.slice(0, 8)}…（準備中の鍵）`]);
  if (r.note) rows.push(['理由', r.note]);
  return rows;
}

export function ApprovalsSection() {
  const [items, setItems] = useState<DualRequest[] | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [status, setStatus] = useState<StatusMessage | null>(null);
  const [confirm, setConfirm] = useState<{ req: DualRequest; kind: 'approve' | 'reject' } | null>(
    null,
  );

  const [person, setPerson] = useState<PersonHit | null>(null);
  const [verification, setVerification] = useState<Verification>('in_person');
  const [note, setNote] = useState('');

  const load = useCallback(async () => {
    const { data } = await api<DualRequest[]>('/admin/dual-control');
    setItems(data);
  }, []);

  useEffect(() => {
    load().catch((e: unknown) => setStatus({ kind: 'error', text: errorText(e) }));
  }, [load]);

  async function handleDecide(req: DualRequest, kind: 'approve' | 'reject') {
    setConfirm(null);
    if (busy) return;
    setBusy(req.id);
    setStatus(null);
    try {
      await api(`/admin/dual-control/${req.id}/${kind}`, { method: 'POST' });
      setStatus({
        kind: 'success',
        text: kind === 'approve' ? `${ACTION_LABEL[req.action]}を承認しました。` : '却下しました。',
      });
    } catch (e) {
      setStatus({
        kind: 'error',
        text: errorText(e, { self: SELF_TEXT, 'already-decided': DECIDED_TEXT }),
      });
    } finally {
      setBusy(null);
      await load().catch(() => undefined);
    }
  }

  async function handleRequestTotpReset(ev: FormEvent) {
    ev.preventDefault();
    if (busy) return;
    if (!person) {
      setStatus({ kind: 'error', text: '対象の人を探して選んでください。' });
      return;
    }
    if (verification === 'other' && note.trim() === '') {
      setStatus({ kind: 'error', text: '「その他」のときは、本人確認の説明を入力してください。' });
      return;
    }
    setBusy('totp');
    setStatus(null);
    try {
      await api(`/admin/accounts/${person.id}/totp-reset`, {
        method: 'POST',
        body: note.trim() ? { verification, note: note.trim() } : { verification },
      });
      setPerson(null);
      setNote('');
      setVerification('in_person');
      setStatus({ kind: 'success', text: '申請しました。別の管理者が承認すると解除されます。' });
      await load();
    } catch (e) {
      setStatus({
        kind: 'error',
        text: errorText(e, {
          'invalid-verification': '本人確認の内容を確かめてください。',
          'totp-not-registered': '認証アプリは登録されていません。',
          anonymised: 'この人は退会しているため、操作できません。',
        }),
      });
    } finally {
      setBusy(null);
    }
  }

  return (
    <div className="space-y-8">
      <StatusAlert status={status} />

      <section aria-labelledby="pending-heading" className="space-y-3">
        <h2 id="pending-heading" className="text-base font-semibold">
          承認待ちの申請
        </h2>
        {items === null ? (
          <Spinner />
        ) : items.length === 0 ? (
          <p className="text-muted-foreground text-sm">承認待ちはありません。</p>
        ) : (
          <ul className="space-y-3">
            {items.map((r) => (
              <li key={r.id} className="space-y-3 rounded-lg border p-3.5">
                <div className="space-y-1">
                  <p className="text-sm font-semibold">{ACTION_LABEL[r.action]}</p>
                  <p className="text-muted-foreground text-xs">申請 {dateJa(r.requestedAt)}</p>
                </div>
                <dl className="space-y-1.5">
                  {detailRows(r).map(([k, v]) => (
                    <div key={k} className="text-sm">
                      <dt className="text-muted-foreground text-xs">{k}</dt>
                      <dd className="break-all whitespace-pre-line">{v}</dd>
                    </div>
                  ))}
                </dl>
                <div className="flex flex-wrap gap-2 pt-1">
                  <Button
                    type="button"
                    size="sm"
                    disabled={busy !== null}
                    onClick={() => setConfirm({ req: r, kind: 'approve' })}
                  >
                    {busy === r.id && <Spinner />}
                    承認する
                  </Button>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={busy !== null}
                    onClick={() => setConfirm({ req: r, kind: 'reject' })}
                  >
                    却下する
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        )}
      </section>

      <section aria-labelledby="totp-heading" className="space-y-4">
        <div className="space-y-1">
          <h2 id="totp-heading" className="text-base font-semibold">
            認証アプリの解除を申請
          </h2>
          <p className="text-muted-foreground text-sm">
            本人確認をしたうえで申請します。リカバリーコードかパスキーがある人は、解除できません。承認されると、認証アプリの登録が消え、全端末からログアウトします。
          </p>
        </div>
        <form onSubmit={(e) => void handleRequestTotpReset(e)} noValidate className="space-y-4">
          <div className="space-y-2">
            <p className="text-sm font-medium">対象の人</p>
            <PersonPicker value={person} disabled={busy !== null} onChange={setPerson} />
          </div>
          <Field>
            <FieldLabel htmlFor="totp-verify">本人確認の方法</FieldLabel>
            <select
              id="totp-verify"
              className="border-input bg-background h-9 w-full rounded-md border px-3 text-sm"
              value={verification}
              disabled={busy !== null}
              onChange={(e) => setVerification(e.target.value as Verification)}
            >
              {(Object.keys(VERIFICATION_LABEL) as Verification[]).map((v) => (
                <option key={v} value={v}>
                  {VERIFICATION_LABEL[v]}
                </option>
              ))}
            </select>
          </Field>
          <Field>
            <FieldLabel htmlFor="totp-note">
              確認の説明{verification === 'other' ? '（必須）' : '（任意）'}
            </FieldLabel>
            <Textarea
              id="totp-note"
              rows={2}
              maxLength={500}
              value={note}
              disabled={busy !== null}
              onChange={(e) => setNote(e.target.value)}
            />
            <FieldDescription>例：学生証を見て本人と確認した。</FieldDescription>
          </Field>
          <Button type="submit" disabled={busy !== null}>
            {busy === 'totp' && <Spinner />}
            申請する
          </Button>
        </form>
      </section>

      <AlertDialog open={confirm !== null} onOpenChange={(open) => !open && setConfirm(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {confirm?.kind === 'approve' ? '承認しますか？' : '却下しますか？'}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {confirm &&
                `${ACTION_LABEL[confirm.req.action]}（申請 ${dateJa(confirm.req.requestedAt)}）`}
              {confirm?.kind === 'approve' && '。承認すると、すぐに操作されます。'}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>キャンセル</AlertDialogCancel>
            <Button
              variant={confirm?.kind === 'approve' ? 'default' : 'destructive'}
              onClick={() => confirm && void handleDecide(confirm.req, confirm.kind)}
            >
              {confirm?.kind === 'approve' ? '承認する' : '却下する'}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
