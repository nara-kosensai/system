import { ChevronRight } from 'lucide-react';
import { Link, useLoaderData } from 'react-router';
import { Page, PageHeader } from '@/components/Page';
import { TEXTS } from '@/lib/texts';
import { SYSTEM_SETTING_GROUPS, SYSTEM_SETTINGS } from '@/lib/workspaces';

export type AdminSettingsData = { legacy: boolean };

/** システム設定の入口（管理者）。使う頻度の低い設定の画面を、まとまりごとに並べる。旧 users の行がない人には、旧の API だけを使う画面を出さない */
export function AdminSettings() {
  const { legacy } = useLoaderData<AdminSettingsData>();
  return (
    <Page width="mid">
      <PageHeader title={TEXTS.systemSettings.title} intro={TEXTS.systemSettings.intro} />
      <div className="space-y-6">
        {SYSTEM_SETTING_GROUPS.map((g) => {
          const items = SYSTEM_SETTINGS.filter((s) => s.group === g.id && (legacy || s.v1));
          if (items.length === 0) return null;
          return (
            <section key={g.id} className="space-y-2">
              <h2 className="text-sm font-semibold">{g.title}</h2>
              <ul className="bg-card divide-y rounded-lg border">
                {items.map((s) => (
                  <li key={s.to}>
                    <Link
                      to={s.to}
                      className="hover:bg-accent/60 flex min-h-16 items-center gap-3 px-4 py-2 text-sm"
                    >
                      <s.icon className="size-4 shrink-0" aria-hidden />
                      <span className="min-w-0 flex-1">
                        <span className="block font-medium">{s.label}</span>
                        <span className="text-muted-foreground block text-xs">{s.note}</span>
                      </span>
                      <ChevronRight className="text-muted-foreground size-4 shrink-0" aria-hidden />
                    </Link>
                  </li>
                ))}
              </ul>
            </section>
          );
        })}
      </div>
    </Page>
  );
}
