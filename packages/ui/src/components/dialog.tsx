import * as React from 'react';
import { Dialog as DialogPrimitive } from '@base-ui/react/dialog';
import { XIcon } from 'lucide-react';
import { cn } from '../lib/cn';
import { Button } from './button';
import { asChildToRender } from '../lib/asChild';

/**
 * ダイアログ（モーダル）。開くと、フォーカスは中へ移り、Esc と閉じるボタンで戻る。
 * 閉じたときのフォーカスは開いたボタンへ戻る（Base UI が管理）。
 * 確認だけの小さなダイアログは AlertDialog を使う。
 */
export const Dialog = DialogPrimitive.Root;
export const DialogTrigger = DialogPrimitive.Trigger;
export const DialogPortal = DialogPrimitive.Portal;
export const DialogClose = DialogPrimitive.Close;

export function DialogOverlay({ className, ...props }: DialogPrimitive.Backdrop.Props) {
  return (
    <DialogPrimitive.Backdrop
      data-slot="dialog-overlay"
      className={cn(
        'fixed inset-0 z-50 bg-surface-overlay transition-opacity duration-200',
        'data-starting-style:opacity-0 data-ending-style:opacity-0',
        className,
      )}
      {...props}
    />
  );
}

export function DialogContent({
  className,
  children,
  showCloseButton = true,
  ...props
}: DialogPrimitive.Popup.Props & { showCloseButton?: boolean }) {
  return (
    <DialogPortal>
      <DialogOverlay />
      <DialogPrimitive.Popup
        data-slot="dialog-content"
        className={cn(
          'fixed top-1/2 left-1/2 z-50 flex max-h-[calc(100dvh-2rem)] w-[calc(100%-2rem)] max-w-lg -translate-x-1/2 -translate-y-1/2 flex-col gap-4',
          'overflow-y-auto rounded-lg border bg-popover p-6 text-popover-foreground shadow-lg outline-none',
          'transition-[opacity,transform] duration-200',
          'data-starting-style:scale-95 data-starting-style:opacity-0 data-ending-style:scale-95 data-ending-style:opacity-0',
          className,
        )}
        {...props}
      >
        {children}
        {showCloseButton && (
          <DialogPrimitive.Close
            data-slot="dialog-close"
            aria-label="閉じる"
            render={<Button variant="ghost" size="icon-sm" className="absolute top-3 right-3" />}
          >
            <XIcon aria-hidden />
          </DialogPrimitive.Close>
        )}
      </DialogPrimitive.Popup>
    </DialogPortal>
  );
}

export function DialogHeader({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="dialog-header"
      className={cn('flex flex-col gap-1.5 pr-8 text-left', className)}
      {...props}
    />
  );
}

export function DialogFooter({ className, ...props }: React.ComponentProps<'div'>) {
  return (
    <div
      data-slot="dialog-footer"
      className={cn('flex flex-col-reverse gap-2 sm:flex-row sm:justify-end', className)}
      {...props}
    />
  );
}

/** 見出し。asChild（shadcn 互換）または render で、描画する要素を差し替えられる */
export function DialogTitle({
  className,
  asChild,
  render,
  children,
  ...props
}: DialogPrimitive.Title.Props & { asChild?: boolean }) {
  const converted = asChildToRender(asChild, children);
  return (
    <DialogPrimitive.Title
      data-slot="dialog-title"
      className={cn('text-lg leading-7 font-semibold text-balance', className)}
      render={render ?? converted.render}
      {...props}
    >
      {converted.children}
    </DialogPrimitive.Title>
  );
}

/** 説明。asChild（shadcn 互換）または render で、描画する要素を差し替えられる（例: <div>） */
export function DialogDescription({
  className,
  asChild,
  render,
  children,
  ...props
}: DialogPrimitive.Description.Props & { asChild?: boolean }) {
  const converted = asChildToRender(asChild, children);
  return (
    <DialogPrimitive.Description
      data-slot="dialog-description"
      className={cn('text-sm leading-6 text-text-3 text-pretty', className)}
      render={render ?? converted.render}
      {...props}
    >
      {converted.children}
    </DialogPrimitive.Description>
  );
}
