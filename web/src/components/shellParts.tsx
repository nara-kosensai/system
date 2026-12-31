import { TEXTS } from '@/lib/texts';
import { cn } from '@kosensai/ui';
import { Check, type LucideIcon } from 'lucide-react';
import { Link } from 'react-router';
import { entryOf, type Workspace } from '@/lib/workspaces';

const T = TEXTS.shellParts;

// 共通レイアウトの部品のうち、サイドバー（AppShell）と上のメニュー（TopNav）の両方で使うもの

export type Shared = { to: string; label: string; icon: LucideIcon };

/** 未読の件数の印。0件なら出さない */
export function CountBadge({ n, className }: { n: number; className?: string }) {
  if (n <= 0) return null;
  return (
    <span
      className={cn(
        'bg-destructive text-destructive-foreground inline-flex h-5 min-w-5 items-center justify-center rounded-full px-1 text-[11px] font-bold tabular-nums',
        className,
      )}
    >
      <span className="sr-only">{T.unreadCountPrefix} </span>
      {n > 99 ? '99+' : n}
    </span>
  );
}

/** ワークスペースのアイコンの面の色。白いアイコンとの差は 3:1 以上（WCAG 1.4.11） */
const TILE: Record<string, string> = {
  staff: 'bg-blue-600',
  stage: 'bg-orange-600',
  org: 'bg-brand',
  review: 'bg-violet-600',
  license: 'bg-teal-700',
};

/** ワークスペースのアイコン。役割ごとの色の面に載せて、今どの役割かを見分けやすくする */
export function WorkspaceTile({ ws }: { ws: Workspace }) {
  return (
    <span
      className={cn(
        'flex size-6 shrink-0 items-center justify-center rounded-md text-white',
        // 団体の id は org:{参加の id}
        TILE[ws.id.split(':')[0]!] ?? 'bg-neutral-700 dark:bg-neutral-600',
      )}
      aria-hidden
    >
      <ws.icon className="size-3.5" />
    </span>
  );
}

/** ワークスペースの切り替えの一覧。切り替えると、そこで最後に開いていた画面へ移る */
export function SwitcherList({
  usable,
  active,
  tiles = false,
  onNavigate,
}: {
  usable: Workspace[];
  active: Workspace;
  /** アイコンを役割ごとの色の面に載せる（PC のサイドバー） */
  tiles?: boolean;
  onNavigate: () => void;
}) {
  return (
    <nav aria-label={TEXTS.shell.workspaceSwitcher}>
      <ul className="space-y-0.5">
        {usable.map((w) => (
          <li key={w.id}>
            <Link
              to={entryOf(w)}
              onClick={onNavigate}
              aria-current={w === active ? 'true' : undefined}
              className="hover:bg-accent flex min-h-11 items-center gap-3 rounded-md px-3 text-sm"
            >
              {tiles ? (
                <WorkspaceTile ws={w} />
              ) : (
                <w.icon className="size-4 shrink-0" aria-hidden />
              )}
              <span className="flex-1">{w.label}</span>
              {w === active && <Check className="text-primary size-4" aria-hidden />}
            </Link>
          </li>
        ))}
      </ul>
    </nav>
  );
}
