import { cn } from '@kosensai/ui';

/**
 * ロゴ（横長）。ダークのときは暗い背景用の版に替える（CSS の dark: で切り替える）。
 * 高さは className で決める（幅は比率で自動）。
 */
export function Logo({ className }: { className?: string }) {
  return (
    <span
      role="img"
      aria-label="Kosensai Online System"
      className={cn('inline-flex max-w-full', className)}
    >
      <img
        src="/logos/svg/kos-logo.svg"
        alt=""
        className="h-full w-auto max-w-full object-contain dark:hidden"
      />
      <img
        src="/logos/svg/kos-logo-dark.svg"
        alt=""
        className="hidden h-full w-auto max-w-full object-contain dark:block"
      />
    </span>
  );
}

/** アイコン（正方形）。名前は見えない文字で残すなら、呼び出し側で sr-only の文字を置く */
export function LogoIcon({ className }: { className?: string }) {
  return <img src="/logos/svg/kos-icon.svg" alt="" className={cn('shrink-0', className)} />;
}
