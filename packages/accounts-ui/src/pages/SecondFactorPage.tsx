import { Button, Field, FieldLabel, Input, Link, Separator, Spinner } from '@kosensai/ui';
import { ChevronDown, ChevronUp } from 'lucide-react';
import { useRef, useState, type FormEvent } from 'react';
import { AuthLayout, StatusAlert, type StatusMessage } from '../components/AuthLayout';
import { api, completeLogin, errorText } from '../lib';

const EXPIRED_TEXT = 'ログインの時間が過ぎました。最初からやり直してください。';

export function SecondFactorPage() {
  const [status, setStatus] = useState<StatusMessage | null>(null);
  const [totpCode, setTotpCode] = useState('');
  const [recoveryOpen, setRecoveryOpen] = useState(false);
  const [recoveryCode, setRecoveryCode] = useState('');
  const [busy, setBusy] = useState<'totp' | 'recovery' | null>(null);

  const totpRef = useRef<HTMLInputElement>(null);
  const recoveryRef = useRef<HTMLInputElement>(null);

  async function handleTotp(ev: FormEvent) {
    ev.preventDefault();
    if (busy) return;
    const code = totpCode.replace(/\s/g, '');
    if (code === '') {
      setStatus({ kind: 'error', text: 'コードを入力してください。' });
      totpRef.current?.focus();
      return;
    }
    setBusy('totp');
    setStatus(null);
    try {
      await api('/auth/second-factor/totp', { method: 'POST', body: { code } });
      completeLogin(() =>
        setStatus({ kind: 'success', text: 'ログインしました。この画面は閉じてかまいません。' }),
      );
    } catch (e) {
      setStatus({
        kind: 'error',
        text: errorText(e, {
          'invalid-code': 'コードが違います。認証アプリの表示を確認してください。',
          401: EXPIRED_TEXT,
          'login-failed': EXPIRED_TEXT,
        }),
      });
    } finally {
      setBusy(null);
    }
  }

  async function handleRecovery(ev: FormEvent) {
    ev.preventDefault();
    if (busy) return;
    const code = recoveryCode.replace(/\s/g, '');
    if (code === '') {
      setStatus({ kind: 'error', text: 'リカバリーコードを入力してください。' });
      recoveryRef.current?.focus();
      return;
    }
    setBusy('recovery');
    setStatus(null);
    try {
      await api('/auth/second-factor/recovery-code', { method: 'POST', body: { code } });
      completeLogin(() =>
        setStatus({ kind: 'success', text: 'ログインしました。この画面は閉じてかまいません。' }),
      );
    } catch (e) {
      setStatus({
        kind: 'error',
        text: errorText(e, {
          'invalid-code': 'リカバリーコードが違います。',
          401: EXPIRED_TEXT,
          'login-failed': EXPIRED_TEXT,
        }),
      });
    } finally {
      setBusy(null);
    }
  }

  return (
    <AuthLayout
      title="2つ目の確認"
      description="認証アプリの 6 桁のコードを入力してください。"
      footer={<Link href="/login">ログインし直す</Link>}
    >
      <StatusAlert status={status} />

      <form onSubmit={(e) => void handleTotp(e)} noValidate className="space-y-4">
        <Field>
          <FieldLabel htmlFor="totp">認証アプリのコード</FieldLabel>
          <Input
            ref={totpRef}
            id="totp"
            name="code"
            type="text"
            inputMode="numeric"
            autoComplete="one-time-code"
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            maxLength={16}
            required
            disabled={busy !== null}
            value={totpCode}
            onChange={(e) => setTotpCode(e.target.value)}
          />
        </Field>
        <Button type="submit" className="w-full" disabled={busy !== null}>
          {busy === 'totp' && <Spinner />}
          確認
        </Button>
      </form>

      <Separator />

      <div className="space-y-3">
        <Button
          type="button"
          variant="outline"
          className="w-full justify-between"
          aria-expanded={recoveryOpen}
          aria-controls="recovery-form"
          disabled={busy !== null}
          onClick={() => {
            const nextOpen = !recoveryOpen;
            setRecoveryOpen(nextOpen);
            if (nextOpen) requestAnimationFrame(() => recoveryRef.current?.focus());
          }}
        >
          <span>リカバリーコードを使う</span>
          {recoveryOpen ? <ChevronUp aria-hidden /> : <ChevronDown aria-hidden />}
        </Button>

        {recoveryOpen && (
          <form
            id="recovery-form"
            onSubmit={(e) => void handleRecovery(e)}
            noValidate
            className="space-y-4 pt-1"
          >
            <Field>
              <FieldLabel htmlFor="recovery">リカバリーコード</FieldLabel>
              <Input
                ref={recoveryRef}
                id="recovery"
                name="code"
                type="text"
                autoComplete="off"
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                maxLength={32}
                required
                disabled={busy !== null}
                value={recoveryCode}
                onChange={(e) => setRecoveryCode(e.target.value)}
              />
            </Field>
            <Button type="submit" className="w-full" disabled={busy !== null}>
              {busy === 'recovery' && <Spinner />}
              確認
            </Button>
          </form>
        )}
      </div>
    </AuthLayout>
  );
}
