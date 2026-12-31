import { useCallback, useEffect, useState } from 'react';
import { useLoaderData, useLocation, useNavigate, useSearchParams } from 'react-router';
import { DueBadge, InboxAnchor, markInboxRead } from '@/components/InboxAnchor';
import { NoticeDialog } from '@/components/NoticeDialog';
import { Empty, ErrorAlert, Page, PageHeader } from '@/components/Page';
import { Button, Tabs, TabsList, TabsTrigger, cn } from '@kosensai/ui';
import { mdhm } from '@/lib/datetime';
import {
  hasNoticeDetail,
  inboxApi,
  inboxLink,
  refreshInboxCount,
  type InboxItem,
} from '@/lib/inbox';
import { markdownText } from '@/lib/markdownText';
import { useAction } from '@/lib/useAction';
import { useQueryParam } from '@/lib/useQueryParam';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.inbox;

export type InboxData = { items: InboxItem[] };

const KINDS = [
  { value: 'all', label: T.kindsAll, empty: T.kindsAllEmpty },
  { value: 'todo', label: T.kindsTodo, empty: T.kindsTodoEmpty },
  { value: 'notice', label: T.kindsNotice, empty: T.kindsNoticeEmpty },
] as const;

/** 受信箱（SPEC-12）。並びはサーバーの順（期限の近い順、期限切れが上） */
export function Inbox() {
  const { items } = useLoaderData<InboxData>();
  const [kindParam, setKind] = useQueryParam('kind');
  const kind = KINDS.find((k) => k.value === kindParam) ?? KINDS[0];
  // 開いた・既読にした項目は、取り直しを待たずに画面へ反映する
  const [readIds, setReadIds] = useState<ReadonlySet<string>>(new Set());
  const { run, pending, error } = useAction();
  const isRead = (i: InboxItem) => i.read || readIds.has(i.id);
  const markLocal = useCallback(
    (ids: string[]) => setReadIds((cur) => new Set([...cur, ...ids])),
    [],
  );

  // お知らせの全文は ?item=<id> で開く（メールとホームからも、この URL で来る）。種類の絞り込みには関係なく items から探す
  const [params] = useSearchParams();
  const navigate = useNavigate();
  const location = useLocation();
  const itemId = params.get('item');
  const opened = items.find((i) => i.id === itemId && hasNoticeDetail(i));
  const openedId = opened?.id;
  const openedUnread = opened !== undefined && !isRead(opened);
  // 開いたら既読にする（直接この URL で来たときも同じ）
  useEffect(() => {
    if (openedId && openedUnread) {
      markLocal([openedId]);
      void markInboxRead(openedId);
    }
  }, [openedId, openedUnread, markLocal]);

  const openItem = (id: string) => {
    const next = new URLSearchParams(params);
    next.set('item', id);
    void navigate({ pathname: location.pathname, search: `?${next}` }, { state: { notice: true } });
  };
  // 戻るで閉じる（開いた履歴から来たとき）。直接来たときは項目の印だけ外す
  const closeItem = () => {
    if ((location.state as { notice?: boolean } | null)?.notice) {
      void navigate(-1);
      return;
    }
    const next = new URLSearchParams(params);
    next.delete('item');
    const search = next.toString();
    void navigate(
      { pathname: location.pathname, search: search ? `?${search}` : '' },
      { replace: true },
    );
  };

  const shown = items.filter((i) => kind.value === 'all' || i.kind === kind.value);
  const unread = shown.filter((i) => !isRead(i));

  const readAll = () =>
    run(
      async () => {
        const ids = unread.map((i) => i.id);
        const results = await Promise.allSettled(ids.map((id) => inboxApi.read(id)));
        markLocal(ids.filter((_, n) => results[n]!.status === 'fulfilled'));
        void refreshInboxCount(true);
        if (results.some((r) => r.status === 'rejected')) throw new Error(T.markReadFailed);
      },
      { success: T.markedReadToast },
    );

  return (
    <Page width="mid">
      <PageHeader
        title={T.inboxTitle}
        refresh
        actions={
          unread.length > 0 && (
            <Button variant="outline" disabled={pending} onClick={() => void readAll()}>
              {T.markAllRead}
            </Button>
          )
        }
      />
      {error && <ErrorAlert>{error}</ErrorAlert>}
      <Tabs value={kind.value} onValueChange={(v) => setKind(v === 'all' ? null : String(v))}>
        <TabsList className="w-full sm:w-fit" aria-label={T.kindAria}>
          {KINDS.map((k) => (
            <TabsTrigger key={k.value} value={k.value} className="h-9 flex-1 sm:flex-none">
              {k.label}
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>
      {shown.length === 0 ? (
        <Empty>{kind.empty}</Empty>
      ) : (
        <ul className="bg-card divide-y rounded-lg border">
          {shown.map((i) => {
            const link = inboxLink(i.link);
            const read = isRead(i);
            const detail = hasNoticeDetail(i);
            const attachments = i.attachments?.length ?? 0;
            const content = (
              <>
                <span
                  aria-hidden
                  className={cn(
                    'mt-1.5 size-2 shrink-0 rounded-full',
                    read ? 'bg-transparent' : 'bg-primary',
                  )}
                />
                <span className="min-w-0 flex-1 space-y-1">
                  <span className={cn('block text-sm', !read && 'font-bold')}>
                    {!read && <span className="sr-only">{T.unreadLabel} </span>}
                    {i.title}
                  </span>
                  {detail && i.body.trim() !== '' && (
                    <span className="text-muted-foreground line-clamp-2 text-sm break-words">
                      {markdownText(i.body)}
                    </span>
                  )}
                  {!detail && i.body && (
                    <span className="text-muted-foreground block text-sm break-words whitespace-pre-wrap">
                      {i.body}
                    </span>
                  )}
                  <span className="text-muted-foreground flex flex-wrap items-center gap-2 text-xs">
                    {mdhm(i.createdAt)}
                    <DueBadge dueAt={i.dueAt} />
                    {attachments > 0 && <span>{TEXTS.inbox.attachmentCount(attachments)}</span>}
                  </span>
                </span>
              </>
            );
            return (
              <li key={i.id} className="flex items-start">
                {detail ? (
                  <button
                    type="button"
                    onClick={() => openItem(i.id)}
                    className="hover:bg-accent/60 flex min-w-0 flex-1 gap-3 px-3 py-3 text-left"
                  >
                    {content}
                  </button>
                ) : (
                  <InboxAnchor
                    link={link}
                    inboxId={read ? undefined : i.id}
                    onOpen={() => markLocal([i.id])}
                    className="flex min-w-0 flex-1 gap-3 px-3 py-3"
                  >
                    {content}
                  </InboxAnchor>
                )}
                {!link && !read && (
                  <Button
                    variant="ghost"
                    size="sm"
                    className="m-1 shrink-0"
                    onClick={() => {
                      markLocal([i.id]);
                      void markInboxRead(i.id);
                    }}
                  >
                    {TEXTS.inbox.markRead}
                  </Button>
                )}
              </li>
            );
          })}
        </ul>
      )}
      {opened && (
        <NoticeDialog
          notice={{
            title: opened.title,
            body: opened.body,
            link: opened.link,
            at: opened.createdAt,
            attachments: opened.attachments,
          }}
          onClose={closeItem}
        />
      )}
    </Page>
  );
}
