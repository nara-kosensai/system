import { Link, useParams } from 'react-router';
import { Button } from '@kosensai/ui';
import { logoutForm } from '../logout';

/** その他（スマホの下のメニューの5つ目）。売上と設定への入口。レジ・キッチン・注文・商品は下のメニューから */
export function MorePage() {
  const { shopId = '' } = useParams();
  const items = [
    { to: '/sales', label: '売上' },
    { to: '/settings', label: '設定' },
  ] as const;
  return (
    <div className="grid gap-2 p-4">
      <h1 className="text-lg font-semibold">その他</h1>
      {items.map((item) => (
        <Button
          key={item.to}
          variant="outline"
          className="h-12 justify-start"
          render={<Link to={`/shops/${shopId}${item.to}`} />}
        >
          {item.label}
        </Button>
      ))}
      <Button variant="outline" className="h-12 justify-start" onClick={() => void logoutForm()}>
        ログアウト
      </Button>
    </div>
  );
}
