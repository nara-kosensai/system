import { markSignedOut } from '@kosensai/sso';

/**
 * ログアウト（POS のセッションを終える。Kosensai ID のセッションは RP 起点のログアウトに従う）。
 * 通常のフォーム送信で POST する（戻りのリダイレクトに従う）。
 */
export async function logoutForm(): Promise<void> {
  await markSignedOut();
  const form = document.createElement('form');
  form.method = 'POST';
  form.action = '/api/v1/auth/logout';
  document.body.append(form);
  form.submit();
}
