import * as React from 'react';
import { Toast as ToastPrimitive } from '@base-ui/react/toast';
import {
  CircleCheckIcon,
  InfoIcon,
  Loader2Icon,
  OctagonXIcon,
  TriangleAlertIcon,
  XIcon,
} from 'lucide-react';
import { cn, focusVisibleRing } from '../lib/cn';
import { Button } from './button';

/**
 * 操作の結果などを短く知らせる（画面の下・右下に出て、数秒で消える）。
 * 既存の sonner に近い API: toast("保存しました")、toast.success(…)、toast.error(…)、
 * toast("…", { description, duration, action: { label, onClick } })。
 * 画面に <Toaster /> を 1 つだけ置く。
 * エラーは操作が続けられないときに使い、確認の必要があるものは Dialog を使う。
 */

export type ToastKind = 'default' | 'success' | 'error' | 'warning' | 'info' | 'loading';

export interface ToastAction {
  label: string;
  onClick: () => void;
}

export interface ToastOptions {
  description?: React.ReactNode;
  /** 表示する時間（ミリ秒）。0 にすると閉じるまで消えない */
  duration?: number;
  action?: ToastAction;
}

interface ToastData {
  kind: ToastKind;
  action?: ToastAction;
}

export const toastManager = ToastPrimitive.createToastManager<ToastData>();

function show(kind: ToastKind, title: React.ReactNode, options: ToastOptions = {}): string {
  return toastManager.add({
    title,
    description: options.description,
    timeout: options.duration,
    type: kind,
    data: { kind, action: options.action },
  });
}

/** 通知を出す関数。戻り値は通知の ID（dismiss で閉じられる） */
export const toast = Object.assign(
  (title: React.ReactNode, options?: ToastOptions) => show('default', title, options),
  {
    success: (title: React.ReactNode, options?: ToastOptions) => show('success', title, options),
    error: (title: React.ReactNode, options?: ToastOptions) => show('error', title, options),
    warning: (title: React.ReactNode, options?: ToastOptions) => show('warning', title, options),
    info: (title: React.ReactNode, options?: ToastOptions) => show('info', title, options),
    loading: (title: React.ReactNode, options?: ToastOptions) => show('loading', title, options),
    dismiss: (id?: string) => toastManager.close(id),
  },
);

const kindIcon: Record<ToastKind, React.ReactNode> = {
  default: null,
  success: <CircleCheckIcon aria-hidden className="size-5 text-text-success" />,
  error: <OctagonXIcon aria-hidden className="size-5 text-text-assertive" />,
  warning: <TriangleAlertIcon aria-hidden className="size-5 text-text-warning" />,
  info: <InfoIcon aria-hidden className="size-5 text-text-link" />,
  loading: <Loader2Icon aria-hidden className="size-5 animate-spin text-text-3" />,
};

function ToastList() {
  const { toasts } = ToastPrimitive.useToastManager<ToastData>();
  return (
    <ToastPrimitive.Portal>
      {/* 領域そのものは操作を通す（通知がないときも画面の下に重なっているため）。下部タブのある画面は、
          --toast-bottom にタブの高さを入れて避ける */}
      <ToastPrimitive.Viewport className="pointer-events-none fixed inset-x-0 bottom-[var(--toast-bottom,0px)] z-[100] flex flex-col items-center gap-2 p-4 outline-none sm:inset-x-auto sm:right-4 sm:bottom-[calc(var(--toast-bottom,0px)+1rem)] sm:items-end">
        {toasts.map((item) => {
          const kind = item.data?.kind ?? 'default';
          const action = item.data?.action;
          return (
            <ToastPrimitive.Root
              key={item.id}
              toast={item}
              data-slot="toast"
              className={cn(
                'pointer-events-auto relative w-full max-w-sm rounded-lg border bg-popover text-popover-foreground shadow-lg',
                'transition-[opacity,transform] duration-200',
                'data-starting-style:opacity-0 data-ending-style:opacity-0',
              )}
            >
              <ToastPrimitive.Content className="flex items-start gap-3 p-4 pr-12">
                {kindIcon[kind]}
                <div className="flex min-w-0 flex-1 flex-col gap-1">
                  <ToastPrimitive.Title className="text-sm leading-6 font-medium text-balance" />
                  <ToastPrimitive.Description className="text-sm leading-6 text-text-3 text-pretty" />
                  {action && (
                    <ToastPrimitive.Action
                      onClick={action.onClick}
                      className={cn(
                        'mt-1 w-fit self-start rounded-sm text-sm font-medium text-text-link underline underline-offset-4',
                        focusVisibleRing,
                      )}
                    >
                      {action.label}
                    </ToastPrimitive.Action>
                  )}
                </div>
              </ToastPrimitive.Content>
              <ToastPrimitive.Close
                aria-label="閉じる"
                // Base UI は折りたたまれた通知の閉じるを aria-hidden にする。最前面の通知は操作できるように戻す
                aria-hidden={false}
                render={
                  <Button variant="ghost" size="icon-xs" className="absolute top-2 right-2" />
                }
              >
                <XIcon aria-hidden />
              </ToastPrimitive.Close>
            </ToastPrimitive.Root>
          );
        })}
      </ToastPrimitive.Viewport>
    </ToastPrimitive.Portal>
  );
}

/** 通知を表示する領域。アプリに 1 つだけ置く（toast() は、この領域に出る） */
export function Toaster({ limit = 3, timeout = 5000 }: { limit?: number; timeout?: number }) {
  return (
    <ToastPrimitive.Provider toastManager={toastManager} limit={limit} timeout={timeout}>
      <ToastList />
    </ToastPrimitive.Provider>
  );
}
