import * as React from 'react';
import {
  CircleCheckIcon,
  CircleIcon,
  CircleXIcon,
  ClockIcon,
  TriangleAlertIcon,
} from 'lucide-react';
import { Badge, type BadgeProps } from './badge';

/**
 * 状態の表示（色・アイコン・文字の3つで伝える。色だけに頼らない。18-FR-40）。
 * 状態の意味と色・アイコンの対応は、ここにまとめる（tone の一覧）。
 */
export const statusTones = {
  neutral: { variant: 'secondary', icon: CircleIcon },
  progress: { variant: 'brand', icon: ClockIcon },
  pending: { variant: 'outline', icon: ClockIcon },
  attention: { variant: 'warning', icon: TriangleAlertIcon },
  success: { variant: 'success', icon: CircleCheckIcon },
  danger: { variant: 'destructive', icon: CircleXIcon },
} as const satisfies Record<string, { variant: BadgeProps['variant']; icon: React.ComponentType }>;

export type StatusTone = keyof typeof statusTones;

/** 状態のラベル。children に文字（例: 調理中）を入れる */
export function StatusBadge({
  tone,
  children,
  ...props
}: Omit<BadgeProps, 'variant' | 'children'> & {
  tone: StatusTone;
  children: React.ReactNode;
}) {
  const { variant, icon: Icon } = statusTones[tone];
  return (
    <Badge data-slot="status-badge" data-tone={tone} variant={variant} {...props}>
      <Icon aria-hidden />
      {children}
    </Badge>
  );
}
