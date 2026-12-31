import { PersonAvatar } from '@/components/PersonAvatar';
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useLoaderData } from 'react-router';
import {
  auditApi,
  auditEventsApi,
  type AdminUser,
  type AuditRow,
  type Department,
  type GoAuditAnchor,
  type GoAuditEvent,
  type GoAuditPage,
  type Post,
  type Slot,
} from '../api';
import { ACTION } from '../lib/auditLabels';
import { diffRows, summaryRows } from '../lib/auditDiff';
import { targetLabel } from '../lib/auditTarget';
import { FilterBar } from '@/components/FilterBar';
import { Empty, ErrorAlert, Page, PageHeader } from '@/components/Page';
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@kosensai/ui';
import { fmtDateTime } from '@/lib/datetime';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.adminAudit;

export type AdminAuditData = {
  events: GoAuditPage;
  anchors: GoAuditAnchor[];
  rows: AuditRow[];
  users: AdminUser[];
  departments: Department[];
  posts: Post[];
  slots: Slot[];
};

type View = 'new' | 'check' | 'old';
const VIEWS: [View, string][] = [
  ['new', T.viewNew],
  ['check', T.viewTamper],
  ['old', T.viewOld],
];

// 過去の記録（旧サーバー）の操作の種類（先頭一致で絞り込む）
const KINDS: [string, string][] = [
  ['user.', TEXTS.common.backUsers],
  ['department.', T.kindDepartment],
  ['slot.', T.kindSlot],
  ['post.', T.kindPost],
  ['availability.', T.kindAvailability],
  ['settings.', T.kindSettings],
  ['assign.', T.kindAssignPublish],
];
const PAGE = 50;

/** 変わった項目の1つ */
type Change = { key: string; label: string; value: ReactNode };

/** 一覧の1行。新しい記録も過去の記録も、この形で表示する */
type Item = {
  key: string;
  at: string;
  actor: string;
  /** 操作者の人の ID（アイコン用。システムと旧い記録にはない） */
  actorPersonId?: string;
  action: string;
  target: string;
  note?: string;
  changes: Change[];
};

const RESULT_NOTE: Record<GoAuditEvent['result'], string | undefined> = {
  success: undefined,
  denied: T.resultNoteDenied,
  error: T.resultNoteError,
};

function legacyChanges(row: AuditRow): Change[] {
  return diffRows(row.before, row.after).map((r) => ({
    key: r.key,
    label: r.label,
    value: (
      <>
        {r.before !== null && <span className="text-text-assertive line-through">{r.before}</span>}
        {r.before !== null && r.after !== null && ' → '}
        {r.after !== null && <span className="text-text-success">{r.after}</span>}
      </>
    ),
  }));
}

/** 変更内容。一覧の行の高さや列の幅が変わらないよう、ダイアログで表示する */
function Changes({ i }: { i: Item }) {
  if (i.changes.length === 0)
    return <span className="text-muted-foreground text-xs">{T.noChanges}</span>;
  return (
    <Dialog>
      <DialogTrigger
        render={
          <Button
            variant="outline"
            size="sm"
            aria-label={T.changesDialogTitle(i.action, i.changes.length)}
          />
        }
      >
        {T.changeCount(i.changes.length)}
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{i.action}</DialogTitle>
          <DialogDescription className="break-words">
            {T.changesDialogDescription(fmtDateTime(i.at), i.actor, i.target)}
          </DialogDescription>
        </DialogHeader>
        <dl className="divide-y text-sm">
          {i.changes.map((c) => (
            <div key={c.key} className="py-2">
              <dt className="text-muted-foreground text-xs">{c.label}</dt>
              <dd className="whitespace-pre-wrap [overflow-wrap:anywhere]">{c.value}</dd>
            </div>
          ))}
        </dl>
      </DialogContent>
    </Dialog>
  );
}

/** 操作者。人の ID がある操作だけ、アイコンを添える（システムと旧い記録は名前だけ） */
function Actor({ i }: { i: Item }) {
  if (!i.actorPersonId) return <span className="truncate">{i.actor}</span>;
  return (
    <span className="flex min-w-0 items-center gap-2">
      <PersonAvatar personId={i.actorPersonId} name={i.actor} className="size-6" />
      <span className="truncate">{i.actor}</span>
    </span>
  );
}

/** スマホは1件を2行にまとめ、広い画面は表にする */
function AuditList({ items }: { items: Item[] }) {
  if (items.length === 0) return <Empty>{TEXTS.common.noMatch}</Empty>;
  return (
    <>
      <ul className="bg-card divide-y rounded-lg border sm:hidden">
        {items.map((i) => (
          <li key={i.key} className="space-y-0.5 px-3 py-2 text-sm">
            <p className="text-muted-foreground flex justify-between gap-2 text-xs">
              <span>{fmtDateTime(i.at)}</span>
              <Actor i={i} />
            </p>
            <p>
              <span className="font-medium">{i.action}</span>
              {i.note && <span className="ml-2 text-xs text-text-assertive">{i.note}</span>}
              <span className="text-muted-foreground ml-2">{i.target}</span>
            </p>
            <Changes i={i} />
          </li>
        ))}
      </ul>
      <div className="bg-card hidden overflow-x-auto rounded-lg border sm:block">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{T.colDateTime}</TableHead>
              <TableHead>{T.colActor}</TableHead>
              <TableHead>{T.colAction}</TableHead>
              <TableHead>{T.colTarget}</TableHead>
              <TableHead>{T.colChanges}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {items.map((i) => (
              <TableRow key={i.key}>
                <TableCell className="whitespace-nowrap">{fmtDateTime(i.at)}</TableCell>
                <TableCell>
                  <Actor i={i} />
                </TableCell>
                <TableCell>
                  {i.action}
                  {i.note && <span className="ml-2 text-xs text-text-assertive">{i.note}</span>}
                </TableCell>
                <TableCell className="text-muted-foreground whitespace-normal">
                  {i.target}
                </TableCell>
                <TableCell className="whitespace-nowrap">
                  <Changes i={i} />
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </>
  );
}

/** 「さらに読み込む」つきの一覧 */
function MoreButton({ pending, onClick }: { pending: boolean; onClick: () => void }) {
  return (
    <Button variant="outline" disabled={pending} onClick={onClick}>
      {pending ? T.loadingMore : T.loadMore}
    </Button>
  );
}

function NewEvents({ first }: { first: GoAuditPage }) {
  const [items, setItems] = useState(first.items);
  const [next, setNext] = useState(first.nextBefore);
  const [kind, setKind] = useState('all');
  const { run, pending, error } = useAction();
  const firstRender = useRef(true);

  // 絞り込み条件が変わったら、先頭から取得し直す
  useEffect(() => {
    if (firstRender.current) {
      firstRender.current = false;
      return;
    }
    void run(() => auditEventsApi.list({ action: kind === 'all' ? undefined : kind }), {
      onSuccess: (p) => {
        setItems(p.items);
        setNext(p.nextBefore);
      },
    });
    // kind の変化だけを見る
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [kind]);

  const more = () =>
    run(() => auditEventsApi.list({ before: next, action: kind === 'all' ? undefined : kind }), {
      onSuccess: (p) => {
        setItems([...items, ...p.items]);
        setNext(p.nextBefore);
      },
    });

  const rows: Item[] = items.map((e) => ({
    key: String(e.seq),
    at: e.at,
    actorPersonId: e.actorPersonId,
    actor: e.actorPersonId ? (e.actorName ?? T.deletedActor) : T.systemActor,
    action: ACTION[e.action] ?? e.action,
    target: e.resourceKind ? `${e.resourceKind} ${e.resourceId ?? ''}`.trim() : '—',
    note: [RESULT_NOTE[e.result], e.reason].filter(Boolean).join(' ') || undefined,
    changes: summaryRows(e.changes),
  }));

  return (
    <>
      <p className="text-muted-foreground mb-3 text-sm">{T.newEventsNote}</p>
      <FilterBar>
        <Select value={kind} onValueChange={(v) => v !== null && setKind(v)}>
          <SelectTrigger className="w-full sm:w-44" aria-label={T.actionTypeFilter}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{T.allActions}</SelectItem>
            {KINDS.map(([k, label]) => (
              <SelectItem key={k} value={k}>
                {label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </FilterBar>
      <AuditList items={rows} />
      {error && <ErrorAlert>{error}</ErrorAlert>}
      {next !== undefined && <MoreButton pending={pending} onClick={() => void more()} />}
    </>
  );
}

function AnchorList({ anchors }: { anchors: GoAuditAnchor[] }) {
  return (
    <>
      <p className="text-muted-foreground mb-3 text-sm">{T.anchorCheckNote}</p>
      {anchors.length === 0 ? (
        <Empty>{T.noAnchorChecks}</Empty>
      ) : (
        <div className="bg-card overflow-x-auto rounded-lg border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{TEXTS.common.date}</TableHead>
                <TableHead>{T.colResult}</TableHead>
                <TableHead>{T.colLastRecord}</TableHead>
                <TableHead>{T.colCheckedAt}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {anchors.map((a) => (
                <TableRow key={a.day}>
                  <TableCell className="whitespace-nowrap">{a.day}</TableCell>
                  <TableCell
                    className={a.ok ? 'text-text-success' : 'font-medium text-text-assertive'}
                  >
                    {a.ok ? T.resultOk : T.resultMismatch}
                  </TableCell>
                  <TableCell>{a.lastSeq}</TableCell>
                  <TableCell className="whitespace-nowrap">{fmtDateTime(a.verifiedAt)}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
    </>
  );
}

function OldEvents({
  first,
  names,
}: {
  first: AuditRow[];
  names: {
    users: Map<number, string>;
    departments: Map<number, string>;
    posts: Map<number, { name: string; departmentId: number }>;
    slots: Map<number, Slot>;
  };
}) {
  const [rows, setRows] = useState(first);
  const [done, setDone] = useState(first.length < PAGE);
  const [kind, setKind] = useState('all');
  const { run, pending, error } = useAction();
  const firstRender = useRef(true);

  const query = () => ({ action: kind === 'all' ? undefined : kind });

  // 絞り込み条件が変わったら、先頭から取得し直す
  useEffect(() => {
    if (firstRender.current) {
      firstRender.current = false;
      return;
    }
    void run(() => auditApi.list(query()), {
      onSuccess: (r) => {
        setRows(r);
        setDone(r.length < PAGE);
      },
    });
    // query() は kind から作るため、kind の変化だけを見る
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [kind]);

  const more = () =>
    run(() => auditApi.list({ ...query(), before: rows[rows.length - 1]?.id }), {
      onSuccess: (next) => {
        setRows([...rows, ...next]);
        setDone(next.length < PAGE);
      },
    });

  const items: Item[] = rows.map((r) => ({
    key: String(r.id),
    at: r.createdAt,
    actor: r.actorName ?? T.deletedActor,
    action: ACTION[r.action] ?? r.action,
    target: targetLabel(r.target, names),
    changes: legacyChanges(r),
  }));

  return (
    <>
      <p className="text-muted-foreground mb-3 text-sm">{T.oldEventsNote}</p>
      <FilterBar>
        <Select value={kind} onValueChange={(v) => v !== null && setKind(v)}>
          <SelectTrigger className="w-full sm:w-44" aria-label={T.actionTypeFilter}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{T.allActions}</SelectItem>
            {KINDS.map(([k, label]) => (
              <SelectItem key={k} value={k}>
                {label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </FilterBar>
      <AuditList items={items} />
      {error && <ErrorAlert>{error}</ErrorAlert>}
      {!done && <MoreButton pending={pending} onClick={() => void more()} />}
    </>
  );
}

export function AdminAudit() {
  const { events, anchors, rows, users, departments, posts, slots } =
    useLoaderData<AdminAuditData>();
  const names = useMemo(
    () => ({
      users: new Map(users.map((u) => [u.id, u.name])),
      departments: new Map(departments.map((d) => [d.id, d.name])),
      posts: new Map(posts.map((p) => [p.id, { name: p.name, departmentId: p.departmentId }])),
      slots: new Map(slots.map((x) => [x.id, x])),
    }),
    [users, departments, posts, slots],
  );
  const [view, setView] = useState<View>('new');

  return (
    <Page wide>
      <PageHeader title={T.auditTitle} intro={T.auditIntro} />
      <div className="mb-3 flex flex-wrap gap-2" role="group" aria-label={T.viewFilterLabel}>
        {VIEWS.map(([v, label]) => (
          <Button
            key={v}
            variant={view === v ? 'default' : 'outline'}
            aria-pressed={view === v}
            onClick={() => setView(v)}
          >
            {label}
          </Button>
        ))}
      </div>
      {view === 'new' && <NewEvents first={events} />}
      {view === 'check' && <AnchorList anchors={anchors} />}
      {view === 'old' && <OldEvents first={rows} names={names} />}
    </Page>
  );
}
