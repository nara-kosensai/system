import { TEXTS } from '@/lib/texts';
import { ChevronRight, MapPin, Plus } from 'lucide-react';
import { useRef, useState } from 'react';
import { Link, useLoaderData, useNavigate, useParams, useRevalidator } from 'react-router';
import {
  Badge,
  Button,
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  EmptyState,
  Tabs,
  TabsList,
  TabsTrigger,
} from '@kosensai/ui';
import { postApi, slotApi, type Slot } from '../../api';
import { Notice, Page, PageHeader } from '@/components/Page';
import { dateKey, hm, md, minutesBetween } from '@/lib/datetime';
import { useQueryParam } from '@/lib/useQueryParam';
import { PostForm } from './PostForm';
import { postTarget, ScopeDialog, scopeDifference } from './scope';
import { Setting, type ShiftSetupData } from './ShiftSetup';
import { GeneratorForm, SlotEditor } from './slots';

const T = TEXTS.shiftsetupShiftPost;

export type ShiftPostData = ShiftSetupData & {
  /** マップに印がある持ち場の id */
  markedPosts?: number[];
};

const NEW = { name: '', restricted: false, memberIds: [], sharedDepartmentIds: [] };

/** 持ち場を1つ開いた画面。枠の作成・編集と、持ち場の設定をここで行う（22-FR-50） */
export function ShiftPost() {
  const {
    departments,
    posts,
    users,
    slots,
    scopes,
    excludedSlotIds,
    markedPosts = [],
  } = useLoaderData<ShiftPostData>();
  const { postId } = useParams();
  const [deptParam] = useQueryParam('dept');
  const [tabParam, setTab] = useQueryParam('tab');
  const [scopeOpen, setScopeOpen] = useState(false);
  const navigate = useNavigate();
  const { revalidate } = useRevalidator();
  const createdId = useRef<number | null>(null);
  const post = postId === 'new' ? null : posts.find((p) => String(p.id) === postId);
  const deptId = post
    ? post.departmentId
    : (departments.find((d) => String(d.id) === deptParam)?.id ?? departments[0]?.id ?? 0);
  // 合同の部門の一覧から開いたときは、その部門へ戻る
  const back = `/admin/shifts/setup?dept=${departments.find((d) => String(d.id) === deptParam)?.id ?? deptId}`;
  const deptName = departments.find((d) => d.id === deptId)?.name ?? '';

  if (postId !== 'new' && !post)
    return (
      <Page>
        <Notice kind="error">{TEXTS.shiftPost.notFound}</Notice>
        <Link to="/admin/shifts/setup" className="text-sm underline">
          {TEXTS.shiftSetup.backToSetup}
        </Link>
      </Page>
    );

  if (!post)
    return (
      <Page width="mid">
        <PageHeader
          back={{ to: back, label: T.backToSetup }}
          title={TEXTS.shiftPost.addPost}
          note={deptName}
        />
        <PostForm
          initial={NEW}
          departmentId={deptId}
          departments={departments}
          users={users}
          save={async (p) => {
            createdId.current = (await postApi.create(deptId, p))?.id ?? null;
          }}
          // 続けて枠を作れるように、できた持ち場を開く
          onDone={() =>
            void navigate(
              createdId.current
                ? `/admin/shifts/setup/posts/${createdId.current}?dept=${deptId}`
                : back,
              { replace: true },
            )
          }
        />
      </Page>
    );

  const tab = tabParam === 'settings' ? 'settings' : 'slots';
  const parentDiffers = scopeDifference(scopes, 'department', post.departmentId) !== null;
  return (
    <Page width="mid">
      <PageHeader back={{ to: back, label: T.backToSetup }} title={post.name} note={deptName} />
      <Tabs value={tab} onValueChange={(v) => setTab(v === 'settings' ? 'settings' : null)}>
        <TabsList className="w-full sm:w-fit" aria-label={TEXTS.common.show}>
          <TabsTrigger value="slots">{TEXTS.shiftPost.slot}</TabsTrigger>
          <TabsTrigger value="settings">{T.settingsTab}</TabsTrigger>
        </TabsList>
      </Tabs>
      {tab === 'slots' ? (
        <PostSlots
          key={post.id}
          slots={slots.filter((s) => s.postId === post.id)}
          eventDays={scopes.eventDays}
          excluded={new Set(excludedSlotIds)}
          post={post}
          onChanged={() => void revalidate()}
        />
      ) : (
        <>
          <dl className="bg-card rounded-lg border text-sm">
            <Setting label={T.acceptanceLabel} onEdit={() => setScopeOpen(true)}>
              {scopeDifference(scopes, 'post', post.id) ??
                (parentDiffers ? T.sameAsDeptOption : T.sameAsAllOption)}
            </Setting>
          </dl>
          <Button asChild variant="outline" className="w-full sm:w-fit">
            <Link
              to={
                markedPosts.includes(post.id)
                  ? `/staff/map?post=${post.id}&edit=1`
                  : `/staff/map?place=${post.id}`
              }
            >
              <MapPin aria-hidden />
              {T.mapLocationLink}
            </Link>
          </Button>
          <PostForm
            key={post.id}
            initial={post}
            departmentId={deptId}
            departments={departments}
            users={users}
            save={(p) => postApi.update(post.id, p)}
            onDone={() => void navigate(back)}
            remove={() => postApi.remove(post.id)}
          />
          <ScopeDialog
            target={scopeOpen ? postTarget(scopes, post) : null}
            data={scopes}
            onClose={() => setScopeOpen(false)}
            onSaved={() => {
              setScopeOpen(false);
              void revalidate();
            }}
          />
        </>
      )}
    </Page>
  );
}

const DAY_MS = 86_400_000;

/** 持ち場の枠。日ごとの一覧で、押すと1つずつ直せる。ドラッグには頼らない */
function PostSlots({
  post,
  slots,
  eventDays,
  excluded,
  onChanged,
}: {
  post: ShiftPostData['posts'][number];
  slots: Slot[];
  eventDays: string[];
  excluded: Set<number>;
  onChanged: () => void;
}) {
  const [dayParam, setDay] = useQueryParam('day');
  const [editing, setEditing] = useState<Slot | 'new' | 'generate' | null>(null);
  // 日程から外れた日の枠も、見つけて直せるように出す
  const days = [...new Set([...eventDays, ...slots.map((s) => dateKey(s.startsAt))])].sort();
  const day = days.includes(dayParam ?? '') ? dayParam! : (days[0] ?? '');
  const list = slots
    .filter((s) => dateKey(s.startsAt) === day)
    .sort((a, b) => a.startsAt.localeCompare(b.startsAt) || a.id - b.id);
  const close = () => setEditing(null);
  const done = () => {
    close();
    onChanged();
  };

  // 追加は、その日の最後の枠の続きから始める（長さと人数も引き継ぐ）
  const last = list.at(-1);
  const lastLength = last ? minutesBetween(last.startsAt, last.endsAt) : 0;
  const next = last ? new Date(Date.parse(last.endsAt) + lastLength * 60_000) : null;
  const fits = next !== null && next.getTime() < new Date(`${day}T00:00`).getTime() + DAY_MS;
  const initial = {
    minPeople: last?.minPeople ?? 1,
    maxPeople: last?.maxPeople ?? 1,
    ...(last && fits ? { startsAt: last.endsAt, endsAt: next.toISOString() } : {}),
  };

  if (days.length === 0)
    return (
      <>
        <EmptyState title={T.noScheduleTitle} />
        <Button asChild className="w-full sm:w-fit">
          <Link to="/admin/shifts/setup">{T.setScheduleLink}</Link>
        </Button>
      </>
    );
  return (
    <>
      <Tabs value={day} onValueChange={(v) => setDay(String(v))}>
        <TabsList aria-label={T.dayTabsAria} className="h-auto! flex-wrap justify-start gap-1">
          {days.map((d) => (
            <TabsTrigger key={d} value={d}>
              {md(d)}
              <span className="text-muted-foreground text-xs tabular-nums">
                {T.slotCountTab(slots.filter((s) => dateKey(s.startsAt) === d).length)}
              </span>
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>
      {!eventDays.includes(day) && <Notice kind="warning">{TEXTS.shiftPost.notInSchedule}</Notice>}
      {list.length === 0 ? (
        <EmptyState title={T.noSlotsTitle} />
      ) : (
        <ul className="bg-card divide-y rounded-lg border">
          {list.map((s) => (
            <li key={s.id}>
              <Button
                variant="ghost"
                className="h-auto min-h-12 w-full justify-start gap-3 rounded-none px-3 font-normal sm:h-auto"
                onClick={() => setEditing(s)}
              >
                <span className="font-medium tabular-nums">
                  {hm(s.startsAt)}–{hm(s.endsAt)}
                </span>
                <span className="text-muted-foreground tabular-nums">
                  {s.minPeople === s.maxPeople
                    ? T.minPeopleLabel(s.minPeople)
                    : T.peopleRangeLabel(s.minPeople, s.maxPeople)}
                </span>
                {excluded.has(s.id) && <Badge variant="warning">{TEXTS.shiftSetup.offDay}</Badge>}
                <ChevronRight className="text-muted-foreground ml-auto size-4" aria-hidden />
              </Button>
            </li>
          ))}
        </ul>
      )}
      <div className="grid grid-cols-2 gap-2 sm:flex">
        <Button onClick={() => setEditing('new')}>
          <Plus aria-hidden />
          {TEXTS.shiftPost.slot}
        </Button>
        {eventDays.length > 0 && (
          <Button variant="outline" onClick={() => setEditing('generate')}>
            {TEXTS.shiftPost.createMany}
          </Button>
        )}
      </div>

      <Dialog open={editing !== null} onOpenChange={(o) => !o && close()}>
        <DialogContent className="max-h-[90vh] overflow-y-auto" aria-describedby={undefined}>
          <DialogHeader>
            <DialogTitle>
              {editing === 'generate'
                ? T.bulkCreateSlotsTitle
                : T.daySlotsTitle(
                    md(day),
                    editing === 'new' ? TEXTS.common.add : TEXTS.common.edit,
                  )}
            </DialogTitle>
          </DialogHeader>
          {editing === 'generate' && (
            <GeneratorForm posts={[post]} days={eventDays} onDone={done} />
          )}
          {editing === 'new' && (
            <SlotEditor
              slot={initial}
              date={day}
              onSaved={done}
              onCancel={close}
              save={(s) => slotApi.create(post.id, s)}
            />
          )}
          {editing !== null && typeof editing === 'object' && (
            <SlotEditor
              key={editing.id}
              slot={editing}
              date={day}
              onSaved={done}
              onCancel={close}
              save={(s) => slotApi.update(editing.id, s)}
              remove={() => slotApi.remove(editing.id)}
            />
          )}
        </DialogContent>
      </Dialog>
    </>
  );
}
