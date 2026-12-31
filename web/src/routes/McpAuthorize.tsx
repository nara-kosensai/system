import { useMemo, useRef, useState } from 'react';
import { useLoaderData, useNavigate, useSearchParams } from 'react-router';
import { Button } from '@kosensai/ui';
import { ErrorAlert, Notice, Page, PageHeader } from '@/components/Page';
import { ProblemError } from '@/lib/auth';
import { appLabelOf, authorizeRequestOf, mcpApi, redirectHostOf } from '@/lib/mcp';
import { TEXTS } from '@/lib/texts';

export type McpAuthorizeData = { name: string };

const T = TEXTS.mcp;

/**
 * AI アプリ（MCP）を KOS につなぐ許可の画面（管理者。SPEC-24 24-FR-11）。
 * 許可を押したときだけ送る。開いただけでは、何も送らない。
 * 送ったあとは、返った戻り先へ移るまで、ボタンを押せないようにする。
 */
export function McpAuthorize() {
  const { name } = useLoaderData<McpAuthorizeData>();
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const req = useMemo(() => authorizeRequestOf(params), [params]);
  const host = req ? redirectHostOf(req.redirectUri) : null;

  const busy = useRef(false);
  const [sending, setSending] = useState(false);
  const [error, setError] = useState('');
  const [restart, setRestart] = useState(false);

  // 押した直後に、もう一度押されても送らない（画面の更新を待たない）
  const allow = async () => {
    if (!req || busy.current) return;
    busy.current = true;
    setSending(true);
    setError('');
    try {
      const { redirectUrl } = await mcpApi.authorize(req);
      // 移るまで押せないままにする（移動の途中の二重送信を防ぐ）
      window.location.assign(redirectUrl);
    } catch (e) {
      busy.current = false;
      setSending(false);
      if (e instanceof ProblemError && e.status === 400 && e.problem === 'invalid-mcp-request') {
        setRestart(true);
      } else {
        setError(T.failed);
      }
    }
  };

  if (!req || host === null || restart) {
    return (
      <Page width="narrow">
        <PageHeader title={T.authorizeTitle} />
        <Notice kind="error">{T.restart}</Notice>
        <Button variant="outline" onClick={() => void navigate('/')}>
          {T.home}
        </Button>
      </Page>
    );
  }

  return (
    <Page width="narrow">
      <PageHeader title={T.authorizeTitle} />
      {error && <ErrorAlert>{error}</ErrorAlert>}
      <div className="bg-card space-y-4 rounded-lg border p-4 text-sm">
        <dl className="grid gap-3">
          <div>
            <dt className="text-muted-foreground text-xs">{T.target}</dt>
            <dd className="font-medium break-all">{appLabelOf(host)}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground text-xs">{T.canDo}</dt>
            <dd>{T.canDoBody}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground text-xs">{T.signedInAs}</dt>
            <dd>{name}</dd>
          </div>
        </dl>
        <Notice kind="warning">
          <p>{T.privacy}</p>
          <p>{T.notYours}</p>
        </Notice>
        <p className="text-muted-foreground">{T.revokeHint}</p>
        <div className="flex flex-col gap-2 sm:flex-row sm:justify-end">
          <Button variant="outline" disabled={sending} onClick={() => void navigate('/')}>
            {T.deny}
          </Button>
          <Button disabled={sending} onClick={() => void allow()}>
            {T.allow}
          </Button>
        </div>
      </div>
    </Page>
  );
}
