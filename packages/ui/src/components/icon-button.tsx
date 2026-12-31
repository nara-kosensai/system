import * as React from 'react';
import { Button, type ButtonProps } from './button';

/**
 * アイコンだけのボタン。見えている文字がないので、aria-label（操作の名前）は必ず必要。
 * 例: <IconButton aria-label="閉じる" variant="ghost"><XIcon /></IconButton>
 */
export type IconButtonProps = Omit<ButtonProps, 'size' | 'children'> & {
  'aria-label': string;
  size?: 'icon' | 'icon-xs' | 'icon-sm' | 'icon-lg';
  /** render で使うときは省略できる（子はトリガーや Close が渡す） */
  children?: React.ReactNode;
};

export function IconButton({ size = 'icon', children, ...props }: IconButtonProps) {
  return (
    <Button size={size} {...props}>
      {children}
    </Button>
  );
}
