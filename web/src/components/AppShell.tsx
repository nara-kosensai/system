import { TEXTS } from '@/lib/texts';
import {
  Button,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Sheet,
  SheetContent,
  SheetTitle,
  cn,
} from '@kosensai/ui';
import {
  Building2,
  ChevronDown,
  ChevronsLeft,
  ChevronsRight,
  ChevronsUpDown,
  Ellipsis,
  ExternalLink,
  Home,
  Inbox,
  Settings,
  Sparkles,
  Store,
  type LucideIcon,
} from 'lucide-react';
import { useEffect, useId, useRef, useState, type ReactNode } from 'react';
import {
  Link,
  Outlet,
  useLoaderData,
  useLocation,
  useNavigation,
  useRevalidator,
} from 'react-router';
import type { Me } from '../api';
import { hm, md } from '@/lib/datetime';
import { setDesign, useDesign } from '@/lib/design';
import { useInboxCount } from '@/lib/inbox';
import { type MyParticipation } from '@/lib/orgs';
import { useReviewPending, type ReviewSummary } from '@/lib/reviews';
import type { AccountingMe } from '@/lib/accounting';
import { useStaleSince } from '@/lib/offline';
import { fetchPosOrigin } from '@/lib/pos';
import {
  activeWorkspace,
  currentItem,
  orgIdOf,
  rememberPlace,
  tabsOf,
  workspaceOf,
  workspacesFor,
  type NavItem,
  type OrgRef,
  type Workspace,
} from '@/lib/workspaces';
import { prefetchRoutes } from '../routes/lazy';
import { Logo, LogoIcon } from './Logo';
import { CountBadge, SwitcherList, WorkspaceTile, type Shared } from './shellParts';
import { AppNavi, BandLink, GlobalHeader } from './TopNav';

const T = TEXTS.appShell;

const HOME: Shared = { to: '/', label: TEXTS.common.backHome, icon: Home };
const INBOX: Shared = { to: '/inbox', label: T.inbox, icon: Inbox };
const SETTINGS: Shared = { to: '/settings', label: T.settings, icon: Settings };
/** 団体の一覧（自分の参加が1つ以上あるとき。1つだけなら開いたときに概要へ移る） */
const ORGS: Shared = { to: '/orgs', label: TEXTS.common.backOrgs, icon: Building2 };

const isShared = (item: Shared, pathname: string) =>
  item.to === '/' || item.to === '/orgs' ? pathname === item.to : pathname.startsWith(item.to);

/**
 * 項目の右端の件数。数字は控えめな灰色にし、未読だけ赤い点で知らせる。
 * compact（アイコンだけ）では数字を出さず、アイコンの右上の点だけにする（読み上げには件数を残す）
 */
function RowCount({ n, unread, compact }: { n: number; unread: boolean; compact?: boolean }) {
  if (n <= 0) return null;
  return (
    <span
      className={cn(
        'text-muted-foreground flex items-center gap-1.5 text-xs tabular-nums',
        compact && 'absolute top-1 right-2',
      )}
    >
      {(unread || compact) && (
        <span
          className={cn('size-1.5 rounded-full', unread ? 'bg-destructive' : 'bg-muted-foreground')}
          aria-hidden
        />
      )}
      {unread && <span className="sr-only">{T.unreadRowPrefix} </span>}
      <span className={cn(compact && 'sr-only')}>{n > 99 ? '99+' : n}</span>
    </span>
  );
}

/** サイドバー・シートの1項目。compact はサイドバーをたたんだとき（アイコンだけ） */
function NavLinkRow({
  to,
  label,
  icon: Icon,
  active,
  compact,
  count = 0,
  unread = false,
  onNavigate,
  external,
}: Shared & {
  active?: boolean;
  compact?: boolean;
  count?: number;
  /** 件数が未読の数（赤い点を付ける） */
  unread?: boolean;
  onNavigate?: () => void;
  external?: boolean;
}) {
  const cls = cn(
    'group relative flex min-h-11 items-center gap-2.5 rounded-lg px-2.5 text-sm font-medium transition-colors lg:min-h-8',
    'focus-visible:outline-ring focus-visible:outline-2 focus-visible:-outline-offset-2',
    compact && 'justify-center px-0',
    active ? 'bg-foreground/8' : 'hover:bg-foreground/5',
  );
  const body = (
    <>
      <Icon
        className={cn(
          'size-4 shrink-0 transition-colors',
          !active && 'text-muted-foreground group-hover:text-foreground',
        )}
        aria-hidden
      />
      <span className={cn('min-w-0 flex-1 truncate', compact && 'sr-only')}>{label}</span>
      <RowCount n={count} unread={unread} compact={compact} />
      {external && !compact && <ExternalLink className="size-3.5 opacity-60" aria-hidden />}
    </>
  );
  return (
    <li>
      {external ? (
        <a href={to} title={compact ? label : undefined} className={cls} onClick={onNavigate}>
          {body}
        </a>
      ) : (
        <Link
          to={to}
          title={compact ? label : undefined}
          aria-current={active ? 'page' : undefined}
          className={cls}
          onClick={onNavigate}
        >
          {body}
        </Link>
      )}
    </li>
  );
}

/** まとまりの見出し。onToggle があれば、押すと開閉する（PC のサイドバー） */
function GroupHeading({
  title,
  open,
  listId,
  onToggle,
}: {
  title: string;
  open: boolean;
  listId: string;
  onToggle?: () => void;
}) {
  if (!onToggle)
    return <p className="text-muted-foreground px-2.5 pt-2 pb-1 text-xs font-medium">{title}</p>;
  return (
    <button
      type="button"
      aria-expanded={open}
      aria-controls={listId}
      onClick={onToggle}
      className="text-muted-foreground hover:text-foreground focus-visible:outline-ring flex min-h-8 w-full cursor-pointer items-center gap-1 rounded-lg px-2.5 text-xs font-medium transition-colors focus-visible:outline-2 focus-visible:-outline-offset-2"
    >
      {title}
      <ChevronDown
        className={cn('size-3.5 transition-transform', !open && '-rotate-90')}
        aria-hidden
      />
    </button>
  );
}

/** 今のワークスペースの画面の一覧 */
function WorkspaceNav({
  ws,
  current,
  compact,
  omit = [],
  posUrl,
  onNavigate,
  counts = {},
  closed = [],
  onToggle,
}: {
  ws: Workspace;
  current: NavItem | null;
  compact?: boolean;
  /** 別の場所に出している項目（スマホの下部タブ） */
  omit?: string[];
  posUrl: string | null;
  onNavigate?: () => void;
  /** 項目の URL ごとの件数の印（審査待ちの件数など） */
  counts?: Record<string, number>;
  /** 閉じているまとまりの見出し */
  closed?: string[];
  /** まとまりを開閉する。なければ、いつも全部出す */
  onToggle?: (title: string) => void;
}) {
  const id = useId();
  const groups = ws.groups
    .map((g) => ({ ...g, items: g.items.filter((i) => !omit.includes(i.to)) }))
    .filter((g) => g.items.length > 0);
  return (
    <>
      {groups.map((g, i) => {
        const title = g.title;
        // アイコンだけのときは見出しを出せないので、閉じていても全部出す
        const open = compact || title === undefined || !closed.includes(title);
        // 閉じていても、今の画面の項目は残す（どこにいるかが分かるように）
        const items = open ? g.items : g.items.filter((item) => item === current);
        return (
          <div
            key={title ?? i}
            className={cn(i > 0 && (compact ? 'border-t pt-2' : onToggle && 'pt-2'))}
          >
            {title !== undefined && !compact && (
              <GroupHeading
                title={title}
                open={open}
                listId={`${id}-${i}`}
                onToggle={onToggle && (() => onToggle(title))}
              />
            )}
            <ul id={`${id}-${i}`} className="space-y-0.5" aria-label={title}>
              {items.map((item) => (
                <NavLinkRow
                  key={item.to}
                  {...item}
                  active={item === current}
                  compact={compact}
                  count={counts[item.to] ?? 0}
                  onNavigate={onNavigate}
                />
              ))}
              {posUrl && i === groups.length - 1 && (
                <NavLinkRow
                  to={posUrl}
                  label={T.stallCashRegister}
                  icon={Store}
                  compact={compact}
                  onNavigate={onNavigate}
                  external
                />
              )}
            </ul>
          </div>
        );
      })}
    </>
  );
}

/** PC のサイドバーの最上部。使えるワークスペースが1つなら、切り替えは出さない */
function SidebarSwitcher({
  usable,
  active,
  compact,
}: {
  usable: Workspace[];
  active: Workspace;
  compact: boolean;
}) {
  const [open, setOpen] = useState(false);
  if (usable.length < 2) return null;
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button
            variant="outline"
            aria-label={TEXTS.shell.workspace(active.label)}
            className={cn(
              'border-border bg-card hover:bg-card w-full justify-start gap-2.5 rounded-lg px-2 shadow-xs hover:shadow-sm sm:h-10 has-[>svg]:px-2',
              'dark:bg-muted dark:hover:bg-muted/80',
              compact && 'justify-center px-0 has-[>svg]:px-0',
            )}
          />
        }
      >
        <WorkspaceTile ws={active} />
        {!compact && (
          <>
            <span className="flex-1 truncate text-left">{active.label}</span>
            <ChevronsUpDown className="opacity-60" aria-hidden />
          </>
        )}
      </PopoverTrigger>
      <PopoverContent align="start" className="w-56 p-1">
        <SwitcherList usable={usable} active={active} tiles onNavigate={() => setOpen(false)} />
      </PopoverContent>
    </Popover>
  );
}

const COMPACT_KEY = 'hr:sidebar-compact';
function useCompact(): [boolean, (v: boolean) => void] {
  const [compact, setCompact] = useState(() => {
    try {
      return localStorage.getItem(COMPACT_KEY) === '1';
    } catch {
      return false;
    }
  });
  return [
    compact,
    (v) => {
      setCompact(v);
      try {
        localStorage.setItem(COMPACT_KEY, v ? '1' : '0');
      } catch {
        // 保存できない環境では、開き直すと元の幅に戻る
      }
    },
  ];
}

/** サイドバーの下端の、続きがあることを示すぼかしの高さ（px。下の nav の mask と pb-6 に合わせる） */
const FADE = 24;

const CLOSED_KEY = 'hr:sidebar-closed';
/** サイドバーで閉じているまとまり（見出しで覚える） */
function useClosedGroups(): [string[], (title: string) => void] {
  const [closed, setClosed] = useState<string[]>(() => {
    try {
      const saved: unknown = JSON.parse(localStorage.getItem(CLOSED_KEY) ?? '[]');
      return Array.isArray(saved) ? saved.filter((t) => typeof t === 'string') : [];
    } catch {
      return [];
    }
  });
  return [
    closed,
    (title) => {
      const next = closed.includes(title) ? closed.filter((t) => t !== title) : [...closed, title];
      setClosed(next);
      try {
        localStorage.setItem(CLOSED_KEY, JSON.stringify(next));
      } catch {
        // 保存できない環境では、開き直すと全部開いた状態に戻る
      }
    },
  ];
}

const tabClass = (active: boolean) =>
  cn(
    'relative flex size-full flex-col items-center justify-center gap-0.5 whitespace-nowrap text-[11px] font-medium transition-colors',
    active ? 'text-primary' : 'text-muted-foreground',
  );

function TabIcon({ icon: Icon, active }: { icon: LucideIcon; active: boolean }) {
  return (
    <span
      className={cn(
        'flex h-7 w-12 items-center justify-center rounded-full transition-colors',
        active && 'bg-primary/10',
      )}
    >
      <Icon className="size-5" aria-hidden />
    </span>
  );
}

/** スマホの下部タブ。左端にホーム、中央に今のワークスペースの画面（最大3つ）、右端に「その他」 */
function BottomNav({
  ws,
  current,
  more,
  counts = {},
}: {
  ws: Workspace;
  current: NavItem | null;
  /** 「その他」のシートの中身 */
  more: (close: () => void) => ReactNode;
  counts?: Record<string, number>;
}) {
  const { pathname } = useLocation();
  const [open, setOpen] = useState(false);
  const tabs = tabsOf(ws);
  const homeActive = pathname === '/';
  const tabActive = tabs.some((t) => current && t.items.includes(current));
  const moreActive = open || (!homeActive && !tabActive);
  return (
    <nav
      aria-label={T.mainMenuAriaLabel}
      className="bg-background/90 fixed inset-x-0 bottom-0 z-40 border-t pb-[env(safe-area-inset-bottom)] backdrop-blur lg:hidden print:hidden"
    >
      <ul className="grid h-16 auto-cols-fr grid-flow-col">
        {[{ ...HOME, items: [] as NavItem[] }, ...tabs].map((t) => {
          const active = t.to === '/' ? homeActive : current !== null && t.items.includes(current);
          return (
            <li key={t.to}>
              <Link
                to={t.to}
                aria-current={active ? 'page' : undefined}
                className={tabClass(active)}
              >
                <span className="relative">
                  <TabIcon icon={t.icon} active={active} />
                  <CountBadge n={counts[t.to] ?? 0} className="absolute -top-0.5 -right-1" />
                </span>
                {t.label}
              </Link>
            </li>
          );
        })}
        <li>
          <Button
            type="button"
            variant="ghost"
            aria-haspopup="dialog"
            aria-expanded={open}
            onClick={() => setOpen(true)}
            className={cn(tabClass(moreActive), 'h-full rounded-none px-0 sm:h-full')}
          >
            <TabIcon icon={Ellipsis} active={moreActive} />
            {T.moreNavButton}
          </Button>
        </li>
      </ul>
      <Sheet open={open} onOpenChange={setOpen}>
        <SheetContent side="bottom" className="gap-2 p-4">
          <SheetTitle className="px-3 text-base">{T.moreNavButton}</SheetTitle>
          {more(() => setOpen(false))}
        </SheetContent>
      </Sheet>
    </nav>
  );
}

/** スマホのヘッダー。左端にワークスペース（2つ以上あれば切り替え）、右端に受信箱 */
function MobileHeader({
  usable,
  active,
  unread,
}: {
  usable: Workspace[];
  active: Workspace;
  unread: number;
}) {
  const [open, setOpen] = useState(false);
  return (
    <header className="bg-card flex h-14 items-center justify-between border-b px-2 lg:hidden print:hidden">
      {usable.length < 2 ? (
        <p className="flex items-center gap-2 px-2 font-bold">
          <Logo className="h-7" />
        </p>
      ) : (
        <>
          <Button
            variant="ghost"
            className="px-2 text-base sm:h-11"
            aria-label={TEXTS.shell.workspace(active.label)}
            aria-haspopup="dialog"
            onClick={() => setOpen(true)}
          >
            <LogoIcon className="size-6" />
            {active.label}
            <ChevronsUpDown className="opacity-60" aria-hidden />
          </Button>
          <Sheet open={open} onOpenChange={setOpen}>
            <SheetContent side="bottom" className="gap-2 p-4">
              <SheetTitle className="px-3 text-base">{T.workspaceSheetTitle}</SheetTitle>
              <SwitcherList usable={usable} active={active} onNavigate={() => setOpen(false)} />
            </SheetContent>
          </Sheet>
        </>
      )}
      <Button variant="ghost" size="icon" className="relative sm:size-11" asChild>
        <Link to="/inbox" aria-label={unread > 0 ? T.inboxUnreadLabel(unread) : T.inbox}>
          <Inbox className="size-5" aria-hidden />
          <CountBadge n={unread} className="absolute top-0.5 right-0" />
        </Link>
      </Button>
    </header>
  );
}

/**
 * まとまりの中の画面を行き来する横並び。スマホでは、下部タブに出すまとまりだけに出す。
 * PC では、新しいデザイン（top）のときだけ、どのまとまりにも出す（現在のデザインはサイドバーに全部出ている）。
 */
function SectionBar({
  ws,
  current,
  top,
}: {
  ws: Workspace;
  current: NavItem | null;
  top: boolean;
}) {
  const group = ws.groups.find(
    (g) =>
      current &&
      g.items.includes(current) &&
      g.items.length > 1 &&
      (g.tab || (top && g.title !== undefined)),
  );
  const onPc = top && group?.title !== undefined && group.items.length > 1;
  // 今の画面の項目が、横に隠れないようにする（縦の位置は動かさない）
  const bar = useRef<HTMLElement>(null);
  useEffect(() => {
    const link = bar.current?.querySelector<HTMLElement>('[aria-current]');
    if (bar.current && link)
      bar.current.scrollLeft = link.offsetLeft - (bar.current.clientWidth - link.offsetWidth) / 2;
  }, [current]);
  if (!group || !current) return null;
  return (
    <nav
      ref={bar}
      aria-label={group.title}
      className={cn(
        'bg-card relative overflow-x-auto border-b print:hidden',
        !group.tab && 'hidden',
        onPc ? 'lg:block' : 'lg:hidden',
      )}
    >
      <ul className="flex w-max px-2 lg:px-4">
        {group.items.map((i) => (
          <li key={i.to}>
            <Link
              to={i.to}
              aria-current={i === current ? 'page' : undefined}
              className={cn(
                'flex h-11 items-center border-b-2 px-3 text-sm whitespace-nowrap',
                i === current
                  ? 'border-primary text-primary font-medium'
                  : 'text-muted-foreground border-transparent',
              )}
            >
              {i.label}
            </Link>
          </li>
        ))}
      </ul>
    </nav>
  );
}

/** 通信できず、端末に控えた情報を見せているときに、いつ時点かを出す。つながったら取り直す */
function OfflineNotice() {
  const since = useStaleSince();
  const { revalidate } = useRevalidator();
  useEffect(() => {
    const onOnline = () => void revalidate();
    window.addEventListener('online', onOnline);
    return () => window.removeEventListener('online', onOnline);
  }, [revalidate]);
  if (!since) return null;
  return (
    <p
      role="status"
      className="bg-muted text-muted-foreground px-4 py-2 text-center text-xs print:hidden"
    >
      {T.offlineNotice(md(since), hm(since))}
    </p>
  );
}

/**
 * ログイン後の共通レイアウト（SPEC-17 §4-1・SPEC-20 §4-2）。
 * ナビには、共通の画面（ホーム・受信箱・設定）と、今のワークスペースの画面だけを出す。
 * PC（lg 以上）は左のサイドバーか、上の2段のメニュー（新しいデザイン。lib/design.ts で切り替える）。
 * スマホは上のヘッダーと下のタブ。印刷時はどれも隠す。
 */
export function AppShell() {
  const { me, participations, review, rosterOnly, accounting } = useLoaderData<{
    me: Me;
    participations: MyParticipation[];
    /** 審査の立場。取れなければ null（審査のナビは出さない。ほかの画面は使える） */
    review: ReviewSummary | null;
    accounting: AccountingMe | null;
    /** 利用者の登録だけの人（10-FR-58）。ワークスペースは出さない（ホーム・受信箱・設定だけ） */
    rosterOnly: boolean;
  }>();
  const loading = useNavigation().state === 'loading';
  const { pathname } = useLocation();
  const [compact, setCompact] = useCompact();
  const [closed, toggleGroup] = useClosedGroups();
  const top = useDesign() === 'new';
  const unread = useInboxCount(pathname);
  /** 審査の1件の画面（/review/submissions/:id）。スマホではアプリの見出しと下のメニューを出さない */
  const location = useLocation();
  // 判断のあとの画面（場所の状態で印が付く）は、アプリの見出しと下のメニューを出す
  const decidedHere = (location.state as { decided?: boolean } | null)?.decided === true;
  const bareOnPhone = /^\/review\/submissions\/[^/]+\/?$/.test(pathname) && !decidedHere;
  /** 下のメニューも、スマホでは出さない（団体の提出の画面も同じ） */
  const noNavOnPhone = bareOnPhone || /^\/orgs\/[^/]+\/submissions\/[^/]+\/?$/.test(pathname);

  // 団体は、今の年度のものと、今開いているもの（過去の年度でも開いていれば出す）
  const openId = orgIdOf(pathname);
  const orgs: OrgRef[] = participations.filter((p) => p.isCurrent || p.id === openId);
  // 管理者は、自分の参加でない団体も URL で開ける（名前は分からないので「団体」）
  if (openId && me.isAdmin && !participations.some((p) => p.id === openId))
    orgs.push({ id: openId, name: TEXTS.common.backOrgs });
  const usable = rosterOnly
    ? []
    : workspacesFor(
        me,
        orgs,
        { reviewer: review?.reviewer === true, staff: review?.staff === true },
        { canView: accounting?.canView === true, canManage: accounting?.canManage === true },
      );
  // 審査待ちの件数は、審査待ちの画面の項目に印を出す
  const pending = useReviewPending(review?.pending ?? 0);
  const reviewCounts = { '/review': review?.reviewer ? pending : 0 };
  const here = workspaceOf(pathname, participations);
  const allowed = !here || usable.some((w) => w.id === here.id);
  const ws = activeWorkspace(allowed ? here : null, usable);
  const current = here?.id === ws.id ? currentItem(ws, pathname) : null;

  // 項目が多いとき、今の画面の項目がサイドバーのスクロールの外に隠れないようにする（画面そのものは動かさない）
  const sideNav = useRef<HTMLElement>(null);
  useEffect(() => {
    const nav = sideNav.current;
    const link = nav?.querySelector<HTMLElement>('[aria-current="page"]');
    if (!nav || !link) return;
    const top = link.getBoundingClientRect().top - nav.getBoundingClientRect().top;
    const over = top + link.offsetHeight - (nav.clientHeight - FADE);
    if (top < 0) nav.scrollTop += top;
    else if (over > 0) nav.scrollTop += over;
  }, [current?.to]);

  useEffect(() => prefetchRoutes(me.isAdmin), [me.isAdmin]);
  // 使えないワークスペース（権限のない画面）は覚えない
  useEffect(() => {
    if (allowed) rememberPlace(pathname, participations);
  }, [pathname, allowed, participations]);

  // POS（レジ）は別のホスト。動いているときだけ出す。スタッフの分は管理者だけ、団体の模擬店は代表者も使う
  const [posOrigin, setPosOrigin] = useState<string | null>(null);
  useEffect(() => {
    let alive = true;
    void fetchPosOrigin().then((o) => alive && setPosOrigin(o));
    return () => {
      alive = false;
    };
  }, []);
  const posUrl =
    ws.id === 'staff'
      ? me.isAdmin && posOrigin
        ? `${posOrigin.replace(/\/+$/, '')}/staff`
        : null
      : ws.pos && posOrigin
        ? `${posOrigin.replace(/\/+$/, '')}/`
        : null;

  // タブの表示名を、今開いているメニュー名にする
  const label =
    current?.label ?? [HOME, INBOX, SETTINGS, ORGS].find((s) => isShared(s, pathname))?.label;
  useEffect(() => {
    document.title = label
      ? `${label.replace(/^\d+\. /, '')} | Kosensai Online System`
      : 'Kosensai Online System';
  }, [label]);

  const shared = (item: Shared, props: { compact?: boolean; onNavigate?: () => void } = {}) => (
    <NavLinkRow
      {...item}
      {...props}
      active={isShared(item, pathname)}
      count={item === INBOX ? unread : 0}
      unread={item === INBOX}
    />
  );

  const band = (item: Shared) => (
    <BandLink {...item} active={isShared(item, pathname)} count={item === INBOX ? unread : 0} />
  );

  // 中の部品は、この data-design を見て上端の余白などを変える（styles.css の new-design:）
  return (
    <div
      data-design={top ? 'new' : 'current'}
      className={cn(
        'min-h-screen print:block',
        !top && 'lg:grid',
        !top &&
          (compact ? 'lg:grid-cols-[4rem_minmax(0,1fr)]' : 'lg:grid-cols-[15rem_minmax(0,1fr)]'),
      )}
    >
      <a
        href="#main"
        className="bg-background sr-only z-50 rounded p-2 focus:not-sr-only focus:fixed focus:top-2 focus:left-2"
      >
        {T.skipToContent}
      </a>
      {top && (
        <>
          <GlobalHeader name={me.name}>
            {band(HOME)}
            {band(INBOX)}
            {participations.length > 0 && band(ORGS)}
          </GlobalHeader>
          <AppNavi
            usable={usable}
            ws={ws}
            current={current}
            posUrl={posUrl}
            counts={reviewCounts}
          />
        </>
      )}
      {!top && (
        <aside
          className={cn(
            'bg-muted dark:bg-card sticky top-[var(--band-h,0px)] hidden h-[calc(100vh-var(--band-h,0px))] flex-col gap-3 border-r pt-4 pb-3 lg:flex print:hidden',
            compact ? 'px-2' : 'px-3',
          )}
        >
          <div
            className={cn(
              'flex items-center gap-2',
              compact ? 'flex-col gap-3' : 'justify-between pl-2.5',
            )}
          >
            {compact ? (
              <p>
                <LogoIcon className="size-7" />
                <span className="sr-only">Kosensai Online System</span>
              </p>
            ) : (
              <p className="flex min-w-0">
                <Logo className="h-7" />
              </p>
            )}
            <Button
              variant="outline"
              size="icon-xs"
              className="border-border bg-card text-muted-foreground hover:bg-card hover:text-foreground dark:bg-muted dark:hover:bg-muted/80 rounded-md shadow-xs"
              aria-label={compact ? T.expandMenu : T.collapseMenu}
              title={compact ? T.expandMenu : T.collapseMenu}
              onClick={() => setCompact(!compact)}
            >
              {compact ? <ChevronsRight aria-hidden /> : <ChevronsLeft aria-hidden />}
            </Button>
          </div>
          <SidebarSwitcher usable={usable} active={ws} compact={compact} />
          <nav
            ref={sideNav}
            aria-label={T.mainMenuAriaLabel}
            className={cn(
              'flex-1 overflow-y-auto pb-6 [mask-image:linear-gradient(to_bottom,black_calc(100%-1.5rem),transparent)]',
              compact && 'space-y-2',
            )}
          >
            <ul className={cn('space-y-0.5', compact ? 'border-b pb-2' : 'pb-3')}>
              {shared(HOME, { compact })}
              {shared(INBOX, { compact })}
              {participations.length > 0 && shared(ORGS, { compact })}
            </ul>
            <WorkspaceNav
              ws={ws}
              current={current}
              compact={compact}
              posUrl={posUrl}
              counts={reviewCounts}
              closed={closed}
              onToggle={toggleGroup}
            />
          </nav>
          <div className="space-y-0.5 border-t pt-2">
            <ul>{shared(SETTINGS, { compact })}</ul>
            <Button
              variant="ghost"
              size="sm"
              className={cn(
                'text-muted-foreground hover:bg-foreground/5 w-full gap-2.5 rounded-lg',
                compact ? 'px-0 has-[>svg]:px-0' : 'justify-start px-2.5',
              )}
              aria-label={T.tryNewDesign}
              title={compact ? T.tryNewDesign : undefined}
              onClick={() => setDesign('new')}
            >
              <Sparkles aria-hidden />
              {!compact && T.tryNewDesign}
            </Button>
          </div>
        </aside>
      )}

      <div
        className={cn(
          'min-w-0 print:pb-0',
          // 審査の1件の画面は、スマホでアプリの見出しと下のメニューを出さない（画面の中で戻る・判断する）
          noNavOnPhone ? 'lg:pb-0' : 'pb-[calc(4rem+env(safe-area-inset-bottom))] lg:pb-0',
        )}
      >
        {/* 画面遷移中は上端に細いバーを出して、押したことが分かるようにする */}
        <div
          aria-hidden
          className={cn(
            'bg-primary fixed top-0 right-0 left-0 z-50 h-0.5 transition-opacity print:hidden',
            loading ? 'animate-pulse opacity-100' : 'opacity-0',
          )}
        />
        <div className={bareOnPhone ? 'max-lg:hidden' : undefined}>
          <MobileHeader usable={usable} active={ws} unread={unread} />
          <SectionBar ws={ws} current={current} top={top} />
        </div>
        <OfflineNotice />
        <Outlet />
      </div>

      <div className={noNavOnPhone ? 'max-lg:hidden' : undefined}>
        <BottomNav
          ws={ws}
          current={current}
          counts={reviewCounts}
          more={(close) => (
            <div className="space-y-2">
              <nav aria-label={T.otherScreensLabel} className="space-y-2">
                <WorkspaceNav
                  ws={ws}
                  current={current}
                  omit={tabsOf(ws).flatMap((t) => (t.items.length === 1 ? [t.to] : []))}
                  posUrl={posUrl}
                  onNavigate={close}
                  counts={reviewCounts}
                />
                <ul className="space-y-0.5 border-t pt-2">
                  {shared(INBOX, { onNavigate: close })}
                  {participations.length > 0 && shared(ORGS, { onNavigate: close })}
                  {shared(SETTINGS, { onNavigate: close })}
                </ul>
              </nav>
            </div>
          )}
        />
      </div>
    </div>
  );
}
