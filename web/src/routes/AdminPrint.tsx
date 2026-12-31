import { useMemo, useState, type ReactNode } from 'react';
import { useLoaderData } from 'react-router';
import type { AdminUser, AssignData, Department, Post, Slot } from '../api';
import { csvCell } from '../lib/csv';
import { downloadText } from '../lib/ics';
import { Notice, Page, PageHeader } from '@/components/Page';
import { FilterBar } from '@/components/FilterBar';
import {
  Button,
  Checkbox,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Tabs,
  TabsList,
  TabsTrigger,
} from '@kosensai/ui';
import { dateKey, hm, hoursLabel, md, mdhm, minutesBetween } from '@/lib/datetime';
import { publicationChanges, publishedSlots } from '@/lib/publication';
import { useQueryParam } from '@/lib/useQueryParam';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.adminPrint;

export type AdminPrintData = {
  departments: Department[];
  posts: Post[];
  slots: Slot[];
  users: AdminUser[];
  assign: AssignData;
};

type Mode = 'dept' | 'person' | 'all';
const cell = 'border border-foreground/60 px-2 py-1 align-top';
const range = (s: { startsAt: string; endsAt: string }) => `${hm(s.startsAt)}–${hm(s.endsAt)}`;
const q = csvCell;

/**
 * 画面では表だけを横にスクロールする（はみ出すとページ全体の幅が広がり、スマホの下部タブが画面の外へずれる）。
 * 印刷では切れないように枠を外す。
 */
function PrintTable({ children }: { children: ReactNode }) {
  return (
    <div className="overflow-x-auto print:overflow-visible">
      <table className="w-full border-collapse text-sm">{children}</table>
    </div>
  );
}

export function AdminPrint() {
  const { departments, posts, slots: draftSlots, users, assign } = useLoaderData<AdminPrintData>();
  const [modeParam, setMode] = useQueryParam('mode');
  const [deptParam, setDept] = useQueryParam('dept');
  const [dayParam, setDay] = useQueryParam('day');
  const [includeDraft, setIncludeDraft] = useState(false);
  const [onePerPage, setOnePerPage] = useState(false);
  const [printedAt] = useState(() => new Date());
  const mode: Mode = modeParam === 'person' || modeParam === 'all' ? modeParam : 'dept';

  const nameOf = useMemo(() => new Map(users.map((u) => [u.id, u.name])), [users]);
  // 公開済みだけを出すときは、本人に見せている公開版（公開した時点の時間と持ち場）で印刷する
  const shown: { userId: number; slotId: number }[] = includeDraft
    ? assign.assignments
    : assign.published;
  const slots = includeDraft ? draftSlots : publishedSlots(draftSlots, assign.published);
  const hasDraft = publicationChanges(assign, draftSlots).length > 0;
  const slotById = new Map(slots.map((s) => [s.id, s]));
  const peopleIn = (slotId: number) =>
    shown.filter((a) => a.slotId === slotId).map((a) => nameOf.get(a.userId) ?? '?');
  const deptName = (id: number) => departments.find((d) => d.id === id)?.name ?? '';
  const postName = (id: number) => posts.find((p) => p.id === id)?.name ?? '';

  const dept = deptParam ? Number(deptParam) : null;
  const allDays = [
    ...new Set(
      slots.filter((s) => !assign.excludedSlotIds.includes(s.id)).map((s) => dateKey(s.startsAt)),
    ),
  ].sort();
  // 対象日以外の枠は、割り当てに使われないので印刷にも出さない
  const excluded = new Set(assign.excludedSlotIds);
  const sorted = [...slots]
    .filter((s) => !excluded.has(s.id))
    .filter((s) => dept === null || s.departmentId === dept)
    .filter((s) => !dayParam || dateKey(s.startsAt) === dayParam)
    .sort((a, b) => a.startsAt.localeCompare(b.startsAt) || a.postId - b.postId);
  const inScope = new Set(sorted.map((s) => s.id));

  const filename = (kind: string) => `shift-${kind}-${includeDraft ? 'draft' : 'confirmed'}.csv`;
  function downloadAllCsv() {
    const lines = [
      [
        TEXTS.common.date,
        TEXTS.common.start,
        T.endColumn,
        T.departmentColumn,
        T.postColumn,
        T.staffColumn,
      ].join(','),
      ...sorted.map((s) =>
        [
          dateKey(s.startsAt),
          hm(s.startsAt),
          hm(s.endsAt),
          deptName(s.departmentId),
          postName(s.postId),
          peopleIn(s.id).join(T.nameSeparator),
        ]
          .map(q)
          .join(','),
      ),
    ];
    downloadText(filename('all'), '﻿' + lines.join('\r\n'), 'text/csv;charset=utf-8');
  }
  function downloadPersonCsv() {
    const lines = [
      [
        T.nameColumn,
        TEXTS.common.date,
        TEXTS.common.start,
        T.endColumn,
        T.departmentColumn,
        T.postColumn,
      ].join(','),
    ];
    for (const u of users) {
      for (const a of shown.filter((x) => x.userId === u.id)) {
        const s = slotById.get(a.slotId);
        if (!s || !inScope.has(s.id)) continue;
        lines.push(
          [
            u.name,
            dateKey(s.startsAt),
            hm(s.startsAt),
            hm(s.endsAt),
            deptName(s.departmentId),
            postName(s.postId),
          ]
            .map(q)
            .join(','),
        );
      }
    }
    downloadText(filename('person'), '﻿' + lines.join('\r\n'), 'text/csv;charset=utf-8');
  }

  return (
    <Page wide>
      <PageHeader
        className="print:hidden"
        title={T.printTitle}
        intro={T.printIntro}
        actions={
          <>
            <Button onClick={() => window.print()}>{T.printAction}</Button>
            {/* 表示中の形式に合わせて、個人別か全体一覧の CSV を保存する */}
            <Button
              variant="outline"
              onClick={mode === 'person' ? downloadPersonCsv : downloadAllCsv}
            >
              {T.csvSave}
            </Button>
          </>
        }
      />
      <Tabs
        className="print:hidden"
        value={mode}
        onValueChange={(v) => setMode(v === 'dept' ? null : v)}
      >
        <TabsList className="w-full sm:w-fit">
          <TabsTrigger value="dept">{T.tabByDept}</TabsTrigger>
          <TabsTrigger value="person">{T.tabByPerson}</TabsTrigger>
          <TabsTrigger value="all">{T.tabAll}</TabsTrigger>
        </TabsList>
      </Tabs>
      <FilterBar>
        <Select value={deptParam ?? 'all'} onValueChange={(v) => setDept(v === 'all' ? null : v)}>
          <SelectTrigger className="w-full sm:w-40" aria-label={T.departmentFilterLabel}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{T.allDepartments}</SelectItem>
            {departments.map((d) => (
              <SelectItem key={d.id} value={String(d.id)}>
                {d.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={dayParam ?? 'all'} onValueChange={(v) => setDay(v === 'all' ? null : v)}>
          <SelectTrigger className="w-full sm:w-40" aria-label={T.dateFilterLabel}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{T.allDates}</SelectItem>
            {allDays.map((d) => (
              <SelectItem key={d} value={d}>
                {md(d)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <div className="flex items-center gap-2">
          <Checkbox
            id="draft"
            checked={includeDraft}
            onCheckedChange={(v) => setIncludeDraft(v === true)}
          />
          <Label htmlFor="draft">{T.includeUnpublished}</Label>
        </div>
        {mode === 'person' && (
          <div className="flex items-center gap-2">
            <Checkbox
              id="one"
              checked={onePerPage}
              onCheckedChange={(v) => setOnePerPage(v === true)}
            />
            <Label htmlFor="one">{T.printOnePerPage}</Label>
          </div>
        )}
      </FilterBar>
      {!includeDraft && shown.length === 0 && (
        <Notice kind="warning" className="print:hidden">
          {T.noPublishedShifts}
        </Notice>
      )}
      {includeDraft && hasDraft && (
        <Notice kind="warning" className="print:hidden">
          {T.includesUnpublishedNote}
        </Notice>
      )}

      {/* 印刷物の見出し。公開版か未公開かを紙の上でも分かるようにする */}
      <div className="hidden items-baseline justify-between border-b border-foreground pb-1 print:flex">
        <b>{T.shiftTableTitle(hasDraft ? T.unpublishedBadge : T.publishedVersion)}</b>
        <span className="text-sm">{T.asOfTime(mdhm(printedAt))}</span>
      </div>
      {hasDraft && (
        <div
          aria-hidden
          className="pointer-events-none fixed inset-0 z-50 hidden items-center justify-center print:flex"
        >
          <span className="-rotate-30 text-9xl font-black tracking-widest text-foreground/10">
            {T.unpublishedBadge}
          </span>
        </div>
      )}

      {mode === 'dept' &&
        departments
          .filter((d) => dept === null || d.id === dept)
          .map((d) => {
            const dSlots = sorted.filter((s) => s.departmentId === d.id);
            const days = [...new Set(dSlots.map((s) => dateKey(s.startsAt)))];
            const dPosts = posts.filter(
              (p) => p.departmentId === d.id && dSlots.some((s) => s.postId === p.id),
            );
            if (days.length === 0) return null;
            return (
              <section key={d.id} className="space-y-4 break-before-page first:break-before-auto">
                <h2 className="text-xl font-bold">{T.departmentShiftTable(d.name)}</h2>
                {days.map((day) => {
                  const daySlots = dSlots.filter((s) => dateKey(s.startsAt) === day);
                  const rows = [...new Set(daySlots.map(range))];
                  return (
                    <div key={day} className="break-inside-avoid">
                      <h3 className="mb-1 font-semibold">{md(day)}</h3>
                      <PrintTable>
                        <thead>
                          <tr>
                            <th className={`${cell} w-28 bg-muted`}>{T.timeHeader}</th>
                            {dPosts.map((p) => (
                              <th key={p.id} className={`${cell} bg-muted`}>
                                {p.name}
                              </th>
                            ))}
                          </tr>
                        </thead>
                        <tbody>
                          {rows.map((r) => (
                            <tr key={r}>
                              <td className={`${cell} whitespace-nowrap tabular-nums`}>{r}</td>
                              {dPosts.map((p) => {
                                const s = daySlots.find((x) => x.postId === p.id && range(x) === r);
                                return (
                                  <td key={p.id} className={cell}>
                                    {s ? (
                                      peopleIn(s.id).join('、') || (
                                        <span className="text-muted-foreground">
                                          {T.undecidedPlaceholder}
                                        </span>
                                      )
                                    ) : (
                                      <span className="text-text-4">—</span>
                                    )}
                                  </td>
                                );
                              })}
                            </tr>
                          ))}
                        </tbody>
                      </PrintTable>
                    </div>
                  );
                })}
              </section>
            );
          })}

      {mode === 'person' &&
        users
          .filter((u) => shown.some((a) => a.userId === u.id && inScope.has(a.slotId)))
          .map((u) => {
            const mine = shown
              .filter((a) => a.userId === u.id && inScope.has(a.slotId))
              .map((a) => slotById.get(a.slotId)!)
              .sort((a, b) => a.startsAt.localeCompare(b.startsAt));
            const total = mine.reduce((n, s) => n + minutesBetween(s.startsAt, s.endsAt), 0);
            return (
              <section
                key={u.id}
                className={`space-y-1 rounded border border-foreground/40 p-3 break-inside-avoid ${
                  onePerPage ? 'print:break-after-page' : ''
                }`}
              >
                <h2 className="text-lg font-bold">
                  {u.name}
                  <span className="ml-3 text-sm font-normal">
                    {T.totalSlotsHours(mine.length, hoursLabel(total))}
                  </span>
                </h2>
                <PrintTable>
                  <tbody>
                    {mine.map((s) => (
                      <tr key={s.id}>
                        <td className={cell}>{md(s.startsAt)}</td>
                        <td className={`${cell} tabular-nums`}>{range(s)}</td>
                        <td className={cell}>
                          {deptName(s.departmentId)}／{postName(s.postId)}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </PrintTable>
              </section>
            );
          })}

      {mode === 'all' && (
        <PrintTable>
          <thead>
            <tr className="bg-muted">
              {[
                TEXTS.common.date,
                T.timeHeader,
                T.departmentColumn,
                T.postColumn,
                T.staffColumn,
              ].map((h) => (
                <th key={h} className={cell}>
                  {h}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {sorted.map((s) => (
              <tr key={s.id} className="break-inside-avoid">
                <td className={cell}>{md(s.startsAt)}</td>
                <td className={`${cell} whitespace-nowrap tabular-nums`}>{range(s)}</td>
                <td className={cell}>{deptName(s.departmentId)}</td>
                <td className={cell}>{postName(s.postId)}</td>
                <td className={cell}>{peopleIn(s.id).join('、')}</td>
              </tr>
            ))}
          </tbody>
        </PrintTable>
      )}
    </Page>
  );
}
