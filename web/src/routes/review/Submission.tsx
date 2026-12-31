import { useIsDesktop } from '@/lib/useIsDesktop';
import { PersonAvatar } from '@/components/PersonAvatar';
import { TEXTS } from '@/lib/texts';
import { fetchMe } from '@/api';
import { useConfirm } from '@/components/ConfirmDialog';
import { AttributedText, AuthorLegend } from '@/components/forms/AttributedText';
import { CommentsPanel, type CommentTarget } from '@/components/forms/CommentsPanel';
import { ConfirmationRecords } from '@/components/forms/ConfirmationRecords';
import { FormContext, type FormCtx } from '@/components/forms/FormContext';
import { FormFields } from '@/components/forms/FormFields';
import { PdfButton } from '@/components/forms/PdfButton';
import { ReviewDrafts } from '@/components/forms/ReviewDrafts';
import { DueBadge } from '@/components/InboxAnchor';
import { Empty, ErrorAlert, Notice, Page, PageHeader, Section } from '@/components/Page';
import { ProblemError } from '@/lib/auth';
import { mdhm } from '@/lib/datetime';
import { ConflictError, DraftSaver } from '@/lib/draftSaver';
import { asNode, setIn, titleOfPointer, type Path } from '@/lib/forms/schema';
import { pagesOf } from '@/lib/forms/sections';
import { mergeDraft } from '@/lib/mergeDraft';
import { reviewDraftApi, type ReviewDraftList } from '@/lib/reviewDrafts';
import {
  DECISION_LABELS,
  fetchReviewSummary,
  reviewKindLabel,
  reviewStatusLabel,
  type ReviewDecision,
  type ReviewItem,
} from '@/lib/reviews';
import {
  canDecide,
  displayData,
  fetchReviewPage,
  filterQueue,
  queueNeighbors,
  reasonError,
  reviewApi,
  reviewBackOf,
  reviewerEditable,
  type ReviewPage,
} from '@/lib/reviewScreen';
import {
  fieldsFor,
  submissionApi,
  type SubmissionChange,
  type SubmissionComment,
} from '@/lib/submissions';
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Button,
  Checkbox,
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
  StatusBadge,
  Textarea,
  cn,
  type StatusTone,
} from '@kosensai/ui';
import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import { CheckCircle2, Info, X } from 'lucide-react';
import {
  Link,
  useBlocker,
  useLoaderData,
  useLocation,
  useNavigate,
  useSearchParams,
} from 'react-router';
import { ReviewAdminTools } from './AdminTools';

const T = TEXTS.reviewSubmission;

const TONE: Record<string, StatusTone> = {
  not_started: 'pending',
  draft: 'pending',
  submitted: 'progress',
  reviewing: 'progress',
  approved: 'success',
  returned: 'danger',
  rejected: 'danger',
};

/** 文字の入力の中（j・k の操作を奪わない） */
const isEditing = (t: EventTarget | null): boolean => {
  const el = t as HTMLElement | null;
  return !!el && (el.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(el.tagName));
};

/** loader が返すもの。canOpenQueue は審査待ちの一覧を開けるか（省けば開ける） */
type ReviewLoaded = ReviewPage & { canOpenQueue?: boolean };

/**
 * 審査の画面（11-FR-30〜43）。中身は最後の版。審査者の項目だけ、審査中の間に書け、自動で保存する。
 * 開いたとき、審査の担当で提出中なら審査を始める（1回だけ。戻る・先読みでは送らない）。
 */
/** 端末に残した「見た」の印を読む（壊れていたら空） */
function readSeen(key: string): ReadonlySet<string> {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(key) ?? '[]');
    return new Set(Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []);
  } catch {
    return new Set();
  }
}

/** 差分の値を読める文字にする（空は「未記入」） */
function valueText(v: unknown, empty: string): string {
  if (v === null || v === undefined || v === '') return empty;
  if (typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean') return String(v);
  const text = JSON.stringify(v);
  return text.length > 120 ? `${text.slice(0, 120)}…` : text;
}

export function ReviewSubmission() {
  const loaded = useLoaderData<ReviewLoaded>();
  // 前後の提出へ移ったとき、前の提出の入力や状態を残さない
  return <ReviewScreen key={loaded.ctx.submissionId} loaded={loaded} />;
}

function ReviewScreen({ loaded }: { loaded: ReviewLoaded }) {
  const id = loaded.ctx.submissionId;
  const location = useLocation();
  const search = location.search;
  const from: unknown = location.state;
  const back = reviewBackOf(from, search, loaded.canOpenQueue ?? true);
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const isDesktop = useIsDesktop();
  const confirm = useConfirm();

  const [page, setPage] = useState<ReviewPage>(loaded);
  const { ctx, form, sub } = page;
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [starting, setStarting] = useState(false);
  const [done, setDone] = useState<ReviewDecision | null>(null);
  const [returning, setReturning] = useState<'return' | 'reject' | null>(null);
  const [reasonText, setReasonText] = useState('');
  const [reasonErr, setReasonErr] = useState('');
  const reasonEdited = useRef(false);
  const [target, setTarget] = useState<CommentTarget | null>(null);
  /** 未解決の指摘（根のコメント）の数。右側の見出しに出す */
  const [openRemarks, setOpenRemarks] = useState<number | null>(null);
  /** 「見た」の印（この端末だけ。版ごとに覚える） */
  const seenKey = `kos-seen:${id}:${page.revisions[page.revisions.length - 1]?.number ?? 0}`;
  const [seen, setSeen] = useState<ReadonlySet<string>>(() => readSeen(seenKey));
  const [recordsOpen, setRecordsOpen] = useState(false);
  const toggleSeen = (sec: string, on: boolean) => {
    setSeen((prev) => {
      const next = new Set(prev);
      if (on) next.add(sec);
      else next.delete(sec);
      try {
        localStorage.setItem(seenKey, JSON.stringify([...next]));
      } catch {
        /* 保存できなくても、画面の中では印を出す */
      }
      return next;
    });
  };
  /** 項目ごとの未解決の指摘（項目の下に出す） */
  const [remarks, setRemarks] = useState<Record<string, SubmissionComment[]>>({});
  // 直すところ（戻す理由の一覧）は、記録の欄を開いていなくても読む。スマホでは記録の欄が閉じているため
  useEffect(() => {
    let live = true;
    void submissionApi.comments(id).then(
      (list) => {
        if (!live) return;
        const next: Record<string, SubmissionComment[]> = {};
        let open = 0;
        for (const c of list) {
          if (c.parentId || c.resolvedAt) continue;
          open += 1;
          (next[c.pointer] ??= []).push(c);
        }
        setRemarks(next);
        setOpenRemarks(open);
      },
      () => undefined,
    );
    return () => {
      live = false;
    };
  }, [id, recordsOpen]);
  /** 再提出で変わった項目（直前の版との差分） */
  const [revChanges, setRevChanges] = useState<SubmissionChange[]>([]);
  /** 値が同じで変わっていないものは「変わった」として出さない */
  const visibleChanges = useMemo(
    () =>
      revChanges.filter(
        (c) =>
          c.kind !== 'changed' || JSON.stringify(c.old ?? null) !== JSON.stringify(c.new ?? null),
      ),
    [revChanges],
  );
  const changed: ReadonlySet<string> = useMemo(
    () => new Set(visibleChanges.map((c) => c.pointer)),
    [visibleChanges],
  );
  /** 見る範囲: 変わったところだけ / すべての回答（再提出で変わったものがあるときは変わったところから） */
  const [view, setView] = useState<'changed' | 'all' | null>(null);
  /** 前の改訂の指摘（直ったかどうか。再提出の審査の右の欄に出す） */
  const [prevRemarks, setPrevRemarks] = useState<SubmissionComment[]>([]);
  const revCount = page.revisions.length;
  useEffect(() => {
    if (revCount < 2) {
      setRevChanges([]);
      return;
    }
    let live = true;
    submissionApi
      .diff(id, revCount - 1, revCount)
      .then((list) => live && setRevChanges(list))
      .catch(() => live && setRevChanges([]));
    return () => {
      live = false;
    };
  }, [id, revCount]);
  useEffect(() => {
    if (revCount < 2) {
      setPrevRemarks([]);
      return;
    }
    let live = true;
    submissionApi
      .previousComments(id)
      .then((list) => live && setPrevRemarks(list.filter((c) => !c.parentId)))
      .catch(() => live && setPrevRemarks([]));
    return () => {
      live = false;
    };
  }, [id, revCount]);
  const [marked, setMarked] = useState<ReadonlySet<string>>(new Set());
  const [isAdmin, setIsAdmin] = useState(false);
  useEffect(() => {
    fetchMe()
      .then((m) => setIsAdmin(m?.isAdmin === true))
      .catch(() => undefined);
  }, []);
  /** 審査の下書きの編集中で、未保存の文があるか（判断・移動を止める） */
  const [draftDirty, setDraftDirty] = useState(false);
  const draftDirtyRef = useRef(false);
  draftDirtyRef.current = draftDirty;
  /** 下書きの一覧と、コメントの一覧を取り直す印（変わったときだけ数を増やす） */
  const [draftsKey, setDraftsKey] = useState(0);
  const [commentsKey, setCommentsKey] = useState(0);
  const [notice, setNotice] = useState('');
  /** 差し戻し・却下の理由のダイアログに出す、公開される下書きの案内 */
  const [returnNote, setReturnNote] = useState('');
  /** 今の段の担当が審査中のとき、書く欄は審査の下書きになる */
  const draftMode = ctx.canReview && sub.status === 'reviewing';

  // 審査者の項目の書きかけ。送るのは審査者の項目だけ（中身の最後の版は読むだけ）
  const saver = useMemo(
    () =>
      new DraftSaver<Record<string, unknown>>({
        initial: loaded.ctx.reviewerData,
        version: loaded.sub.version,
        send: (data, version) =>
          reviewApi.saveReviewerData(id, version, data).then((s) => s.version),
      }),
    // 提出が変わったときだけ作り直す（同じ提出の取り直しは下の reset で入れる）
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [id],
  );
  useEffect(() => () => saver.dispose(), [saver]);
  const state = useSyncExternalStore(saver.subscribe, saver.getState);

  // 版が違ったとき: 違う項目の変更は自動で取り込み、同じ項目が食い違うときだけ選ばせる（11-FR-34）
  const mergingRef = useRef(false);
  /** 自動で取り込めなかった（選ぶ画面を出す。取り込んでいる間は出さない） */
  const [choosing, setChoosing] = useState(false);
  useEffect(() => {
    if (state.status !== 'conflict' || mergingRef.current) return;
    mergingRef.current = true;
    void fetchReviewPage(id)
      .then((fresh) => {
        const mine = saver.getState().data;
        const { merged, conflicts } = mergeDraft(saver.serverBase, mine, fresh.ctx.reviewerData);
        setPage(fresh);
        if (conflicts.length === 0) {
          saver.resolve(merged, fresh.ctx.reviewerData, fresh.sub.version);
          setNotice(T.mergedOthersChanges);
        } else {
          setChoosing(true);
        }
      })
      .catch(() => {
        setError(T.latestFetchFailed);
        setChoosing(true);
      })
      .finally(() => {
        mergingRef.current = false;
      });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [state.status]);

  // 取り直した内容は、送っていない書きかけがなければ入れる（あれば残す）
  useEffect(() => {
    setPage(loaded);
    saver.reset(loaded.ctx.reviewerData, loaded.sub.version);
  }, [loaded, saver]);

  /** サーバーの内容を全部取り直す（判断のあと、版の食い違いのあと。下書きとコメントも取り直す） */
  const reloadPage = async (): Promise<boolean> => {
    try {
      const fresh = await fetchReviewPage(id);
      setPage(fresh);
      saver.reset(fresh.ctx.reviewerData, fresh.sub.version);
      setCommentsKey((k) => k + 1);
      setDraftsKey((k) => k + 1);
      return true;
    } catch {
      setError(T.latestFetchFailed);
      return false;
    }
  };

  // 審査を開く（担当で、提出中のとき。1回だけ送る。StrictMode の二重の実行でも送らない）
  const startedFor = useRef<string | null>(null);
  useEffect(() => {
    const key = `${id}:${sub.version}`;
    if (!ctx.canReview || sub.status !== 'submitted' || startedFor.current === key) return;
    startedFor.current = key;
    setStarting(true);
    void reviewApi
      .start(id, sub.version)
      .then(
        (res) => {
          setPage((p) => ({ ...p, sub: res }));
          saver.resetVersion(res.version);
        },
        (e: unknown) => {
          setError(e instanceof ConflictError ? T.startedByOther : T.startFailed);
          void reloadPage();
        },
      )
      .finally(() => setStarting(false));
    // 開いたときと、取り直したら再提出されていたとき。下の関数は、この描画のものを使えば足りる
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id, sub.status, sub.version]);

  // 画面を離れるとき: 送り終えてから移る。失敗していたら、移るかを聞く
  const blocker = useBlocker(saver.unsaved || draftDirty);
  useEffect(() => {
    if (blocker.state !== 'blocked') return;
    void saver.flush().then(async (ok) => {
      if (ok && !draftDirtyRef.current) return blocker.proceed();
      const leave = await confirm({
        title: T.unsavedChangesTitle,
        description: T.unsavedLeaveDescription,
        confirmLabel: T.leaveConfirmLabel,
        cancelLabel: T.stayHereLabel,
        destructive: true,
      });
      if (leave) blocker.proceed();
      else blocker.reset();
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [blocker.state]);
  // タブを閉じる・再読み込みの前にも、未保存の確認を出す
  useEffect(() => {
    if (!saver.unsaved && !draftDirty) return;
    const h = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener('beforeunload', h);
    return () => window.removeEventListener('beforeunload', h);
  }, [saver.unsaved, draftDirty]);

  /** 版が違った（ほかの端末や、ほかの審査者が変えた）ときの解決。相手の内容を読むか、自分の内容で上書きする */
  const resolveConflict = async (mode: 'server' | 'mine') => {
    setError('');
    try {
      // 版だけを新しくすると、見ていない改訂に判断できてしまう。中身も一緒に取り直す
      const fresh = await fetchReviewPage(id);
      const mine = saver.getState().data;
      const server = fresh.ctx.reviewerData;
      const { merged, conflicts } = mergeDraft(saver.serverBase, mine, server);
      // 選ぶのは食い違う項目だけ。相手がほかの項目に入れた変更は、どちらを選んでも残す
      const picked = mode === 'mine' ? mine : server;
      const final = { ...merged };
      for (const key of conflicts.flatMap((u) => [u, `${u}__other`]))
        if (picked[key] !== undefined) final[key] = picked[key];
      setPage(fresh);
      setChoosing(false);
      saver.resolve(final, server, fresh.sub.version);
    } catch {
      setError(T.latestFetchFailed);
    }
  };

  /** 判断の前に、書きかけを送り終える。送れなければ false（判断しない） */
  const saveFirst = async (): Promise<boolean> => {
    const ok = await saver.flush();
    if (!ok) setError(T.saveBeforeAction);
    return ok;
  };

  /** 審査の下書きを取り直す（判断の前の件数と、理由の本文に使う）。失敗なら null（画面に出す） */
  const freshDrafts = async (): Promise<ReviewDraftList | null> => {
    try {
      return await reviewDraftApi.list(id);
    } catch (e) {
      if (e instanceof ProblemError && e.status === 404) {
        void reloadPage();
        return null;
      }
      setError(T.draftsFetchFailed);
      return null;
    }
  };

  const decide = async (decision: ReviewDecision, reason?: string): Promise<boolean> => {
    setError('');
    if (draftDirty) {
      setError(TEXTS.review.unsavedDraft);
      return false;
    }
    if (!(await saveFirst())) return false;
    setBusy(true);
    try {
      const res = await reviewApi.decide(id, saver.getState().version, decision, reason);
      setPage((p) => ({ ...p, sub: res }));
      setDone(decision);
      // 判断のあとの画面は、スマホでもアプリの見出しと下のメニューを出す（場所の状態で AppShell に伝える）
      void navigate(location.pathname + location.search, {
        replace: true,
        state: { decided: true },
      });
      setCommentsKey((k) => k + 1);
      setDraftsKey((k) => k + 1);
      void fetchReviewSummary().catch(() => undefined);
      await reloadPage();
      return true;
    } catch (e) {
      if (e instanceof ConflictError) {
        // 理由の画面を閉じる（開いたままだと、見ていない版にそのまま送れてしまう。書いた理由は残す）
        setReturning(null);
        setError(TEXTS.review.actedByOther);
        await reloadPage();
      } else {
        setError(e instanceof Error ? e.message : T.decideFailed);
      }
      return false;
    } finally {
      setBusy(false);
    }
  };

  /** 判断で公開される下書きのコメントの件数と、その案内（段が通るまで残るときは、段が終わると公開） */
  const publishNote = (drafts: ReviewDraftList, decision: ReviewDecision): string => {
    const n = drafts.items.filter((d) => d.kind === 'comment').length;
    if (n === 0) return '';
    const passRule = ctx.stages.find((st) => st.position === ctx.currentStage)?.passRule;
    const when = decision === 'approve' && passRule === 'all' ? T.stageCompletionNote : '';
    return `${TEXTS.review.draftsWillPublish(n)}${when}`;
  };

  const approve = async () => {
    setError('');
    if (draftDirty) {
      setError(TEXTS.review.unsavedDraft);
      return;
    }
    if (!(await saveFirst())) return;
    const drafts = await freshDrafts();
    if (!drafts) return;
    const go = await confirm({
      title: T.approveSubmissionTitle,
      description: [T.approveSubmissionDescription, publishNote(drafts, 'approve')]
        .filter((x) => x !== '')
        .join(' '),
      confirmLabel: TEXTS.common.approve,
    });
    if (!go) return;
    await decide('approve');
  };

  const openReason = async (kind: 'return' | 'reject') => {
    setError('');
    setReasonErr('');
    if (draftDirty) {
      setError(TEXTS.review.unsavedDraft);
      return;
    }
    const drafts = await freshDrafts();
    if (!drafts) return;
    // 理由は共有の下書きから始める（段に一つ）
    // この画面で書き直した文があれば、そちらを残す
    if (!reasonEdited.current)
      setReasonText(drafts.items.find((d) => d.kind === 'reason')?.body ?? '');
    setReturnNote(publishNote(drafts, kind));
    setReturning(kind);
  };

  /** 下書きの返信（コメントの一覧の「返信」から） */
  const replyDraft = async (pointer: string, parentId: string, body: string) => {
    await reviewDraftApi.create(id, { kind: 'comment', pointer, parentId, body });
    setDraftsKey((k) => k + 1);
  };

  const submitReason = async () => {
    if (!returning) return;
    const err = reasonError(reasonText);
    if (err) {
      setReasonErr(err);
      return;
    }
    if (await decide(returning === 'return' ? 'return' : 'reject', reasonText.trim())) {
      setReturning(null);
      setReasonText('');
      reasonEdited.current = false;
      setReturnNote('');
    }
  };

  // 前後の審査待ち（URL の絞り込みと同じ並び）
  const filtered = filterQueue(page.queue, {
    requirement: params.get('requirement'),
  });
  const pos = queueNeighbors(filtered, id);
  const posIndex = filtered.findIndex((i) => i.submissionId === id);

  const goTo = async (item: ReviewItem | null) => {
    if (!item || busy) return;
    if (!(await saveFirst())) return;
    void navigate(`/review/submissions/${encodeURIComponent(item.submissionId)}${search}`, {
      state: from,
    });
  };

  // j・k で前後へ。入力の中・ダイアログの中・修飾キーつきでは効かない
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey || e.metaKey || e.altKey || e.shiftKey) return;
      if (e.key !== 'j' && e.key !== 'k') return;
      if (isEditing(e.target) || document.querySelector('[role="dialog"],[role="alertdialog"]')) {
        return;
      }
      void goTo(e.key === 'j' ? pos.next : pos.prev);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  const revision = page.revisions[page.revisions.length - 1] ?? null;
  const data = displayData(revision, state.data, ctx.reviews);
  const fields = fieldsFor(form, data);
  const sections = pagesOf(form.uiSchema, fields);
  const editableNow = reviewerEditable(ctx, sub.status) && !busy && !starting;
  const openRootList = Object.values(remarks).flat();
  const decidable = canDecide(ctx, sub.status) && !busy && !starting && done === null;
  const labelOf = (pointer: string) => titleOfPointer(asNode(form.schema), pointer) || pointer;

  const setAt = (path: Path, value: unknown) => {
    saver.change(setIn(saver.getState().data, path, value) as Record<string, unknown>);
  };

  const [draftNote, setDraftNote] = useState('');
  const draftPanel = draftMode ? (
    <div className="mt-3 space-y-2 rounded-lg border p-3">
      <ReviewDrafts
        submissionId={id}
        labelOf={labelOf}
        target={target}
        onClearTarget={() => setTarget(null)}
        refreshKey={draftsKey}
        onPublished={() => setCommentsKey((k) => k + 1)}
        onStale={() => void reloadPage()}
        onDirtyChange={setDraftDirty}
      />
    </div>
  ) : null;

  const formCtx: FormCtx = {
    data,
    editable: false,
    reviewerEditable: editableNow,
    reviewing: true,
    setAt,
    errors: {},
    marked,
    remarks,
    changed,
    compact: true,
    formVersionId: form.formVersionId,
    onComment: (pointer, label) => {
      // 書きかけの文があるときは、別の項目へ移らない（文を消さないため）
      if (draftDirtyRef.current && target?.pointer !== pointer) {
        setDraftNote(T.draftFirst);
        return;
      }
      setDraftNote('');
      setTarget({ pointer, label });
    },
    inlineDraft: (pointer) => (draftMode && target?.pointer === pointer ? draftPanel : null),
  };

  const saveText = {
    idle: '',
    dirty: T.unsavedStatus,
    saving: T.savingStatus,
    saved: state.savedAt
      ? T.savedAtTime(
          new Date(state.savedAt).toLocaleTimeString('ja-JP', {
            hour: '2-digit',
            minute: '2-digit',
          }),
        )
      : T.savedStatus,
    failed: TEXTS.common.saveFailed,
    conflict: T.savedConflictStatus,
  }[state.status];

  const nextLabel = pos.after
    ? T.upNextLabel
    : back.label === T.toReviewQueueLabel
      ? T.toReviewQueueListLabel
      : T.goToLabel(back.label);

  /** 却下。PC では右の欄に出し、スマホでは指摘の欄の中に出す */
  const rejectButton = (
    <Button
      variant="ghost"
      className="h-11 flex-1 sm:flex-none"
      onClick={() => void openReason('reject')}
    >
      {TEXTS.common.reject}
    </Button>
  );
  /** 判断のボタン（差し戻し・承認・却下）。右の欄（PC）か下の帯（スマホ）に一つだけ出す */
  const decisionGroup = (
    <>
      <Button className="h-11 flex-1 sm:flex-none" onClick={() => void openReason('return')}>
        {TEXTS.review.sendBack}
      </Button>
      <Button
        variant="outline"
        className="h-11 flex-1 sm:flex-none"
        disabled={state.status === 'saving'}
        onClick={() => void approve()}
      >
        {TEXTS.common.approve}
      </Button>
      {isDesktop && rejectButton}
    </>
  );
  /** 判断できないときの「次へ」など（判断の代わりに出す） */
  const nextNav = pos.after ? (
    <Button
      variant="outline"
      // PC では上の「次へ」と重なるので、下の帯には出さない
      className="h-11 flex-1 sm:flex-none lg:hidden"
      disabled={busy}
      onClick={() => void goTo(pos.after)}
    >
      {nextLabel}
    </Button>
  ) : (
    <Button asChild variant="outline" className="h-11 flex-1 sm:flex-none">
      <Link to={back.to}>{nextLabel}</Link>
    </Button>
  );
  // 判断できるときは、PC では右の欄に出すので、下の帯は次へだけにする
  const decisionInFooter = !isDesktop && decidable;

  // 判断したあとは、結果だけを出す（見直し案の場面4）。次の審査へは下の帯から行ける
  if (done !== null) {
    const remaining = Math.max(filtered.length - 1, 0);
    return (
      <Page width="narrow">
        <div className="mx-auto max-w-lg space-y-6 py-10 text-center">
          <div className="bg-success/10 text-success mx-auto flex size-14 items-center justify-center rounded-full">
            <CheckCircle2 className="size-7" aria-hidden />
          </div>
          <div className="space-y-2">
            <p className="text-2xl font-bold">
              {done === 'return' ? T.sentBack : T.actionDoneTitle(DECISION_LABELS[done])}
            </p>
            <p className="text-muted-foreground text-sm break-words">
              {done === 'return'
                ? T.sentBackTo(ctx.participation.name, openRootList.length)
                : `${ctx.participation.name}・${ctx.requirementName}`}
            </p>
          </div>
          {pos.next && (
            <div className="rounded-lg border px-4 py-4 text-left">
              <div className="text-muted-foreground flex items-center justify-between text-sm">
                <span>{T.upNextLabel}</span>
                <span className="tabular-nums">{T.leftInQueueCount(remaining)}</span>
              </div>
              <div className="mt-2 flex flex-wrap items-center gap-2">
                <span className="text-lg font-bold break-words">{pos.next.participationName}</span>
                <DueBadge dueAt={pos.next.stageDueAt} />
              </div>
              <p className="text-muted-foreground mt-1 text-sm break-words">
                {pos.next.requirementName}・{pos.next.organizationName}
              </p>
              <Button
                className="mt-4 h-11 w-full"
                disabled={busy}
                onClick={() => void goTo(pos.next)}
              >
                {T.reviewNextButton}
              </Button>
            </div>
          )}
          <Button variant="ghost" className="h-11" onClick={() => void navigate('/review')}>
            {T.backToQueue}
          </Button>
        </div>
      </Page>
    );
  }

  // スマホの上の行に出す「あと○日」（締切までの日数）
  const dueDaysLabel = ctx.stageDueAt
    ? (() => {
        const d = Math.ceil((new Date(ctx.stageDueAt).getTime() - Date.now()) / 86_400_000);
        if (d < 0) return TEXTS.reviewQueue.overdueDays(-d);
        return d === 0 ? TEXTS.reviewQueue.dueToday : TEXTS.reviewQueue.dueInDays(d);
      })()
    : null;

  return (
    <Page width="wide">
      <PageHeader
        title={ctx.participation.name}
        back={back}
        badges={
          <>
            {/* スマホでは審査中の印と締切の印を出さず、下の「あと○日」だけにする */}
            <span className="hidden lg:contents">
              <StatusBadge tone={TONE[sub.status] ?? 'pending'}>
                {reviewStatusLabel(sub.status)}
              </StatusBadge>
              {sub.late && <StatusBadge tone="attention">{T.reviewLateBadge}</StatusBadge>}
              <DueBadge dueAt={ctx.stageDueAt} />
            </span>
            {dueDaysLabel && <span className="text-sm font-bold lg:hidden">{dueDaysLabel}</span>}
          </>
        }
        note={
          <span className="flex flex-wrap items-center gap-2">
            {ctx.requirementName}
            {T.separatorDot}
            {ctx.participation.organizationName}
            <span>{reviewKindLabel(ctx.participation.kind)}</span>
          </span>
        }
        actions={
          <span className="flex flex-wrap items-center justify-end gap-x-4 gap-y-2">
            {ctx.stages.length > 0 && (
              <details className="w-full text-sm lg:hidden">
                <summary className="flex cursor-pointer list-none items-center justify-between gap-2 rounded-lg border px-3 py-2 font-bold">
                  <span className="min-w-0 break-words">
                    {ctx.stages.find((st) => st.position === ctx.currentStage)?.roleName ?? ''}
                    {T.stageProgressShort(ctx.currentStage, ctx.stages.length)}
                  </span>
                  <span aria-hidden>▾</span>
                </summary>
                <ol aria-label={T.stagesAria} className="mt-2 flex flex-col gap-2">
                  {ctx.stages.map((st) => {
                    const doneStage = st.position < ctx.currentStage;
                    return (
                      <li key={st.position} className="flex items-center gap-2">
                        <span aria-hidden>{doneStage ? '✓' : st.position}</span>
                        <span className="font-bold">{st.roleName}</span>
                        <span className="text-muted-foreground text-xs">
                          {doneStage
                            ? T.stageDone
                            : st.position === ctx.currentStage
                              ? T.stageNow
                              : T.stageLater}
                        </span>
                      </li>
                    );
                  })}
                </ol>
              </details>
            )}
            {ctx.stages.length > 0 && (
              <ol
                aria-label={T.stagesAria}
                className="hidden flex-wrap gap-x-4 gap-y-2 text-sm lg:flex"
              >
                {ctx.stages.map((st) => {
                  const doneStage = st.position < ctx.currentStage;
                  const cur = st.position === ctx.currentStage;
                  return (
                    <li key={st.position} className="flex items-center gap-2">
                      <span
                        className={cn(
                          'flex size-6 items-center justify-center rounded-full border text-xs',
                          doneStage && 'bg-primary text-primary-foreground border-primary',
                          cur && 'border-primary text-primary font-bold',
                        )}
                      >
                        {doneStage ? '✓' : st.position}
                      </span>
                      <span>
                        <span className="font-bold">{st.roleName}</span>
                        <span className="text-muted-foreground block text-xs">
                          {doneStage
                            ? T.stageDone
                            : cur
                              ? ctx.canReview
                                ? T.yourTurn
                                : T.stageNow
                              : T.stageLater}
                        </span>
                      </span>
                    </li>
                  );
                })}
              </ol>
            )}
            {posIndex >= 0 && (
              <span className="hidden items-center gap-2 lg:flex">
                <span className="text-muted-foreground text-sm">
                  {T.queuePosition(posIndex + 1, filtered.length)}
                </span>
                <Button
                  variant="outline"
                  className="h-8"
                  disabled={!pos.prev || busy}
                  onClick={() => void goTo(pos.prev)}
                >
                  {T.prevLabel}
                </Button>
                <Button
                  variant="outline"
                  className="h-8"
                  disabled={!pos.next || busy}
                  onClick={() => void goTo(pos.next)}
                >
                  {T.nextShortLabel}
                </Button>
              </span>
            )}
          </span>
        }
      />

      {error && <ErrorAlert>{error}</ErrorAlert>}
      {notice && <Notice title={notice} />}
      {!ctx.canReview &&
        done === null &&
        (sub.status === 'submitted' || sub.status === 'reviewing') && (
          <Notice>{TEXTS.review.outOfCharge}</Notice>
        )}
      {ctx.approvedByMe && sub.status === 'reviewing' && (
        <Notice title={T.youAlreadyApproved}>{T.remainingApprovalsNotice}</Notice>
      )}
      {done && (
        <Notice title={done === 'return' ? T.sentBack : T.actionDoneTitle(DECISION_LABELS[done])} />
      )}

      {sections.length > 0 && (
        <nav aria-label={T.tocTitle} className="-mx-4 mb-4 overflow-x-auto px-4 xl:hidden">
          <ul className="flex gap-2 pb-1">
            {sections.map((p, i) => {
              const key = p.id || String(i);
              const on = seen.has(key);
              return (
                <li key={key} className="shrink-0">
                  <a
                    href={`#sec-${i}`}
                    className={cn(
                      'flex items-center gap-1 rounded-full border px-3 py-1.5 text-sm whitespace-nowrap',
                      on ? 'border-primary text-primary' : 'text-muted-foreground',
                    )}
                  >
                    <span aria-hidden>{on ? '✓' : '○'}</span>
                    {p.title || T.sectionFallbackTitle(i + 1)}
                  </a>
                </li>
              );
            })}
          </ul>
        </nav>
      )}

      <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_20rem] xl:grid-cols-[14rem_minmax(0,1fr)_20rem]">
        <nav
          aria-label={T.reviewQueueAriaLabel}
          className="hidden min-w-0 xl:sticky xl:top-6 xl:block xl:self-start"
        >
          {/* 左は目次（見た数と段）。審査待ちの一覧は上の「前へ・次へ」で行き来する */}
          <div className="mb-2 flex items-center justify-between gap-2 text-sm">
            <span className="font-bold">{T.tocTitle}</span>
            <span className="text-muted-foreground tabular-nums">
              {T.seenCount(seen.size, sections.length)}
            </span>
          </div>
          <ul className="space-y-1">
            {sections.map((p, i) => {
              const key = p.id || String(i);
              const on = seen.has(key);
              return (
                <li key={key}>
                  <a
                    href={`#sec-${i}`}
                    className="hover:bg-accent flex items-center gap-2 rounded px-2 py-1.5 text-sm"
                  >
                    <span aria-hidden className={on ? 'text-primary' : 'text-muted-foreground'}>
                      {on ? '✓' : '○'}
                    </span>
                    <span className="min-w-0 break-words">
                      {p.title || T.sectionFallbackTitle(i + 1)}
                    </span>
                  </a>
                </li>
              );
            })}
          </ul>
          <div className="mt-4 space-y-2 border-t pt-4">
            <PdfButton submissionId={id} />
            <Button variant="outline" className="h-11 w-full" onClick={() => setRecordsOpen(true)}>
              {T.recordsTitle}
            </Button>
          </div>
        </nav>

        <div className="min-w-0 space-y-6">
          <Section
            titleHiddenOnPhone
            title={T.submissionContentsTitle}
            aside={
              revision ? T.revisionAndTime(revision.number, mdhm(revision.submittedAt)) : undefined
            }
          >
            {revision === null ? (
              <Empty>{T.noRevisionSubmitted}</Empty>
            ) : (
              <>
                <FormContext.Provider value={formCtx}>
                  {visibleChanges.length > 0 && (
                    <div
                      role="tablist"
                      className="bg-muted inline-flex gap-1 rounded-lg p-1 text-sm"
                    >
                      {(['changed', 'all'] as const).map((v) => {
                        const on = (view ?? 'changed') === v;
                        return (
                          <button
                            key={v}
                            type="button"
                            role="tab"
                            aria-selected={on}
                            onClick={() => setView(v)}
                            className={cn(
                              'h-9 rounded-md px-3 font-bold',
                              on ? 'bg-background shadow-sm' : 'text-muted-foreground',
                            )}
                          >
                            {v === 'changed' ? T.tabChanged(visibleChanges.length) : T.tabAll}
                          </button>
                        );
                      })}
                    </div>
                  )}
                  {visibleChanges.length > 0 && (view ?? 'changed') === 'changed' ? (
                    <div className="space-y-3">
                      {visibleChanges.map((c) => (
                        <div key={c.pointer} className="space-y-2 rounded-lg border p-4">
                          <p className="font-bold break-words">{labelOf(c.pointer)}</p>
                          {prevRemarks
                            .filter((p) => p.pointer === c.pointer)
                            .map((p) => (
                              <div
                                key={p.id}
                                className="space-y-1 rounded-md bg-amber-50 px-3 py-2 text-sm"
                              >
                                <p className="flex items-center justify-between gap-2 text-xs font-bold text-amber-800">
                                  {T.prevRemarkLabel}
                                  <span
                                    className={p.resolvedAt ? 'text-emerald-700' : 'text-amber-700'}
                                  >
                                    {p.resolvedAt ? T.prevFixed : T.prevNotFixed}
                                  </span>
                                </p>
                                <p className="break-words">{p.body}</p>
                              </div>
                            ))}
                          <div className="grid grid-cols-2 gap-2 text-sm sm:grid-cols-[1fr_auto_1fr] sm:items-center">
                            <div className="bg-muted rounded-md px-3 py-2">
                              <p className="text-muted-foreground text-xs">{T.beforeLabel}</p>
                              <p className="break-words">{valueText(c.old, T.noValue)}</p>
                            </div>
                            <span
                              aria-hidden
                              className="text-muted-foreground hidden text-center sm:block"
                            >
                              →
                            </span>
                            <div className="rounded-md bg-emerald-50 px-3 py-2">
                              <p className="text-xs font-bold text-emerald-800">{T.nowLabel}</p>
                              <p className="font-bold break-words">{valueText(c.new, T.noValue)}</p>
                            </div>
                          </div>
                          <div className="flex flex-wrap items-center gap-2">
                            <label className="flex cursor-pointer items-center gap-1.5 text-sm">
                              <Checkbox
                                checked={seen.has(`chg:${c.pointer}`)}
                                onCheckedChange={(v) => toggleSeen(`chg:${c.pointer}`, v === true)}
                              />
                              {T.seenLabel}
                            </label>
                            {draftMode && (
                              <Button
                                variant="ghost"
                                size="sm"
                                className="h-11 sm:h-8"
                                onClick={() => formCtx.onComment?.(c.pointer, labelOf(c.pointer))}
                              >
                                {T.remarkButton}
                              </Button>
                            )}
                          </div>
                          {draftMode && target?.pointer === c.pointer && draftPanel}
                        </div>
                      ))}
                    </div>
                  ) : (
                    /* 審査は全部の段を一つの画面で読めるように、段の見出しを付けて並べる */
                    <div className="space-y-8">
                      {sections.map((page, i) => (
                        <div
                          key={page.id || i}
                          id={`sec-${i}`}
                          className="scroll-mt-6 space-y-4 rounded-lg border p-4"
                        >
                          {
                            <div className="flex items-center justify-between gap-2 border-b pb-1">
                              <h3 className="text-base font-bold break-words">
                                {page.title || T.sectionFallbackTitle(i + 1)}
                              </h3>
                              {/* 「見た」は、この端末だけの印（団体には出さない） */}
                              <label className="flex shrink-0 cursor-pointer items-center gap-1.5 text-sm">
                                <Checkbox
                                  checked={seen.has(page.id || String(i))}
                                  onCheckedChange={(v) =>
                                    toggleSeen(page.id || String(i), v === true)
                                  }
                                />
                                {T.seenLabel}
                              </label>
                            </div>
                          }
                          {page.description && (
                            <p className="text-muted-foreground text-sm break-words whitespace-pre-wrap">
                              {page.description}
                            </p>
                          )}
                          <FormFields fields={page.fields} />
                        </div>
                      ))}
                    </div>
                  )}
                </FormContext.Provider>
              </>
            )}
          </Section>

          {revision !== null && revision.confirmations.length > 0 && (
            <Section title={TEXTS.common.confirmationRecord}>
              <ConfirmationRecords confirmations={revision.confirmations} />
            </Section>
          )}

          <Section title={T.decisionHistoryTitle}>
            {ctx.reviews.length === 0 ? (
              <Empty>{T.noDecisions}</Empty>
            ) : (
              <ul className="divide-y rounded-lg border">
                {ctx.reviews.map((r, i) => (
                  <li key={`${r.at}-${i}`} className="space-y-1 px-3 py-2 text-sm">
                    <span className="flex items-center gap-2">
                      <PersonAvatar personId={r.reviewerId} name={r.reviewerName} />
                      <span className="min-w-0 font-medium break-words">
                        {T.reviewerDecisionLine(r.reviewerName, DECISION_LABELS[r.decision])}
                      </span>
                    </span>
                    <span className="text-muted-foreground block text-xs">
                      {T.reviewDecisionLine(r.revisionNumber, r.stagePosition, mdhm(r.at))}
                    </span>
                    {r.reason && (
                      <span className="block">
                        <AttributedText segments={r.reasonSegments ?? []} text={r.reason} />
                      </span>
                    )}
                    {r.reasonSegments && <AuthorLegend segments={r.reasonSegments} />}
                  </li>
                ))}
              </ul>
            )}
          </Section>

          <ReviewAdminTools submission={sub} ctx={ctx} isAdmin={isAdmin} onChanged={reloadPage} />

          <Section title={T.flowTitle}>
            <dl className="grid gap-x-4 gap-y-2 text-sm sm:grid-cols-2">
              <div className="min-w-0">
                <dt className="text-muted-foreground text-xs">{T.orgAndParticipationLabel}</dt>
                <dd className="break-words">
                  {T.orgAndNameValue(ctx.participation.organizationName, ctx.participation.name)}
                </dd>
              </div>
              <div className="min-w-0">
                <dt className="text-muted-foreground text-xs">{T.placeLabel}</dt>
                <dd className="break-words">{ctx.participation.location || TEXTS.common.unset}</dd>
              </div>
              {ctx.participation.customerCode && (
                <div className="min-w-0">
                  <dt className="text-muted-foreground text-xs">{T.customerCodeLabel}</dt>
                  <dd className="break-all">{ctx.participation.customerCode}</dd>
                </div>
              )}
              {ctx.submittedByName && (
                <div className="min-w-0">
                  <dt className="text-muted-foreground text-xs">{T.submittedByLabel}</dt>
                  <dd className="flex items-center gap-2 break-words">
                    <PersonAvatar
                      personId={ctx.submittedById}
                      name={ctx.submittedByName}
                      className="size-6"
                    />
                    {ctx.submittedByName}
                  </dd>
                </div>
              )}
            </dl>
            <ol className="space-y-1 text-sm">
              {ctx.stages.map((s) => (
                <li
                  key={s.position}
                  className={cn('break-words', s.position === ctx.currentStage && 'font-medium')}
                >
                  {T.stageOrdinalPrefix}
                  {s.position}
                  {T.stageOrdinalSuffix}
                  {s.roleName}
                  {T.separatorDot}
                  {s.passRule === 'all' ? T.allMustApprove : T.oneMustApprove}
                  {s.position === ctx.currentStage && T.currentStageLabel}
                </li>
              ))}
            </ol>
          </Section>
        </div>

        <aside
          id="comments"
          className="min-w-0 lg:col-start-2 lg:sticky lg:top-6 lg:row-start-1 lg:self-start xl:col-start-3"
        >
          {(ctx.changedCount ?? 0) > 0 && (
            <div className="mb-4 rounded-lg border px-3 py-2">
              <p className="font-bold break-words">{T.changedCount(ctx.changedCount ?? 0)}</p>
            </div>
          )}
          {prevRemarks.length > 0 && (
            <div className="mb-4 space-y-2 rounded-lg border p-4">
              <p className="font-bold break-words">{T.prevRemarksTitle(prevRemarks.length)}</p>
              <ul className="space-y-2">
                {prevRemarks.map((c) => (
                  <li key={c.id} className="flex items-start justify-between gap-2 text-sm">
                    <span className="min-w-0 break-words">
                      <span className="text-muted-foreground block text-xs">
                        {labelOf(c.pointer)}
                      </span>
                      {c.body}
                    </span>
                    <span
                      className={cn(
                        'shrink-0 text-xs font-bold',
                        c.resolvedAt ? 'text-emerald-700' : 'text-amber-700',
                      )}
                    >
                      {c.resolvedAt ? T.prevFixed : T.prevNotFixed}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {isDesktop && decidable && (
            <div className="mb-4 space-y-3 rounded-lg border p-4">
              <p className="font-bold break-words">
                {openRemarks !== null ? T.openRemarksCount(openRemarks) : ''}
              </p>
              {draftMode && (
                <p className="text-muted-foreground text-xs break-words">{T.remarksHiddenNote}</p>
              )}
              {openRootList.length > 0 && (
                <ul className="space-y-2">
                  {openRootList.map((c) => (
                    <li
                      key={c.id}
                      className="border-l-4 border-amber-600 bg-amber-50 px-3 py-2 text-sm"
                    >
                      <p className="text-xs font-bold text-amber-900">{labelOf(c.pointer)}</p>
                      <p className="break-words whitespace-pre-wrap">{c.body}</p>
                    </li>
                  ))}
                </ul>
              )}
              <Button
                className="h-11 w-full"
                disabled={busy}
                onClick={() => void openReason('return')}
              >
                {TEXTS.review.sendBack}
              </Button>
              <p className="text-muted-foreground text-xs break-words">
                {T.sendBackNote(openRemarks ?? 0)}
              </p>
              <Button
                variant="outline"
                className="h-11 w-full"
                disabled={state.status === 'saving'}
                onClick={() => void approve()}
              >
                {TEXTS.common.approve}
              </Button>
              <p className="text-muted-foreground text-xs break-words">{T.approveNote}</p>
              <div className="flex items-center justify-between gap-2 pt-1 text-sm">
                <span className="text-muted-foreground">{T.rejectWhen}</span>
                <Button variant="ghost" disabled={busy} onClick={() => void openReason('reject')}>
                  {TEXTS.common.reject}
                </Button>
              </div>
            </div>
          )}
          {draftMode && !target && (
            <div className="mb-4 space-y-2 rounded-lg border p-4">
              <p className="font-bold break-words">{T.addOverallRemark}</p>
              {draftNote && <p className="text-destructive text-sm break-words">{draftNote}</p>}
              {draftPanel}
            </div>
          )}
          {draftMode && target && (
            <div className="mb-4 space-y-2">
              <p className="text-muted-foreground text-sm break-words">{T.draftUnderItem}</p>
              {draftNote && <p className="text-destructive text-sm break-words">{draftNote}</p>}
            </div>
          )}
          {openRemarks !== null && !(isDesktop && decidable) && (
            <div className="mb-4 space-y-2 rounded-lg border px-3 py-2">
              <p className="font-bold break-words">{T.openRemarksCount(openRemarks)}</p>
              {!isDesktop && decidable && (
                <div className="flex flex-wrap gap-2">{rejectButton}</div>
              )}
              {draftMode && (
                <p className="text-muted-foreground text-xs break-words">{T.remarksHiddenNote}</p>
              )}
            </div>
          )}
        </aside>
      </div>

      <Sheet open={recordsOpen} onOpenChange={setRecordsOpen}>
        <SheetContent
          side={isDesktop ? 'right' : 'bottom'}
          className="max-h-[85vh] overflow-y-auto"
        >
          <SheetHeader>
            <SheetTitle>{T.recordsTitle}</SheetTitle>
          </SheetHeader>

          <CommentsPanel
            submissionId={id}
            labelOf={labelOf}
            target={target}
            onClearTarget={() => setTarget(null)}
            onLoaded={setMarked}
            onCount={setOpenRemarks}
            onRoots={(roots) => {
              const next: Record<string, SubmissionComment[]> = {};
              for (const c of roots) (next[c.pointer] ??= []).push(c);
              setRemarks(next);
            }}
            onResolve={async (commentId) => {
              await reviewApi.resolveComment(commentId);
            }}
            reloadKey={commentsKey}
            draft={draftMode ? { reply: replyDraft } : undefined}
          />
        </SheetContent>
      </Sheet>

      <div
        className={cn(
          // 画面の下に付ける（fixed にすると、PC でサイドバーの下の項目を隠す）
          'bg-background/95 sticky z-30 -mx-4 border-t px-4 py-3 backdrop-blur print:hidden',
          'bottom-0',
          // スマホで項目の下に入力を開いているあいだは、帯で入力を隠さないよう出さない
          draftMode && target !== null && !isDesktop && 'hidden',
        )}
      >
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3">
          <p role="status" aria-live="polite" className="flex flex-wrap items-center gap-2 text-sm">
            {decisionInFooter && openRemarks !== null && (
              <span className="font-bold">{T.openRemarksCount(openRemarks)}</span>
            )}
            {saveText}
            {state.status === 'failed' && (
              <Button
                variant="outline"
                size="sm"
                className="h-11 sm:h-8"
                onClick={() => saver.retry()}
              >
                {T.redoButton}
              </Button>
            )}
          </p>
          <div className="flex flex-wrap gap-2 sm:w-auto">
            {decisionInFooter ? decisionGroup : nextNav}
          </div>
        </div>
      </div>

      <AlertDialog
        open={returning !== null}
        onOpenChange={(o) => !o && !busy && setReturning(null)}
      >
        {/* スマホでは画面の下から出す（指摘の一覧を見ながら書ける） */}
        <AlertDialogContent className="max-sm:w-full max-sm:top-auto max-sm:right-0 max-sm:bottom-0 max-sm:left-0 max-sm:max-w-none max-sm:translate-x-0 max-sm:translate-y-0 max-sm:rounded-t-xl max-sm:rounded-b-none max-sm:max-h-[90vh] max-sm:overflow-y-auto">
          <Button
            variant="ghost"
            size="icon"
            className="absolute top-3 right-3 size-11 sm:size-8"
            aria-label={T.closeDialog}
            onClick={() => setReturning(null)}
          >
            <X aria-hidden />
          </Button>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {returning === 'return'
                ? T.sendBackDialogTitle(ctx.participation.name)
                : returning
                  ? T.reasonDialogTitle(DECISION_LABELS[returning])
                  : ''}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {returning === 'return' ? T.sendBackDialogNote : T.reasonShownToOrg}
              {returnNote && <span className="mt-1 block">{returnNote}</span>}
            </AlertDialogDescription>
          </AlertDialogHeader>
          {returning === 'return' && openRootList.length > 0 && (
            <div className="max-h-48 space-y-2 overflow-y-auto">
              <p className="text-sm font-bold">{T.remarkListTitle(openRootList.length)}</p>
              {openRootList.map((c) => (
                <div
                  key={c.id}
                  className="border-l-4 border-amber-500 bg-amber-50 px-3 py-2 text-sm"
                >
                  <p className="text-muted-foreground text-xs">{labelOf(c.pointer)}</p>
                  <p className="break-words whitespace-pre-wrap">{c.body}</p>
                </div>
              ))}
            </div>
          )}
          {returning === 'return' && (
            <p className="flex items-center gap-2 text-sm font-bold">
              {T.reasonLabel}
              <span className="text-muted-foreground text-xs font-normal">{T.optionalLabel}</span>
            </p>
          )}
          <Textarea
            aria-label={TEXTS.common.reason}
            placeholder={returning === 'return' ? T.reasonPlaceholder : undefined}
            aria-invalid={reasonErr !== ''}
            value={reasonText}
            rows={4}
            maxLength={2000}
            onChange={(e) => {
              setReasonText(e.target.value);
              reasonEdited.current = true;
              setReasonErr('');
            }}
            className="text-base sm:text-sm"
          />
          {returning === 'return' && (
            <p className="bg-muted text-muted-foreground flex items-start gap-2 rounded-md px-3 py-2 text-sm">
              <Info className="mt-0.5 size-4 shrink-0" aria-hidden />
              {T.resubmitNotice}
            </p>
          )}
          {reasonErr && (
            <p role="alert" className="text-destructive text-sm">
              {reasonErr}
            </p>
          )}
          {error && (
            <p role="alert" className="text-destructive text-sm">
              {error}
            </p>
          )}
          <AlertDialogFooter className="flex-col gap-2 sm:flex-row">
            <Button
              variant="outline"
              className="h-11"
              disabled={busy}
              onClick={() => setReturning(null)}
            >
              {returning === 'return' ? T.stopDialogButton : T.cancelDialogButton}
            </Button>
            <Button
              variant={returning === 'reject' ? 'destructive' : 'default'}
              className="h-11"
              disabled={busy}
              onClick={() => void submitReason()}
            >
              {returning === 'reject' ? TEXTS.common.reject : TEXTS.review.sendBack}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog open={state.status === 'conflict' && choosing}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{TEXTS.submission.conflictTitle}</AlertDialogTitle>
            <AlertDialogDescription>{T.savedElsewhereConflict}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter className="flex-col gap-2 sm:flex-row">
            <Button variant="outline" className="h-11" onClick={() => void resolveConflict('mine')}>
              {TEXTS.reviewDrafts.overwriteWithMine}
            </Button>
            <Button className="h-11" onClick={() => void resolveConflict('server')}>
              {T.loadTheirContent}
            </Button>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Page>
  );
}
