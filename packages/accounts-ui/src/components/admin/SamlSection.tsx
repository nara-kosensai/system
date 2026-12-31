// SAML の接続先（Buddycom など）と署名鍵。接続先の登録・変更と、鍵の切り替えは別の管理者の承認が要る。
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Badge,
  Button,
  Field,
  FieldDescription,
  FieldLabel,
  Input,
  Spinner,
  Textarea,
  toast,
} from '@kosensai/ui';
import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { StatusAlert, type StatusMessage } from '../AuthLayout';
import { api, dateJa, errorText } from '../../lib';
import {
  type DualRequest,
  type SamlKeyRotation,
  type SamlSigningKey,
  type SamlSp,
  type SamlSpInput,
} from './types';

const NAME_ID = 'urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress' as const;

const KEY_STATE_LABEL: Record<SamlSigningKey['state'], string> = {
  next: '次の鍵（準備中）',
  active: '使用中',
  retired: '退役',
};

const EMPTY_FORM = {
  name: '',
  entityId: '',
  acsUrl: '',
  spCertPem: '',
  signResponse: true,
  signAssertion: true,
  note: '',
};

function inputFrom(sp: SamlSp, patch: Partial<SamlSpInput>): SamlSpInput {
  return {
    name: sp.name,
    entityId: sp.entityId,
    acsUrl: sp.acsUrl,
    nameIdFormat: NAME_ID,
    signResponse: sp.signResponse,
    signAssertion: sp.signAssertion,
    spCertPem: sp.spCertPem ?? null,
    disabled: sp.disabled,
    ...patch,
  };
}

export function SamlSection() {
  const [sps, setSps] = useState<SamlSp[] | null>(null);
  const [keys, setKeys] = useState<SamlSigningKey[] | null>(null);
  const [form, setForm] = useState(EMPTY_FORM);
  const [busy, setBusy] = useState<string | null>(null);
  const [status, setStatus] = useState<StatusMessage | null>(null);
  const [confirmRetire, setConfirmRetire] = useState(false);

  const load = useCallback(async () => {
    const [a, b] = await Promise.all([
      api<SamlSp[]>('/admin/saml/sps'),
      api<SamlSigningKey[]>('/admin/saml/keys'),
    ]);
    setSps(a.data);
    setKeys(b.data);
  }, []);

  useEffect(() => {
    load().catch((e: unknown) => setStatus({ kind: 'error', text: errorText(e) }));
  }, [load]);

  function set<K extends keyof typeof EMPTY_FORM>(key: K, value: (typeof EMPTY_FORM)[K]) {
    setForm((f) => ({ ...f, [key]: value }));
  }

  async function handleCreate(ev: FormEvent) {
    ev.preventDefault();
    if (busy) return;
    if (!form.acsUrl.startsWith('https://')) {
      setStatus({ kind: 'error', text: 'ACS URL は https:// で始めてください。' });
      return;
    }
    setBusy('create');
    setStatus(null);
    const body: SamlSpInput = {
      name: form.name.trim(),
      entityId: form.entityId.trim(),
      acsUrl: form.acsUrl.trim(),
      nameIdFormat: NAME_ID,
      signResponse: form.signResponse,
      signAssertion: form.signAssertion,
      disabled: false,
    };
    if (form.spCertPem.trim()) body.spCertPem = form.spCertPem.trim();
    try {
      await api<DualRequest>('/admin/saml/sps', { method: 'POST', body });
      setForm(EMPTY_FORM);
      setStatus({ kind: 'success', text: '申請しました。別の管理者が承認すると登録されます。' });
    } catch (e) {
      setStatus({ kind: 'error', text: errorText(e) });
    } finally {
      setBusy(null);
    }
  }

  async function handleDisable(sp: SamlSp) {
    if (busy) return;
    setBusy(`off-${sp.id}`);
    setStatus(null);
    try {
      await api(`/admin/saml/sps/${sp.id}`, {
        method: 'PUT',
        body: inputFrom(sp, { disabled: true }),
      });
      toast.success(`${sp.name} の無効化を申請しました`);
    } catch (e) {
      setStatus({ kind: 'error', text: errorText(e) });
    } finally {
      setBusy(null);
    }
  }

  async function handleRotate(step: SamlKeyRotation['step']) {
    if (busy) return;
    setConfirmRetire(false);
    setBusy(`rot-${step}`);
    setStatus(null);
    try {
      await api<SamlKeyRotation>('/admin/saml/keys:rotate', {
        method: 'POST',
        body: { step },
      });
      if (step === 'prepare') {
        setStatus({
          kind: 'success',
          text: '次の鍵を作りました。下のメタデータを Buddycom に渡してください。',
        });
      } else if (step === 'activate') {
        setStatus({
          kind: 'success',
          text: '切り替えを申請しました。別の管理者が承認すると切り替わります。',
        });
      } else {
        setStatus({ kind: 'success', text: '準備中の鍵を捨てました。' });
      }
      await load();
    } catch (e) {
      setStatus({
        kind: 'error',
        text: errorText(e, { conflict: '今の状態では、この操作はできません。' }),
      });
    } finally {
      setBusy(null);
    }
  }

  const hasNext = keys?.some((k) => k.state === 'next') ?? false;

  return (
    <div className="space-y-8">
      <StatusAlert status={status} />

      <section aria-labelledby="sp-heading" className="space-y-3">
        <h2 id="sp-heading" className="text-base font-semibold">
          接続先（SAML の SP）
        </h2>
        {sps === null ? (
          <Spinner />
        ) : sps.length === 0 ? (
          <p className="text-muted-foreground text-sm">登録された接続先はありません。</p>
        ) : (
          <ul className="space-y-3">
            {sps.map((sp) => (
              <li key={sp.id} className="space-y-2 rounded-lg border p-3.5">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-semibold">{sp.name}</span>
                  {sp.disabled ? (
                    <Badge variant="destructive">無効</Badge>
                  ) : (
                    <Badge variant="secondary">有効</Badge>
                  )}
                </div>
                <p className="text-muted-foreground font-mono text-xs break-all">{sp.entityId}</p>
                <p className="text-muted-foreground text-xs break-all">{sp.acsUrl}</p>
                {!sp.disabled && (
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={busy !== null}
                    onClick={() => void handleDisable(sp)}
                  >
                    {busy === `off-${sp.id}` && <Spinner />}
                    無効にする申請
                  </Button>
                )}
              </li>
            ))}
          </ul>
        )}
      </section>

      <section aria-labelledby="new-sp-heading" className="space-y-4">
        <div className="space-y-1">
          <h2 id="new-sp-heading" className="text-base font-semibold">
            接続先を申請
          </h2>
          <p className="text-muted-foreground text-sm">
            申請したあと、別の管理者が承認すると登録されます。
          </p>
        </div>
        <form onSubmit={(e) => void handleCreate(e)} noValidate className="space-y-4">
          <Field>
            <FieldLabel htmlFor="sp-name">名前</FieldLabel>
            <Input
              id="sp-name"
              value={form.name}
              disabled={busy !== null}
              onChange={(e) => set('name', e.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="sp-entity">Entity ID</FieldLabel>
            <Input
              id="sp-entity"
              value={form.entityId}
              disabled={busy !== null}
              onChange={(e) => set('entityId', e.target.value)}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="sp-acs">ACS URL</FieldLabel>
            <Input
              id="sp-acs"
              type="url"
              value={form.acsUrl}
              disabled={busy !== null}
              onChange={(e) => set('acsUrl', e.target.value)}
            />
            <FieldDescription>
              https:// で始まる URL。ログインの要求と完全に一致します。
            </FieldDescription>
          </Field>
          <Field>
            <FieldLabel htmlFor="sp-cert">SP の証明書（任意）</FieldLabel>
            <Textarea
              id="sp-cert"
              rows={3}
              className="font-mono text-xs"
              value={form.spCertPem}
              disabled={busy !== null}
              onChange={(e) => set('spCertPem', e.target.value)}
            />
          </Field>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              className="size-4"
              checked={form.signResponse}
              disabled={busy !== null}
              onChange={(e) => set('signResponse', e.target.checked)}
            />
            Response に署名する
          </label>
          <label className="flex items-center gap-2 text-sm">
            <input
              type="checkbox"
              className="size-4"
              checked={form.signAssertion}
              disabled={busy !== null}
              onChange={(e) => set('signAssertion', e.target.checked)}
            />
            Assertion に署名する
          </label>
          <Button type="submit" disabled={busy !== null}>
            {busy === 'create' && <Spinner />}
            申請する
          </Button>
        </form>
      </section>

      <section aria-labelledby="keys-heading" className="space-y-3">
        <div className="space-y-1">
          <h2 id="keys-heading" className="text-base font-semibold">
            署名鍵
          </h2>
          <p className="text-muted-foreground text-sm">
            鍵を替えるときは、次の順に進めます。1. 次の鍵を作る、2. メタデータを Buddycom に渡す、3.
            切り替えを申請する。
          </p>
        </div>

        {keys === null ? (
          <Spinner />
        ) : keys.length === 0 ? (
          <p className="text-muted-foreground text-sm">署名鍵はまだありません。</p>
        ) : (
          <ul className="divide-y rounded-lg border">
            {keys.map((k) => (
              <li key={k.id} className="space-y-1 px-3.5 py-3">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-semibold">{KEY_STATE_LABEL[k.state]}</span>
                  {k.valid ? (
                    <Badge variant="secondary">有効期間内</Badge>
                  ) : (
                    <Badge variant="destructive">期間外</Badge>
                  )}
                </div>
                <p className="text-muted-foreground text-xs">
                  {dateJa(k.notBefore)} から {dateJa(k.notAfter)} まで
                </p>
              </li>
            ))}
          </ul>
        )}

        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            variant="outline"
            disabled={busy !== null}
            onClick={() => void handleRotate('prepare')}
          >
            {busy === 'rot-prepare' && <Spinner />}
            次の鍵を作る
          </Button>
          <Button
            type="button"
            variant="outline"
            disabled={busy !== null || !hasNext}
            onClick={() => void handleRotate('activate')}
          >
            {busy === 'rot-activate' && <Spinner />}
            切り替えを申請
          </Button>
          <Button
            type="button"
            variant="outline"
            className="text-destructive"
            disabled={busy !== null || !hasNext}
            onClick={() => setConfirmRetire(true)}
          >
            準備中の鍵を捨てる
          </Button>
        </div>
        <p className="text-muted-foreground text-xs">
          切り替えは、別の管理者が承認すると行われます。
        </p>
      </section>

      <section aria-labelledby="meta-heading" className="space-y-3">
        <h2 id="meta-heading" className="text-base font-semibold">
          メタデータ（Buddycom に渡す）
        </h2>
        <div className="flex flex-wrap gap-2">
          <Button asChild variant="outline">
            <a href="/api/v1/admin/saml/metadata?variant=both">現役と準備中の鍵</a>
          </Button>
          <Button asChild variant="outline">
            <a href="/api/v1/admin/saml/metadata?variant=next">準備中の鍵だけ</a>
          </Button>
        </div>
      </section>

      <AlertDialog open={confirmRetire} onOpenChange={setConfirmRetire}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>準備中の鍵を捨てますか？</AlertDialogTitle>
            <AlertDialogDescription>
              作り直すまで、切り替えはできません。Buddycom に渡したメタデータは使えなくなります。
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>キャンセル</AlertDialogCancel>
            <Button variant="destructive" onClick={() => void handleRotate('retire-next')}>
              捨てる
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
