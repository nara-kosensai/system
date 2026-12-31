import { useEffect, useMemo, useRef, useState } from 'react';
import { useLoaderData, useRevalidator, useSearchParams } from 'react-router';
import { Eye } from 'lucide-react';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Checkbox,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@kosensai/ui';
import { useConfirm } from '@/components/ConfirmDialog';
import { AttachmentList } from '@/components/FilePreview';
import { toBase64 } from '@/components/forms/FileField';
import { MarkdownEditor } from '@/components/MarkdownEditor';
import { NoticeDialog } from '@/components/NoticeDialog';
import { TargetConditions } from '@/components/TargetConditions';
import { Empty, ErrorAlert, Page, PageHeader } from '@/components/Page';
import { mdhm } from '@/lib/datetime';
import { type FiscalYearRef } from '@/lib/reviews';
import {
  ANNOUNCE_CHOICES,
  ANNOUNCE_MAX_PARTICIPATIONS,
  EMPTY_ANNOUNCE_FORM,
  NOTICE_BODY_MAX,
  NOTICE_FILE_ACCEPT,
  NOTICE_MAX_BYTES,
  NOTICE_MAX_FILES,
  announceKey,
  announceLink,
  announceProblem,
  announceRequest,
  announcementApi,
  fieldsFor,
  isNoticeFileName,
  noticeAttachmentOf,
  type AnnounceForm,
  type AnnouncementRecipients,
  type AnnouncementSummary,
  type AnnouncementTargetOptions,
  type TargetParticipation,
} from '@/lib/announcements';
import { uploadAttachment } from '@/lib/attachmentUpload';
import { ProblemError } from '@/lib/auth';
import { submissionApi, type AttachedFile } from '@/lib/submissions';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

export type StaffAnnouncementsData = {
  isAdmin: boolean;
  years: FiscalYearRef[];
  year: FiscalYearRef | null;
  history: AnnouncementSummary[];
  /** 送る相手の選択肢（年度の参加と、条件に使える追加項目）。年度がなければ null */
  options: AnnouncementTargetOptions | null;
};

const T = TEXTS.staffAnnouncements;

/** 添付の送信の途中（送っている・検査している・送れなかった）。送れたものは form.files に入る */
type Upload = {
  key: string;
  name: string;
  state: 'sending' | 'checking' | 'failed';
  message?: string;
};
/** 添付の検査を待つ間隔と回数（3秒 × 40回 = 2分） */
const CHECK_POLL_MS = 3000;
const CHECK_POLL_MAX = 40;

/** 履歴の日時。予約は予約の時刻、送った記録は送った時刻、取り消しは作った時刻 */
const historyAt = (h: AnnouncementSummary) =>
  h.status === 'scheduled' ? h.scheduledAt : h.status === 'sent' ? h.sentAt : h.createdAt;

/**
 * お知らせの一斉配信（SPEC-12 12-FR-30〜33・SPEC-20 /staff/announcements）。
 * 「送る」を押すと、件数を数えてから確認を出す。人数だけ見たいときは「人数を確かめる」を使う。
 */
export function StaffAnnouncements() {
  const { isAdmin, years, year, history, options } = useLoaderData<StaffAnnouncementsData>();
  const { revalidate } = useRevalidator();
  const [, setParams] = useSearchParams();
  const confirm = useConfirm();
  const { run, pending, error } = useAction();
  const [form, setForm] = useState<AnnounceForm>(EMPTY_ANNOUNCE_FORM);
  const [checked, setChecked] = useState<{ key: string; count: number } | null>(null);
  const [reading, setReading] = useState<AnnouncementSummary | null>(null);
  const [orgQuery, setOrgQuery] = useState('');
  const [previewing, setPreviewing] = useState(false);
  const [uploads, setUploads] = useState<Upload[]>([]);
  const [fileMessage, setFileMessage] = useState('');
  const [viewing, setViewing] = useState<AnnouncementSummary | null>(null);
  // 送れなかった理由（送る前の確かめで止まったとき）。内容が変わったら出さない
  const [stop, setStop] = useState<{ key: string; text: string } | null>(null);
  // 数えてから確認し、送り終わるまでの流れの途中。二重に流さない
  const flowing = useRef(false);
  // 画面を離れたあとは、送信の途中の結果を反映しない
  const mounted = useRef(false);
  // 添付は、送り終わった順でなく、選んだ順に並べる（ファイルの id → 選んだ順の番号）
  const pickSeq = useRef(0);
  const pickOrder = useRef(new Map<string, number>());
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  // 添付の状態が変わったら、前に止まった理由は出さない
  useEffect(() => setStop(null), [uploads]);

  const fields = options?.fields ?? [];
  const choices = ANNOUNCE_CHOICES.filter((c) => isAdmin || !c.adminOnly);
  const conditionFields = fieldsFor(fields, form.choice);
  const key = `${year?.id ?? ''}|${announceKey(form, fields)}`;
  const problem = announceProblem(form);
  const count = checked?.key === key ? checked.count : null;
  const stopNote = stop?.key === key ? stop.text : null;
  const bodyCount = Array.from(form.body).length;

  const orgs = useMemo(() => {
    const q = orgQuery.trim();
    const all = options?.participations ?? [];
    return q === '' ? all : all.filter((p) => p.name.includes(q) || p.organizationName.includes(q));
  }, [options, orgQuery]);

  const set = <K extends keyof AnnounceForm>(k: K, v: AnnounceForm[K]) =>
    setForm((f) => ({ ...f, [k]: v }));

  // 種類を変えたら、条件は前の種類のものなので空にする
  const chooseAudience = (c: AnnounceForm['choice']) =>
    setForm((f) => ({ ...f, choice: c, conditions: {} }));

  const updateUpload = (key: string, patch: Partial<Upload>) =>
    setUploads((cur) => cur.map((u) => (u.key === key ? { ...u, ...patch } : u)));
  const removeUpload = (key: string) => setUploads((cur) => cur.filter((u) => u.key !== key));

  /** 送れたら検査を待ち、使えるものを添付に入れる。送れなかったら理由をその行に出す */
  const sendFile = async (key: string, file: File, seq: number) => {
    try {
      let up: AttachedFile = await uploadAttachment(file, submissionApi, toBase64);
      if (up.status === 'pending' || up.status === 'scanning') {
        if (mounted.current) updateUpload(key, { state: 'checking' });
        for (
          let n = 0;
          n < CHECK_POLL_MAX && (up.status === 'pending' || up.status === 'scanning');
          n++
        ) {
          await new Promise((r) => setTimeout(r, CHECK_POLL_MS));
          if (!mounted.current) return;
          up = await submissionApi.file(up.id);
        }
      }
      if (!mounted.current) return;
      if (up.status === 'clean') {
        const attached = noticeAttachmentOf(up);
        const order = pickOrder.current;
        order.set(attached.id, seq);
        setForm((f) => ({
          ...f,
          files: [...f.files, attached].sort(
            (a, b) => (order.get(a.id) ?? 0) - (order.get(b.id) ?? 0),
          ),
        }));
        removeUpload(key);
      } else {
        updateUpload(key, {
          state: 'failed',
          message: up.status === 'rejected' ? T.attachFailed.rejected : T.attachFailed.failed,
        });
      }
    } catch (e) {
      if (!mounted.current) return;
      const message =
        e instanceof ProblemError && e.status === 413
          ? T.attachFailed.large
          : e instanceof ProblemError && e.status >= 400 && e.status < 500
            ? T.attachFailed.type
            : T.attachFailed.failed;
      updateUpload(key, { state: 'failed', message });
    }
  };

  /** 選んだファイルを上げる。種類・大きさは先に確かめ、件数は添付と送信の途中を合わせて数える */
  const pickFiles = (picked: File[]) => {
    setFileMessage('');
    const room = Math.max(0, NOTICE_MAX_FILES - form.files.length - uploads.length);
    if (picked.length > room) setFileMessage(T.attachTooMany);
    for (const file of picked.slice(0, room)) {
      const key = `${Date.now()}-${Math.random().toString(36).slice(2)}`;
      const name = file.name.slice(0, 200);
      let message: string | undefined;
      if (!isNoticeFileName(file.name)) message = T.attachFailed.type;
      else if (file.size > NOTICE_MAX_BYTES) message = T.attachFailed.large;
      if (message) {
        setUploads((cur) => [...cur, { key, name, state: 'failed', message }]);
        continue;
      }
      setUploads((cur) => [...cur, { key, name, state: 'sending' }]);
      void sendFile(key, file, ++pickSeq.current);
    }
  };

  const removeFile = (id: string) =>
    setForm((f) => ({ ...f, files: f.files.filter((a) => a.id !== id) }));

  const togglePicked = (p: TargetParticipation, on: boolean) =>
    setForm((f) => {
      const rest = f.participationIds.filter((id) => id !== p.id);
      return { ...f, participationIds: on ? [...rest, p.id] : rest };
    });

  const countRecipients = () => {
    if (!year || problem) return;
    const k = key;
    void run(() => announcementApi.send(announceRequest(form, year.id, fields, true)), {
      onSuccess: (r) => setChecked({ key: k, count: r.recipientCount }),
    });
  };

  /**
   * 送る。先に内容と添付を確かめ、人数を数えてから確認を出す（12-FR-30）。
   * 要求は押した時点で固定し、確認のあとは同じ内容のまま送る。数えたものと違うものは送らない。
   */
  const send = async () => {
    if (!year || flowing.current) return;
    const stopWith = (text: string) => setStop({ key, text });
    setStop(null);
    if (problem) return stopWith(problem);
    if (uploads.some((u) => u.state === 'sending' || u.state === 'checking')) {
      return stopWith(T.stopAttachBusy);
    }
    if (uploads.length > 0) return stopWith(T.stopAttachFailed);

    const base = announceRequest(form, year.id, fields, false);
    const at = base.scheduledAt;
    flowing.current = true;
    try {
      const counted = await run(() => announcementApi.send({ ...base, dryRun: true }));
      if (!counted.ok) return;
      const n = counted.value.recipientCount;
      setChecked({ key, count: n });
      if (n === 0) return stopWith(T.noRecipients);

      const ok = await confirm({
        title: at ? T.confirmScheduleTitle(n) : T.confirmSendTitle(n),
        description: at
          ? T.confirmScheduleBody(base.title, mdhm(at))
          : T.confirmSendBody(base.title),
        confirmLabel: at ? T.scheduleTo(n) : T.sendTo(n),
      });
      if (!ok) return;

      await run(() => announcementApi.send({ ...base, dryRun: false }), {
        success: at ? T.scheduled : T.sent,
        onSuccess: () => {
          setForm(EMPTY_ANNOUNCE_FORM);
          setChecked(null);
          setStop(null);
          setOrgQuery('');
          setUploads([]);
          setFileMessage('');
          setPreviewing(false);
          void revalidate();
        },
      });
    } finally {
      flowing.current = false;
    }
  };

  const cancel = async (h: AnnouncementSummary) => {
    const ok = await confirm({
      title: T.cancelScheduleTitle(h.title),
      description: T.scheduledNotSentNote,
      confirmLabel: T.cancelSchedule,
      destructive: true,
    });
    if (!ok) return;
    void run(() => announcementApi.cancel(h.id), {
      success: T.canceled,
      onSuccess: () => void revalidate(),
    });
  };

  return (
    <Page width="mid">
      <PageHeader title={T.announcementsTitle} refresh />
      {error && <ErrorAlert>{error}</ErrorAlert>}

      {years.length === 0 || !year ? (
        <Empty>{T.noEditionForAnnouncements}</Empty>
      ) : (
        <>
          {years.length > 1 && (
            <Select
              value={year.id}
              onValueChange={(v) => setParams({ year: String(v) }, { replace: true })}
            >
              <SelectTrigger className="w-full sm:w-64" aria-label={T.editionSelectLabel}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {years.map((y) => (
                  <SelectItem key={y.id} value={y.id}>
                    {T.editionYearOption(y.number, y.isCurrent ? T.currentEditionSuffix : '')}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}

          <Card>
            <CardHeader>
              <CardTitle>{T.send}</CardTitle>
            </CardHeader>
            <CardContent className="space-y-4">
              <div className="space-y-2">
                <Label>{T.recipientLabel}</Label>
                <div className="flex flex-wrap gap-2">
                  {choices.map((c) => (
                    <Button
                      key={c.value}
                      type="button"
                      size="sm"
                      variant={form.choice === c.value ? 'default' : 'outline'}
                      aria-pressed={form.choice === c.value}
                      onClick={() => chooseAudience(c.value)}
                    >
                      {c.label}
                    </Button>
                  ))}
                </div>
              </div>

              {conditionFields.length > 0 && (
                <div className="space-y-2">
                  <Label>{T.conditions}</Label>
                  <TargetConditions
                    fields={conditionFields}
                    value={form.conditions}
                    onChange={(next) => set('conditions', next)}
                  />
                </div>
              )}

              {form.choice === 'picked' && (
                <div className="space-y-2">
                  <div className="flex flex-wrap gap-2">
                    {(['representatives', 'members'] as const).map((m) => (
                      <Button
                        key={m}
                        type="button"
                        size="sm"
                        variant={form.pickedMembers === m ? 'default' : 'outline'}
                        aria-pressed={form.pickedMembers === m}
                        onClick={() => set('pickedMembers', m)}
                      >
                        {m === 'representatives' ? T.representatives : T.members}
                      </Button>
                    ))}
                  </div>
                  <Label htmlFor="announce-org-search">{T.searchOrg}</Label>
                  <Input
                    id="announce-org-search"
                    type="search"
                    value={orgQuery}
                    onChange={(e) => setOrgQuery(e.target.value)}
                  />
                  <p className="text-muted-foreground text-sm">
                    {T.pickedCount(form.participationIds.length)}
                    {form.participationIds.length > ANNOUNCE_MAX_PARTICIPATIONS && T.overLimitNote}
                  </p>
                  <ul className="max-h-64 divide-y overflow-y-auto rounded-md border">
                    {orgs.map((p) => (
                      <li key={p.id}>
                        <Label className="flex min-h-11 items-center gap-3 px-3 text-sm sm:min-h-9">
                          <Checkbox
                            checked={form.participationIds.includes(p.id)}
                            onCheckedChange={(v) => togglePicked(p, v === true)}
                          />
                          <span className="min-w-0 flex-1 break-words">
                            {p.name}
                            <span className="text-muted-foreground ml-2 text-xs">
                              {p.organizationName}
                            </span>
                          </span>
                        </Label>
                      </li>
                    ))}
                  </ul>
                </div>
              )}

              <div className="space-y-2">
                <Label htmlFor="announce-title">{TEXTS.common.title}</Label>
                <Input
                  id="announce-title"
                  value={form.title}
                  maxLength={100}
                  onChange={(e) => set('title', e.target.value)}
                />
              </div>

              <MarkdownEditor
                label={T.body}
                value={form.body}
                onChange={(body) => set('body', body)}
                footer={
                  <span className={bodyCount > NOTICE_BODY_MAX ? 'text-destructive' : undefined}>
                    {T.bodyCount(bodyCount)}
                  </span>
                }
              />

              <div className="space-y-2">
                <Label htmlFor="announce-files">{T.attachments}</Label>
                <p className="text-muted-foreground text-xs">{T.attachHelp}</p>
                <Input
                  id="announce-files"
                  type="file"
                  multiple
                  accept={NOTICE_FILE_ACCEPT}
                  disabled={form.files.length + uploads.length >= NOTICE_MAX_FILES}
                  onChange={(e) => {
                    const picked = Array.from(e.target.files ?? []);
                    e.target.value = '';
                    pickFiles(picked);
                  }}
                  className="h-11 max-w-full text-sm sm:h-9"
                />
                {fileMessage && <p className="text-destructive text-sm">{fileMessage}</p>}
                {form.files.length > 0 && (
                  <AttachmentList attachments={form.files} onRemove={removeFile} />
                )}
                {uploads.length > 0 && (
                  <ul className="divide-y rounded-md border">
                    {uploads.map((u) => (
                      <li key={u.key} className="flex flex-wrap items-center gap-2 px-3 py-1">
                        <span className="min-w-0 flex-1 text-sm break-all">{u.name}</span>
                        <span
                          className={
                            u.state === 'failed'
                              ? 'text-destructive text-xs'
                              : 'text-muted-foreground text-xs'
                          }
                        >
                          {u.state === 'sending'
                            ? T.attachSending
                            : u.state === 'checking'
                              ? T.attachChecking
                              : u.message}
                        </span>
                        {u.state === 'failed' && (
                          <Button
                            type="button"
                            variant="ghost"
                            size="sm"
                            className="h-11 sm:h-8"
                            onClick={() => removeUpload(u.key)}
                          >
                            {TEXTS.filePreview.remove}
                          </Button>
                        )}
                      </li>
                    ))}
                  </ul>
                )}
                {uploads.some((u) => u.state === 'failed') && (
                  <p className="text-muted-foreground text-sm">{T.attachBlocked}</p>
                )}
              </div>

              <div className="space-y-2">
                <Label htmlFor="announce-link">{T.link}</Label>
                <p id="announce-link-help" className="text-muted-foreground text-xs">
                  {T.linkHelp}
                </p>
                <Input
                  id="announce-link"
                  aria-describedby="announce-link-help"
                  placeholder={T.linkExample}
                  value={form.link}
                  onChange={(e) => set('link', e.target.value)}
                  onBlur={() => set('link', announceLink(form.link))}
                />
              </div>

              <Button
                type="button"
                variant="outline"
                className="h-11 sm:h-9"
                onClick={() => setPreviewing(true)}
              >
                <Eye aria-hidden />
                {T.recipientPreview}
              </Button>
              {previewing && (
                <NoticeDialog
                  notice={{
                    title: form.title.trim() || T.untitled,
                    body: form.body,
                    link: announceLink(form.link),
                    attachments: form.files,
                  }}
                  onClose={() => setPreviewing(false)}
                />
              )}

              <div className="space-y-2">
                <div className="flex flex-wrap gap-2">
                  {(['now', 'at'] as const).map((w) => (
                    <Button
                      key={w}
                      type="button"
                      size="sm"
                      variant={form.when === w ? 'default' : 'outline'}
                      aria-pressed={form.when === w}
                      onClick={() => set('when', w)}
                    >
                      {w === 'now' ? T.sendNow : T.scheduleAt}
                    </Button>
                  ))}
                </div>
                {form.when === 'at' && (
                  <>
                    <Label htmlFor="announce-at">{T.scheduledAt}</Label>
                    <Input
                      id="announce-at"
                      type="datetime-local"
                      value={form.at}
                      onChange={(e) => set('at', e.target.value)}
                    />
                  </>
                )}
              </div>

              {problem && <p className="text-muted-foreground text-sm">{problem}</p>}
              {count !== null && <p className="text-sm font-bold">{T.reach(count)}</p>}
              {stopNote && <ErrorAlert>{stopNote}</ErrorAlert>}

              <div className="flex flex-col gap-2 sm:flex-row sm:justify-end">
                <Button
                  variant="outline"
                  disabled={pending || problem !== null}
                  onClick={() => void countRecipients()}
                  className="w-full sm:w-auto"
                >
                  {T.checkCount}
                </Button>
                <Button disabled={pending} onClick={() => void send()} className="w-full sm:w-auto">
                  {count === null
                    ? form.when === 'at'
                      ? T.schedule
                      : T.send
                    : form.when === 'at'
                      ? T.scheduleTo(count)
                      : T.sendTo(count)}
                </Button>
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>{T.sentHistoryTitle}</CardTitle>
            </CardHeader>
            <CardContent>
              {history.length === 0 ? (
                <Empty>{T.noSentYet}</Empty>
              ) : (
                <ul className="divide-y">
                  {history.map((h) => {
                    const at = historyAt(h);
                    return (
                      <li key={h.id} className="flex flex-col gap-2 py-3">
                        <div className="flex flex-col gap-1 sm:flex-row sm:justify-between">
                          <span className="min-w-0 break-words text-sm font-bold">{h.title}</span>
                          <span className="text-muted-foreground flex shrink-0 flex-wrap items-center gap-x-2 text-xs">
                            <Badge variant={h.status === 'canceled' ? 'outline' : 'secondary'}>
                              {T.statusLabel[h.status]}
                            </Badge>
                            {at && <span>{mdhm(at)}</span>}
                            <span>{T.recipientCountSuffix(h.recipientCount)}</span>
                            {h.readCount !== undefined && (
                              <span>{T.readCountSuffix(T.readCount(h.readCount))}</span>
                            )}
                            {(h.attachments?.length ?? 0) > 0 && (
                              <span>
                                {T.attachmentCountSuffix(
                                  T.attachmentCount(h.attachments?.length ?? 0),
                                )}
                              </span>
                            )}
                          </span>
                        </div>
                        <div>
                          <Button variant="outline" size="sm" onClick={() => setViewing(h)}>
                            {T.viewContent}
                          </Button>
                        </div>
                        {h.canManage && h.status === 'scheduled' && (
                          <div>
                            <Button
                              variant="outline"
                              size="sm"
                              disabled={pending}
                              onClick={() => void cancel(h)}
                            >
                              {T.cancelSchedule}
                            </Button>
                          </div>
                        )}
                        {h.canManage && h.status === 'sent' && (
                          <div>
                            <Button variant="outline" size="sm" onClick={() => setReading(h)}>
                              {T.readStatus}
                            </Button>
                          </div>
                        )}
                      </li>
                    );
                  })}
                </ul>
              )}
            </CardContent>
          </Card>

          {reading && <ReadStatusDialog announcement={reading} onClose={() => setReading(null)} />}
          {viewing && (
            <NoticeDialog
              notice={{
                title: viewing.title,
                body: viewing.body,
                link: viewing.link,
                at: historyAt(viewing),
                attachments: viewing.attachments,
              }}
              onClose={() => setViewing(null)}
            />
          )}
        </>
      )}
    </Page>
  );
}

/** 送った配信の宛先と既読（未読が先・名前の順は API の順のまま）。送った人と管理者だけ見られる */
function ReadStatusDialog({
  announcement,
  onClose,
}: {
  announcement: AnnouncementSummary;
  onClose: () => void;
}) {
  const [data, setData] = useState<AnnouncementRecipients | null>(null);
  const [failed, setFailed] = useState('');

  useEffect(() => {
    let alive = true;
    announcementApi
      .recipients(announcement.id)
      .then((r) => {
        if (alive) setData(r);
      })
      .catch((e: unknown) => {
        if (alive) setFailed(e instanceof Error ? e.message : String(e));
      });
    return () => {
      alive = false;
    };
  }, [announcement.id]);

  const items = data?.items ?? [];
  const unread = items.filter((r) => !r.read);
  const read = items.filter((r) => r.read);

  const list = (rows: typeof items) => (
    <ul className="divide-y rounded-md border">
      {rows.map((r, i) => (
        <li key={`${r.displayName}-${i}`} className="px-3 py-2 text-sm">
          <span className="break-words font-bold">{r.displayName}</span>
          {r.participations.length > 0 && (
            <span className="text-muted-foreground ml-2 text-xs break-words">
              {r.participations.join('、')}
            </span>
          )}
        </li>
      ))}
    </ul>
  );

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{T.readStatusTitle}</DialogTitle>
          <DialogDescription className="break-words">{announcement.title}</DialogDescription>
        </DialogHeader>
        {failed && <ErrorAlert>{failed}</ErrorAlert>}
        {!data && !failed && <p className="text-muted-foreground text-sm">{T.readStatusLoading}</p>}
        {data && (
          <div className="space-y-4">
            <section className="space-y-2">
              <h3 className="text-sm font-bold">
                {T.unread}（{unread.length}）
              </h3>
              {unread.length === 0 ? <Empty>{T.nobodyListed}</Empty> : list(unread)}
            </section>
            <section className="space-y-2">
              <h3 className="text-sm font-bold">
                {T.read}（{read.length}）
              </h3>
              {read.length === 0 ? <Empty>{T.nobodyListed}</Empty> : list(read)}
            </section>
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}
