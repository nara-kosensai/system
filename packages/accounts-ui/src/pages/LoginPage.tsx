import { Button, Field, FieldLabel, Input, Separator, Spinner } from '@kosensai/ui';
import { KeyRound, Mail } from 'lucide-react';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { AuthLayout, StatusAlert, type StatusMessage } from '../components/AuthLayout';
import {
  api,
  cleanNext,
  completeLogin,
  errorText,
  loginErrorText,
  passkeyLogin,
  passkeysAvailable,
  queryParam,
} from '../lib';

function secondFactorHref(next: string | null): string {
  const q = new URLSearchParams();
  if (next) q.set('next', next);
  if (queryParam('fedcm') === '1') q.set('fedcm', '1');
  const s = q.toString();
  return s ? `/login/second-factor?${s}` : '/login/second-factor';
}

/** 有効な提供元（/meta の features）。Microsoft は既定で出す（設定が無ければ /meta から外れる） */
interface Providers {
  microsoft: boolean;
  google: boolean;
  github: boolean;
  devLogin: boolean;
}

const NO_PROVIDERS: Providers = { microsoft: true, google: false, github: false, devLogin: false };

export function LoginPage() {
  const [status, setStatus] = useState<StatusMessage | null>(() => {
    const err = queryParam('error');
    if (err) {
      return { kind: 'error', text: loginErrorText(err) };
    }
    if (queryParam('aal') === '2') {
      return {
        kind: 'info',
        text: 'この操作は二段階認証が必要です。パスキーでログインするか、認証コードを入力してください。',
      };
    }
    return null;
  });

  const [email, setEmail] = useState('');
  const [providers, setProviders] = useState<Providers>(NO_PROVIDERS);
  const [busy, setBusy] = useState<'dev-login' | 'passkey' | null>(null);

  const emailRef = useRef<HTMLInputElement>(null);

  const next = cleanNext(queryParam('next'), location.origin);
  const back = next ? `&return_to=${encodeURIComponent(next)}` : '';
  const msHref = `/api/v1/auth/microsoft/start?purpose=login${back}`;
  const googleHref = `/api/v1/auth/google/start?purpose=login${back}`;
  const githubHref = `/api/v1/auth/github/start?purpose=login${back}`;
  const canPasskey = passkeysAvailable();

  useEffect(() => {
    void api<{ features?: string[] }>('/meta')
      .then(({ data }) => {
        const f = new Set(data.features ?? []);
        setProviders({
          microsoft: f.has('microsoft'),
          google: f.has('google'),
          github: f.has('github'),
          devLogin: f.has('dev_login'),
        });
      })
      .catch((e: unknown) => setStatus({ kind: 'error', text: errorText(e) }));
  }, []);

  async function handleDevLogin(ev: FormEvent) {
    ev.preventDefault();
    if (busy) return;
    const trimmed = email.trim();
    if (trimmed === '' || (emailRef.current && !emailRef.current.checkValidity())) {
      setStatus({ kind: 'error', text: 'メールアドレスを入力してください。' });
      emailRef.current?.focus();
      return;
    }
    setBusy('dev-login');
    setStatus(null);
    try {
      const { status: httpStatus } = await api('/auth/dev-login', {
        method: 'POST',
        body: { email: trimmed },
      });
      if (httpStatus === 202) {
        location.assign(secondFactorHref(next));
        return;
      }
      completeLogin(() =>
        setStatus({ kind: 'success', text: 'ログインしました。この画面は閉じてかまいません。' }),
      );
    } catch (e) {
      setStatus({ kind: 'error', text: errorText(e) });
    } finally {
      setBusy(null);
    }
  }

  async function handlePasskey() {
    if (busy) return;
    setBusy('passkey');
    setStatus(null);
    try {
      await passkeyLogin();
      completeLogin(() =>
        setStatus({ kind: 'success', text: 'ログインしました。この画面は閉じてかまいません。' }),
      );
    } catch (e) {
      setStatus({
        kind: 'error',
        text: errorText(e, { 'login-failed': 'パスキーでのログインに失敗しました。' }),
      });
    } finally {
      setBusy(null);
    }
  }

  return (
    <AuthLayout
      title="ログイン"
      footer="Google・GitHub は、Microsoft（学校のアカウント）の接続後に使えます。"
    >
      <StatusAlert status={status} />

      <section aria-labelledby="sso-heading" className="space-y-2.5">
        <h2 id="sso-heading" className="sr-only">
          アカウントでログイン
        </h2>
        {providers.microsoft && (
          <>
            <Button asChild className="w-full">
              <a href={msHref}>Microsoft（学校のアカウント）でログイン</a>
            </Button>
            <p className="text-muted-foreground text-center text-xs">
              はじめての方は Microsoft（学校のアカウント）でログイン
            </p>
          </>
        )}
        {providers.google && (
          <Button asChild variant="outline" className="w-full">
            <a href={googleHref}>Google でログイン</a>
          </Button>
        )}
        {providers.github && (
          <Button asChild variant="outline" className="w-full">
            <a href={githubHref}>GitHub でログイン</a>
          </Button>
        )}
        {canPasskey && (
          <Button
            type="button"
            variant="outline"
            className="w-full"
            disabled={busy !== null}
            onClick={() => void handlePasskey()}
          >
            {busy === 'passkey' ? <Spinner /> : <KeyRound aria-hidden />}
            パスキーでログイン
          </Button>
        )}
      </section>

      {providers.devLogin && (
        <>
          <div className="flex items-center gap-3" aria-hidden>
            <Separator className="flex-1" />
            <span className="text-muted-foreground text-xs">開発用</span>
            <Separator className="flex-1" />
          </div>
          <section aria-labelledby="dev-login-heading" className="space-y-4">
            <h2 id="dev-login-heading" className="text-sm font-semibold">
              開発用ログイン（テストアカウント）
            </h2>
            <form onSubmit={(e) => void handleDevLogin(e)} noValidate className="space-y-4">
              <Field>
                <FieldLabel htmlFor="email">メールアドレス</FieldLabel>
                <Input
                  ref={emailRef}
                  id="email"
                  name="email"
                  type="email"
                  autoComplete="username"
                  inputMode="email"
                  autoCapitalize="none"
                  autoCorrect="off"
                  spellCheck={false}
                  maxLength={254}
                  required
                  disabled={busy !== null}
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                />
              </Field>
              <Button type="submit" variant="outline" className="w-full" disabled={busy !== null}>
                {busy === 'dev-login' ? <Spinner /> : <Mail aria-hidden />}
                テストアカウントでログイン
              </Button>
            </form>
          </section>
        </>
      )}
    </AuthLayout>
  );
}
