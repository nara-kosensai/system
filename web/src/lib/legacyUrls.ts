/**
 * 以前の URL → 今の URL（SPEC-20 §5）。配った案内・ブックマーク・通知のリンクが切れないように転送する。
 * :name は前後で同じ名前の部分。検索部分（?post=5 など）は引き継ぐ。
 */
export const LEGACY_URLS: Record<string, string> = {
  '/onboarding': '/welcome',
  '/me': '/',
  '/availability': '/staff/shifts/requests',
  '/shifts': '/staff/shifts',
  '/map': '/staff/map',
  '/org': '/staff/org',
  '/catalog': '/staff/catalog',
  '/admin/org': '/staff/org?edit=1',
  '/admin/users': '/admin/people',
  '/admin/users/:userId': '/admin/people/:userId',
  '/admin/users/:userId/availability': '/admin/people/:userId?tab=availability',
  '/admin/activation': '/admin/people',
  '/admin/people/invitations': '/admin/people',
  '/admin/invites': '/admin/people/invite-codes',
  '/admin/people/invite-links': '/admin/people/invite-codes',
  '/admin/slots': '/admin/shifts/setup',
  '/admin/posts': '/admin/shifts/setup',
  '/admin/posts/:postId': '/admin/shifts/setup/posts/:postId',
  '/admin/shifts/slots': '/admin/shifts/setup',
  '/admin/shifts/posts': '/admin/shifts/setup',
  '/admin/shifts/posts/:postId': '/admin/shifts/setup/posts/:postId',
  '/admin/availability': '/admin/shifts/requests',
  '/admin/assign': '/admin/shifts',
  '/admin/shifts/assign': '/admin/shifts',
  // Buddycom の利用者・利用枠・CSV 作成の画面は消した。利用者は「ユーザー」へ、ほかは「ログイン情報」へ
  '/admin/license-groups': '/admin/people',
  '/admin/license-groups/grants': '/admin/buddycom',
  '/admin/buddycom/members': '/admin/people',
  '/admin/buddycom/licenses': '/admin/buddycom',
  '/admin/buddycom/license-export': '/admin/buddycom',
  '/admin/buddycom/export': '/admin/buddycom',
  // 参加コードは招待コードにまとめた
  '/participation-code': '/join/code',
  '/admin/print': '/admin/exports',
  // 企画の遅延は、管理の「当日」（投票状況もそこへ）
  '/admin/progress': '/admin/event-day',
  '/stage/live': '/admin/event-day',
  '/admin/votes': '/admin/event-day',
  '/admin/requirements': '/admin/forms',
  '/admin/requirements/new': '/admin/forms/new',
  '/admin/requirements/roles': '/admin/forms/roles',
  '/admin/requirements/:requirementId': '/admin/forms/:requirementId',
  '/staff/surveys': '/admin/forms',
  '/staff/surveys/new': '/admin/forms/new',
  '/staff/surveys/:requirementId': '/admin/forms/:requirementId/results',
};

const SHIFT_TABS: Record<string, string> = { request: 'requests', shifts: 'mine' };

/** 転送先を作る。params は URL の :name の値、search は元の検索部分 */
export function legacyTarget(
  from: string,
  params: Record<string, string | undefined>,
  search: string,
): string {
  const [path = '/', fixed] = LEGACY_URLS[from]!.split('?');
  const query = new URLSearchParams(search);
  let to = path.replace(/:(\w+)/g, (_, name: string) => encodeURIComponent(params[name] ?? ''));
  // シフトのタブは、検索部分から URL の階層に移した
  if (from === '/shifts') {
    const tab = SHIFT_TABS[query.get('tab') ?? ''];
    query.delete('tab');
    if (tab) to += `/${tab}`;
  }
  // 以前の「人ごと」「個人TT」は、シフト表の「人」にまとめた
  if (path === '/admin/shifts' && query.get('view') === 'person') query.set('view', 'people');
  for (const [k, v] of new URLSearchParams(fixed)) query.set(k, v);
  const s = query.toString();
  return s ? `${to}?${s}` : to;
}
