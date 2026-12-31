import { ChevronRight } from 'lucide-react';
import { useState } from 'react';
import { useLoaderData } from 'react-router';
import { Empty, Page, PageHeader, Section } from '@/components/Page';
import type { ThirdPartyLicenses, ThirdPartyPackage } from '@/lib/thirdPartyLicenses';

const SECTIONS: { ecosystem: ThirdPartyPackage['ecosystem']; title: string }[] = [
  { ecosystem: 'npm', title: 'Web app (npm)' },
  { ecosystem: 'go', title: 'Server (Go)' },
];

/** 1件のライブラリ。全文は開いたときだけ描く（DOM を軽くするため） */
function PackageItem({ pkg, texts }: { pkg: ThirdPartyPackage; texts: string[] }) {
  const [open, setOpen] = useState(false);
  const bodies = pkg.text.map((i) => texts[i]).filter((t): t is string => t !== undefined);
  // 配布元は https のときだけ出す
  const source = pkg.url?.startsWith('https://') ? pkg.url : undefined;
  return (
    <details className="group" onToggle={(e) => setOpen(e.currentTarget.open)}>
      <summary className="hover:bg-accent/60 flex min-h-11 cursor-pointer flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2 text-sm">
        <ChevronRight
          className="text-muted-foreground size-4 shrink-0 transition-transform group-open:rotate-90"
          aria-hidden
        />
        <span className="font-medium break-all">{pkg.name}</span>
        <span className="text-muted-foreground break-all">{pkg.version}</span>
        <span className="text-muted-foreground ml-auto break-all">{pkg.license}</span>
      </summary>
      <div className="space-y-3 px-4 pt-1 pb-4 text-sm">
        {source && (
          <p>
            <a
              href={source}
              target="_blank"
              rel="noopener noreferrer"
              className="text-primary break-all underline"
            >
              Source
            </a>
          </p>
        )}
        {open &&
          (bodies.length > 0 ? (
            bodies.map((body, i) => (
              <pre
                key={i}
                className="bg-muted rounded-md p-3 text-xs whitespace-pre-wrap break-words"
              >
                {body}
              </pre>
            ))
          ) : (
            <p className="text-muted-foreground">
              The full license text is not included in the package.
            </p>
          ))}
      </div>
    </details>
  );
}

/** Copyright（設定から開く）。使用しているライブラリとそのライセンスを示す。画面の文字は英語 */
export function SettingsCopyright() {
  const { licenses } = useLoaderData<{ licenses: ThirdPartyLicenses }>();
  return (
    <Page width="mid">
      <div lang="en" className="space-y-4">
        <PageHeader title="Copyright" back={{ to: '/settings', label: 'Settings' }} />
        <p className="text-sm">
          This page lists the open source software in the web app, and the Go distribution used by
          the server. Copyright in each component belongs to its respective holders.
        </p>
        <p className="text-sm">
          None of the software listed on this page is licensed under the GNU Affero General Public
          License (AGPL).
        </p>
        {SECTIONS.map(({ ecosystem, title }) => {
          const items = licenses.packages.filter((p) => p.ecosystem === ecosystem);
          return (
            <Section
              key={ecosystem}
              id={`copyright-${ecosystem}`}
              title={title}
              aside={`${items.length} ${items.length === 1 ? 'package' : 'packages'}`}
            >
              {items.length === 0 ? (
                <Empty>No packages</Empty>
              ) : (
                <ul className="bg-card divide-y rounded-lg border">
                  {items.map((p) => (
                    <li key={`${p.name}@${p.version}`}>
                      <PackageItem pkg={p} texts={licenses.texts} />
                    </li>
                  ))}
                </ul>
              )}
            </Section>
          );
        })}
      </div>
    </Page>
  );
}
