import {
  redirect,
  type LoaderFunctionArgs,
  type RouteObject,
  type ShouldRevalidateFunction,
} from 'react-router';
import {
  ApiError,
  activationApi,
  adminApi,
  adminAvailabilityApi,
  buddycomApi,
  assignApi,
  auditApi,
  auditEventsApi,
  availabilityApi,
  fetchMyBuddycom,
  fetchMyProfile,
  mapApi,
  fetchMyShifts,
  fetchOrgChart,
  fetchMe,
  type Me,
  fetchOnboarding,
  periodApi,
  postApi,
  scopeApi,
  slotApi,
  unitApi,
  votesApi,
  progressApi,
  fetchCatalog,
} from './api';
import { AppShell } from '@/components/AppShell';
import { approvalApi } from '@/lib/adminPeople';
import { safeNext } from '@/lib/auth';
import { announcementApi } from '@/lib/announcements';
import { inboxApi, inboxForHome } from '@/lib/inbox';
import { materialApi } from '@/lib/materials';
import { mcpApi } from '@/lib/mcp';
import { stagingAccessApi } from '@/lib/stagingAccess';
import { settingsApi } from '@/lib/settings';
import { fetchThirdPartyLicenses } from '@/lib/thirdPartyLicenses';
import { activeInvitesOf, inviteApi, unusedApi } from '@/lib/inviteApi';
import { adminOrgApi, adminParticipationApi } from '@/lib/participationsAdmin';
import {
  editionApi,
  formApi,
  pickEdition,
  requirementApi,
  reviewerRoleApi,
  roleApi,
  targetFieldsOf,
} from '@/lib/documentsAdmin';
import { loadEditionDetail } from '@/lib/editionSettings';
import { LEGACY_URLS, legacyTarget } from '@/lib/legacyUrls';
import {
  fetchAdvisorPeople,
  fetchMyParticipations,
  fetchParticipation,
  fetchParticipationMembers,
  fetchSubmissionSummaries,
  headOf,
  headOfView,
  memberApi,
  participationExtraApi,
  type MyParticipation,
} from '@/lib/orgs';
import { loadSubmission, loadSubmissions } from '@/lib/submissions';
import { loadQueue, loadReview } from '@/lib/reviewScreen';
import { loadRequirementTable } from '@/lib/reviewRequirement';
import { loadStatus } from '@/lib/reviewStatus';
import { loadExports } from '@/lib/reviewExports';
import { fetchFiscalYears, fetchReviewSummary } from '@/lib/reviews';
import { gradeApi } from '@/lib/grade';
import { fetchMyGroups, isRosterOnly } from '@/lib/groups';
import { Home } from './routes/Home';
import { lazyRoute } from './routes/lazy';
import {
  accountingApi,
  advanceApi,
  cashFundApi,
  fetchAccountingAccess,
  receiptApi,
  submissionApi,
  closingApi,
} from '@/lib/accounting';
import { loadFormResults } from './routes/AdminFormResults';
import { Login } from './routes/Login';
import { Onboarding } from './routes/Onboarding';
import { RouteError } from './routes/RouteError';
import { TEXTS } from '@/lib/texts';

// ログイン必須。初回確認が済むまでは /welcome 以外に進ませない（サーバー側でも業務APIを拒否する）。
// ログイン状態と「初回確認済みか」は /api/me の1回の通信で分かる。
// 開こうとした画面は、ログインのあとに戻れるように渡す（17-FR-13）
async function requireUser(request: Request) {
  const me = await fetchMe();
  if (!me) {
    const { pathname, search } = new URL(request.url);
    const next = pathname + search;
    throw redirect(next === '/' ? '/login' : `/login?next=${encodeURIComponent(next)}`);
  }
  return me;
}

// 初回確認が済んだ一般ユーザー向けの画面
async function requireConfirmed(request: Request) {
  const me = await requireUser(request);
  if (!me.confirmed) throw redirect('/welcome');
  return me;
}

// 旧の API（/api/ の v1 以外）を使う画面。旧 users の行がない人は開けない（団体の画面だけ使える）
async function requireLegacy(request: Request) {
  const me = await requireConfirmed(request);
  if (me.legacy === false) throw new ApiError(TEXTS.common.noPermission, 403);
  return me;
}

// 管理者のみ。見た目の制限であり、本当の権限判定はサーバー側（/api/admin/*）で行う
async function requireAdmin(request: Request) {
  const me = await requireLegacy(request);
  if (!me.isAdmin) throw new ApiError(TEXTS.common.noPermission, 403);
  return me;
}

// 管理者のみ。/api/v1 だけを使う画面に使う（旧 users の行がない人も開ける）
async function requireAdminV1(request: Request) {
  const me = await requireConfirmed(request);
  if (!me.isAdmin) throw new ApiError(TEXTS.common.noPermission, 403);
  return me;
}

/**
 * 団体（参加）の画面を開ける人。自分の参加（構成員か担当教員）か、管理者（URL を直接開いて読める。サーバーが判定する）。
 * 自分の参加の一覧も返す（自分の参加なら役割が分かる）。
 */
async function requireOrg(request: Request, participationId: string) {
  const me = await requireConfirmed(request);
  const mine = await fetchMyParticipations();
  const p = mine.find((x) => x.id === participationId) ?? null;
  if (!p && !me.isAdmin) throw new ApiError(TEXTS.common.noPermission, 403);
  return { me, p };
}

/**
 * 審査の画面（/review/*）を開ける人。審査者（審査待ち。担当教員を含む）・役割表の担当（状況・要件の表・出力。13-FR-30）・そのどちらか（提出の審査）。
 * 管理者は、審査の担当でなくても全部開ける。
 * 立場の取得に失敗したときは止めない（見た目の制限。本当の権限はサーバーが判定する）。
 * 返すのは、審査待ちの一覧も開けるか（審査の画面の「戻る」の行き先に使う）。
 */
async function requireReview(request: Request, need: 'reviewer' | 'staff' | 'either') {
  const me = await requireConfirmed(request);
  if (me.isAdmin) return { canOpenQueue: true };
  const s = await fetchReviewSummary().catch(() => null);
  const ok =
    !s || (need === 'reviewer' ? s.reviewer : need === 'staff' ? s.staff : s.reviewer || s.staff);
  if (!ok) throw new ApiError(TEXTS.common.noPermission, 403);
  return { canOpenQueue: !s || s.reviewer };
}

/** 団体の参加（今の年度）・審査の立場など、ほかの所属があるか（利用者の登録だけの人の判定に使う） */
const hasOtherWork = (
  participations: MyParticipation[],
  review: { reviewer: boolean; staff: boolean } | null,
) => participations.some((p) => p.isCurrent) || review?.reviewer === true || review?.staff === true;

/** 利用者の登録だけの人か（10-FR-58）。取れなければ偽（ふつうの画面） */
async function rosterOnlyOf(me: Me): Promise<boolean> {
  // 管理者は対象外（isRosterOnly と同じ）。立場の確認を待たずに、画面のデータを取りに行く
  if (me.isAdmin) return false;
  const [groups, participations, review] = await Promise.all([
    fetchMyGroups(),
    fetchMyParticipations().catch(() => [] as MyParticipation[]),
    fetchReviewSummary().catch(() => null),
  ]);
  return isRosterOnly({
    isAdmin: me.isAdmin,
    groups,
    hasOtherWork: hasOtherWork(participations, review),
  });
}

/** 審査の画面の読み込み。権限の確認を先に行う（確認に失敗した人の分は読まない） */
const reviewGuarded =
  <T,>(need: 'reviewer' | 'staff' | 'either', load: (request: Request) => Promise<T>) =>
  async ({ request }: LoaderFunctionArgs): Promise<T> => {
    await requireReview(request, need);
    return load(request);
  };

/** 団体の画面の読み込みを、権限の確認と同時に走らせる（guarded と同じ。権限がなければ捨てる） */
const orgGuarded =
  <T,>(load: (participationId: string, request: Request) => Promise<T>) =>
  ({ params, request }: LoaderFunctionArgs): Promise<T> => {
    const id = params.participationId ?? '';
    const data = load(id, request);
    data.catch(() => undefined);
    return requireOrg(request, id).then(() => data);
  };

/** 団体の画面の見出し（自分の参加なら一覧の形、管理者が直接開いたなら参加の詳細の形） */
// 部門・日付タブなど、URL の ?query だけが変わるときは、データを取り直さない
const ignoreSearchChange: ShouldRevalidateFunction = ({
  currentUrl,
  nextUrl,
  defaultShouldRevalidate,
}) =>
  currentUrl.pathname === nextUrl.pathname && currentUrl.search !== nextUrl.search
    ? false
    : defaultShouldRevalidate;

// シフトの2つのタブ（/staff/shifts/mine・/requests）の行き来では、データを取り直さない
const ignoreShiftTabChange: ShouldRevalidateFunction = ({
  currentUrl,
  nextUrl,
  defaultShouldRevalidate,
}) => (currentUrl.pathname === nextUrl.pathname ? defaultShouldRevalidate : false);

// 共通レイアウト（ログイン確認）は、別のページへ移るときだけ確認する。画面内の更新では取り直さない
const onlyOnNavigation: ShouldRevalidateFunction = ({ currentUrl, nextUrl }) =>
  currentUrl.pathname !== nextUrl.pathname;

/**
 * 画面の権限確認とデータ取得を同時に走らせる（確認を待ってからデータを取ると、通信が1往復分遅くなる）。
 * 権限がなければエラー（またはリダイレクト）にし、先に走らせたデータの結果は捨てる。
 */
const guarded =
  <T,>(
    guard: (request: Request) => Promise<unknown>,
    load: (args: LoaderFunctionArgs) => Promise<T>,
  ) =>
  (args: LoaderFunctionArgs): Promise<T> => {
    const data = load(args);
    data.catch(() => undefined); // 権限エラーで捨てるとき、未処理のエラーにしない
    return guard(args.request).then(() => data);
  };

/** マップに印がある持ち場の id（持ち場名を、マップへのリンクにするかの判断に使う） */
const markedPostIds = () =>
  mapApi
    .markers()
    .then((ms) => ms.flatMap((m) => (m.postId === null ? [] : [m.postId])))
    .catch(() => []);

/** シフトの準備（一覧と、持ち場を1つ開いた画面で同じものを使う） */
const shiftSetupData = async () => {
  const [departments, posts, slots, users, scopes, assign, me] = await Promise.all([
    adminApi.departments(),
    postApi.list(),
    slotApi.list(),
    adminApi.users(),
    scopeApi.get(),
    assignApi.data(),
    fetchMe(),
  ]);
  return {
    departments,
    posts,
    slots,
    users,
    scopes,
    excludedSlotIds: assign.excludedSlotIds,
    meId: me?.id,
  };
};

/** 以前の URL の転送（SPEC-20 §5） */
const legacyRoutes = Object.keys(LEGACY_URLS).map((path): RouteObject => ({
  path,
  loader: ({ params, request }) =>
    redirect(legacyTarget(path, params, new URL(request.url).search)),
}));

/** 画面の一覧（SPEC-20 §5）。URL の先頭がワークスペースを表す（lib/workspaces.ts） */
export const routes: RouteObject[] = [
  {
    path: '/login',
    element: <Login />,
    errorElement: <RouteError />,
    loader: async ({ request }) =>
      (await fetchMe()) ? redirect(safeNext(new URL(request.url).searchParams.get('next'))) : null,
  },
  {
    // 招待コードでの登録の完了（ログインのあと戻る先）。ログインの要らない画面
    path: '/join/done',
    lazy: lazyRoute('JoinDone'),
    errorElement: <RouteError />,
  },
  {
    // 招待コードを入力して登録する画面（公開）
    path: '/join',
    lazy: lazyRoute('Join'),
    errorElement: <RouteError />,
    // ログイン中の人は、登録ではなく、所属を足す画面へ
    loader: async ({ request }) =>
      (await fetchMe()) ? redirect(`/join/code${new URL(request.url).search}`) : null,
  },
  {
    // ログインした人が招待コードを入力する画面（アカウントを作った直後にも開く）
    path: '/join/code',
    lazy: lazyRoute('EnterInviteCode'),
    errorElement: <RouteError />,
    loader: async ({ request }) => {
      await requireUser(request);
      return null;
    },
  },
  {
    // 以前の招待URL（/join/{token}）は廃止した。コードの入力を案内する
    path: '/join/:token',
    errorElement: <RouteError />,
    loader: () => redirect('/join?error=url'),
  },
  {
    // ログインとセキュリティの案内（設定は Kosensai ID で行う）
    path: '/settings/security',
    lazy: async () => {
      const m = await import('./routes/SecuritySettings');
      return { Component: m.SecuritySettings };
    },
    errorElement: <RouteError />,
  },
  {
    // AI アプリ（MCP）を KOS につなぐ許可の画面（管理者。ナビのない1枚の画面。SPEC-24 24-FR-11）
    path: '/oauth/authorize',
    lazy: lazyRoute('McpAuthorize'),
    errorElement: <RouteError />,
    loader: async ({ request }) => {
      const me = await requireAdminV1(request);
      return { name: me.name };
    },
  },
  {
    path: '/welcome',
    element: <Onboarding />,
    errorElement: <RouteError />,
    loader: async ({ request }) => {
      const [me, data] = await Promise.all([requireUser(request), fetchOnboarding()]);
      if (me.confirmed) throw redirect('/');
      return data;
    },
  },
  ...legacyRoutes,
  {
    element: <AppShell />,
    errorElement: <RouteError />,
    // 自分の参加の一覧は、ナビ（団体のワークスペース）に使う。取れなくても、ほかの画面は使える
    loader: async ({ request }) => {
      const [me, participations, review, groups, accounting] = await Promise.all([
        requireConfirmed(request),
        fetchMyParticipations().catch(() => [] as MyParticipation[]),
        // 審査の立場も、取れなくてもほかの画面は使える（審査のナビが出ないだけ）
        fetchReviewSummary().catch(() => null),
        // 所属も同じ（取れなければ、ナビに出ないだけ）
        fetchMyGroups(),
        // 会計の立場も同じ（取れなければ、会計のメニューが出ないだけ）
        fetchFiscalYears()
          .catch(() => [])
          .then((years) => fetchAccountingAccess(years)),
      ]);
      // 利用者の登録だけの人は、ワークスペースを出さない（ホーム・受信箱・設定と、Buddycom のカードだけ。10-FR-58）
      const rosterOnly = isRosterOnly({
        isAdmin: me.isAdmin,
        groups,
        hasOtherWork: hasOtherWork(participations, review),
      });
      return { me, participations, review, rosterOnly, accounting };
    },
    shouldRevalidate: onlyOnNavigation,
    children: [
      {
        // 画面のエラー・権限なしは、ナビを残したまま中身の場所に出す
        errorElement: <RouteError />,
        children: [
          {
            path: '/',
            element: <Home />,
            shouldRevalidate: ignoreSearchChange,
            loader: async ({ request }) => {
              const me = await requireConfirmed(request);
              // 利用者の登録だけの人のホーム（受信箱・設定と Buddycom のカードだけ。10-FR-58）
              if (await rosterOnlyOf(me)) {
                const [inbox, buddycom] = await Promise.all([
                  inboxForHome(),
                  fetchMyBuddycom().catch(() => null),
                ]);
                return {
                  me,
                  rosterOnly: true,
                  availability: null,
                  shifts: [],
                  buddycom,
                  profile: null,
                  markedPosts: [],
                  inbox,
                  participations: [],
                };
              }
              // 旧 users の行がない人は、旧 URL の API（シフト・Buddycom など）を呼ばない
              const legacy = me.legacy !== false;
              const [availability, shifts, buddycom, profile, markedPosts, inbox, participations] =
                await Promise.all([
                  legacy ? availabilityApi.get() : null,
                  legacy ? fetchMyShifts() : null,
                  legacy ? fetchMyBuddycom().catch(() => null) : null,
                  legacy ? fetchMyProfile().catch(() => null) : null,
                  legacy ? markedPostIds() : [],
                  inboxForHome(),
                  fetchMyParticipations().catch(() => [] as MyParticipation[]),
                ]);
              return {
                me,
                rosterOnly: false,
                availability,
                shifts: shifts?.shifts ?? [],
                buddycom,
                profile,
                markedPosts,
                inbox,
                participations,
              };
            },
          },
          {
            path: '/staff/shifts/:tab?',
            lazy: lazyRoute('Shifts'),
            shouldRevalidate: ignoreShiftTabChange,
            loader: guarded(requireLegacy, async () => {
              const [availability, shifts, markedPosts] = await Promise.all([
                availabilityApi.get(),
                fetchMyShifts(),
                markedPostIds(),
              ]);
              return { availability, shifts, markedPosts };
            }),
          },
          {
            path: '/staff/catalog',
            lazy: lazyRoute('Catalog'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireLegacy, async () => ({ catalog: await fetchCatalog() })),
          },
          {
            // お知らせの一斉配信と送信履歴（年度は URL の ?year= で選ぶ。全体は管理者だけ。サーバーが判定する）
            path: '/staff/announcements',
            lazy: lazyRoute('StaffAnnouncements'),
            loader: guarded(requireConfirmed, async ({ request }) => {
              const [me, years] = await Promise.all([fetchMe(), fetchFiscalYears()]);
              const picked = new URL(request.url).searchParams.get('year');
              const year =
                years.find((y) => y.id === picked) ?? years.find((y) => y.isCurrent) ?? null;
              const [history, options] = year
                ? await Promise.all([
                    announcementApi.history(year.id),
                    announcementApi.targetOptions(year.id),
                  ])
                : [{ items: [] }, null];
              return {
                isAdmin: me?.isAdmin === true,
                years,
                year,
                history: history.items,
                options,
              };
            }),
          },
          {
            // 団体に見せる資料の管理（年度は URL の ?year= で選ぶ。スタッフと管理者。サーバーが判定する）
            path: '/staff/materials',
            lazy: lazyRoute('StaffMaterials'),
            loader: guarded(requireConfirmed, async ({ request }) => {
              const years = await fetchFiscalYears();
              const picked = new URL(request.url).searchParams.get('year');
              const year =
                years.find((y) => y.id === picked) ?? years.find((y) => y.isCurrent) ?? null;
              const [list, options] = year
                ? await Promise.all([
                    materialApi.list(year.id),
                    announcementApi.targetOptions(year.id),
                  ])
                : [{ items: [] }, { fields: [] }];
              return { years, year, items: list.items, fields: options.fields };
            }),
          },
          {
            // 会計の予算（計画書「予算の管理」）。見せる範囲はサーバーが決める
            path: '/accounting/budget',
            lazy: lazyRoute('AccountingBudget'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireConfirmed, async () => {
              const fy = (await fetchFiscalYears()).find((y) => y.isCurrent);
              if (!fy) throw new ApiError(TEXTS.common.noPermission, 404);
              const [budget, access, requests] = await Promise.all([
                accountingApi.budget(fy.id),
                accountingApi.me(fy.id),
                accountingApi.requests(fy.id).catch(() => null),
              ]);
              return { fiscalYear: fy, budget, access, requests };
            }),
          },
          {
            // 予算の設定（総額・部署ごとの割当・融通・会計の担当）。年度の初めに使う。見せる範囲はサーバーが決める
            path: '/accounting/budget/settings',
            lazy: lazyRoute('AccountingBudgetSettings'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireConfirmed, async () => {
              const fy = (await fetchFiscalYears()).find((y) => y.isCurrent);
              if (!fy) throw new ApiError(TEXTS.common.noPermission, 404);
              const [budget, access, requests] = await Promise.all([
                accountingApi.budget(fy.id),
                accountingApi.me(fy.id),
                accountingApi.requests(fy.id).catch(() => null),
              ]);
              return { fiscalYear: fy, budget, access, requests };
            }),
          },
          {
            // 決算（財源と部署ごとの予算・実績・差。Excel と PDF）。会計の担当と管理者
            path: '/accounting/closing',
            lazy: lazyRoute('AccountingClosing'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireConfirmed, async () => {
              const fy = (await fetchFiscalYears()).find((y) => y.isCurrent);
              if (!fy) throw new ApiError(TEXTS.common.noPermission, 404);
              return { fiscalYear: fy, closing: await closingApi.get(fy.id) };
            }),
          },
          {
            // 提出（領収書を選んで1回にまとめ、明細書と立替者ごとの金額を出す）。会計の担当と管理者
            path: '/accounting/submissions',
            lazy: lazyRoute('AccountingSubmissions'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireConfirmed, async () => {
              const fy = (await fetchFiscalYears()).find((y) => y.isCurrent);
              if (!fy) throw new ApiError(TEXTS.common.noPermission, 404);
              return { fiscalYear: fy, list: await submissionApi.list(fy.id) };
            }),
          },
          {
            // 領収書を選ぶ画面（提出を作る）
            path: '/accounting/submissions/new',
            lazy: lazyRoute('AccountingSubmissionNew'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireConfirmed, async () => {
              const fy = (await fetchFiscalYears()).find((y) => y.isCurrent);
              if (!fy) throw new ApiError(TEXTS.common.noPermission, 404);
              const candidates = await submissionApi.candidates(fy.id);
              return { fiscalYear: fy, candidates: candidates.items };
            }),
          },
          {
            // 提出の詳細（作成中は編集・記録）
            path: '/accounting/submissions/:id',
            lazy: lazyRoute('AccountingSubmissionDetail'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireConfirmed, async ({ params }) => {
              const fy = (await fetchFiscalYears()).find((y) => y.isCurrent);
              if (!fy) throw new ApiError(TEXTS.common.noPermission, 404);
              const [detail, candidates, list] = await Promise.all([
                submissionApi.get(fy.id, params.id ?? ''),
                submissionApi.candidates(fy.id),
                submissionApi.list(fy.id),
              ]);
              return { fiscalYear: fy, detail, candidates: candidates.items, list };
            }),
          },
          {
            // 後援会から受け取った現金（部署ごと）。会計の担当と管理者
            path: '/accounting/cash-funds',
            lazy: lazyRoute('AccountingCashFunds'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireConfirmed, async () => {
              const fy = (await fetchFiscalYears()).find((y) => y.isCurrent);
              if (!fy) throw new ApiError(TEXTS.common.noPermission, 404);
              const [cash, budget] = await Promise.all([
                cashFundApi.list(fy.id),
                accountingApi.budget(fy.id),
              ]);
              return { fiscalYear: fy, cash, budget };
            }),
          },
          {
            // 立替えた人ごとの合計（会計の担当と管理者）
            path: '/accounting/advances',
            lazy: lazyRoute('AccountingAdvances'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireConfirmed, async () => {
              const fy = (await fetchFiscalYears()).find((y) => y.isCurrent);
              if (!fy) throw new ApiError(TEXTS.common.noPermission, 404);
              return { fiscalYear: fy, advances: await advanceApi.list(fy.id) };
            }),
          },
          {
            // 領収書の登録・確定（会計の担当と管理者。見せる範囲はサーバーが決める）
            path: '/accounting/receipts',
            lazy: lazyRoute('AccountingReceipts'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireConfirmed, async () => {
              const fy = (await fetchFiscalYears()).find((y) => y.isCurrent);
              if (!fy) throw new ApiError(TEXTS.common.noPermission, 404);
              const [receipts, access] = await Promise.all([
                receiptApi.list(fy.id),
                accountingApi.me(fy.id),
              ]);
              return { fiscalYear: fy, receipts, access };
            }),
          },
          {
            // AI アプリから領収書を登録する手順（会計の担当と管理者）
            path: '/accounting/receipts/mcp',
            lazy: lazyRoute('AccountingMcp'),
            loader: guarded(requireConfirmed, async () => ({
              serverUrl: await mcpApi.connections().then(
                (c) => c.serverUrl,
                () => null,
              ),
            })),
          },
          {
            // 領収書を登録する（部長・委員長・会計など。部署は見られる範囲だけサーバーが決める）
            path: '/accounting/receipts/new',
            lazy: lazyRoute('AccountingReceiptNew'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireConfirmed, async () => {
              const fy = (await fetchFiscalYears()).find((y) => y.isCurrent);
              if (!fy) throw new ApiError(TEXTS.common.noPermission, 404);
              const [budget, access] = await Promise.all([
                accountingApi.budget(fy.id),
                accountingApi.me(fy.id),
              ]);
              return { fiscalYear: fy, budget, access };
            }),
          },
          {
            // 領収書の中身（購入先・日付・金額・明細）を入れて直す。登録した本人だけ
            path: '/accounting/receipts/:id/edit',
            lazy: lazyRoute('AccountingReceiptEdit'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireConfirmed, async ({ params }) => {
              const fy = (await fetchFiscalYears()).find((y) => y.isCurrent);
              if (!fy) throw new ApiError(TEXTS.common.noPermission, 404);
              const [receipt, budget, access] = await Promise.all([
                receiptApi.get(fy.id, params.id ?? ''),
                accountingApi.budget(fy.id),
                accountingApi.me(fy.id),
              ]);
              return { fiscalYear: fy, receipt, budget, access };
            }),
          },
          {
            // 会計の確認: 1件の明細と残り。確定は会計の担当だけ
            path: '/accounting/receipts/:id',
            lazy: lazyRoute('AccountingReceiptDetail'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireConfirmed, async ({ params }) => {
              const fy = (await fetchFiscalYears()).find((y) => y.isCurrent);
              if (!fy) throw new ApiError(TEXTS.common.noPermission, 404);
              const [receipt, budget, me] = await Promise.all([
                receiptApi.get(fy.id, params.id ?? ''),
                accountingApi.budget(fy.id),
                accountingApi.me(fy.id).catch(() => null),
              ]);
              return { fiscalYear: fy, receipt, budget, me };
            }),
          },
          {
            // 会計の担当を決める（管理者だけ。見せる範囲はサーバーが決める）
            path: '/accounting/staff',
            lazy: lazyRoute('AccountingStaff'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireConfirmed, async () => {
              const fy = (await fetchFiscalYears()).find((y) => y.isCurrent);
              if (!fy) throw new ApiError(TEXTS.common.noPermission, 404);
              return { fiscalYear: fy, staff: await accountingApi.staff(fy.id) };
            }),
          },
          {
            path: '/inbox',
            lazy: lazyRoute('Inbox'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireConfirmed, async () => ({ items: await inboxApi.list() })),
          },
          {
            path: '/settings',
            lazy: lazyRoute('Settings'),
            loader: async ({ request }) => {
              const [me, grade] = await Promise.all([
                requireConfirmed(request),
                gradeApi.get().catch(() => null),
              ]);
              return { me, grade };
            },
          },
          {
            path: '/settings/display',
            lazy: lazyRoute('SettingsDisplay'),
          },
          {
            path: '/settings/account',
            lazy: lazyRoute('SettingsAccount'),
          },
          {
            path: '/settings/notifications',
            lazy: lazyRoute('NotificationSettings'),
            loader: guarded(requireConfirmed, async () => ({ prefs: await inboxApi.prefs() })),
          },
          {
            path: '/settings/push',
            lazy: lazyRoute('SettingsPush'),
            loader: guarded(requireConfirmed, () => Promise.resolve({})),
          },
          {
            path: '/settings/data',
            lazy: lazyRoute('SettingsData'),
            loader: guarded(requireConfirmed, async () => ({ data: await settingsApi.myData() })),
          },
          {
            path: '/settings/activity',
            lazy: lazyRoute('SettingsActivity'),
            loader: guarded(requireConfirmed, async () => ({
              page: await settingsApi.auditEvents(),
            })),
          },
          {
            // Copyright（使用しているライブラリのライセンス）
            path: '/settings/copyright',
            lazy: lazyRoute('SettingsCopyright'),
            loader: guarded(requireConfirmed, async () => ({
              licenses: await fetchThirdPartyLicenses(),
            })),
          },
          {
            path: '/settings/withdraw',
            lazy: lazyRoute('SettingsWithdraw'),
            loader: guarded(requireConfirmed, () => Promise.resolve({})),
          },
          {
            // 団体の一覧（参加の一覧。1つだけなら一覧を出さずに概要へ）
            path: '/orgs',
            lazy: lazyRoute('OrgList'),
            loader: async ({ request }) => {
              await requireConfirmed(request);
              const participations = await fetchMyParticipations();
              if (participations.length === 1) throw redirect(`/orgs/${participations[0]!.id}`);
              return { participations };
            },
          },
          {
            // 団体を自分で作る（10-FR-79）。/orgs/:participationId より前に置く
            path: '/orgs/new',
            lazy: lazyRoute('OrgCreate'),
            loader: async ({ request }) => {
              await requireConfirmed(request);
              const [participations, grade] = await Promise.all([
                fetchMyParticipations(),
                gradeApi.get().catch(() => null),
              ]);
              return { participations, grade };
            },
          },
          {
            path: '/orgs/:participationId',
            lazy: lazyRoute('OrgOverview'),
            shouldRevalidate: ignoreSearchChange,
            loader: async ({ params, request }) => {
              const id = params.participationId ?? '';
              const { me, p } = await requireOrg(request, id);
              const head = p ? headOf(p) : headOfView(await fetchParticipation(id));
              const [submissions, advisors, extra, materials] = await Promise.all([
                fetchSubmissionSummaries(id),
                // 担当教員は、読める人だけ（取れなければ出さない）
                fetchAdvisorPeople(id).catch(() => null),
                // 追加の質問も、取れなければ出さない（概要は出す）
                participationExtraApi.get(id).catch(() => null),
                materialApi.forOrg(id).catch(() => null),
              ]);
              return {
                head,
                submissions,
                advisors,
                extra,
                materials: materials?.items ?? [],
                canChangeStatus: me.isAdmin,
              };
            },
          },
          {
            path: '/orgs/:participationId/submissions',
            lazy: lazyRoute('OrgSubmissions'),
            shouldRevalidate: ignoreSearchChange,
            loader: orgGuarded((id) => loadSubmissions(id)),
          },
          {
            path: '/orgs/:participationId/submissions/:requirementId',
            lazy: lazyRoute('OrgSubmission'),
            loader: async ({ params, request }) => {
              const id = params.participationId ?? '';
              const requirementId = params.requirementId ?? '';
              const data = loadSubmission(id, requirementId);
              data.catch(() => undefined);
              await requireOrg(request, id);
              return data;
            },
          },
          {
            path: '/orgs/:participationId/materials',
            lazy: lazyRoute('OrgMaterials'),
            shouldRevalidate: ignoreSearchChange,
            loader: orgGuarded((id) => materialApi.forOrg(id)),
          },
          {
            path: '/orgs/:participationId/members',
            lazy: lazyRoute('OrgMembers'),
            shouldRevalidate: ignoreSearchChange,
            loader: async ({ params, request }) => {
              const id = params.participationId ?? '';
              const { me, p } = await requireOrg(request, id);
              const head = p ? headOf(p) : headOfView(await fetchParticipation(id));
              // 名簿は、代表者・担当教員・管理者だけ（一般の構成員は 403。取れなければ出さない）
              const canIssue =
                head.memberships.some((m) => m.role === 'representative') || me.isAdmin;
              const [members, requests, invites] = await Promise.all([
                fetchParticipationMembers(id).catch((e: unknown) => {
                  if (e instanceof ApiError && e.status === 403) return null;
                  throw e;
                }),
                canIssue ? memberApi.requests(id) : Promise.resolve([]),
                canIssue ? activeInvitesOf(id) : Promise.resolve([]),
              ]);
              return { head, members, requests, invites, isAdmin: me.isAdmin };
            },
          },
          {
            // 審査待ち（審査者）。絞り込みは URL に持つ
            path: '/review',
            lazy: lazyRoute('ReviewQueue'),
            // 状態（state）が変わったときは取り直す。ほかの絞り込みは取り直さない
            shouldRevalidate: (a) =>
              a.currentUrl.searchParams.get('state') !== a.nextUrl.searchParams.get('state')
                ? true
                : ignoreSearchChange(a),
            loader: reviewGuarded('reviewer', loadQueue),
          },
          {
            path: '/review/submissions/:submissionId',
            lazy: lazyRoute('ReviewSubmission'),
            loader: async ({ params, request }) => {
              const id = params.submissionId ?? '';
              const { canOpenQueue } = await requireReview(request, 'either');
              return { ...(await loadReview(id, request)), canOpenQueue };
            },
          },
          {
            // 提出状況の表（年度・絞り込みは URL に持つ）
            path: '/review/status',
            lazy: lazyRoute('ReviewStatus'),
            loader: reviewGuarded('staff', loadStatus),
          },
          {
            // 審査の出力（出展者リスト・名札・店札・書類の ZIP）
            path: '/review/exports',
            lazy: lazyRoute('ReviewExports'),
            loader: reviewGuarded('staff', loadExports),
          },
          {
            // 要件ごとの提出の表（一括承認）
            path: '/review/requirements/:requirementId',
            lazy: lazyRoute('ReviewRequirement'),
            loader: async ({ params, request }) => {
              const id = params.requirementId ?? '';
              await requireReview(request, 'staff');
              return loadRequirementTable(id, request);
            },
          },
          {
            path: '/staff/buddycom',
            lazy: lazyRoute('StaffBuddycom'),
            loader: guarded(requireConfirmed, async () => ({ buddycom: await fetchMyBuddycom() })),
          },
          {
            path: '/staff/org',
            lazy: lazyRoute('OrgChart'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireLegacy, async () => {
              const [chart, me] = await Promise.all([fetchOrgChart(), fetchMe()]);
              const canEdit = me?.isAdmin === true;
              // 代表者などを選ぶ候補（管理者だけが取れる）
              const users = canEdit ? await adminApi.users().catch(() => []) : [];
              return { chart, canEdit, candidates: users.map((u) => ({ id: u.id, name: u.name })) };
            }),
          },
          {
            path: '/staff/map',
            lazy: lazyRoute('MapView'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireLegacy, async () => {
              const [me, markers, ops] = await Promise.all([
                fetchMe(),
                mapApi.markers(),
                mapApi.ops(),
              ]);
              // 印を持ち場に結び付けるための持ち場の一覧（管理者だけが取れる）
              const posts = me?.isAdmin ? await postApi.list().catch(() => []) : [];
              return { me, markers, ops, posts };
            }),
          },
          {
            path: '/admin',
            lazy: lazyRoute('AdminDashboard'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireAdmin, async () => {
              const [
                period,
                status,
                slots,
                departments,
                users,
                assign,
                run,
                scopes,
                activation,
                buddycom,
                dual,
                retention,
              ] = await Promise.all([
                periodApi.get(),
                periodApi.status(),
                slotApi.list(),
                adminApi.departments(),
                adminApi.users(),
                assignApi.data(),
                assignApi.latestRun(),
                scopeApi.get(),
                activationApi.get(),
                buddycomApi.periods().catch(() => null),
                // 承認待ち（人の統合・非常時の CSV・保存期限の延長）。取れなければ 0 件として出さない
                approvalApi.dualControl().catch(() => []),
                approvalApi.retention().catch(() => []),
              ]);
              const pendingApprovals =
                dual.filter((r) => r.status === 'pending').length +
                retention.filter((r) => r.status === 'pending').length;
              return {
                pendingApprovals,
                activation,
                buddycom,
                scopes,
                period,
                status,
                slots,
                departments,
                users,
                assign,
                run,
              };
            }),
          },
          {
            path: '/admin/people',
            lazy: lazyRoute('AdminUsers'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireAdmin, async () => {
              const [users, departments, units, activation] = await Promise.all([
                adminApi.users(),
                adminApi.departments(),
                unitApi.list(),
                activationApi.get(),
              ]);
              return { users, departments, units, activation };
            }),
          },
          {
            path: '/admin/people/:userId',
            lazy: lazyRoute('AdminUserDetail'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireAdmin, async ({ params }) => {
              const id = Number(params.userId);
              const [users, departments, units, activation, status, buddycom, availability] =
                await Promise.all([
                  adminApi.users(),
                  adminApi.departments(),
                  unitApi.list(),
                  activationApi.get(),
                  periodApi.status().catch(() => []),
                  buddycomApi.status().catch(() => null),
                  adminAvailabilityApi.get(id).catch(() => null),
                ]);
              const user = users.find((u) => u.id === id);
              if (!user) throw new ApiError(TEXTS.appRoutes.userNotFound, 404);
              const bc = buddycom?.users.find((u) => u.userId === id);
              return {
                user,
                departments,
                units,
                activation: activation.users.find((a) => a.userId === id),
                input: status.find((s) => s.userId === id) ?? null,
                buddycom: bc ? { state: bc.state, firstViewedAt: bc.firstViewedAt } : null,
                availability: availability && { ...availability, userName: user.name },
              };
            }),
          },
          {
            // 招待コードを一度も使っていない人の一括削除（10-FR-54）
            path: '/admin/people/unused',
            lazy: lazyRoute('AdminUnusedPeople'),
            loader: guarded(requireAdminV1, async () => ({ people: await unusedApi.list() })),
          },
          {
            path: '/admin/people/invite-codes',
            lazy: lazyRoute('AdminInvites'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireAdminV1, async () => {
              const [links, targets] = await Promise.all([inviteApi.list(), inviteApi.targets()]);
              return { links, targets };
            }),
          },
          {
            // 承認待ち（二者承認と、保存期限の延長。申請した本人以外が承認する）
            path: '/admin/approvals',
            lazy: lazyRoute('AdminApprovals'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireAdminV1, async () => {
              const [dual, retention, me] = await Promise.all([
                approvalApi.dualControl(),
                approvalApi.retention(),
                fetchMe(),
              ]);
              return { dual, retention, meId: me ? String(me.id) : null };
            }),
          },
          {
            // 使う頻度の低い設定（年度・部門・審査の担当者）の入口
            path: '/admin/settings',
            lazy: lazyRoute('AdminSettings'),
            // 旧 users の行がない管理者には、操作履歴の行を出さない（SYSTEM_SETTINGS の v1 で絞る）
            loader: async ({ request }) => ({
              legacy: (await requireAdminV1(request)).legacy !== false,
            }),
          },
          {
            // AI アプリ（MCP）との連携。接続の一覧と取り消し（SPEC-24 24-FR-20）
            path: '/admin/ai',
            lazy: lazyRoute('AdminAi'),
            loader: guarded(requireAdminV1, () => mcpApi.connections()),
          },
          {
            // ステージング環境に入れる人（SPEC-26）
            path: '/admin/staging-access',
            lazy: lazyRoute('AdminStagingAccess'),
            loader: guarded(requireAdminV1, () => stagingAccessApi.list()),
          },
          {
            path: '/admin/departments',
            lazy: lazyRoute('AdminDepartments'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireAdmin, async () => {
              const [departments, units, users, slots] = await Promise.all([
                adminApi.departments(),
                unitApi.list(),
                adminApi.users(),
                slotApi.list(),
              ]);
              return { departments, units, users, slots };
            }),
          },
          {
            // 管理の団体（年度の参加の一覧。年度は ?edition=。既定は今の年度）（SPEC-10 10-FR-20・21）
            path: '/admin/participations',
            lazy: lazyRoute('AdminParticipations'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireAdminV1, async ({ request }) => {
              const [years, organizations] = await Promise.all([
                editionApi.list(),
                adminOrgApi.list(),
              ]);
              const edition = pickEdition(years, new URL(request.url).searchParams.get('edition'));
              const participations = edition
                ? await adminParticipationApi.listOfYear(edition.id)
                : [];
              return { years, edition, participations, organizations };
            }),
          },
          {
            // 年度の準備（年に一度の作業の入口。使用頻度の見直し）
            path: '/admin/year',
            lazy: lazyRoute('AdminYearSetup'),
            loader: guarded(requireAdmin, () => Promise.resolve({})),
          },
          {
            // 年度（西暦）の作成・編集・今の年度の切り替え（SPEC-10 10-FR-01）
            path: '/admin/editions',
            lazy: lazyRoute('AdminEditions'),
            loader: guarded(requireAdminV1, async () => ({ years: await editionApi.list() })),
          },
          {
            // 年度の詳細（状態・締切・人数・追加項目・休業日・兼任の例外・前年からの写し・休眠の確認）
            path: '/admin/editions/:editionId',
            lazy: lazyRoute('AdminEditionDetail'),
            loader: guarded(requireAdminV1, ({ params }) =>
              loadEditionDetail(params.editionId ?? ''),
            ),
          },
          {
            // 年度のフォームの一覧（SPEC-11 §7。年度は ?edition=。既定は今の年度）
            path: '/admin/forms',
            lazy: lazyRoute('AdminForms'),
            loader: guarded(requireAdminV1, async ({ request }) => {
              const years = await requirementApi.listYears();
              const edition = pickEdition(years, new URL(request.url).searchParams.get('edition'));
              const requirements = edition ? await requirementApi.list(edition.id) : [];
              return { years, edition, requirements };
            }),
          },
          {
            // 審査の担当者（年度の役割表）。担当教員は参加ごとなので、ここには出さない
            path: '/admin/forms/roles',
            lazy: lazyRoute('AdminFormRoles'),
            loader: guarded(requireAdminV1, async ({ request }) => {
              const years = await requirementApi.listYears();
              const edition = pickEdition(years, new URL(request.url).searchParams.get('edition'));
              const reviewerRoles = await reviewerRoleApi.list();
              const entries = edition
                ? await Promise.all(
                    reviewerRoles
                      .filter((r) => r.assignable)
                      .map(async (r) => [r.key, await roleApi.list(edition.id, r.key)] as const),
                  )
                : [];
              return {
                years,
                edition,
                reviewerRoles,
                assignments: Object.fromEntries(entries),
              };
            }),
          },
          {
            path: '/admin/forms/new',
            lazy: lazyRoute('AdminForm'),
            loader: guarded(requireAdminV1, async ({ request }) => {
              const [me, years, forms, roles] = await Promise.all([
                requireAdminV1(request),
                requirementApi.listYears(),
                formApi.list(),
                reviewerRoleApi.list(),
              ]);
              const edition = pickEdition(years, new URL(request.url).searchParams.get('edition'));
              return {
                personId: me.id,
                edition,
                forms,
                roles,
                requirement: null,
                version: null,
                stages: [],
                targetFields: await targetFieldsOf(edition?.id),
              };
            }),
          },
          {
            path: '/admin/forms/:requirementId',
            lazy: lazyRoute('AdminForm'),
            loader: guarded(requireAdminV1, async ({ request, params }) => {
              const id = params.requirementId ?? '';
              const [me, years, forms, roles, requirement, stages] = await Promise.all([
                requireAdminV1(request),
                requirementApi.listYears(),
                formApi.list(),
                reviewerRoleApi.list(),
                requirementApi.get(id),
                requirementApi.stages(id),
              ]);
              const version = await formApi.version(requirement.formVersionId);
              const edition = years.find((y) => y.id === requirement.fiscalYearId) ?? null;
              const targetFields = await targetFieldsOf(edition?.id);
              return {
                personId: me.id,
                edition,
                forms,
                roles,
                requirement,
                version,
                stages,
                targetFields,
              };
            }),
          },
          {
            // 集計（絞り込みは URL。検索部分が変わると取り直す）
            path: '/admin/forms/:requirementId/results',
            lazy: lazyRoute('AdminFormResults'),
            loader: guarded(requireAdminV1, async ({ request, params }) =>
              loadFormResults(params.requirementId ?? '', new URL(request.url).search),
            ),
          },
          {
            path: '/admin/shifts/setup',
            lazy: lazyRoute('ShiftSetup'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireAdmin, shiftSetupData),
          },
          {
            path: '/admin/shifts/setup/posts/:postId',
            lazy: lazyRoute('ShiftPost'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireAdmin, async () => {
              const [data, markedPosts] = await Promise.all([shiftSetupData(), markedPostIds()]);
              return { ...data, markedPosts };
            }),
          },
          {
            path: '/admin/shifts/requests',
            lazy: lazyRoute('ShiftRequests'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireAdmin, async () => {
              const [status, users, departments, posts, slots, scopes, board, me] =
                await Promise.all([
                  periodApi.status(),
                  adminApi.users(),
                  adminApi.departments(),
                  postApi.list(),
                  slotApi.list(),
                  scopeApi.get(),
                  assignApi.board(),
                  fetchMe(),
                ]);
              return { status, users, departments, posts, slots, scopes, board, meId: me?.id };
            }),
          },
          {
            path: '/admin/shifts',
            lazy: lazyRoute('ShiftBoard'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireAdmin, async () => {
              const [departments, posts, slots, users, board, me, status] = await Promise.all([
                adminApi.departments(),
                postApi.list(),
                slotApi.list(),
                adminApi.users(),
                assignApi.board(),
                fetchMe(),
                periodApi.status(),
              ]);
              return { departments, posts, slots, users, board, meId: me?.id, status };
            }),
          },
          {
            path: '/admin/exports',
            lazy: lazyRoute('AdminPrint'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireAdmin, async () => {
              const [departments, posts, slots, users, assign] = await Promise.all([
                adminApi.departments(),
                postApi.list(),
                slotApi.list(),
                adminApi.users(),
                assignApi.data(),
              ]);
              return { departments, posts, slots, users, assign };
            }),
          },
          {
            path: '/admin/buddycom',
            lazy: lazyRoute('AdminBuddycom'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireAdmin, async () => {
              const [status, departments] = await Promise.all([
                buddycomApi.status(),
                adminApi.departments(),
              ]);
              return { status, departments };
            }),
          },
          {
            path: '/admin/buddycom/periods',
            lazy: lazyRoute('AdminBuddycomPeriods'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireAdmin, async () => ({ periods: await buddycomApi.periods() })),
          },
          {
            // 当日（企画の遅延と投票状況）。旧の /admin/votes と /stage/live は legacyUrls.ts で転送する
            path: '/admin/event-day',
            lazy: lazyRoute('AdminEventDay'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireAdmin, async () => ({
              progress: await progressApi.get().catch(() => null),
              results: await votesApi.results().catch(() => null),
            })),
          },
          {
            path: '/admin/audit',
            lazy: lazyRoute('AdminAudit'),
            shouldRevalidate: ignoreSearchChange,
            loader: guarded(requireAdmin, async () => {
              const [events, anchors, rows, users, departments, posts, slots] = await Promise.all([
                auditEventsApi.list(),
                auditEventsApi.anchors(),
                auditApi.list(),
                adminApi.users(),
                adminApi.departments(),
                postApi.list(),
                slotApi.list(),
              ]);
              return { events, anchors, rows, users, departments, posts, slots };
            }),
          },
          {
            path: '*',
            loader: () => {
              throw new Response(null, { status: 404, statusText: 'Not Found' });
            },
          },
        ],
      },
    ],
  },
];
