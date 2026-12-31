import { useEffect, type ReactNode } from 'react';
import {
  Alert,
  AlertDescription,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  Toaster,
  cn,
} from '@kosensai/ui';
import { AlertCircle, CheckCircle2, Info, ShieldCheck } from 'lucide-react';

export type StatusMessage = {
  kind: 'error' | 'success' | 'info';
  text: string;
};

/** OS の外観（明るい・暗い）に合わせて .dark クラスを切り替える（インライン script を使わない） */
function useSystemTheme(): void {
  useEffect(() => {
    const mq = window.matchMedia('(prefers-color-scheme: dark)');
    const apply = () => document.documentElement.classList.toggle('dark', mq.matches);
    apply();
    mq.addEventListener('change', apply);
    return () => mq.removeEventListener('change', apply);
  }, []);
}

export function StatusAlert({
  status,
  className,
}: {
  status: StatusMessage | null;
  className?: string;
}) {
  if (!status || !status.text) return null;
  const variant =
    status.kind === 'error' ? 'destructive' : status.kind === 'success' ? 'success' : 'info';
  const Icon =
    status.kind === 'error' ? AlertCircle : status.kind === 'success' ? CheckCircle2 : Info;
  return (
    <Alert
      variant={variant}
      role={status.kind === 'error' ? 'alert' : 'status'}
      aria-live={status.kind === 'error' ? 'assertive' : 'polite'}
      className={className}
    >
      <Icon aria-hidden />
      <AlertDescription>{status.text}</AlertDescription>
    </Alert>
  );
}

/**
 * Kosensai ID の各画面の共通レイアウト。
 * @kosensai/ui の Card・トークンを使い、スマホ幅から快適に操作できるように整える。
 */
export function AuthLayout({
  title,
  description,
  children,
  footer,
  wide = false,
  toaster = false,
}: {
  title: string;
  description?: ReactNode;
  children: ReactNode;
  footer?: ReactNode;
  wide?: boolean;
  toaster?: boolean;
}) {
  useSystemTheme();

  return (
    <div className="flex min-h-screen flex-col items-center justify-center px-4 py-8 sm:py-12">
      <div className={cn('w-full space-y-5', wide ? 'max-w-xl' : 'max-w-md')}>
        <div className="flex items-center justify-center gap-2.5 text-foreground">
          <div className="bg-brand text-brand-foreground flex size-9 items-center justify-center rounded-lg">
            <ShieldCheck className="size-5" aria-hidden />
          </div>
          <div className="leading-tight">
            <p className="text-base font-semibold tracking-tight">Kosensai ID</p>
            <p className="text-muted-foreground text-xs">奈良高専祭 運営アカウント</p>
          </div>
        </div>

        <Card>
          <CardHeader>
            <CardTitle render={<h1 className="text-xl font-semibold" />}>{title}</CardTitle>
            {description && <CardDescription>{description}</CardDescription>}
          </CardHeader>
          <CardContent className="space-y-5">{children}</CardContent>
        </Card>

        {footer && (
          <div className="text-muted-foreground px-1 text-center text-xs leading-relaxed">
            {footer}
          </div>
        )}
      </div>
      {toaster && <Toaster />}
    </div>
  );
}
