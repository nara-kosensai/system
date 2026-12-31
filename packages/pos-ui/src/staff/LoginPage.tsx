import { takeSignedOut } from '@kosensai/sso';
import { useEffect, useRef, useState } from 'react';
import { useNavigate, useSearchParams } from 'react-router';
import { Button } from '@kosensai/ui';
import { fedcmAvailable, signInWithFedCM, type FedCMOutcome } from '../lib/fedcm';
import { loginHref, safeNext } from '../lib/nextPath';
import { TEXTS } from '../lib/texts';

/** FedCM で断られた（コードは得た）ときの理由（画面に出す短い文） */
const failedText = TEXTS.login.failed;

/**
 * 店舗側のログイン（SPEC-07 07-FR-10。KOS のログインと同じ）。
 * 開いたら FedCM を静かに1回（passive。何も出さない）。ボタン（ログイン）は button モードで FedCM を試し、
 * 使えない・閉じた・開始で失敗したときは、別の画面（リダイレクト）のログインへ自動で送る。
 */
export function LoginPage() {
  const [params] = useSearchParams();
  const next = safeNext(params.get('next'));
  const navigate = useNavigate();
  const [fedcm] = useState(fedcmAvailable);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const tried = useRef(false);

  useEffect(() => {
    if (!fedcm || tried.current) return;
    tried.current = true;
    // ログアウトの直後は自動で試さない（同じアカウントですぐ戻ってしまうため）
    if (takeSignedOut()) return;
    // 閉じた・使えない（skipped）は何もしない（ボタンが残っている）
    void signInWithFedCM(next, 'passive').then((o) => {
      if (o.kind === 'done') void navigate(o.next, { replace: true });
      else if (o.kind === 'rejected') setError(failedText);
    });
  }, [fedcm, next, navigate]);

  const login = () => {
    setBusy(true);
    setError(null);
    void signInWithFedCM(next, 'button').then((o: FedCMOutcome) => {
      if (o.kind === 'done') {
        void navigate(o.next, { replace: true });
      } else if (o.kind === 'skipped') {
        // FedCM が使えない・閉じた・開始で失敗: 別の画面（リダイレクト）のログインへ
        window.location.assign(loginHref(next));
      } else {
        // 断られた（コードは得た）: 理由を出し、もう一度押せるようにする
        setError(failedText);
        setBusy(false);
      }
    });
  };

  return (
    <main className="mx-auto flex min-h-dvh max-w-sm flex-col justify-center gap-4 p-6">
      <h1 className="text-xl font-semibold">模擬店のレジ・キッチン</h1>
      <p className="text-sm text-text-2">ログインしてください。</p>
      {error && (
        <p role="alert" className="text-sm text-text-assertive">
          {error}
        </p>
      )}
      {fedcm ? (
        <Button className="w-full" disabled={busy} onClick={login}>
          {TEXTS.login.submit}
        </Button>
      ) : (
        <Button className="w-full" render={<a href={loginHref(next)} />}>
          {TEXTS.login.submit}
        </Button>
      )}
    </main>
  );
}
