import { TEXTS } from '@/lib/texts';
import { useEffect, useState, type KeyboardEvent } from 'react';
import { Button, Popover, PopoverContent, PopoverTrigger, Input } from '@kosensai/ui';
import { useAuthFeatures, v1 } from '@/lib/auth';

// 開発用: 人を切り替えてログインし直す。main.tsx が、サーバーの開発用ログインが有効なときだけ読み込む（本番では読み込まない）。

export type DevUserRow = { email: string; name: string; isAdmin: boolean; labels: string[] };

const RECENT_KEY = 'dev-user-switcher:recent';
const RECENT_MAX = 3;

/** 直近に使った人（新しい順。最大3人） */
export function readRecent(): string[] {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(RECENT_KEY) ?? '[]');
    return Array.isArray(v)
      ? v.filter((x): x is string => typeof x === 'string').slice(0, RECENT_MAX)
      : [];
  } catch {
    return [];
  }
}

export function pushRecent(email: string, recent: string[]): string[] {
  const next = [email, ...recent.filter((e) => e !== email)].slice(0, RECENT_MAX);
  try {
    localStorage.setItem(RECENT_KEY, JSON.stringify(next));
  } catch {
    // 保存できなくても切り替えは続ける（直近の並びが出ないだけ）
  }
  return next;
}

/** 名前・役割・メールで絞り、直近の人を先頭にする（それ以外は一覧の並びのまま） */
export function visibleUsers(users: DevUserRow[], recent: string[], query: string): DevUserRow[] {
  const q = query.trim().toLowerCase();
  const rank = (email: string) => {
    const i = recent.indexOf(email);
    return i === -1 ? RECENT_MAX : i;
  };
  return users
    .filter((u) => !q || [u.name, u.email, ...u.labels].some((s) => s.toLowerCase().includes(q)))
    .sort((a, b) => rank(a.email) - rank(b.email));
}

async function fetchMeName(): Promise<string | null> {
  const res = await fetch('/api/v1/me');
  if (!res.ok) return null;
  return ((await res.json()) as { name: string }).name;
}

async function fetchUsers(): Promise<DevUserRow[]> {
  const res = await fetch('/api/v1/auth/dev-users');
  if (!res.ok) throw new Error(`dev-users ${res.status}`);
  return (await res.json()) as DevUserRow[];
}

export function DevUserSwitcher({
  onSwitched = () => window.location.reload(),
}: {
  onSwitched?: () => void;
}) {
  const features = useAuthFeatures();
  const enabled = features?.devLogin === true;
  const [open, setOpen] = useState(false);
  const [users, setUsers] = useState<DevUserRow[] | null>(null);
  const [loadFailed, setLoadFailed] = useState(false);
  const [query, setQuery] = useState('');
  const [recent, setRecent] = useState<string[]>(readRecent);
  const [meName, setMeName] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (!enabled) return;
    void fetchMeName().then(setMeName, () => setMeName(null));
  }, [enabled]);

  useEffect(() => {
    if (!enabled || !open || users) return;
    setLoadFailed(false);
    fetchUsers().then(setUsers, () => setLoadFailed(true));
  }, [enabled, open, users]);

  // Alt+U で開く・閉じる（キーの位置に依らず U の物理キー）
  useEffect(() => {
    if (!enabled) return;
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.altKey && !e.ctrlKey && !e.metaKey && e.code === 'KeyU') {
        e.preventDefault();
        setOpen((o) => !o);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [enabled]);

  if (!enabled) return null;

  const switchTo = async (email: string) => {
    setBusy(true);
    setError(null);
    try {
      await v1('/auth/dev-login', 'POST', { email });
      setRecent(pushRecent(email, recent));
      onSwitched();
    } catch {
      setError(TEXTS.devUser.switchFailed);
      setBusy(false);
    }
  };

  // 矢印キーで一覧の中を移る（入力欄からは下キーで一覧へ）
  const moveFocus = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
    const items = Array.from(
      e.currentTarget.querySelectorAll<HTMLButtonElement>('button[data-dev-user]'),
    );
    if (items.length === 0) return;
    e.preventDefault();
    const i = items.indexOf(document.activeElement as HTMLButtonElement);
    const step = e.key === 'ArrowDown' ? 1 : items.length - 1;
    items[(i + step) % items.length]?.focus();
  };

  const shown = users ? visibleUsers(users, recent, query) : [];

  return (
    <div className="print:hidden">
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger
          render={
            <Button
              variant="outline"
              size="sm"
              className="fixed bottom-[calc(4rem+env(safe-area-inset-bottom))] left-2 z-50 max-w-[60vw] bg-background shadow lg:bottom-2"
            />
          }
        >
          <span className="truncate">
            {TEXTS.devUser.prefix} {meName ?? TEXTS.devUser.signedOut}
          </span>
        </PopoverTrigger>
        <PopoverContent align="start" className="w-80 p-3">
          <div onKeyDown={moveFocus} className="space-y-2">
            <Input
              autoFocus
              aria-label={TEXTS.devUser.filter}
              placeholder="名前・役職・メールで絞る"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
            />
            {error && (
              <p role="alert" className="text-destructive text-xs">
                {error}
              </p>
            )}
            {users === null ? (
              <p className="text-muted-foreground text-xs">
                {loadFailed ? TEXTS.devUser.loadFailed : '読み込み中…'}
              </p>
            ) : (
              <ul className="max-h-80 overflow-y-auto">
                {shown.map((u) => (
                  <li key={u.email}>
                    <button
                      type="button"
                      data-dev-user
                      disabled={busy}
                      onClick={() => void switchTo(u.email)}
                      className="hover:bg-muted focus-visible:bg-muted w-full rounded px-2 py-1.5 text-left outline-none disabled:opacity-50"
                    >
                      <span className="flex items-center gap-2 text-sm">
                        {u.name}
                        {u.isAdmin && (
                          <span className="bg-muted rounded px-1 text-[10px]">管理者</span>
                        )}
                      </span>
                      <span className="text-muted-foreground block text-xs">
                        {u.labels.length > 0 ? u.labels.join(' / ') : u.email}
                      </span>
                    </button>
                  </li>
                ))}
                {shown.length === 0 && (
                  <li className="text-muted-foreground px-2 py-1 text-xs">
                    {TEXTS.devUser.noMatch}
                  </li>
                )}
              </ul>
            )}
          </div>
        </PopoverContent>
      </Popover>
    </div>
  );
}
