import * as React from 'react';
import { cn } from '../lib/cn';

/** データが無いときの表示（理由と、次にできること）。文字だけで伝え、アイコンは装飾 */
export function EmptyState({
  icon,
  title,
  description,
  action,
  className,
}: {
  icon?: React.ReactNode;
  title: React.ReactNode;
  description?: React.ReactNode;
  action?: React.ReactNode;
  className?: string;
}) {
  return (
    <div
      data-slot="empty-state"
      className={cn(
        'flex flex-col items-center justify-center gap-3 rounded-lg border border-dashed px-6 py-10 text-center',
        className,
      )}
    >
      {icon && (
        <div
          aria-hidden
          className="flex size-12 items-center justify-center rounded-full bg-muted text-text-3 [&_svg]:size-6"
        >
          {icon}
        </div>
      )}
      <div className="flex max-w-prose flex-col gap-1">
        <p className="text-base font-medium text-foreground text-balance">{title}</p>
        {description && <p className="text-sm leading-6 text-text-3 text-pretty">{description}</p>}
      </div>
      {action && <div className="mt-1">{action}</div>}
    </div>
  );
}
