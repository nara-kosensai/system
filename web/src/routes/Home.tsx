import { CalendarDays, ChevronRight, Map as MapIcon, Timer } from 'lucide-react';
import { Link, useLoaderData } from 'react-router';
import type { AvailabilityData, Me, MyBuddycom, MyProfile, MyShift } from '../api';
import { BuddycomCard } from '@/components/BuddycomCard';
import { DueBadge, InboxAnchor } from '@/components/InboxAnchor';
import { OrgRow } from '@/components/OrgRow';
import { PostLink } from '@/components/PostLink';
import { Empty, Page, PageHeader, Section } from '@/components/Page';
import { Badge, Button } from '@kosensai/ui';
import { hm, mdhm } from '@/lib/datetime';
import { hasNoticeDetail, inboxLink, type InboxItem } from '@/lib/inbox';
import { markdownText } from '@/lib/markdownText';
import { takenKinds, type MyParticipation, type ParticipationKind } from '@/lib/orgs';
import { buildTodos } from '@/lib/todos';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.home;

/** お知らせの全文（本文か添付がある）は /inbox?item=<id> で開く。ほかは今のまま */
const noticeLink = (n: InboxItem) =>
  hasNoticeDetail(n)
    ? { href: `/inbox?item=${encodeURIComponent(n.id)}`, kind: 'app' as const }
    : (inboxLink(n.link) ?? { href: '/inbox?kind=notice', kind: 'app' as const });
/** 一行の要約。全文のお知らせは Markdown の記号を外す */
const noticeText = (n: InboxItem) => (hasNoticeDetail(n) ? markdownText(n.body) : n.body);

export type HomeData = {
  me: Me;
  /** 利用者の登録だけの人（10-FR-58）。ホームは受信箱・設定と、Buddycom のカードだけ */
  rosterOnly: boolean;
  /** 旧 users の行がない人は null（スタッフの画面は使えない） */
  availability: AvailabilityData | null;
  shifts: MyShift[];
  buddycom: MyBuddycom | null;
  profile: MyProfile | null;
  /** 受信箱（使えないときは空） */
  inbox: InboxItem[];
  /** マップに印がある持ち場の id */
  markedPosts: number[];
  /** 自分の団体（参加）。今の年度のものをホームに出す */
  participations: MyParticipation[];
};

const ALL_KINDS: ParticipationKind[] = ['exhibit', 'shop', 'stage'];
const SOON_MS = 2 * 60 * 60 * 1000;
const LIST = 'bg-card divide-y rounded-lg border';

function ShiftLine({ s, markedPosts }: { s: MyShift; markedPosts: number[] }) {
  return (
    <div className="flex min-h-12 items-center justify-between gap-3 px-3 py-2 text-sm">
      <span className="shrink-0 font-medium tabular-nums">
        {mdhm(s.startsAt)}–{hm(s.endsAt)}
      </span>
      <span className="text-right">
        {s.department}
        <span className="text-muted-foreground ml-1 text-xs">
          <PostLink postId={s.postId} name={s.post} markedPosts={markedPosts} />
        </span>
      </span>
    </div>
  );
}

/** 招待コードの入力と、団体の作成の入口。createable が偽なら、団体の作成は出さない（今年度は全区分に入っている） */
function JoinCodeLink({ createable }: { createable: boolean }) {
  return (
    <span className="flex flex-wrap gap-x-4 gap-y-2">
      <Link to="/join/code" className="text-primary underline">
        {TEXTS.join.enter}
      </Link>
      {createable && (
        <Link to="/orgs/new" className="text-primary underline">
          {TEXTS.orgCreate.link}
        </Link>
      )}
    </span>
  );
}

/**
 * ログイン後の最初の画面。いまのシフト → やること（全部のワークスペースの分）→ このあとのシフトの順に並べる。
 * 当てはまらないものは出さない。
 */
export function Home() {
  const data = useLoaderData<HomeData>();
  if (data.rosterOnly) return <RosterHome data={data} />;
  return <FullHome data={data} />;
}

/** 利用者の登録だけの人のホーム（10-FR-58）。受信箱（やること・お知らせ）と、Buddycom のカードだけ */
function RosterHome({ data }: { data: HomeData }) {
  const { me, inbox, buddycom } = data;
  const todos = buildTodos({ availability: null, buddycom: null, inbox });
  const notices = inbox.filter((i) => i.kind === 'notice' && !i.read).slice(0, 3);
  return (
    <Page width="wide">
      <PageHeader title={T.greetingWithName(me.name)} />
      <div className="grid grid-cols-[minmax(0,1fr)] gap-6 pt-2 lg:grid-cols-[minmax(0,1fr)_22rem] lg:items-start">
        <div className="space-y-6">
          <Section
            id="home-todos"
            title={T.todosTitle}
            aside={todos.length > 0 && T.todoCount(todos.length)}
          >
            {todos.length === 0 ? (
              <Empty>{T.noTodos}</Empty>
            ) : (
              <ul className={LIST}>
                {todos.map((t) => (
                  <li key={t.key}>
                    <InboxAnchor
                      link={t.link}
                      inboxId={t.inboxId}
                      className="flex min-h-14 items-center gap-3 px-3 py-2"
                    >
                      <span className="min-w-0 flex-1">
                        <span className="block text-sm font-medium">{t.title}</span>
                      </span>
                      <DueBadge dueAt={t.dueAt} />
                    </InboxAnchor>
                  </li>
                ))}
              </ul>
            )}
          </Section>
        </div>
        <div className="space-y-6">
          {notices.length > 0 && (
            <Section id="home-notices" title={T.homeAnnouncementsTitle}>
              <ul className={LIST}>
                {notices.map((n) => (
                  <li key={n.id}>
                    <InboxAnchor
                      link={noticeLink(n)}
                      inboxId={!hasNoticeDetail(n) && inboxLink(n.link) ? n.id : undefined}
                      className="block min-h-14 px-3 py-2"
                    >
                      <span className="block text-sm font-medium">{n.title}</span>
                      <span className="text-muted-foreground block truncate text-xs">
                        {noticeText(n)}
                      </span>
                    </InboxAnchor>
                  </li>
                ))}
              </ul>
            </Section>
          )}
          <p className="text-sm">
            <JoinCodeLink createable />
          </p>
          <Section id="home-buddycom" title="Buddycom">
            {buddycom ? <BuddycomCard data={buddycom} /> : <Empty>{TEXTS.buddycomCard.none}</Empty>}
          </Section>
        </div>
      </div>
    </Page>
  );
}

function FullHome({ data }: { data: HomeData }) {
  const { me, availability, shifts, buddycom, profile, inbox, markedPosts, participations } = data;
  // 旧 users の行がない人には、シフトの画面は出さない（使えないため）
  const legacy = me.legacy !== false;
  const now = Date.now();
  const upcoming = shifts.filter((s) => new Date(s.endsAt).getTime() > now);
  // 開始の2時間前から終了までのシフト（いまのシフト、または間近の次のシフト）
  const current = upcoming.find((s) => new Date(s.startsAt).getTime() - now <= SOON_MS) ?? null;
  const isNow = current !== null && new Date(current.startsAt).getTime() <= now;
  const later = upcoming.filter((s) => s !== current).slice(0, 3);
  const todos = buildTodos({ availability, buddycom, inbox });
  const notices = inbox.filter((i) => i.kind === 'notice' && !i.read).slice(0, 3);

  // 当日によく使う画面は、ここから1回で開ける（20-FR-13）
  const shortcuts = legacy
    ? [
        { to: '/staff/shifts/mine', label: T.myShiftShortcut, icon: CalendarDays },
        { to: '/staff/map', label: T.mapShortcut, icon: MapIcon },
        ...(me.isAdmin ? [{ to: '/admin/event-day', label: T.lateProjectsShortcut, icon: Timer }] : []),
      ]
    : [];
  const orgs = participations.filter((p) => p.isCurrent).slice(0, 5);
  // 今年度の全区分に入っている人には、団体の作成を出さない（10-FR-79）
  const canCreate = ALL_KINDS.some((k) => !takenKinds(participations).includes(k));

  return (
    <Page width="wide">
      <PageHeader
        title={T.greetingWithName(me.name)}
        badges={me.isAdmin && <Badge variant="secondary">{T.adminBadge}</Badge>}
      />

      {shortcuts.length > 0 && (
        <nav aria-label={T.frequentScreensLabel} className="flex gap-2">
          {shortcuts.map((s) => (
            <Button
              key={s.to}
              asChild
              variant="outline"
              className="h-14 min-w-0 flex-1 flex-col gap-1 rounded-lg px-1 text-xs sm:h-9 sm:flex-none sm:flex-row sm:gap-2 sm:rounded-full sm:px-4 sm:text-sm"
            >
              <Link to={s.to}>
                <s.icon aria-hidden />
                {s.label}
              </Link>
            </Button>
          ))}
        </nav>
      )}

      <div className="grid grid-cols-[minmax(0,1fr)] gap-6 pt-2 lg:grid-cols-[minmax(0,1fr)_22rem] lg:items-start">
        <div className="space-y-6">
          <Section
            id="home-todos"
            title={T.todosTitle}
            aside={todos.length > 0 && T.todoCount(todos.length)}
          >
            {todos.length === 0 ? (
              <Empty>{T.noTodos}</Empty>
            ) : (
              <ul className={LIST}>
                {todos.map((t) => (
                  <li key={t.key}>
                    <InboxAnchor
                      link={t.link}
                      inboxId={t.inboxId}
                      className="flex min-h-14 items-center gap-3 px-3 py-2"
                    >
                      <span className="min-w-0 flex-1">
                        <span className="block text-sm font-medium">{t.title}</span>
                        {(t.workspace || t.detail) && (
                          <span className="text-muted-foreground block truncate text-xs">
                            {[t.workspace, t.detail].filter(Boolean).join(T.inboxItemSeparator)}
                          </span>
                        )}
                      </span>
                      <DueBadge dueAt={t.dueAt} />
                      {t.link && (
                        <ChevronRight
                          className="text-muted-foreground size-4 shrink-0"
                          aria-hidden
                        />
                      )}
                    </InboxAnchor>
                  </li>
                ))}
              </ul>
            )}
          </Section>

          {legacy && current && (
            <Section
              id="home-now"
              title={isNow ? T.currentShiftTitle : TEXTS.common.nextShift}
              aside={isNow && <Badge>{T.onDutyBadge}</Badge>}
            >
              <div className="bg-card border-primary/50 rounded-lg border">
                <ShiftLine s={current} markedPosts={markedPosts} />
              </div>
            </Section>
          )}


          {legacy && (
            <Section
              id="home-shifts"
              title={current ? TEXTS.home.upcomingShift : TEXTS.common.nextShift}
              aside={
                shifts.length > 0 && (
                  <Link to="/staff/shifts/mine" className="text-primary underline">
                    {T.viewAllLink}
                  </Link>
                )
              }
            >
              {later.length === 0 ? (
                <Empty>{shifts.length === 0 ? T.notPublishedYet : T.noUpcomingShifts}</Empty>
              ) : (
                <ul className={LIST}>
                  {later.map((s) => (
                    <li key={s.slotId}>
                      <ShiftLine s={s} markedPosts={markedPosts} />
                    </li>
                  ))}
                </ul>
              )}
            </Section>
          )}
        </div>

        <div className="space-y-6">
          {orgs.length > 0 && (
            <Section
              id="home-orgs"
              title={TEXTS.common.backOrgs}
              aside={
                <span className="flex gap-3">
                  <JoinCodeLink createable={canCreate} />
                  <Link to="/orgs" className="text-primary underline">
                    {T.viewAllLink}
                  </Link>
                </span>
              }
            >
              <ul className={LIST}>
                {orgs.map((p) => (
                  <OrgRow key={p.id} p={p} />
                ))}
              </ul>
            </Section>
          )}

          {/* 団体にまだ入っていない人は、代表者から受け取った招待コードで入る */}
          {orgs.length === 0 && !me.isAdmin && (
            <p className="text-sm">
              <JoinCodeLink createable={canCreate} />
            </p>
          )}

          {notices.length > 0 && (
            <Section
              id="home-notices"
              title={T.homeAnnouncementsTitle}
              aside={
                <Link to="/inbox?kind=notice" className="text-primary underline">
                  {T.viewAllLink}
                </Link>
              }
            >
              <ul className={LIST}>
                {notices.map((n) => (
                  <li key={n.id}>
                    <InboxAnchor
                      link={noticeLink(n)}
                      inboxId={!hasNoticeDetail(n) && inboxLink(n.link) ? n.id : undefined}
                      className="block min-h-14 px-3 py-2"
                    >
                      <span className="block text-sm font-medium">{n.title}</span>
                      <span className="text-muted-foreground block truncate text-xs">
                        {noticeText(n)}
                      </span>
                    </InboxAnchor>
                  </li>
                ))}
              </ul>
            </Section>
          )}

          {profile && profile.roles.length > 0 && (
            <Section id="home-roles" title={T.affiliationTitle}>
              <ul className={LIST}>
                {profile.roles.map((r) => (
                  <li
                    key={`${r.department}/${r.unit ?? ''}`}
                    className="flex min-h-12 flex-wrap items-center gap-x-2 px-3 py-2 text-sm"
                  >
                    <span className="font-medium">{r.department}</span>
                    {r.unit && <span className="text-muted-foreground">{r.unit}</span>}
                    {r.kind === 'manager' && <Badge variant="outline">{T.officerRoleBadge}</Badge>}
                    {r.position && <Badge variant="secondary">{r.position}</Badge>}
                  </li>
                ))}
              </ul>
            </Section>
          )}
        </div>
      </div>
    </Page>
  );
}
