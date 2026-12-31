import * as React from 'react';
import { useRender } from '@base-ui/react/use-render';

/** 画面には出さず、読み上げ（スクリーンリーダー）にだけ伝える文字 */
export function VisuallyHidden({
  render,
  children,
  ...props
}: React.ComponentProps<'span'> & { render?: React.ReactElement }) {
  return useRender({
    defaultTagName: 'span',
    render,
    props: {
      'data-slot': 'visually-hidden',
      className: 'sr-only',
      children,
      ...props,
    },
  });
}
