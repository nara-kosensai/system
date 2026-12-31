import { Copy } from 'lucide-react';
import { useLoaderData, useRevalidator } from 'react-router';
import { Button, Input, toast } from '@kosensai/ui';
import { useConfirm } from '@/components/ConfirmDialog';
import { Empty, ErrorAlert, Notice, Page, PageHeader, Section } from '@/components/Page';
import { fmtDateTime } from '@/lib/datetime';
import { mcpApi, type McpConnection, type McpConnections } from '@/lib/mcp';
import { TEXTS } from '@/lib/texts';
import { useAction } from '@/lib/useAction';

const T = TEXTS.mcp;

/**
 * AI アプリ（MCP）との連携の管理（管理者。SPEC-24 24-FR-20）。
 * KOS の URL と、つなぎ方を出す。自分の接続の一覧を見て、取り消せる。
 */
export function AdminAi() {
  const { serverUrl, items } = useLoaderData<McpConnections>();
  const { revalidate } = useRevalidator();
  const confirm = useConfirm();
  const { run, pending, error } = useAction();

  const copyUrl = async () => {
    try {
      await navigator.clipboard.writeText(serverUrl);
      toast.success(T.urlCopied);
    } catch {
      toast.error(T.urlCopyFailed);
    }
  };

  const revoke = async (c: McpConnection) => {
    const ok = await confirm({
      title: T.revokeTitle(c.app),
      description: T.revokeDescription,
      confirmLabel: T.revoke,
      destructive: true,
    });
    if (!ok) return;
    void run(() => mcpApi.revoke(c.id), {
      success: T.revoked,
      onSuccess: () => void revalidate(),
    });
  };

  return (
    <Page width="mid">
      <PageHeader
        title={T.adminTitle}
        intro={T.adminIntro}
        refresh
        back={{ to: '/admin/settings', label: TEXTS.systemSettings.title }}
      />
      {error && <ErrorAlert>{error}</ErrorAlert>}

      <Section title={T.urlLabel} id="mcp-url">
        <p className="text-muted-foreground text-sm">{T.urlHint}</p>
        <div className="flex gap-2">
          <Input
            readOnly
            value={serverUrl}
            aria-label={T.urlLabel}
            onFocus={(e) => e.currentTarget.select()}
            className="font-mono text-sm"
          />
          <Button variant="outline" onClick={() => void copyUrl()}>
            <Copy aria-hidden />
            {T.copyUrl}
          </Button>
        </div>
      </Section>

      <Section title={T.howTo} id="mcp-howto">
        <div className="space-y-2 text-sm">
          <h3 className="font-medium">{T.claudeTitle}</h3>
          <ol className="list-decimal space-y-1 pl-5">
            {T.claudeSteps.map((s) => (
              <li key={s}>{s}</li>
            ))}
          </ol>
        </div>
        <div className="space-y-2 text-sm">
          <h3 className="font-medium">{T.claudeCodeTitle}</h3>
          <pre className="bg-muted overflow-x-auto rounded-md p-3 font-mono text-xs">
            {`claude mcp add --transport http kos ${serverUrl}`}
          </pre>
          <p>{T.claudeCodeStep}</p>
        </div>
      </Section>

      <Section
        title={T.connections}
        id="mcp-connections"
        aside={TEXTS.adminAi.countItems(items.length)}
      >
        {items.length === 0 ? (
          <Empty>{T.empty}</Empty>
        ) : (
          <ul className="bg-card divide-y rounded-lg border">
            {items.map((c) => (
              <li key={c.id} className="flex flex-wrap items-center gap-3 px-4 py-3 text-sm">
                <div className="min-w-0 flex-1 space-y-1">
                  <p className="font-medium break-all">{c.app}</p>
                  <dl className="grid gap-x-4 gap-y-1 sm:grid-cols-[auto_1fr]">
                    <dt className="text-muted-foreground">{T.connectedAt}</dt>
                    <dd className="tabular-nums">{fmtDateTime(c.createdAt)}</dd>
                    <dt className="text-muted-foreground">{T.lastUsedAt}</dt>
                    <dd className="tabular-nums">{fmtDateTime(c.lastUsedAt, T.neverUsed)}</dd>
                    <dt className="text-muted-foreground">{T.expiresAt}</dt>
                    <dd className="tabular-nums">{fmtDateTime(c.expiresAt)}</dd>
                  </dl>
                </div>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={pending}
                  onClick={() => void revoke(c)}
                  aria-label={TEXTS.adminAi.connectionRevokeLabel(c.app, T.revoke)}
                >
                  {T.revoke}
                </Button>
              </li>
            ))}
          </ul>
        )}
      </Section>

      <Notice kind="warning">{T.privacyNote}</Notice>
    </Page>
  );
}
