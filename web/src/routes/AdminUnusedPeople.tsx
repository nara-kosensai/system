import { PersonAvatar } from '@/components/PersonAvatar';
import { useState } from 'react';
import { useLoaderData, useRevalidator } from 'react-router';
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Badge,
  Button,
  Checkbox,
  Input,
} from '@kosensai/ui';
import { Empty, ErrorAlert, Notice, Page, PageHeader } from '@/components/Page';
import { AFFILIATION_LABEL } from '@/lib/invite';
import {
  unusedApi,
  type DeleteUnusedResult,
  type SkipReason,
  type UnusedPerson,
} from '@/lib/inviteApi';
import { TEXTS } from '@/lib/texts';
import { useAction } from '@/lib/useAction';

const T = TEXTS.adminUnusedPeople;

export type AdminUnusedPeopleData = { people: UnusedPerson[] };

/** 一度に送る人数（サーバーの上限は500） */
const CHUNK = 200;

const REASON: Record<SkipReason, string> = TEXTS.unusedPeople.reason;

/**
 * 招待コードを一度も使っていない人の一括削除（10-FR-54）。
 * 管理画面や CSV で登録したスタッフもここに出るので、初めは誰も選ばない。選んで、確認の言葉を打ってから消す。
 */
export function AdminUnusedPeople() {
  const { people } = useLoaderData<AdminUnusedPeopleData>();
  const { revalidate } = useRevalidator();
  const { run, pending, error } = useAction();
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [open, setOpen] = useState(false);
  const [typed, setTyped] = useState('');
  const [result, setResult] = useState<(DeleteUnusedResult & { names: string[] }) | null>(null);

  const selectable = people.filter((p) => !p.soleRepresentative);
  // 取り直して一覧から消えた人は、選んだ中に数えない
  const chosen = selectable.filter((p) => picked.has(p.personId));
  const all = selectable.length > 0 && chosen.length === selectable.length;

  const close = () => {
    setOpen(false);
    setTyped('');
  };

  const remove = async () => {
    const total: DeleteUnusedResult = { deleted: 0, skipped: [] };
    const ids = chosen.map((p) => p.personId);
    await run(async () => {
      for (let i = 0; i < ids.length; i += CHUNK) {
        const r = await unusedApi.delete(ids.slice(i, i + CHUNK));
        total.deleted += r.deleted;
        total.skipped.push(...r.skipped);
      }
    });
    // 途中で失敗しても、消した分は出す
    const nameOf = new Map(people.map((p) => [p.personId, p.displayName]));
    setResult({
      ...total,
      names: total.skipped.map((s) => `${nameOf.get(s.personId) ?? ''}: ${REASON[s.reason]}`),
    });
    setPicked(new Set());
    close();
    void revalidate();
  };

  return (
    <Page width="mid">
      <PageHeader
        title={TEXTS.unusedPeople.title}
        back={{ to: '/admin/people', label: TEXTS.common.backUsers }}
        refresh
      />
      <Notice kind="warning" title={TEXTS.unusedPeople.staffNoticeTitle}>
        {TEXTS.unusedPeople.staffNotice}
      </Notice>
      {error && <ErrorAlert>{error}</ErrorAlert>}
      {result && (
        <Notice kind="info" title={TEXTS.unusedPeople.deleted(result.deleted)}>
          {result.names.length > 0 && (
            <>
              <p>{TEXTS.unusedPeople.skippedCount(result.names.length)}</p>
              <ul className="list-disc pl-5">
                {result.names.map((n, i) => (
                  <li key={i}>{n}</li>
                ))}
              </ul>
            </>
          )}
        </Notice>
      )}
      {people.length === 0 ? (
        <Empty>{TEXTS.common.noMatch}</Empty>
      ) : (
        <>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <label className="flex min-h-11 items-center gap-3 text-sm">
              <Checkbox
                checked={all}
                disabled={selectable.length === 0}
                onCheckedChange={(v) =>
                  setPicked(v === true ? new Set(selectable.map((p) => p.personId)) : new Set())
                }
              />
              {TEXTS.unusedPeople.selectAll(chosen.length, selectable.length)}
            </label>
            <Button
              variant="destructive"
              disabled={chosen.length === 0 || pending}
              onClick={() => setOpen(true)}
            >
              {TEXTS.unusedPeople.delete}
            </Button>
          </div>
          <ul className="bg-card divide-y rounded-lg border">
            {people.map((p) => (
              <li key={p.personId}>
                <label className="flex min-h-14 items-center gap-3 px-3 py-2">
                  <Checkbox
                    checked={picked.has(p.personId) && !p.soleRepresentative}
                    disabled={p.soleRepresentative || pending}
                    aria-label={TEXTS.common.selectItem(p.displayName)}
                    onCheckedChange={(v) =>
                      setPicked((cur) => {
                        const next = new Set(cur);
                        if (v === true) next.add(p.personId);
                        else next.delete(p.personId);
                        return next;
                      })
                    }
                  />
                  <PersonAvatar personId={p.personId} name={p.displayName} />
                  <span className="min-w-0 flex-1">
                    <span className="block text-sm font-medium">{p.displayName}</span>
                    <span className="text-muted-foreground block text-xs break-all">{p.email}</span>
                    <span className="text-muted-foreground block text-xs">
                      {[AFFILIATION_LABEL[p.affiliation], ...p.belongs].join(T.separatorDot)}
                    </span>
                  </span>
                  {p.soleRepresentative && (
                    <Badge variant="outline">{TEXTS.unusedPeople.soleRepresentative}</Badge>
                  )}
                </label>
              </li>
            ))}
          </ul>
        </>
      )}
      <AlertDialog open={open} onOpenChange={(o) => !o && !pending && close()}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{TEXTS.unusedPeople.confirmTitle(chosen.length)}</AlertDialogTitle>
            <AlertDialogDescription>
              {TEXTS.unusedPeople.confirmDescription(TEXTS.unusedPeople.phrase)}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <Input
            aria-label={TEXTS.unusedPeople.phraseLabel}
            value={typed}
            onChange={(e) => setTyped(e.target.value)}
            autoComplete="off"
          />
          <AlertDialogFooter className="flex-col gap-2 sm:flex-row">
            <Button variant="outline" disabled={pending} onClick={close}>
              {TEXTS.unusedPeople.stop}
            </Button>
            <Button
              variant="destructive"
              disabled={typed.trim() !== TEXTS.unusedPeople.phrase || pending}
              onClick={() => void remove()}
            >
              {TEXTS.unusedPeople.deleteCount(chosen.length)}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Page>
  );
}
