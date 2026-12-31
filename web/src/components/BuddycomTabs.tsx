import { useLocation, useNavigate } from 'react-router';
import { Tabs, TabsList, TabsTrigger } from '@kosensai/ui';
import { TEXTS } from '@/lib/texts';

const TABS = [
  { to: '/admin/buddycom', label: TEXTS.buddycomCard.loginInfo },
  { to: '/admin/buddycom/periods', label: TEXTS.buddycomPeriod.period },
];

/** Buddycom の2つの画面（ログイン情報の登録・閲覧／配布期間の設定）を行き来するタブ。Buddycom のアカウントは Buddycom 側で管理する */
export function BuddycomTabs() {
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const current = TABS.find((t) => t.to === pathname.replace(/\/$/, ''))?.to ?? '/admin/buddycom';
  return (
    <Tabs value={current} onValueChange={(to) => void navigate(to)}>
      <TabsList className="w-full sm:w-fit" aria-label="Buddycom">
        {TABS.map((t) => (
          <TabsTrigger key={t.to} value={t.to} className="h-9 flex-1 sm:flex-none">
            {t.label}
          </TabsTrigger>
        ))}
      </TabsList>
    </Tabs>
  );
}
