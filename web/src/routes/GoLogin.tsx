import { takeSignedOut } from '@kosensai/sso';
import { ErrorAlert } from '@/components/Page';
import { Button } from '@kosensai/ui';
import { forgetMe, type DevUser } from '@/api';
import { ACCOUNTS_URL, loginHref, v1, type IdentityMe } from '@/lib/auth';
import { fedcmAvailable, signInWithFedCM, type FedCMOutcome } from '@/lib/fedcm';
import { useEffect, useRef, useState } from 'react';
import { useNavigate } from 'react-router';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.goLogin;

/** FedCM の結果の行き先（完了は次へ。断られたら（コードは得た）ログインの画面のエラーへ戻す） */
function fedcmTarget(o: Exclude<FedCMOutcome, { kind: 'skipped' }>, next: string): string {
  if (o.kind === 'done') return o.next;
  return `/login?error=${encodeURIComponent(o.error)}&next=${encodeURIComponent(next)}`;
}

/**
 * ログインの入口。ログインの手段（パスキー・2段階認証・外部アカウント）は Kosensai ID が持つので、
 * ここは Kosensai ID への入口と、開発用のテストアカウントだけ。
 * ボタン（ログイン）は、FedCM が使えるブラウザでは FedCM を試し、使えない・閉じた・開始で失敗したときは、
 * 別の画面（リダイレクト）のログインへ自動で送る。autoSignIn が真なら、ページを開いたときにも、
 * FedCM で自動の再ログインを一度だけ試す（何も出さない）。
 * entra が真（Microsoft Entra ID でログインする）のときは、FedCM を使わず、学校の Microsoft アカウントの入口だけを出す。
 */
export function GoLogin({
  next,
  devLogin,
  devUsers,
  autoSignIn,
  entra,
}: {
  next: string;
  devLogin: boolean;
  devUsers: DevUser[] | null;
  autoSignIn: boolean;
  entra: boolean;
}) {
  const navigate = useNavigate();
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [fedcm] = useState(() => !entra && fedcmAvailable());
  const tried = useRef(false);

  useEffect(() => {
    if (!fedcm || !autoSignIn || tried.current) return;
    tried.current = true;
    // ログアウトの直後は自動で試さない（同じアカウントですぐ戻ってしまうため）
    if (takeSignedOut()) return;
    // 閉じた・使えない（skipped）は何もしない（ボタンが残っている）
    void signInWithFedCM(next, 'passive').then((o) => {
      if (o.kind === 'skipped') return;
      if (o.kind === 'done') forgetMe();
      void navigate(fedcmTarget(o, next), { replace: true });
    });
  }, [fedcm, autoSignIn, next, navigate]);

  const loginAsDevUser = async (email: string) => {
    setBusy(true);
    setError(null);
    try {
      await v1<IdentityMe>('/auth/dev-login', 'POST', { email });
      forgetMe();
      void navigate(next, { replace: true });
    } catch {
      setError(T.devLoginFailed);
    } finally {
      setBusy(false);
    }
  };

  const login = async () => {
    setBusy(true);
    setError(null);
    const o = await signInWithFedCM(next, 'button');
    if (o.kind === 'skipped') {
      // FedCM が使えない・閉じた・開始で失敗: 別の画面（リダイレクト）のログインへ
      window.location.assign(loginHref(next));
      return;
    }
    if (o.kind === 'done') forgetMe();
    // 断られた（コードは得た）: ログインの画面のエラーを出し、もう一度押せるようにする
    setBusy(false);
    void navigate(fedcmTarget(o, next), { replace: true });
  };

  return (
    <div className="space-y-4">
      {error && <ErrorAlert>{error}</ErrorAlert>}
      {entra ? (
        <Button className="w-full" asChild>
          <a href={loginHref(next)}>{TEXTS.login.entraButton}</a>
        </Button>
      ) : (
        <>
          {fedcm ? (
            <>
              <Button className="w-full" disabled={busy} onClick={() => void login()}>
                {TEXTS.common.login}
              </Button>
            </>
          ) : (
            <Button className="w-full" asChild>
              <a href={loginHref(next)}>{TEXTS.common.login}</a>
            </Button>
          )}
          <p className="text-muted-foreground text-xs">{T.passkeySettingsNote(ACCOUNTS_URL)}</p>
        </>
      )}
      {devLogin && devUsers && (
        <>
          <h2 className="font-medium">{T.testAccountLoginHeading}</h2>
          <ul className="grid gap-2">
            {devUsers.map((u) => (
              <li key={u.email}>
                <Button
                  variant="outline"
                  className="h-auto w-full flex-col items-start gap-0.5 rounded-xl py-2 sm:h-auto"
                  disabled={busy}
                  onClick={() => void loginAsDevUser(u.email)}
                >
                  <span>
                    {u.name}
                    {u.isAdmin ? T.adminDevUserLabel : ''}
                  </span>
                  <span className="text-muted-foreground text-xs font-normal">{u.email}</span>
                </Button>
              </li>
            ))}
          </ul>
        </>
      )}
    </div>
  );
}
