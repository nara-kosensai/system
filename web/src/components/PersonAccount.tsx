import { useEffect, useState } from 'react';
import { fetchMe, forgetMe } from '@/api';
import {
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Dialog,
  DialogContent,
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
import { ErrorAlert, Notice } from '@/components/Page';
import { personApi } from '@/lib/adminPeople';
import type { PersonHit } from '@/lib/documentsAdmin';
import { ProblemError, reauthHref } from '@/lib/auth';
import { clearSnapshots } from '@/lib/offline';
import { tellOtherTabs } from '@/lib/impersonation';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.personAccount;
const I = TEXTS.impersonation;

/** 再認証（aal2）が要るときの問題の名前 */
const needsStepUp = (e: unknown) => e instanceof ProblemError && e.problem === 'step-up-required';

/**
 * ユーザー1人分の「アカウント」欄（管理者）。停止と再開・全端末からのログアウト・人の統合・代理操作。
 * 画面の人を、メールで Kosensai ID の人に結び付けて使う。結び付かなければ操作はできない。
 * 自分自身には代理操作を出さない。停止中の人は、サーバーが断る。
 */
export function PersonAccount({
  email,
  name,
  onChanged,
}: {
  email: string;
  name: string;
  onChanged: () => void;
}) {
  const confirm = useConfirm();
  const { run, pending, error } = useAction();
  const [personId, setPersonId] = useState<string | null | undefined>(undefined);
  const [stepUp, setStepUp] = useState(false);
  const [mergeOpen, setMergeOpen] = useState(false);
  // 今の操作者と別の人のときだけ、代理操作を出す（確かめるまでは出さない）
  const [otherThanMe, setOtherThanMe] = useState(false);

  useEffect(() => {
    let alive = true;
    personApi
      .findByEmail(email)
      .then((p) => alive && setPersonId(p?.id ?? null))
      .catch(() => alive && setPersonId(null));
    fetchMe()
      .then(
        (me) =>
          alive &&
          setOtherThanMe(
            me !== null &&
              !me.impersonator &&
              me.email.trim().toLowerCase() !== email.trim().toLowerCase(),
          ),
      )
      .catch(() => alive && setOtherThanMe(false));
    return () => {
      alive = false;
    };
  }, [email]);

  /** この人として操作を始める。確認のあと、控えを消して読み込み直す（代理操作の間の画面になる） */
  const startAs = async () => {
    if (!personId) return;
    const ok = await confirm({
      title: I.confirmTitle(name),
      description: I.confirmBody(name),
      confirmLabel: I.confirmLabel,
    });
    if (!ok) return;
    await run(() => personApi.impersonate(personId), {
      onSuccess: () => {
        forgetMe();
        clearSnapshots();
        tellOtherTabs();
        window.location.assign('/');
      },
    });
  };

  const act = async (
    title: string,
    description: string,
    confirmLabel: string,
    fn: (id: string) => Promise<unknown>,
    success: string,
  ) => {
    if (!personId) return;
    const ok = await confirm({ title, description, confirmLabel });
    if (!ok) return;
    setStepUp(false);
    let stepped = false;
    await run(
      async () => {
        try {
          return await fn(personId);
        } catch (e) {
          stepped = needsStepUp(e);
          throw e;
        }
      },
      { success, onSuccess: () => onChanged() },
    );
    setStepUp(stepped);
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-base">{T.accountTitle}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        {personId === undefined && (
          <p className="text-muted-foreground text-sm">{T.checkingLabel}</p>
        )}
        {personId === null && (
          <p className="text-muted-foreground text-sm">{T.emailAmbiguousNotice}</p>
        )}
        {personId && (
          <>
            <div className="grid grid-cols-2 gap-2">
              <Button
                variant="outline"
                className="h-11 sm:h-9"
                disabled={pending}
                onClick={() =>
                  void act(
                    T.suspendConfirmTitle(name),
                    T.suspendConfirmBody,
                    T.suspendButton,
                    (id) => personApi.suspend(id),
                    T.suspendedToast,
                  )
                }
              >
                {T.suspendButton}
              </Button>
              <Button
                variant="outline"
                className="h-11 sm:h-9"
                disabled={pending}
                onClick={() =>
                  void act(
                    T.resumeConfirmTitle(name),
                    T.resumeConfirmBody,
                    T.resumeButton,
                    (id) => personApi.activate(id),
                    T.resumedToast,
                  )
                }
              >
                {T.resumeButton}
              </Button>
            </div>
            <Button
              variant="outline"
              className="h-11 w-full sm:h-9"
              disabled={pending}
              onClick={() =>
                void act(
                  T.logoutAllConfirmTitle(name),
                  T.logoutAllConfirmBody,
                  T.logoutButton,
                  (id) => personApi.revokeSessions(id),
                  T.loggedOutToast,
                )
              }
            >
              {T.logoutAllButton}
            </Button>
            <Button
              variant="outline"
              className="h-11 w-full sm:h-9"
              disabled={pending}
              onClick={() => setMergeOpen(true)}
            >
              {T.mergeButton}
            </Button>
            {otherThanMe && (
              <Button
                variant="outline"
                className="h-11 w-full sm:h-9"
                disabled={pending}
                onClick={() => void startAs()}
              >
                {I.startButton}
              </Button>
            )}
            {error && <ErrorAlert>{error}</ErrorAlert>}
            {stepUp && (
              <Notice kind="warning" title={T.reauthRequiredTitle}>
                {T.reauthNotice}
                <a
                  className="ml-1 underline"
                  href={reauthHref(window.location.pathname + window.location.search)}
                >
                  {T.reauthLink}
                </a>
              </Notice>
            )}
            <MergeDialog
              open={mergeOpen}
              onOpenChange={setMergeOpen}
              selfId={personId}
              selfName={name}
              selfEmail={email}
              onMerged={() => {
                setMergeOpen(false);
                onChanged();
              }}
            />
          </>
        )}
      </CardContent>
    </Card>
  );
}

/** 人を統合する。確認のあと、消す人を残す人に付け替えて、すぐに消す */
function MergeDialog({
  open,
  onOpenChange,
  selfId,
  selfName,
  selfEmail,
  onMerged,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  selfId: string;
  selfName: string;
  selfEmail: string;
  onMerged: () => void;
}) {
  const [q, setQ] = useState('');
  const [hits, setHits] = useState<PersonHit[]>([]);
  const [other, setOther] = useState<PersonHit | null>(null);
  const [keep, setKeep] = useState<'self' | 'other'>('self');
  const confirm = useConfirm();
  const { run, pending, error } = useAction();

  const search = () =>
    run(() => personApi.search(q.trim()), {
      onSuccess: (r) => setHits(r.filter((p) => p.id !== selfId)),
    });

  const submit = async () => {
    if (!other) return;
    // 重複した登録は同姓同名が多いので、メールも出して見分けられるようにする
    const self = `${selfName}（${selfEmail}）`;
    const target = `${other.displayName}（${other.email}）`;
    const [keepName, dropName] = keep === 'self' ? [self, target] : [target, self];
    const ok = await confirm({
      title: T.mergeConfirmTitle,
      description: T.mergeConfirmBody(dropName, keepName),
      confirmLabel: T.mergeConfirmLabel,
      destructive: true,
    });
    if (!ok) return;
    const keepId = keep === 'self' ? selfId : other.id;
    const dropId = keep === 'self' ? other.id : selfId;
    await run(() => personApi.merge(keepId, dropId), {
      success: T.mergedToast,
      onSuccess: () => {
        setOther(null);
        setHits([]);
        setQ('');
        onMerged();
      },
    });
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        className="max-h-[90vh] overflow-y-auto sm:max-w-lg"
        aria-describedby={undefined}
      >
        <DialogHeader>
          <DialogTitle>{T.mergeDialogTitle}</DialogTitle>
        </DialogHeader>
        <p className="text-muted-foreground text-sm">{T.mergeDialogIntro}</p>
        <div className="flex gap-2">
          <Input
            placeholder={T.searchNameEmailPlaceholder}
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' && q.trim()) void search();
            }}
            aria-label={T.searchNameEmailPlaceholder}
          />
          <Button
            variant="outline"
            className="h-11 sm:h-9"
            disabled={pending || !q.trim()}
            onClick={() => void search()}
          >
            {T.searchButton}
          </Button>
        </div>
        {hits.length > 0 && (
          <ul className="max-h-48 divide-y overflow-auto rounded border">
            {hits.map((h) => (
              <li key={h.id}>
                <button
                  type="button"
                  className={`w-full px-3 py-2 text-left text-sm ${other?.id === h.id ? 'bg-muted font-medium' : ''}`}
                  onClick={() => setOther(h)}
                >
                  {h.displayName}
                  <span className="text-muted-foreground ml-2 break-all text-xs">{h.email}</span>
                </button>
              </li>
            ))}
          </ul>
        )}
        {other && (
          <div className="space-y-2">
            <Label>{T.keepWhichLabel}</Label>
            <Select value={keep} onValueChange={(v) => setKeep(v as 'self' | 'other')}>
              <SelectTrigger className="h-11 w-full sm:h-9" aria-label={T.keepPersonSelectLabel}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="self">{T.keepSelfOption(selfName, selfEmail)}</SelectItem>
                <SelectItem value="other">
                  {T.keepOtherOption(other.displayName, other.email)}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
        )}
        {error && <ErrorAlert>{error}</ErrorAlert>}
        <Button
          className="h-11 w-full sm:h-9"
          disabled={!other || pending}
          onClick={() => void submit()}
        >
          {T.mergeSubmitButton}
        </Button>
      </DialogContent>
    </Dialog>
  );
}
