import { PersonAvatar } from '@/components/PersonAvatar';
import { mdhm } from '@/lib/datetime';
import { submissionApi, type SubmissionComment } from '@/lib/submissions';
import { Button, Textarea } from '@kosensai/ui';
import { useEffect, useState, type ReactNode } from 'react';
import { AttributedText, AuthorLegend } from './AttributedText';
import { REVEAL_EVENT } from './FormContext';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.formsCommentsPanel;

export type CommentTarget = { pointer: string; label: string };

/** 書いた人の立場（団体の側か審査の側か）。名前は見る人が見てよいときだけ来る */
export type CommentAuthor = Pick<
  SubmissionComment,
  'authorId' | 'authorSide' | 'mine' | 'authorName'
>;
type CommentView = SubmissionComment;

/** 書いた人の印（「審査者」「団体」・名前・「自分」）。名前が来たときだけ名前を出す */
export function AuthorMark({ c }: { c: CommentAuthor }) {
  const side =
    c.authorSide === 'reviewer'
      ? T.reviewerAuthor
      : c.authorSide === 'submitter'
        ? TEXTS.common.backOrgs
        : '';
  const parts = [side, c.authorName, c.mine ? T.selfAuthor : ''].filter(
    (x) => x !== undefined && x !== '',
  );
  if (parts.length === 0) return null;
  return (
    <span className="text-muted-foreground inline-flex items-center gap-1.5 text-xs break-words">
      {c.authorName && (
        <PersonAvatar personId={c.authorId} name={c.authorName} className="size-6" />
      )}
      <span>{parts.join(T.authorSeparator)}</span>
    </span>
  );
}

/** 項目のページ内の位置へ移る（data-pointer の目印を探す） */
/**
 * 項目へ移って、見えるところに寄せてフォーカスする。閉じている表の行（や、まだ描かれていない項目）は、
 * REVEAL_EVENT で開いてもらい、描かれるまで数回待つ。
 */
export function scrollToPointer(pointer: string) {
  let tries = 0;
  const find = () =>
    Array.from(document.querySelectorAll<HTMLElement>('[data-pointer]')).find(
      (n) => n.dataset.pointer === pointer,
    );
  const tick = () => {
    const el = find();
    if (el) {
      el.scrollIntoView({ block: 'center', behavior: 'smooth' });
      el.querySelector<HTMLElement>('input,textarea,button')?.focus({ preventScroll: true });
      return;
    }
    if (tries++ >= 10) return;
    window.dispatchEvent(new CustomEvent(REVEAL_EVENT, { detail: pointer }));
    setTimeout(tick, 50);
  };
  tick();
}

/**
 * コメント（11-FR-40・41）。項目ごとのスレッドを、作成の順に。返信できる。
 * 本人の下書きは端末に保存しない（コメントの文面もこの画面の中だけ）。
 */
export function CommentsPanel({
  submissionId,
  labelOf,
  target,
  onClearTarget,
  onLoaded,
  onCount,
  onTotal,
  onRoots,
  onAllRoots,
  onResolve,
  resolveLabel,
  onJump,
  draft,
  reloadKey = 0,
}: {
  submissionId: string;
  labelOf: (pointer: string) => string;
  target: CommentTarget | null;
  onClearTarget: () => void;
  onLoaded: (pointers: Set<string>) => void;
  /** 未解決の根のコメントの数を知らせる（審査の画面で、指摘の件数を出すため） */
  onCount?: (openRoots: number) => void;
  /** 根のコメントの全部の数（直した分を含む）。団体の「あと N か所」の進みに使う */
  onTotal?: (roots: number) => void;
  /** 未解決の根のコメントを知らせる（項目の下に指摘を出すため） */
  onRoots?: (roots: SubmissionComment[]) => void;
  /** 根のコメントの全部（直した分を含む）。団体の「直すところ」の一覧に使う */
  onAllRoots?: (roots: SubmissionComment[]) => void;
  /** 審査の画面だけ: スレッドを解決にする（根のコメントに出す） */
  onResolve?: (commentId: string) => Promise<void>;
  /** 解決のボタンの文字（団体の「直した」。既定は「解決にする」） */
  resolveLabel?: string;
  /** 項目へ移る（別のページ・閉じた行を開くのは、呼び出し側か REVEAL_EVENT が行う）。なければ直接寄せる */
  onJump?: (pointer: string) => void;
  /** 審査の担当が審査中のとき: 書く欄の代わりに審査の下書きを出し、返信も下書きにする */
  draft?: {
    /** 下書きの入力（審査の画面では、右の欄に別に出すので省く） */
    panel?: ReactNode;
    reply: (pointer: string, parentId: string, body: string) => Promise<void>;
  };
  /** 親が変えると、コメントを取り直す（下書きが公開されたあと） */
  reloadKey?: number;
}) {
  const [items, setItems] = useState<CommentView[] | null>(null);
  const [body, setBody] = useState('');
  const [replyTo, setReplyTo] = useState<string | null>(null);
  const [replyBody, setReplyBody] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const load = () =>
    submissionApi.comments(submissionId).then(
      (list) => {
        setItems(list);
        onLoaded(new Set(list.filter((c) => !c.resolvedAt).map((c) => c.pointer)));
        onCount?.(list.filter((c) => !c.parentId && !c.resolvedAt).length);
        onTotal?.(list.filter((c) => !c.parentId).length);
        onRoots?.(list.filter((c) => !c.parentId && !c.resolvedAt));
        onAllRoots?.(list.filter((c) => !c.parentId));
      },
      () => setError(T.loadCommentsFailed),
    );

  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => void load(), [submissionId, reloadKey]);

  const resolve = async (id: string) => {
    if (!onResolve) return;
    setBusy(true);
    setError('');
    try {
      await onResolve(id);
      await load();
    } catch {
      setError(T.resolveFailed);
    } finally {
      setBusy(false);
    }
  };

  const post = async (pointer: string, text: string, parentId?: string) => {
    if (text.trim() === '') return;
    setBusy(true);
    setError('');
    try {
      if (draft && parentId) {
        // 審査の下書きの返信（公開は判断か「今すぐ公開」のあと）
        await draft.reply(pointer, parentId, text);
        setReplyTo(null);
        setReplyBody('');
        return;
      }
      await submissionApi.addComment(submissionId, { pointer, parentId, body: text });
      await load();
      if (parentId) {
        setReplyTo(null);
        setReplyBody('');
      } else {
        setBody('');
        onClearTarget();
      }
    } catch {
      setError(T.postFailed);
    } finally {
      setBusy(false);
    }
  };

  const roots = (items ?? []).filter((c) => !c.parentId);
  const pointers = [...new Set(roots.map((c) => c.pointer))];

  return (
    <section aria-label={T.commentsAria} className="space-y-4">
      <h2 className="text-lg font-bold">{T.commentsAria}</h2>
      {draft ? (
        (draft.panel ?? null)
      ) : (
        <div className="space-y-2">
          <p className="text-muted-foreground text-sm break-words">
            {target ? T.jumpToItemLabel(target.label) : T.jumpToOverall}
            {T.commentsSuffix}
            {target && (
              <Button
                variant="ghost"
                size="sm"
                className="ml-1 h-11 sm:h-8"
                onClick={onClearTarget}
              >
                {T.clearItemSelection}
              </Button>
            )}
          </p>
          <Textarea
            aria-label={T.commentBodyAria}
            value={body}
            maxLength={2000}
            rows={3}
            onChange={(e) => setBody(e.target.value)}
            className="text-base sm:text-sm"
          />
          <Button
            className="h-11 w-full sm:w-auto"
            disabled={busy || body.trim() === ''}
            onClick={() => void post(target?.pointer ?? '', body)}
          >
            {T.sendComment}
          </Button>
        </div>
      )}
      {error && <p className="text-destructive text-sm">{error}</p>}
      {items === null && !error && <p className="text-muted-foreground text-sm">{T.loadingText}</p>}
      {items !== null && roots.length === 0 && (
        <p className="text-muted-foreground text-sm">{T.noComments}</p>
      )}
      {pointers.map((p) => (
        <div key={p || 'all'} className="space-y-3">
          <div className="flex items-center justify-between gap-2">
            <h3 className="min-w-0 text-sm font-medium break-words">
              {p ? labelOf(p) : T.overallLabel}
            </h3>
            {p && (
              <Button
                variant="ghost"
                size="sm"
                className="h-11 shrink-0 sm:h-8"
                onClick={() => (onJump ? onJump(p) : scrollToPointer(p))}
              >
                {T.gotoItem}
              </Button>
            )}
          </div>
          {roots
            .filter((r) => r.pointer === p)
            .map((r) => (
              <div key={r.id} className="bg-card space-y-2 rounded-lg border p-3">
                <CommentText c={r} />
                <p className="text-muted-foreground flex flex-wrap items-center gap-x-2 text-xs">
                  <AuthorMark c={r} />
                  <span>{mdhm(r.createdAt)}</span>
                  {r.resolvedAt && <span>{T.resolvedSuffix}</span>}
                </p>
                {(items ?? [])
                  .filter((c) => c.parentId === r.id)
                  .map((c) => (
                    <div key={c.id} className="border-muted ml-3 space-y-1 border-l-2 pl-3">
                      <CommentText c={c} />
                      <p className="text-muted-foreground flex flex-wrap items-center gap-x-2 text-xs">
                        <AuthorMark c={c} />
                        <span>{mdhm(c.createdAt)}</span>
                      </p>
                    </div>
                  ))}
                {onResolve && !r.resolvedAt && (
                  <Button
                    variant="ghost"
                    size="sm"
                    className="h-11 sm:h-8"
                    disabled={busy}
                    onClick={() => void resolve(r.id)}
                  >
                    {resolveLabel ?? T.markResolved}
                  </Button>
                )}
                {replyTo === r.id ? (
                  <div className="space-y-2">
                    <Textarea
                      aria-label={T.replyBodyAria}
                      rows={2}
                      maxLength={2000}
                      value={replyBody}
                      onChange={(e) => setReplyBody(e.target.value)}
                      className="text-base sm:text-sm"
                    />
                    <div className="flex gap-2">
                      <Button
                        className="h-11 sm:h-8"
                        disabled={busy || replyBody.trim() === ''}
                        onClick={() => void post(r.pointer, replyBody, r.id)}
                      >
                        {T.sendReply}
                      </Button>
                      <Button
                        variant="ghost"
                        className="h-11 sm:h-8"
                        onClick={() => setReplyTo(null)}
                      >
                        {T.cancelReply}
                      </Button>
                    </div>
                  </div>
                ) : (
                  <Button
                    variant="ghost"
                    size="sm"
                    className="h-11 sm:h-8"
                    onClick={() => setReplyTo(r.id)}
                  >
                    {T.replyButton}
                  </Button>
                )}
              </div>
            ))}
        </div>
      ))}
    </section>
  );
}

/** コメントの本文。書いた人の部分があれば、人ごとに分けて出す（審査の側だけ来る） */
function CommentText({ c }: { c: CommentView }) {
  if (!c.segments?.length) {
    return <p className="text-sm break-words whitespace-pre-wrap">{c.body}</p>;
  }
  return (
    <div className="space-y-1">
      <p className="text-sm">
        <AttributedText segments={c.segments} text={c.body} />
      </p>
      <AuthorLegend segments={c.segments} />
    </div>
  );
}
