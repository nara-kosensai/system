import { Page, PageHeader } from '@/components/Page';
import { TEXTS } from '@/lib/texts';
import { Link } from 'react-router';
import { ChevronRight, Copyright, Download, History, UserX } from 'lucide-react';

const T = TEXTS.settings;
const ROW = 'hover:bg-accent/60 flex min-h-14 items-center gap-3 px-4 text-sm';

/** アカウントとデータ（自分のデータ・最近の操作・退会・Copyright）。設定の「アカウントとデータ」から入る */
export function SettingsAccount() {
  return (
    <Page width="mid">
      <PageHeader title={T.accountTitle} back={{ to: '/settings', label: TEXTS.settingsData.dataBackToSettings }} />
      <ul className="bg-card divide-y rounded-lg border">
        <li>
          <Link to="/settings/data" className={ROW}>
            <Download className="size-4" aria-hidden />
            <span className="flex-1">{T.myDataLink}</span>
            <ChevronRight className="text-muted-foreground size-4" aria-hidden />
          </Link>
        </li>
        <li>
          <Link to="/settings/activity" className={ROW}>
            <History className="size-4" aria-hidden />
            <span className="flex-1">{T.recentActivityLink}</span>
            <ChevronRight className="text-muted-foreground size-4" aria-hidden />
          </Link>
        </li>
        <li>
          <Link to="/settings/copyright" className={ROW}>
            <Copyright className="size-4" aria-hidden />
            <span className="flex-1">Copyright</span>
            <ChevronRight className="text-muted-foreground size-4" aria-hidden />
          </Link>
        </li>
        <li>
          <Link to="/settings/withdraw" className={ROW}>
            <UserX className="size-4" aria-hidden />
            <span className="flex-1">{T.withdrawLink}</span>
            <ChevronRight className="text-muted-foreground size-4" aria-hidden />
          </Link>
        </li>
      </ul>
    </Page>
  );
}
