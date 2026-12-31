import { useEffect, useState } from 'react';

/**
 * /m/ の中の小さな経路（来場者の画面は2つだけなので、ルーターのライブラリを読み込まない＝JavaScript を小さく保つ）。
 * /m/orders → 注文の一覧、/m/<コード> → メニュー、/m/ → 案内。
 */
export type Route = { kind: 'orders' } | { kind: 'shop'; code: string } | { kind: 'home' };

export function parseRoute(pathname: string): Route {
  const rest = pathname.replace(/^\/m\/?/, '').replace(/\/$/, '');
  if (rest === '') return { kind: 'home' };
  if (rest === 'orders') return { kind: 'orders' };
  return { kind: 'shop', code: decodeURIComponent(rest) };
}

export function useRoute(): [Route, (to: string) => void] {
  const [route, setRoute] = useState(() => parseRoute(window.location.pathname));
  useEffect(() => {
    const onPop = () => setRoute(parseRoute(window.location.pathname));
    window.addEventListener('popstate', onPop);
    return () => window.removeEventListener('popstate', onPop);
  }, []);
  const navigate = (to: string) => {
    window.history.pushState(null, '', to);
    setRoute(parseRoute(to));
    window.scrollTo(0, 0);
  };
  return [route, navigate];
}
