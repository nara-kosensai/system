import * as React from 'react';

/**
 * shadcn/Radix の `asChild` を Base UI の `render` に変換する。
 * `asChild` のとき、唯一の子要素（例: <a href>）をそのまま描画する要素として使う。
 * 既存の `<Button asChild><a href="…">…</a></Button>` を、書き換えなしで動かすため。
 */
export function asChildToRender(
  asChild: boolean | undefined,
  children: React.ReactNode,
): { render: React.ReactElement | undefined; children: React.ReactNode } {
  if (!asChild) return { render: undefined, children };
  if (!React.isValidElement<{ children?: React.ReactNode }>(children)) {
    throw new Error('asChild を指定したときは、子要素は 1 つの React 要素にしてください');
  }
  return { render: children, children: undefined };
}
