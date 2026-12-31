import { ChevronRight } from 'lucide-react';
import { Link } from 'react-router';
import { Page, PageHeader } from '@/components/Page';
import { TEXTS } from '@/lib/texts';
import { YEAR_SETUP_GROUPS } from '@/lib/workspaces';

/** 年度の準備（管理者）。年に一度の作業を一か所に集める（使用頻度の見直し・Figma 10） */
export function AdminYearSetup() {
  return (
    <Page width="mid">
      <PageHeader title={TEXTS.yearSetup.title} intro={TEXTS.yearSetup.intro} />
      <div className="grid gap-6 md:grid-cols-2">
        {YEAR_SETUP_GROUPS.map((g) => (
          <section key={g.title} className="space-y-2">
            <h2 className="text-sm font-semibold">{g.title}</h2>
            <ul className="bg-card divide-y rounded-lg border">
              {g.items.map((s) => (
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
        ))}
      </div>
    </Page>
  );
}
