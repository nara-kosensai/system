import { TEXTS } from '@/lib/texts';
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Popover,
  PopoverContent,
  PopoverTrigger,
  cn,
} from '@kosensai/ui';
import {
  BookOpen,
  Check,
  ChevronDown,
  ChevronsUpDown,
  ExternalLink,
  LogOut,
  Settings,
  Undo2,
} from 'lucide-react';
import { useState, type ReactNode } from 'react';
import { Link } from 'react-router';
import { AccountAvatar } from './AccountAvatar';
import { logout } from '@/lib/auth';
import { setDesign } from '@/lib/design';
import type { NavGroup, NavItem, Workspace } from '@/lib/workspaces';
import { CountBadge, SwitcherList, type Shared } from './shellParts';

// 新しいデザイン（lib/design.ts）の PC のメニュー。サイドバーの代わりに、上に2段で置く（SmartHR の AppHeader を参考にした）

/** 緑の帯の上に置くボタン・リンクの見た目 */
const BAND = 'text-white hover:bg-white/15 hover:text-white aria-expanded:bg-white/15';

/** 帯の右側の、全体で共通の画面へのリンク */
export function BandLink({
  to,
  label,
  icon: Icon,
  active,
  count = 0,
}: Shared & { active: boolean; count?: number }) {
  return (
    <li>
      <Button
        asChild
        variant="ghost"
        size="sm"
        className={cn(BAND, 'font-normal', active && 'bg-white/15 font-medium')}
      >
        <Link to={to} aria-current={active ? 'page' : undefined}>
          <Icon aria-hidden />
          {label}
          <CountBadge n={count} />
        </Link>
      </Button>
    </li>
  );
}

/**
 * PC の上段の帯（SmartHR の Header にあたる）。どのワークスペースでも同じものだけを置く。
 * 左にロゴ、右に共通の画面・マニュアル・アカウント。
 */
export function GlobalHeader({ name, children }: { name: string; children: ReactNode }) {
  return (
    <header className="hidden h-14 items-center gap-4 bg-[#1f7a38] px-6 text-white lg:flex dark:border-b dark:bg-card print:hidden">
      <Link to="/" aria-label={TEXTS.topNav.homeAria} className="shrink-0 rounded-sm">
        <img src="/logos/svg/kos-logo-mono-white.svg" alt="" className="h-8 w-auto" />
      </Link>
      <nav aria-label={TEXTS.topNav.commonMenuAria} className="ml-auto">
        <ul className="flex items-center gap-1">{children}</ul>
      </nav>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              variant="ghost"
              size="sm"
              className={cn(BAND, 'font-normal')}
              aria-label={TEXTS.topNav.account(name)}
            />
          }
        >
          <AccountAvatar />
          <span className="max-w-40 truncate">{name}</span>
          <ChevronDown aria-hidden />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="min-w-48">
          <DropdownMenuItem render={<Link to="/settings" />}>
            <Settings aria-hidden />
            {TEXTS.topNav.settings}
          </DropdownMenuItem>
          <DropdownMenuItem
            render={
              <a
                href="/manual.pdf"
                target="_blank"
                rel="noopener"
                aria-label={TEXTS.topNav.manual}
              />
            }
          >
            <BookOpen aria-hidden />
            {TEXTS.topNav.manual}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={() => setDesign('current')}>
            <Undo2 aria-hidden />
            {TEXTS.topNav.backToPreviousDesign}
          </DropdownMenuItem>
          <DropdownMenuSeparator />
          <DropdownMenuItem onClick={() => void logout()}>
            <LogOut aria-hidden />
            {TEXTS.topNav.logout}
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </header>
  );
}

/** 下段の左端の機能名。使えるワークスペースが2つ以上なら、ここで切り替える */
function WorkspaceSwitcher({ usable, active }: { usable: Workspace[]; active: Workspace }) {
  const [open, setOpen] = useState(false);
  const name = <span className="max-w-48 truncate">{active.label}</span>;
  if (usable.length < 2)
    return (
      <p className="flex items-center gap-2 px-2 text-sm font-bold">
        <active.icon className="size-4" aria-hidden />
        {name}
      </p>
    );
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button
            variant="ghost"
            size="sm"
            className="rounded-md px-2 font-bold"
            aria-label={TEXTS.shell.workspace(active.label)}
          />
        }
      >
        <active.icon aria-hidden />
        {name}
        <ChevronsUpDown className="opacity-60" aria-hidden />
      </PopoverTrigger>
      <PopoverContent align="start" className="w-56 p-1">
        <SwitcherList usable={usable} active={active} onNavigate={() => setOpen(false)} />
      </PopoverContent>
    </Popover>
  );
}

const naviClass = (active: boolean) =>
  cn(
    'relative flex h-11 items-center gap-1.5 rounded-none px-3 text-sm whitespace-nowrap transition-colors',
    'after:absolute after:inset-x-0 after:bottom-0 after:h-0.5',
    active
      ? 'text-foreground after:bg-brand font-medium'
      : 'text-muted-foreground hover:text-foreground hover:bg-accent font-normal',
  );

/** 見出しのあるまとまりは、下段では1つのメニューにする */
function NaviGroup({ group, current }: { group: NavGroup; current: NavItem | null }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            variant="ghost"
            className={cn(
              naviClass(current !== null && group.items.includes(current)),
              'sm:h-11 aria-expanded:bg-accent',
            )}
          />
        }
      >
        {group.title}
        <ChevronDown className="size-3.5 opacity-60" aria-hidden />
      </DropdownMenuTrigger>
      <DropdownMenuContent className="min-w-52">
        {group.items.map((item) => (
          <DropdownMenuItem
            key={item.to}
            render={<Link to={item.to} aria-current={item === current ? 'page' : undefined} />}
            className={cn(item === current && 'font-medium')}
          >
            <item.icon aria-hidden />
            {item.label}
            {item === current && <Check className="text-brand ml-auto" aria-hidden />}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/**
 * PC の下段（SmartHR の AppNavi にあたる）。今のワークスペースの画面だけを横に並べる。
 * 長い画面でも行き来できるように、上端に残す。高さ（2.75rem）は、画面の中で上端に固定する部品がよける。
 */
export function AppNavi({
  usable,
  ws,
  current,
  posUrl,
  counts,
}: {
  usable: Workspace[];
  ws: Workspace;
  current: NavItem | null;
  posUrl: string | null;
  counts: Record<string, number>;
}) {
  return (
    <div className="bg-card sticky top-[var(--band-h,0px)] z-40 hidden h-11 items-center gap-2 border-b px-4 lg:flex print:hidden">
      <WorkspaceSwitcher usable={usable} active={ws} />
      <span className="bg-border h-5 w-px" aria-hidden />
      <nav aria-label={TEXTS.topNav.mainMenuAria} className="min-w-0">
        <ul className="flex">
          {ws.groups.map((g) =>
            g.title && g.items.length > 1 ? (
              <li key={g.title}>
                <NaviGroup group={g} current={current} />
              </li>
            ) : (
              g.items.map((item) => (
                <li key={item.to}>
                  <Link
                    to={item.to}
                    aria-current={item === current ? 'page' : undefined}
                    className={naviClass(item === current)}
                  >
                    {item.label}
                    <CountBadge n={counts[item.to] ?? 0} />
                  </Link>
                </li>
              ))
            ),
          )}
          {posUrl && (
            <li>
              <a href={posUrl} className={naviClass(false)}>
                {TEXTS.topNav.posRegister}
                <ExternalLink className="size-3.5 opacity-60" aria-hidden />
              </a>
            </li>
          )}
        </ul>
      </nav>
    </div>
  );
}
