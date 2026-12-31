import { ApiFailure, NetworkError } from './client';

/**
 * 画面に出す文言。何が起きたか・どうすればよいかを書く（18-FR-62）。
 * 問題の種類（pos-sold-out など）は server の problem の type の末尾。
 */
const byProblem: Record<string, string> = {
  'pos-sold-out': '品切れの商品があります。メニューを再読込してください',
  'pos-stock-short': '残数不足です。数を減らしてください',
  'pos-shop-closed': '現在注文を受け付けていません',
  'pos-mobile-closed': 'モバイル注文は現在受付停止中です',
  'pos-too-many-open': '未受取の注文が多いため、新規注文不可です',
  'pos-locked': 'この項目は委員会が固定しているため変更不可です',
  'pos-reason-required': '理由を入力してください',
  'pos-transition': 'この状態では操作不可です。画面を再読込してください',
  'pos-in-use': '注文のある商品は削除不可です。品切れにしてください',
  'pos-not-counting': 'この商品は在庫を数えていません',
  'pos-code-taken': 'このコードは他の店舗が使用中です',
  'pos-id-reused': 'この注文番号は使用済みです',
  'precondition-failed': 'ほかの人が先に変更しました。再読込して再度お試しください',
  'rate-limited': '送信が多すぎます。少し待ってから再度お試しください',
  'invalid-request': '入力内容を確認してください',
  'not-found': '見つかりません。URL か、取消されていないか確認してください',
};

/** エラーを画面の文言にする（操作ごとの文言が無いときの既定） */
export function messageFor(
  error: unknown,
  fallback = '操作に失敗しました。再度お試しください',
): string {
  if (error instanceof NetworkError) {
    return '通信に失敗しました。電波状況を確認して再度お試しください';
  }
  if (error instanceof ApiFailure) {
    if (error.status === 401) return 'ログインが切れています。再度ログインしてください';
    if (error.status === 403) {
      return byProblem[error.problem] ?? 'この操作は役割（担当・店長・委員会）では使用不可です';
    }
    if (byProblem[error.problem]) return byProblem[error.problem] ?? fallback;
    if (error.status === 404) return byProblem['not-found'] ?? fallback;
    if (error.status >= 500) return 'サーバーで問題が起きました。少し待ってから再度お試しください';
  }
  return fallback;
}
