import { AlertTriangle, ChevronLeft, Info, OctagonAlert, RefreshCw } from 'lucide-react';
import { createContext, useContext, type ReactNode } from 'react';
import { Link, useRevalidator } from 'react-router';
import { Button, Alert, AlertDescription, AlertTitle, cn } from '@kosensai/ui';
import { TEXTS } from '@/lib/texts';

/** 別の画面の中に埋め込んで表示するとき（「シフト」タブの中身など）は、外枠（main・余白）を付けない */
export const EmbeddedPage = createContext(false);

/** 画面の幅。narrow: スマホ向けの細い列。mid: 文章や一覧を読む幅。wide: 表や時間割。full: 横幅いっぱい */
const WIDTH = {
  narrow: 'max-w-md',
  mid: 'max-w-3xl',
  wide: 'max-w-6xl',
  full: 'max-w-none',
} as const;

/** 幅は width で決める。wide / full は従来の書き方（width の短縮） */
export function Page({
  children,
  wide,
  full,
  width,
}: {
  children: ReactNode;
  wide?: boolean;
  full?: boolean;
  width?: keyof typeof WIDTH;
}) {
  const embedded = useContext(EmbeddedPage);
  const max = WIDTH[width ?? (full ? 'full' : wide ? 'wide' : 'narrow')];
  if (embedded) return <div className={cn('mx-auto w-full space-y-4', max)}>{children}</div>;
  return (
    <main id="main" className={cn('mx-auto w-full space-y-4 px-4 py-6 lg:py-8', max)}>
      {children}
    </main>
  );
}

const NOTICE = {
  info: { variant: 'info', icon: Info },
  warning: { variant: 'warning', icon: AlertTriangle },
  error: { variant: 'destructive', icon: OctagonAlert },
} as const;

/** お知らせの表示。案内(info)・注意(warning)・エラー(error)を見た目で分ける */
export function Notice({
  kind = 'info',
  title,
  children,
  className,
}: {
  kind?: keyof typeof NOTICE;
  title?: string;
  children?: ReactNode;
  className?: string;
}) {
  const { variant, icon: Icon } = NOTICE[kind];
  return (
    <Alert variant={variant} className={className} role={kind === 'error' ? 'alert' : 'status'}>
      <Icon />
      {title && <AlertTitle>{title}</AlertTitle>}
      {children && <AlertDescription>{children}</AlertDescription>}
    </Alert>
  );
}

/** 操作した場所の近くに出すエラー */
export function ErrorAlert({ children }: { children: ReactNode }) {
  return <Notice kind="error">{children}</Notice>;
}

/**
 * 画面の先頭。全画面で同じ並びにする。
 *   [← 戻る]
 *   画面名 [バッジ]                      [操作]
 *   補足
 * 画面名は、メニューの名前と同じにする。refresh を付けると「更新」ボタンを出す（データを取り直す）。
 */
export function PageHeader({
  title,
  badges,
  note,
  intro,
  back,
  actions,
  refresh,
  refreshSmall,
  className,
}: {
  title: ReactNode;
  badges?: ReactNode;
  note?: ReactNode;
  /** 画面の短い説明。新しいデザインのときだけ出す */
  intro?: string;
  /** 一つ上の画面へ戻るリンク。to は戻り先、label は行き先の名前 */
  back?: { to: string; label: string } | { onClick: () => void; label: string };
  actions?: ReactNode;
  refresh?: boolean;
  /** 「更新」を小さく出す（予算など、ボタンの多い画面） */
  refreshSmall?: boolean;
  className?: string;
}) {
  const revalidator = useRevalidator();
  return (
    <header className={cn('space-y-2', className)}>
      {back &&
        ('to' in back ? (
          <Button asChild variant="ghost" size="sm" className="-ml-2 h-11 sm:h-8">
            <Link to={back.to}>
              <ChevronLeft className="size-4" aria-hidden />
              {back.label}
            </Link>
          </Button>
        ) : (
          <Button variant="ghost" size="sm" className="-ml-2 h-11 sm:h-8" onClick={back.onClick}>
            <ChevronLeft className="size-4" aria-hidden />
            {back.label}
          </Button>
        ))}
      <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-2">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <h1 className="text-2xl font-bold">{title}</h1>
          {badges}
        </div>
        {(actions || refresh) && (
          <div className="flex w-full flex-wrap gap-2 sm:w-auto [&>*]:flex-1 sm:[&>*]:flex-none">
            {actions}
            {refresh && (
              <Button
                variant="outline"
                size={refreshSmall ? 'sm' : 'default'}
                className={refreshSmall ? 'flex-none' : undefined}
                onClick={() => void revalidator.revalidate()}
                disabled={revalidator.state === 'loading'}
              >
                <RefreshCw
                  className={revalidator.state === 'loading' ? 'animate-spin' : undefined}
                  aria-hidden
                />
                {TEXTS.common.update}
              </Button>
            )}
          </div>
        )}
      </div>
      {intro && <p className="text-muted-foreground new-design:block hidden text-sm">{intro}</p>}
      {note && <p className="text-muted-foreground text-sm break-words">{note}</p>}
    </header>
  );
}

/** 画面の中の節。見出しは h2 で、大きさは1種類 */
export function Section({
  title,
  aside,
  children,
  id,
  className,
  titleHiddenOnPhone = false,
}: {
  title: ReactNode;
  /** 見出しの右端に置く補足（件数など） */
  aside?: ReactNode;
  children: ReactNode;
  id?: string;
  className?: string;
  /** スマホでは見出しを画面に出さない（読み上げには残す） */
  titleHiddenOnPhone?: boolean;
}) {
  return (
    <section className={cn('space-y-3', className)} aria-labelledby={id}>
      <div className="flex items-baseline justify-between gap-4">
        <h2 id={id} className={cn('text-lg font-bold', titleHiddenOnPhone && 'max-lg:sr-only')}>
          {title}
        </h2>
        {aside && <div className="text-muted-foreground text-sm tabular-nums">{aside}</div>}
      </div>
      {children}
    </section>
  );
}

/** 一覧や表が空のときの表示 */
export function Empty({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <p
      className={cn(
        'text-muted-foreground rounded-lg border border-dashed py-6 text-center text-sm',
        className,
      )}
    >
      {children}
    </p>
  );
}

/** 数字を1つ見せるタイル（<dl> の中に並べる） */
export function Stat({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div className="bg-card rounded-lg border p-3 text-center">
      <dt className="text-muted-foreground text-xs">{label}</dt>
      <dd className="text-2xl font-bold tabular-nums">{value}</dd>
    </div>
  );
}
