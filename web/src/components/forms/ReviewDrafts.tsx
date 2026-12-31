import { TEXTS } from '@/lib/texts';
import { useConfirm } from '@/components/ConfirmDialog';
import { ProblemError } from '@/lib/auth';
import { mdhm } from '@/lib/datetime';
import { ConflictError } from '@/lib/draftSaver';
import { reviewDraftApi, type ReviewDraft, type ReviewDraftList } from '@/lib/reviewDrafts';
import { Button, Textarea } from '@kosensai/ui';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { AttributedText, AuthorLegend } from './AttributedText';
import type { CommentTarget } from './CommentsPanel';

const T = TEXTS.formsReviewDrafts;

/** 取り直す周期（画面が見えているとき） */
const POLL_MS = 10_000;

/** 編集中の下書き。文は取り直しで消さない */
type Editing = {
  id: string;
  /** 編集を始めたときの下書き（消されたあとも、項目の名前と種類を出すのに使う） */
  snapshot: ReviewDraft;
  text: string;
  /** 編集を始めたときの本文（未保存かどうかに使う） */
  original: string;
  /** 編集を始めたときの版（保存はこの版で送る。食い違えば相手の内容を出す） */
  baseVersion: number;
  /** 保存で版が食い違ったときの、相手の今の下書き */
  theirs: ReviewDraft | null;
  /** 編集中に相手が消した */
  gone: boolean;
};

/** 下書きの項目の名前（返信は根の項目へ） */
function labelOfDraft(d: ReviewDraft, labelOf: (pointer: string) => string): string {
  if (d.parentId)
    return T.replyToDraftLabel(d.pointer ? labelOf(d.pointer) : T.wholeFormDraftLabel);
  return d.pointer ? labelOf(d.pointer) : T.wholeFormDraftLabel;
}

/**
 * 審査の下書き（11-FR-37・38）。今の段の担当が、段の中で共有して書く。
 * 同じ段の担当だけに見え、判断か「今すぐ公開」で提出者に公開される。
 */
export function ReviewDrafts({
  submissionId,
  labelOf,
  target,
  onClearTarget,
  refreshKey,
  onPublished,
  onStale,
  onDirtyChange,
}: {
  submissionId: string;
  labelOf: (pointer: string) => string;
  /** 入力中の項目（コメントの宛先）。なければ全体 */
  target: CommentTarget | null;
  onClearTarget: () => void;
  /** 親が変えると取り直す（返信の下書きを足したあと） */
  refreshKey: number;
  /** 今すぐ公開したあと（コメントの一覧を取り直す） */
  onPublished: () => void;
  /** 段が変わった（この画面の担当でなくなった）。画面を読み直す */
  onStale: () => void;
  /** 編集中で未保存の下書きがあるか（判断や移動を止めるのに使う） */
  onDirtyChange: (dirty: boolean) => void;
}) {
  const confirm = useConfirm();
  const [list, setList] = useState<ReviewDraftList | null>(null);
  const [loadError, setLoadError] = useState('');
  const [body, setBody] = useState('');
  const [asReason, setAsReason] = useState(false);
  const [composeError, setComposeError] = useState('');
  const [busy, setBusy] = useState(false);
  const [editing, setEditing] = useState<Editing | null>(null);
  const [editError, setEditError] = useState('');
  const [notice, setNotice] = useState('');

  /** 最初に読んだ段。変わったら、段が終わっている */
  const stageRef = useRef<number | null>(null);
  const dirtyRef = useRef(false);
  /** 段が終わった。書きかけの文があるときは、消さずに知らせるだけにする */
  const stale = () => {
    if (dirtyRef.current) setLoadError(TEXTS.review.stageEnded);
    else onStale();
  };

  // 取り直す（編集中の文は残す。消されたものは gone にする）
  const refresh = async (): Promise<void> => {
    try {
      const next = await reviewDraftApi.list(submissionId);
      // 審査が終わったか、次の段へ進んだ。前の段の下書きを残さない
      if (!next.canEdit || (stageRef.current ?? next.stagePosition) !== next.stagePosition)
        return stale();
      stageRef.current = next.stagePosition;
      setList(next);
      setLoadError('');
      setEditing((e) => (e && !next.items.some((d) => d.id === e.id) ? { ...e, gone: true } : e));
    } catch (e) {
      if (e instanceof ProblemError && e.status === 404) return stale();
      setLoadError(T.draftLoadFailed);
    }
  };

  // 取り直し: 入ったとき・親が変えたとき・10秒ごと（見えているとき）・フォーカスが戻ったとき
  useEffect(() => {
    void refresh();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [submissionId, refreshKey]);
  useEffect(() => {
    const tick = () => {
      if (!document.hidden) void refresh();
    };
    const timer = setInterval(tick, POLL_MS);
    window.addEventListener('focus', tick);
    return () => {
      clearInterval(timer);
      window.removeEventListener('focus', tick);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [submissionId]);

  // 足していない文・未保存の編集があるかを親へ知らせる
  const dirty = body.trim() !== '' || (editing !== null && editing.text !== editing.original);
  dirtyRef.current = dirty;
  useEffect(() => {
    onDirtyChange(dirty);
  }, [dirty, onDirtyChange]);
  // 画面を離れるときに、未保存の編集を消さない（アンマウントで通知だけ止める）
  const onDirtyRef = useRef(onDirtyChange);
  onDirtyRef.current = onDirtyChange;
  useEffect(() => () => onDirtyRef.current(false), []);

  const act = async (fn: () => Promise<unknown>, fail: (e: unknown) => void) => {
    setBusy(true);
    try {
      await fn();
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  };

  const add = () => {
    const text = body.trim();
    if (text === '') return;
    if (asReason) {
      setComposeError('');
      void act(
        () =>
          reviewDraftApi.create(submissionId, { kind: 'reason', body: text }).then(() => {
            setBody('');
            setAsReason(false);
            return refresh();
          }),
        (e) => reasonFailed(e),
      );
      return;
    }
    setComposeError('');
    void act(
      () =>
        reviewDraftApi
          .create(submissionId, { kind: 'comment', pointer: target?.pointer ?? '', body: text })
          .then(() => {
            setBody('');
            return refresh();
          }),
      (e) => addFailed(e),
    );
  };

  const reasonFailed = (e: unknown) => {
    if (e instanceof ConflictError) {
      setComposeError(T.draftAlreadyExists);
      void refresh();
      return;
    }
    if (e instanceof ProblemError && e.status === 404) return onStale();
    setComposeError(e instanceof Error ? e.message : T.draftAddFailed);
  };
  const addFailed = (e: unknown) => {
    if (e instanceof ProblemError && e.status === 404) return onStale();
    setComposeError(e instanceof Error ? e.message : T.draftAddFailed);
  };

  const startEdit = (d: ReviewDraft) => {
    setEditError('');
    setEditing({
      id: d.id,
      snapshot: d,
      text: d.body,
      original: d.body,
      baseVersion: d.version,
      theirs: null,
      gone: false,
    });
  };

  /** 保存。版が違えば相手の今の下書きを出し、どちらの文を残すかを選ばせる */
  const saveEdit = () => {
    if (!editing) return;
    const text = editing.text.trim();
    if (text === '') {
      setEditError(T.draftBodyRequired);
      return;
    }
    setEditError('');
    void act(
      () =>
        reviewDraftApi.update(editing.id, editing.baseVersion, text).then(() => {
          setEditing(null);
          return refresh();
        }),
      (e) => {
        saveFailed(e, editing.id);
      },
    );
  };

  /** 保存できなかった。版の違いなら相手の今の内容を出し、消されていれば文を残して知らせる */
  const saveFailed = (e: unknown, id: string) => {
    if (e instanceof ConflictError) {
      void reviewDraftApi.list(submissionId).then(
        (next) => {
          if (!next.canEdit) return stale();
          setList(next);
          const theirs = next.items.find((d) => d.id === id) ?? null;
          setEditing((cur) => cur && { ...cur, theirs, gone: theirs === null });
        },
        () => setEditError(T.draftFetchLatestFailed),
      );
      return;
    }
    if (e instanceof ProblemError && e.status === 404) {
      setEditing((cur) => (cur ? { ...cur, theirs: null, gone: true } : cur));
      void refresh();
      return;
    }
    setEditError(e instanceof Error ? e.message : TEXTS.common.saveFailed);
  };

  /** 相手の内容の上に、自分の内容で保存する（相手の今の版で） */
  const overwrite = () => {
    if (!editing?.theirs) return;
    const text = editing.text.trim();
    if (text === '') return;
    const theirs = editing.theirs;
    void act(
      () =>
        reviewDraftApi.update(theirs.id, theirs.version, text).then(() => {
          setEditing(null);
          setNotice(T.overwriteWithMine);
          return refresh();
        }),
      (e) => saveFailed(e, theirs.id),
    );
  };

  /** 相手の内容を読み込む（自分の文は、編集欄を入れ替えるまで残す） */
  const loadTheirs = () => {
    if (!editing?.theirs) return;
    const theirs = editing.theirs;
    setEditing({
      id: theirs.id,
      snapshot: theirs,
      text: theirs.body,
      original: theirs.body,
      baseVersion: theirs.version,
      theirs: null,
      gone: false,
    });
  };

  /** 消えた下書きの文を、新しい下書きとして足す */
  const addAgain = () => {
    if (!editing) return;
    const text = editing.text.trim();
    if (text === '') return;
    const old = editing.snapshot;
    void act(
      () =>
        reviewDraftApi
          .create(submissionId, {
            kind: old.kind,
            ...(old.kind === 'comment'
              ? { pointer: old.pointer, ...(old.parentId ? { parentId: old.parentId } : {}) }
              : {}),
            body: text,
          })
          .then(() => {
            setEditing(null);
            return refresh();
          }),
      (e) => setEditError(e instanceof Error ? e.message : T.draftAddAgainFailed),
    );
  };

  const publish = async (d: ReviewDraft) => {
    const ok = await confirm({
      title: T.publishCommentConfirmTitle,
      description: T.publishCommentDescription,
      confirmLabel: TEXTS.common.publish,
    });
    if (!ok) return;
    void act(
      () =>
        reviewDraftApi.publish(d.id, d.version).then(() => {
          setNotice(T.commentPublished);
          onPublished();
          return refresh();
        }),
      (e) => {
        if (e instanceof ConflictError) {
          setNotice(T.draftChangedReload);
          void refresh();
          return;
        }
        if (e instanceof ProblemError && e.status === 404) return onStale();
        setNotice(e instanceof Error ? e.message : T.draftPublishFailed);
      },
    );
  };

  const remove = async (d: ReviewDraft) => {
    const ok = await confirm({
      title: T.deleteDraftConfirmTitle,
      description: T.deleteDraftConfirmDescription,
      confirmLabel: TEXTS.common.erase,
      destructive: true,
    });
    if (!ok) return;
    void act(
      () => reviewDraftApi.remove(d.id, d.version).then(() => refresh()),
      (e) => {
        if (e instanceof ConflictError) {
          setNotice(T.draftChangedReload);
          void refresh();
          return;
        }
        setNotice(e instanceof Error ? e.message : T.draftDeleteFailed);
      },
    );
  };

  const reason = list?.items.find((d) => d.kind === 'reason') ?? null;
  const comments = list?.items.filter((d) => d.kind === 'comment') ?? [];

  return (
    <section aria-label={T.reviewDraftsAriaLabel} className="space-y-3">
      <div className="space-y-2">
        <h3 className="text-sm font-medium">{T.reviewDraftsAriaLabel}</h3>
        <p className="text-muted-foreground text-xs break-words">{T.reviewDraftsVisibility}</p>
        <p className="text-muted-foreground text-sm break-words">
          {target ? T.scopeToLabel(target.label) : T.scopeToWhole}
          {target && (
            <Button variant="ghost" size="sm" className="ml-1 h-11 sm:h-8" onClick={onClearTarget}>
              {T.scopeBackToWhole}
            </Button>
          )}
        </p>
        <label className="flex items-center gap-2 text-sm">
          <input
            type="checkbox"
            className="size-5 sm:size-4"
            checked={asReason}
            onChange={(e) => setAsReason(e.target.checked)}
          />
          {TEXTS.reviewDrafts.reasonToggle}
        </label>
        <Textarea
          aria-label={TEXTS.reviewDrafts.draftContent}
          value={body}
          maxLength={2000}
          rows={3}
          onChange={(e) => setBody(e.target.value)}
          className="text-base sm:text-sm"
        />
        {composeError && (
          <p role="alert" className="text-destructive text-sm break-words">
            {composeError}
          </p>
        )}
        <Button
          className="h-11 w-full sm:w-auto"
          disabled={busy || body.trim() === ''}
          onClick={add}
        >
          {TEXTS.reviewDrafts.addDraft}
        </Button>
      </div>

      {notice && (
        <p role="status" className="text-muted-foreground text-sm break-words">
          {notice}
        </p>
      )}
      {loadError && <p className="text-destructive text-sm">{loadError}</p>}
      {list === null && !loadError && (
        <p className="text-muted-foreground text-sm">{T.loadingText}</p>
      )}

      {reason && (
        <DraftCard title={T.reviewReasonHeading} draft={reason} editing={editing?.id === reason.id}>
          {editing?.id === reason.id ? (
            <EditBox
              editing={editing}
              error={editError}
              busy={busy}
              onText={(text) => setEditing({ ...editing, text })}
              onSave={saveEdit}
              onCancel={() => {
                setEditing(null);
                setEditError('');
              }}
              onOverwrite={overwrite}
              onLoadTheirs={loadTheirs}
              onAddAgain={addAgain}
            />
          ) : (
            <DraftActions
              busy={busy}
              onEdit={() => startEdit(reason)}
              onRemove={() => void remove(reason)}
              onPublish={null}
            />
          )}
        </DraftCard>
      )}

      {list !== null && comments.length === 0 && !reason && (
        <p className="text-muted-foreground text-sm">{TEXTS.reviewDrafts.noDrafts}</p>
      )}
      {/* 編集中の下書きが相手に消された: 文を残したまま、項目の名前を出す */}
      {editing?.gone && !list?.items.some((d) => d.id === editing.id) && (
        <DraftCard
          title={
            editing.snapshot.kind === 'reason'
              ? T.reviewReasonHeading
              : labelOfDraft(editing.snapshot, labelOf)
          }
          draft={editing.snapshot}
          editing
        >
          <EditBox
            editing={editing}
            error={editError}
            busy={busy}
            onText={(text) => setEditing({ ...editing, text })}
            onSave={saveEdit}
            onCancel={() => {
              setEditing(null);
              setEditError('');
            }}
            onOverwrite={overwrite}
            onLoadTheirs={loadTheirs}
            onAddAgain={addAgain}
          />
        </DraftCard>
      )}
      {comments.map((d) => (
        <DraftCard
          key={d.id}
          title={labelOfDraft(d, labelOf)}
          draft={d}
          editing={editing?.id === d.id}
        >
          {editing?.id === d.id ? (
            <EditBox
              editing={editing}
              error={editError}
              busy={busy}
              onText={(text) => setEditing({ ...editing, text })}
              onSave={saveEdit}
              onCancel={() => {
                setEditing(null);
                setEditError('');
              }}
              onOverwrite={overwrite}
              onLoadTheirs={loadTheirs}
              onAddAgain={addAgain}
            />
          ) : (
            <DraftActions
              busy={busy}
              onEdit={() => startEdit(d)}
              onRemove={() => void remove(d)}
              onPublish={() => void publish(d)}
            />
          )}
        </DraftCard>
      ))}
    </section>
  );
}

/** 一つの下書きの表示（書いた人ごとの色分け・最後に編集した人と時刻） */
function DraftCard({
  title,
  draft,
  editing,
  children,
}: {
  title: string;
  draft: ReviewDraft;
  /** 編集中は本文を出さず、編集の欄を出す */
  editing: boolean;
  children: ReactNode;
}) {
  const last = draft.editors[0];
  return (
    <div className="bg-card space-y-2 rounded-lg border p-3">
      <h4 className="text-sm font-medium break-words">{title}</h4>
      {!editing && (
        <>
          <div className="text-sm">
            <AttributedText segments={draft.segments} text={draft.body} />
          </div>
          <AuthorLegend segments={draft.segments} />
        </>
      )}
      {last && (
        <p className="text-muted-foreground text-xs break-words">
          {TEXTS.reviewDrafts.lastEditedBy} {last.name}
          {last.mine && TEXTS.reviewDrafts.mine}
          {T.draftBullet}
          {mdhm(last.at)}
        </p>
      )}
      {children}
    </div>
  );
}

/** 編集中のときの欄（保存・やめる。版が違えば相手の内容を出し、選ばせる。消されていれば文を残す） */
function EditBox({
  editing,
  error,
  busy,
  onText,
  onSave,
  onCancel,
  onOverwrite,
  onLoadTheirs,
  onAddAgain,
}: {
  editing: Editing;
  error: string;
  busy: boolean;
  onText: (text: string) => void;
  onSave: () => void;
  onCancel: () => void;
  onOverwrite: () => void;
  onLoadTheirs: () => void;
  onAddAgain: () => void;
}) {
  return (
    <div className="space-y-2">
      {editing.gone && (
        <p role="alert" className="text-sm break-words">
          {TEXTS.reviewDrafts.erasedByOther}
        </p>
      )}
      {editing.theirs && (
        <div className="bg-muted/50 space-y-2 rounded-md border p-2">
          <p className="text-sm break-words">{T.savedByOthersFirst}</p>
          <div className="text-sm">
            <AttributedText segments={editing.theirs.segments} text={editing.theirs.body} />
          </div>
          <AuthorLegend segments={editing.theirs.segments} />
          <div className="flex flex-col gap-2 sm:flex-row">
            <Button variant="outline" className="h-11 sm:h-8" disabled={busy} onClick={onOverwrite}>
              {TEXTS.reviewDrafts.overwriteWithMine}
            </Button>
            <Button
              variant="outline"
              className="h-11 sm:h-8"
              disabled={busy}
              onClick={onLoadTheirs}
            >
              {TEXTS.reviewDrafts.loadTheirs}
            </Button>
          </div>
        </div>
      )}
      <Textarea
        aria-label={TEXTS.reviewDrafts.editDraft}
        value={editing.text}
        maxLength={2000}
        rows={3}
        onChange={(e) => onText(e.target.value)}
        className="text-base sm:text-sm"
      />
      {error && (
        <p role="alert" className="text-destructive text-sm break-words">
          {error}
        </p>
      )}
      <div className="flex flex-wrap gap-2">
        {editing.gone ? (
          <Button className="h-11 sm:h-8" disabled={busy} onClick={onAddAgain}>
            {T.addAsNew}
          </Button>
        ) : (
          <Button className="h-11 sm:h-8" disabled={busy} onClick={onSave}>
            {TEXTS.common.save}
          </Button>
        )}
        <Button variant="ghost" className="h-11 sm:h-8" onClick={onCancel}>
          {T.cancelEdit}
        </Button>
      </div>
    </div>
  );
}

/** 編集・今すぐ公開・消す（理由は公開できないので、公開は出さない） */
function DraftActions({
  busy,
  onEdit,
  onRemove,
  onPublish,
}: {
  busy: boolean;
  onEdit: () => void;
  onRemove: () => void;
  onPublish: (() => void) | null;
}) {
  return (
    <div className="flex flex-wrap gap-1">
      <Button variant="ghost" size="sm" className="h-11 sm:h-8" disabled={busy} onClick={onEdit}>
        {TEXTS.common.edit}
      </Button>
      {onPublish && (
        <Button
          variant="ghost"
          size="sm"
          className="h-11 sm:h-8"
          disabled={busy}
          onClick={onPublish}
        >
          {TEXTS.reviewDrafts.publishNow}
        </Button>
      )}
      <Button variant="ghost" size="sm" className="h-11 sm:h-8" disabled={busy} onClick={onRemove}>
        {TEXTS.common.erase}
      </Button>
    </div>
  );
}
