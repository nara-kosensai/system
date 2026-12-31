import { ErrorAlert, Page } from '@/components/Page';
import { Card, CardContent, CardHeader, CardTitle } from '@kosensai/ui';
import { useEffect, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { fetchDevUsers, type DevUser } from '../api';
import { safeNext, useAuthFeatures } from '@/lib/auth';
import { Logo } from '@/components/Logo';
import { GoLogin } from './GoLogin';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.login;

export function Login() {
  const [params] = useSearchParams();
  const [devUsers, setDevUsers] = useState<DevUser[] | null>(null);
  const error = params.get('error');
  // ログインのあとに戻る先（KOS の中の path）
  const next = safeNext(params.get('next'));
  const features = useAuthFeatures();
  // エラーコード（Kosensai ID の RP の失敗）を、利用者が次に何をすればよいかが分かる文言にする
  const errorText =
    error === 'not-invited'
      ? TEXTS.login.notInvited
      : error === 'join-invalid'
        ? T.inviteCodeInvalid
        : error === 'inactive'
          ? T.accountSuspendedOrInactive
          : error === 'unavailable'
            ? features?.entra
              ? TEXTS.login.entraUnavailable
              : T.kosensaiConnectFailed
            : TEXTS.login.failed;

  useEffect(() => {
    if (!features?.devLogin) return;
    void fetchDevUsers().then(setDevUsers);
  }, [features]);

  return (
    <Page>
      <Logo className="flex h-12 justify-center" />
      <Card>
        <CardHeader>
          <CardTitle className="text-xl">{TEXTS.common.login}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-3">
          {error && <ErrorAlert>{errorText}</ErrorAlert>}
          {features && (
            <GoLogin
              next={next}
              devLogin={features.devLogin}
              devUsers={devUsers}
              autoSignIn={error === null}
              entra={features.entra}
            />
          )}
          <p className="text-center text-sm">
            <Link to="/join" className="text-primary underline">
              {TEXTS.join.title}
            </Link>
          </p>
        </CardContent>
      </Card>
    </Page>
  );
}
