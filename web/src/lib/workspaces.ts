import {
  Building2,
  CalendarDays,
  BarChart3,
  Send,
  CalendarRange,
  ClipboardCheck,
  ClipboardList,
  DoorOpen,
  FileText,
  FolderOpen,
  History,
  Info,
  KeyRound,
  LayoutDashboard,
  LayoutGrid,
  Map as MapIcon,
  Megaphone,
  MicVocal,
  Network,
  Plug,
  Settings2,
  Store,
  Table2,
  Ticket,
  Timer,
  HandCoins,
  Receipt,
  UserCheck,
  Users,
  Wallet,
  type LucideIcon,
  CalendarCheck,
} from 'lucide-react';
import type { Me } from '../api';
import { TEXTS } from './texts';

const T = TEXTS.workspaces;

/** 使う頻度の低い設定。メニューには出さず、「システム設定」の画面に並べる（URL は前のまま）。group のまとまりごとに並べる */
export const SYSTEM_SETTINGS: {
  to: string;
  label: string;
  note: string;
  icon: LucideIcon;
  group: 'record' | 'connect';
  /** /api/v1 だけを使う画面。旧 users の行がない管理者（legacy: false）にも出す */
  v1?: boolean;
}[] = [
  {
    to: '/admin/approvals',
    label: TEXTS.systemSettings.approvalsLabel,
    note: TEXTS.systemSettings.approvals,
    icon: ClipboardList,
    group: 'record',
    v1: true,
  },
  {
    to: '/admin/audit',
    label: TEXTS.systemSettings.auditLabel,
    note: TEXTS.systemSettings.audit,
    icon: History,
    group: 'record',
  },
  {
    to: '/admin/ai',
    label: TEXTS.systemSettings.aiLabel,
    note: TEXTS.systemSettings.ai,
    icon: Plug,
    group: 'connect',
    v1: true,
  },
  {
    to: '/admin/staging-access',
    label: TEXTS.systemSettings.stagingAccessLabel,
    note: TEXTS.systemSettings.stagingAccess,
    icon: DoorOpen,
    group: 'connect',
    v1: true,
  },
];

/** システム設定の画面のまとまり */
export const SYSTEM_SETTING_GROUPS: { id: SystemSettingGroup; title: string }[] = [
  { id: 'record', title: TEXTS.systemSettings.groupRecord },
  { id: 'connect', title: TEXTS.systemSettings.groupConnect },
];
export type SystemSettingGroup = 'record' | 'connect';

/** 年度の準備の画面の項目（年に一度の作業。使用頻度の見直しで、管理のメニューから移した） */
const Y = TEXTS.yearSetup;
const yi = (key: keyof typeof Y.items, to: string, icon: LucideIcon) => ({
  to,
  label: Y.items[key].label,
  note: Y.items[key].note,
  icon,
});
export const YEAR_SETUP_GROUPS: { title: string; items: ReturnType<typeof yi>[] }[] = [
  {
    title: Y.groupFirst,
    items: [
      yi('editions', '/admin/editions', CalendarRange),
      yi('departments', '/admin/departments', Network),
      yi('reviewers', '/admin/forms/roles', UserCheck),
      yi('budget', '/accounting/budget/settings', Wallet),
      yi('copyOrgs', '/admin/participations', Building2),
      yi('copyForms', '/admin/forms', FileText),
    ],
  },
  {
    title: Y.groupBefore,
    items: [
      yi('shiftSetup', '/admin/shifts/setup', LayoutGrid),
      yi('buddycom', '/admin/buddycom/periods', KeyRound),
    ],
  },
  {
    title: Y.groupPeople,
    items: [
      yi('csv', '/admin/people', Users),
      yi('invites', '/admin/people/invite-codes', Ticket),
      yi('unused', '/admin/people/unused', Users),
    ],
  },
  {
    title: Y.groupEnd,
    items: [yi('closing', '/accounting/closing', BarChart3)],
  },
];

/**
 * ワークスペース（役割ごとの画面のまとまり。SPEC-17 §4-1・SPEC-20 §4-2）の定義。
 * ナビゲーション・切り替え・権限の画面・ページの題名は、すべてこの表から作る。
 * 団体（参加ごと）のワークスペースは、自分の参加の一覧から作る（orgWorkspace）。
 * まだ画面のないワークスペース（審査）と項目は、画面ができるまで載せない。
 */
export type WorkspaceId = string;

export type NavItem = {
  to: string;
  label: string;
  icon: LucideIcon;
  /** その URL だけを今の画面とみなす（下の階層を含めない） */
  end?: boolean;
  /** スマホの下部タブに出す */
  tab?: boolean;
  /** この URL の下にあっても、この項目の画面とみなす（審査の要件の表など） */
  also?: string[];
  /** /api/v1 だけを使う画面。旧 users の行がない人（legacy: false）の管理者にも出す */
  v1?: boolean;
  /** 今の年度の役割表に載っている人（審査の担当）と管理者だけが開ける画面。ほかの人には出さない（20-FR-16） */
  assigned?: boolean;
  /** 管理者だけに出す項目（会計の担当を決める画面など） */
  adminOnly?: boolean;
  /** 会計の担当・管理者だけ（見られるだけの委員長・部長には出さない） */
  manageOnly?: boolean;
};
export type NavGroup = {
  title?: string;
  items: NavItem[];
  /** スマホの下部タブに、まとまりごと1つのタブで出す。中の行き来は、画面の上の横並びで行う */
  tab?: { label: string; icon: LucideIcon };
};
export type Workspace = {
  id: WorkspaceId;
  label: string;
  icon: LucideIcon;
  /** 切り替えたとき、最後に開いた画面がなければ開く画面 */
  root: string;
  /** この URL の下にあるものが、このワークスペースの画面 */
  base: string;
  groups: NavGroup[];
  /** 模擬店の団体だけ、POS（レジ）への外部リンクを出す */
  pos?: boolean;
};

/** 団体の一覧に使う参加の情報（MyParticipation の一部） */
export type OrgRef = {
  id: string;
  name: string;
  kind?: string;
};

/** 固定のワークスペース（並びは スタッフ → ステージ・放送 → 団体 → 審査 → 管理。団体は orgWorkspace で差し込む） */
export const WORKSPACES: Workspace[] = [
  {
    id: 'staff',
    label: T.workspacesStaff,
    icon: Users,
    root: '/staff/shifts',
    base: '/staff',
    groups: [
      {
        items: [
          { to: '/staff/shifts', label: T.workspacesGroupsItems, icon: CalendarDays, tab: true },
          { to: '/staff/map', label: T.workspacesGroupsItems2, icon: MapIcon, tab: true },
          { to: '/staff/catalog', label: T.workspacesGroupsItems4, icon: Store, tab: true },
          { to: '/staff/org', label: T.workspacesGroupsItems3, icon: Network },
          {
            to: '/staff/announcements',
            label: T.workspacesGroupsItems5,
            icon: Megaphone,
            v1: true,
            assigned: true,
          },
          {
            to: '/staff/materials',
            label: TEXTS.materials.title,
            icon: FolderOpen,
            v1: true,
            assigned: true,
          },
          { to: '/staff/buddycom', label: 'Buddycom', icon: KeyRound },
        ],
      },
    ],
  },
  {
    id: 'stage',
    label: T.workspacesStage,
    icon: MicVocal,
    root: '/stage/live',
    base: '/stage',
    groups: [
      { items: [{ to: '/stage/live', label: T.workspacesGroupsItems6, icon: Timer, tab: true }] },
    ],
  },
  {
    // 審査（SPEC-11・13）。審査待ちは審査者だけ、状況と出力は役割表の担当と管理者だけ（項目は reviewWorkspaceFor で絞る）
    id: 'review',
    label: T.workspacesReview,
    icon: ClipboardCheck,
    root: '/review',
    base: '/review',
    groups: [
      {
        items: [
          { to: '/review', label: TEXTS.review.queue, icon: ClipboardList, tab: true },
          {
            to: '/review/status',
            label: T.workspacesGroupsItems7,
            icon: Table2,
            tab: true,
            also: ['/review/requirements'],
          },
        ],
      },
    ],
  },
  {
    // 会計（計画書「予算の管理」）。まだ作っていない領収書・立替の項目は、画面ができるまで出さない
    id: 'accounting',
    label: TEXTS.accounting.workspace,
    icon: Wallet,
    root: '/accounting/budget',
    base: '/accounting',
    groups: [
      {
        items: [
          {
            to: '/accounting/receipts',
            label: TEXTS.accounting.navReceipts,
            icon: Receipt,
            v1: true,
            tab: true,
          },
          {
            to: '/accounting/budget',
            label: TEXTS.accounting.navBudget,
            icon: Wallet,
            tab: true,
            v1: true,
          },
          {
            to: '/accounting/advances',
            label: TEXTS.accounting.navAdvances,
            icon: HandCoins,
            v1: true,
            manageOnly: true,
            tab: true,
          },
          {
            to: '/accounting/submissions',
            label: TEXTS.accounting.navSubmissions,
            icon: Send,
            v1: true,
            manageOnly: true,
          },
        ],
      },
    ],
  },
  {
    id: 'admin',
    label: TEXTS.adminMenu.title,
    icon: Settings2,
    root: '/admin',
    base: '/admin',
    // 使用頻度の見直し（Figma 10）。管理のメニューは8項目。年に一度の作業は「年度の準備」へ
    groups: [
      {
        items: [
          { to: '/admin', label: TEXTS.adminMenu.dashboard, icon: LayoutDashboard, end: true },
          {
            to: '/admin/participations',
            label: TEXTS.adminMenu.participations,
            icon: Building2,
            tab: true,
            v1: true,
          },
          { to: '/admin/people', label: TEXTS.adminMenu.people, icon: Users, tab: true },
          { to: '/admin/forms', label: TEXTS.adminMenu.forms, icon: FileText, v1: true },
          {
            to: '/admin/shifts',
            label: TEXTS.adminMenu.shifts,
            icon: CalendarDays,
            end: true,
            tab: true,
            also: ['/admin/shifts/requests', '/admin/shifts/setup', '/admin/exports'],
          },
          { to: '/admin/event-day', label: TEXTS.adminMenu.eventDay, icon: Timer },
          { to: '/admin/year', label: TEXTS.yearSetup.title, icon: CalendarCheck, v1: true },
          {
            to: '/admin/settings',
            label: TEXTS.systemSettings.title,
            icon: Settings2,
            also: SYSTEM_SETTINGS.map((s) => s.to),
            v1: true,
          },
        ],
      },
    ],
  },
];

const under = (pathname: string, base: string) =>
  pathname === base || pathname.startsWith(`${base}/`);

/** 団体（参加）の画面の URL の /orgs/{参加の id}。ほかの URL は null */
export const orgIdOf = (pathname: string): string | null =>
  pathname.match(/^\/orgs\/([^/]+)/)?.[1] ?? null;

/** 参加ごとの団体のワークスペース。id は org:{参加の id}。項目は 概要・フォーム・構成員（下部タブ）と資料 */
export function orgWorkspace(o: OrgRef): Workspace {
  const base = `/orgs/${o.id}`;
  return {
    id: `org:${o.id}`,
    label: o.name || TEXTS.common.backOrgs,
    icon: Building2,
    root: base,
    base,
    pos: o.kind === 'shop',
    groups: [
      {
        items: [
          { to: base, label: T.overview, icon: Info, end: true, tab: true },
          {
            to: `${base}/submissions`,
            label: T.workspacesGroupsItems11,
            icon: FileText,
            tab: true,
          },
          { to: `${base}/materials`, label: TEXTS.materials.title, icon: FolderOpen, tab: true },
          { to: `${base}/members`, label: T.members, icon: Users },
        ],
      },
    ],
  };
}

/** URL の先頭から決まるワークスペース。ホーム・受信箱・設定・団体の一覧（共通の画面）は null */
export const workspaceOf = (pathname: string, orgs: OrgRef[] = []): Workspace | null => {
  const id = orgIdOf(pathname);
  if (id !== null)
    return orgWorkspace(orgs.find((o) => o.id === id) ?? { id, name: TEXTS.common.backOrgs });
  return WORKSPACES.find((w) => under(pathname, w.base)) ?? null;
};

/** 審査の立場（GET /me/review-summary の reviewer・staff） */
export type ReviewRole = { reviewer: boolean; staff: boolean };
/** 会計の立場（GET /accounting/me）。見られるかどうかだけ、メニューに使う */
export type AccountingRole = { canView: boolean; canManage?: boolean };

/**
 * 審査のワークスペース。審査待ちは審査者、状況と出力は役割表の担当（管理者を含む。部門の所属だけでは出さない。13-FR-30）だけの項目。どちらもなければ出さない。
 * 管理者には全部出す。審査者でない人は、開いたときに状況の画面へ行く。
 */
export function reviewWorkspaceFor(r: ReviewRole, isAdmin = false): Workspace[] {
  const base = WORKSPACES.find((w) => w.id === 'review')!;
  const items = base.groups[0]!.items.filter(
    (i) => isAdmin || (i.to === base.root ? r.reviewer : r.staff),
  );
  if (items.length === 0) return [];
  return [{ ...base, root: r.reviewer ? base.root : '/review/status', groups: [{ items }] }];
}

/**
 * その人が使えるワークスペース。見た目の制限で、本当の権限はサーバーが判定する。
 * 団体は orgs（表示するもの）だけ。旧 users の行がない人（legacy: false）は団体と審査だけ（シフトなどの画面は使えない）。
 */
export const workspacesFor = (
  me: Pick<Me, 'isAdmin' | 'legacy'>,
  orgs: OrgRef[] = [],
  review: ReviewRole = { reviewer: false, staff: false },
  accounting: AccountingRole = { canView: false },
): Workspace[] => {
  const orgWs = orgs.map(orgWorkspace);
  const reviewWs = reviewWorkspaceFor(review, me.isAdmin);
  // 会計は、管理者と、会計の担当・委員長・部長（見られる人）
  const canAccounting = me.isAdmin || accounting.canView;
  const canManageAccounting = me.isAdmin || accounting.canManage === true;
  const accountingWs = (): Workspace => ({
    ...WORKSPACES.find((w) => w.id === 'accounting')!,
    groups: WORKSPACES.find((w) => w.id === 'accounting')!.groups.map((g) => ({
      ...g,
      items: g.items.filter(
        (i) => (!i.adminOnly || me.isAdmin) && (!i.manageOnly || canManageAccounting),
      ),
    })),
  });
  if (me.legacy === false) {
    // 旧 users の行がない管理者には、/api/v1 だけの画面の項目を出す（ほかの管理の画面は旧い API を使うので出さない）
    const v1Ws = WORKSPACES.filter((w) => (w.id === 'accounting' ? canAccounting : me.isAdmin))
      .map((w) => (w.id === 'accounting' ? accountingWs() : w))
      .map(v1Only)
      .filter((w): w is Workspace => w !== null);
    return [...orgWs, ...v1Ws, ...reviewWs].sort(byOrder);
  }
  const canOpen = (i: NavItem) => !i.assigned || me.isAdmin || review.staff;
  return [
    ...WORKSPACES.filter(
      (w) =>
        w.id !== 'review' &&
        (w.id === 'staff' || (w.id === 'accounting' ? canAccounting : me.isAdmin)),
    ).map((w) =>
      w.id === 'accounting'
        ? accountingWs()
        : { ...w, groups: w.groups.map((g) => ({ ...g, items: g.items.filter(canOpen) })) },
    ),
    ...orgWs,
    ...reviewWs,
  ].sort(byOrder);
};

/**
 * ワークスペースを、/api/v1 だけの項目に絞る（項目がなければ null）。
 * 切り替えたときの行き先（root）が絞った中になければ、いちばん前の項目にする。
 */
function v1Only(w: Workspace): Workspace | null {
  if (w.id === 'review') return null;
  const groups = w.groups
    .map((g) => ({ ...g, items: g.items.filter((i) => i.v1) }))
    .filter((g) => g.items.length > 0);
  const first = groups[0]?.items[0]?.to;
  if (first === undefined) return null;
  const hasRoot = groups.some((g) => g.items.some((i) => i.to === w.root));
  return { ...w, root: hasRoot ? w.root : first, groups };
}

/** 並びの順（スタッフ → ステージ・放送 → 団体 → 審査 → 管理） */
const ORDER = ['staff', 'stage', 'org:', 'review', 'accounting', 'admin'];
const rank = (id: string) => {
  const i = ORDER.findIndex((k) => (k.endsWith(':') ? id.startsWith(k) : id === k));
  return i < 0 ? ORDER.length : i;
};
const byOrder = (a: Workspace, b: Workspace) => rank(a.id) - rank(b.id);

/** 今の画面にあたるナビの項目（いちばん長く一致するもの） */
export function currentItem(ws: Workspace, pathname: string): NavItem | null {
  // 一致した URL の長さ（当てはまらなければ 0）
  const match = (i: NavItem) =>
    Math.max(
      0,
      ...(i.end
        ? [i.to].filter((u) => pathname === u)
        : [i.to, ...(i.also ?? [])].filter((u) => under(pathname, u))
      ).map((u) => u.length),
    );
  return (
    ws.groups
      .flatMap((g) => g.items)
      .filter((i) => match(i) > 0)
      .sort((a, b) => match(b) - match(a))[0] ?? null
  );
}

export type Tab = { to: string; label: string; icon: LucideIcon; items: NavItem[] };

/** スマホの下部タブの中央に出すもの（最大3つ） */
export const tabsOf = (ws: Workspace): Tab[] =>
  ws.groups
    .flatMap((g): Tab[] =>
      g.tab
        ? [{ ...g.tab, to: g.items[0]!.to, items: g.items }]
        : g.items.filter((i) => i.tab).map((i) => ({ ...i, items: [i] })),
    )
    .slice(0, 3);

// ───────── 最後に使ったワークスペースと画面（端末に覚える） ─────────

/** 利用者が変わる・ログアウトするときに消す（offline.ts） */
export const NAV_PREFIX = 'hr:nav:';

const read = (key: string) => {
  try {
    return localStorage.getItem(NAV_PREFIX + key);
  } catch {
    return null;
  }
};

/** 開いた画面を覚える。詳細の画面は、あとで消えていることがあるので、その一覧を覚える */
export function rememberPlace(pathname: string, orgs: OrgRef[] = []) {
  const ws = workspaceOf(pathname, orgs);
  if (!ws) return;
  try {
    localStorage.setItem(`${NAV_PREFIX}last`, ws.id);
    const item = currentItem(ws, pathname);
    if (item) localStorage.setItem(NAV_PREFIX + ws.id, item.to);
  } catch {
    // 保存できない環境では、いつも最初の画面を開く
  }
}

/** 切り替えたときに開く画面 */
export function entryOf(ws: Workspace): string {
  const saved = read(ws.id);
  return ws.groups.some((g) => g.items.some((i) => i.to === saved)) ? saved! : ws.root;
}

/** 使えるものがない人（招待で登録し、まだ団体に入っていない・過去の年度の団体だけ）。項目は共通の画面だけになる */
const NO_WORKSPACE: Workspace = {
  id: 'none',
  label: TEXTS.common.backOrgs,
  icon: Building2,
  root: '/orgs',
  base: '/orgs',
  groups: [],
};

/** 今のワークスペース（here は今の URL のもの。共通の画面では null）。共通の画面では、最後に使ったもの */
export function activeWorkspace(here: Workspace | null, usable: Workspace[]): Workspace {
  return (
    usable.find((w) => w.id === here?.id) ??
    usable.find((w) => w.id === read('last')) ??
    usable[0] ??
    NO_WORKSPACE
  );
}
