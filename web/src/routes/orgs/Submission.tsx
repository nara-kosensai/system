import { TEXTS } from '@/lib/texts';
import { useConfirm } from '@/components/ConfirmDialog';
import {
  CommentsPanel,
  scrollToPointer,
  type CommentTarget,
} from '@/components/forms/CommentsPanel';
import { ConfirmationPanel, pledgeNoteOf } from '@/components/forms/ConfirmationPanel';
import { ConfirmationRecords } from '@/components/forms/ConfirmationRecords';
import { ConflictPicker, differingKeys } from '@/components/forms/ConflictPicker';
import { FormContext, type FormCtx } from '@/components/forms/FormContext';
import { FormPages } from '@/components/forms/FormPages';
import { FieldAt } from '@/components/forms/FormFields';
import { JsonPayloadEditor } from '@/components/forms/JsonPayloadEditor';
import { PdfButton } from '@/components/forms/PdfButton';
import { DueBadge } from '@/components/InboxAnchor';
import { ErrorAlert, Notice, Page, PageHeader, Section } from '@/components/Page';
import { ProblemError } from '@/lib/auth';
import { mdhm } from '@/lib/datetime';
import { DraftSaver } from '@/lib/draftSaver';
import { asNode, getIn, setIn, titleOfPointer, type Path } from '@/lib/forms/schema';
import { hasValue, pageIndexOf, pagesOf, requiredDone } from '@/lib/forms/sections';
import { fetchOpenApiMe } from '@/lib/groups';
import { mergeDraft, unitOf } from '@/lib/mergeDraft';
import { needsAction, submissionStatusLabel } from '@/lib/orgs';
import {
  canSubmitNow,
  confirmRoleLabel,
  draftPayload,
  editableOf,
  fieldsFor,
  isClosed,
  loadSubmissions,
  submissionApi,
  type RevisionConfirmation,
  type Submission,
  type SubmissionConfirmation,
  type SubmissionComment,
  type SubmissionForm,
  type SubmissionPageData,
  type SubmissionStatus,
} from '@/lib/submissions';
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogHeader,
  AlertDialogTitle,
  Button,
  Checkbox,
  Label,
  Sheet,
  SheetContent,
  SheetHeader,
  SheetTitle,
  StatusBadge,
  cn,
  type StatusTone,
} from '@kosensai/ui';
import { useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import { Link, useBlocker, useLoaderData, useParams, useRevalidator } from 'react-router';

const T = TEXTS.orgsSubmission;

const TONE: Record<SubmissionStatus, StatusTone> = {
  not_started: 'pending',
  draft: 'pending',
  submitted: 'progress',
  reviewing: 'progress',
  approved: 'success',
  returned: 'danger',
  rejected: 'danger',
};

/** ほかの人の変更を自動で取り込むのは、続けて最大この回数まで（保存が通ったら数え直す。無限に送り直さない） */
const MAX_AUTO_MERGE = 3;
/** 版の確認の周期（ms）。画面が見えているあいだだけ */
const POLL_MS = 10_000;

/** 様式の検査（422）の keyword から、日本語の文を作る。サーバーの英語の文は出さない */
function fieldMessage(keyword: string): string {
  switch (keyword) {
    case 'required':
      return TEXTS.submission.enterValue;
    case 'minLength':
    case 'maxLength':
      return T.invalidLength;
    case 'minimum':
    case 'maximum':
    case 'exclusiveMinimum':
    case 'exclusiveMaximum':
      return T.invalidRange;
    case 'minItems':
    case 'maxItems':
      return T.invalidCount;
    case 'uniqueItems':
      return T.duplicateValue;
    case 'enum':
    case 'const':
      return T.chooseFromOptions;
    case 'type':
    case 'format':
    case 'pattern':
      return T.invalidFormat;
    default:
      return T.invalidContent;
  }
}

/** 最上位の鍵のうち、様式にもう無いもの（その他の自由記述は親の項目で数える） */
const removedKeysOf = (data: Record<string, unknown>, form: SubmissionForm): string[] => {
  const props = asNode(asNode(form.schema).properties);
  return Object.keys(data).filter(
    (k) => !Object.hasOwn(props, k) && !Object.hasOwn(props, unitOf(k)),
  );
};

/** 変わった項目の数（最上位の鍵。その他の自由記述は親と一緒に数える） */
const changedCount = (base: Record<string, unknown>, now: Record<string, unknown>) =>
  new Set(differingKeys(base, now).map(unitOf)).size;

/** 衝突した単位の鍵（項目と、その他の自由記述）のうち、どちらかにあるもの */
const keysOfUnits = (units: string[], ...sources: Record<string, unknown>[]) =>
  units.flatMap((u) => [u, `${u}__other`].filter((k) => sources.some((s) => Object.hasOwn(s, k))));

/** 提出の画面（11-FR-20〜24）。下書きは自動で保存し、版が違えば取り込むか選ばせる。画面を離れるときは保存を終えてから */
export function OrgSubmission() {
  const loaded = useLoaderData<SubmissionPageData>();
  // 「次のフォーム」へ移ったとき、前のフォームの表示や入力の状態を残さない
  return <SubmissionScreen key={loaded.submission.id} loaded={loaded} />;
}

type ConflictState = {
  mine: Record<string, unknown>;
  server: Record<string, unknown>;
  keys: string[];
  merged: Record<string, unknown>;
  latest: Submission;
};

function SubmissionScreen({ loaded }: { loaded: SubmissionPageData }) {
  const { participationId = '' } = useParams();
  const { summary } = loaded;
  const id = loaded.submission.id;
  const confirm = useConfirm();
  const revalidator = useRevalidator();

  const [form, setForm] = useState<SubmissionForm>(loaded.form);
  // 保存や確認の処理は、いつも最新の様式を使う（版が変わったあとも）
  const formRef = useRef(form);
  formRef.current = form;
  const [sub, setSub] = useState<Submission>(loaded.submission);
  const [recordsOpen, setRecordsOpen] = useState(false);
  const [confirmation, setConfirmation] = useState<SubmissionConfirmation | null>(null);
  /** 自分の人の id（確認する人の宣誓を見つけるため） */
  const [me, setMe] = useState('');
  /** 自分の宣誓のチェック。版か宣誓の文が変わったら、key が違うのでチェックは外れる */
  const [agreed, setAgreed] = useState<{ key: string; checked: boolean[] }>({
    key: '',
    checked: [],
  });
  /** 最新の版の確認の記録（提出済みのとき。読めなければ出さない） */
  const [records, setRecords] = useState<RevisionConfirmation[]>([]);
  const [pageId, setPageId] = useState('');
  const [focusPointer, setFocusPointer] = useState<string | null>(null);
  const topRef = useRef<HTMLDivElement>(null);
  const skipTop = useRef(false);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [marked, setMarked] = useState<ReadonlySet<string>>(new Set());
  const [target, setTarget] = useState<CommentTarget | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState<{ title: string; body?: string } | null>(null);
  const [next, setNext] = useState<{ requirementId: string; name: string } | null>(null);
  /** 版が違ったときの選ばせ方（衝突した項目だけ）。開いている間だけ入る */
  const [conflict, setConflict] = useState<ConflictState | null>(null);
  /** JSON の入力欄の作り直しの印（相手の内容を取り込んだときなど、画面の値を入れ替えたときだけ変える） */
  const [reloads, setReloads] = useState(0);
  /** 選ばせる画面を開いているか（周期の処理から見る） */
  const conflictOpen = useRef(false);
  conflictOpen.current = conflict !== null;
  const resolving = useRef(false);
  const autoMerges = useRef(0);

  // 自動保存。画面の中の値は、ここが持つ（送った版は応答の版で更新する）
  const saver = useMemo(
    () =>
      new DraftSaver<Record<string, unknown>>({
        initial: loaded.submission.data,
        version: loaded.submission.version,
        send: async (data, version) => {
          const p = draftPayload(formRef.current, data);
          const next = await submissionApi.saveDraft(id, version, p.data, p.fileIds);
          autoMerges.current = 0;
          setSub((s) => ({
            ...s,
            draftUpdatedByName: T.draftUpdatedBySelf,
            updatedAt: new Date().toISOString(),
          }));
          return next;
        },
      }),
    // 提出が変わったときだけ作り直す（同じ提出の取り直しは下の effect で入れる）
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [id],
  );
  useEffect(() => () => saver.dispose(), [saver]);
  const state = useSyncExternalStore(saver.subscribe, saver.getState);

  // 取り直した内容は、送っていない変更がなければ入れる
  useEffect(() => {
    formRef.current = loaded.form;
    setForm(loaded.form);
    saver.reset(loaded.submission.data, loaded.submission.version);
    setSub(loaded.submission);
  }, [loaded, saver]);

  const hasConfirm = form.confirmRoles.length > 0;
  const confirming = sub.confirming;
  // 自分が確認するときの宣誓（すべてに同意しないと確認できない）
  const mine =
    confirming && confirmation?.canConfirm
      ? confirmation.confirmers.find((c) => c.personId === me)
      : undefined;
  const myPledges = mine?.pledges ?? [];
  const pledgeKey = JSON.stringify([sub.version, myPledges]);
  const checks = agreed.key === pledgeKey ? agreed.checked : myPledges.map(() => false);
  const allChecked = myPledges.every((_, i) => checks[i] === true);
  const setCheck = (i: number, on: boolean) =>
    setAgreed({
      key: pledgeKey,
      checked: myPledges.map((_, k) => (k === i ? on : checks[k] === true)),
    });
  // 書ける人で、今の状態で直せるか（確認中は直せない）
  /** 未解決の指摘の数（差し戻しのとき、直してもらうことの数に使う） */
  const [openRemarks, setOpenRemarks] = useState<number | null>(null);
  const [remarkTotal, setRemarkTotal] = useState<number>(0);
  const [allRoots, setAllRoots] = useState<SubmissionComment[]>([]);
  // 直すところと残りの数は、記録の欄（開くと出る）を開いていなくても読む。スマホでは記録の欄が閉じているため
  useEffect(() => {
    let live = true;
    void submissionApi.comments(id).then(
      (list) => {
        if (!live) return;
        setMarked(new Set(list.filter((c) => !c.resolvedAt).map((c) => c.pointer)));
        setOpenRemarks(list.filter((c) => !c.parentId && !c.resolvedAt).length);
        setRemarkTotal(list.filter((c) => !c.parentId).length);
        setAllRoots(list.filter((c) => !c.parentId));
      },
      () => undefined,
    );
    return () => {
      live = false;
    };
  }, [id, recordsOpen]);
  // 直し終わるまで再提出できない（サーバーでも同じ規則で断る）
  const remarksLeft = sub.status === 'returned' && openRemarks !== null && openRemarks > 0;
  // 直すところ（差し戻し）は、指摘のすぐ下で直す。ほかの回答は「ほかの回答も見る」で開く
  const [showAll, setShowAll] = useState(false);
  const fixMode = sub.status === 'returned' && allRoots.length > 0 && form.formKind !== 'custom';
  const showFullForm = !fixMode || showAll;
  const statusOk = editableOf(form, sub.status);
  const editable = statusOk && !confirming && !busy;
  const canSubmit = statusOk && canSubmitNow(form);
  const data = state.data;
  const fields = useMemo(() => fieldsFor(form, data), [form, data]);
  const pages = useMemo(() => pagesOf(form.uiSchema, fields), [form.uiSchema, fields]);
  const pageIdx = Math.max(
    0,
    pages.findIndex((p) => p.id === pageId),
  );
  // 必須がないページは、開くか何か入れるまで済みにしない
  const [visited, setVisited] = useState<ReadonlySet<string>>(new Set());
  const doneIds = useMemo(
    () =>
      new Set(
        pages
          .filter(
            (p) =>
              requiredDone(p.fields, data) &&
              (visited.has(p.id) || p.fields.some((f) => hasValue(getIn(data, f.path)))),
          )
          .map((p) => p.id),
      ),
    [pages, data, visited],
  );
  const invalidIds = useMemo(
    () =>
      new Set(
        Object.keys(errors)
          .map((p) => pages[pageIndexOf(pages, p)]?.id)
          .filter((x): x is string => x !== undefined),
      ),
    [errors, pages],
  );
  const labelOf = (pointer: string) => titleOfPointer(asNode(form.schema), pointer) || pointer;

  // ページを変えたら、ページの先頭へ（ほかの要因で番号が変わったときは動かさない）
  const shownPage = useRef(pageId);
  useEffect(() => {
    if (shownPage.current === pageId) return;
    shownPage.current = pageId;
    if (skipTop.current) {
      skipTop.current = false;
      return;
    }
    topRef.current?.scrollIntoView({ block: 'start', behavior: 'smooth' });
    topRef.current?.focus({ preventScroll: true });
  }, [pageId]);
  // 422 や「項目へ」のあとは、描き直したあとで項目へ寄せる
  useEffect(() => {
    if (focusPointer === null) return;
    scrollToPointer(focusPointer);
    setFocusPointer(null);
  }, [focusPointer]);

  const goPage = (index: number) => {
    const p = pages[index];
    const from = pages[pageIdx];
    if (from) setVisited((v) => new Set(v).add(from.id));
    if (p) setPageId(p.id);
  };
  /** 項目へ移る（別のページなら、そのページを開いてから寄せる） */
  const jumpTo = (pointer: string) => {
    const i = pageIndexOf(pages, pointer);
    const page = pages[i];
    if (page && page.id !== pageId) {
      skipTop.current = true;
      setPageId(page.id);
    }
    setFocusPointer(pointer);
  };

  const setAt = (path: Path, value: unknown) => {
    saver.change(setIn(saver.getState().data, path, value) as Record<string, unknown>);
    setErrors((cur) => (Object.keys(cur).length === 0 ? cur : {}));
  };

  // コメントは提出した内容（改訂）に付く。まだ提出していないフォームには出さない
  const commentable = !['not_started', 'draft'].includes(sub.status) || marked.size > 0;

  const ctx: FormCtx = {
    data,
    editable,
    setAt,
    errors,
    marked,
    // 差し戻しのあとの再提出では、残っているコメントを「差し戻しのコメント」として強調する（11-FR-41）
    markLabel: sub.status === 'returned' ? T.returnCommentLabel : undefined,
    formVersionId: form.formVersionId,
    onComment: commentable
      ? (pointer, label) => {
          setTarget({ pointer, label });
          document
            .getElementById('comments')
            ?.scrollIntoView({ block: 'start', behavior: 'smooth' });
        }
      : undefined,
  };

  // 画面を離れるとき: 送り終えてから移る。失敗していたら、移るかを聞く（入力は消えるため）
  const unsaved = saver.unsaved;
  const blocker = useBlocker(unsaved);
  useEffect(() => {
    if (blocker.state !== 'blocked') return;
    void saver.flush().then(async (ok) => {
      if (ok) return blocker.proceed();
      const leave = await confirm({
        title: T.unsavedLeaveTitle,
        description: T.unsavedLeaveDesc,
        confirmLabel: T.leaveConfirmLabel,
        cancelLabel: T.stayCancelLabel,
        destructive: true,
      });
      if (leave) blocker.proceed();
      else blocker.reset();
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [blocker.state]);
  // タブを閉じる・再読み込みの前にも、未保存の確認を出す
  useEffect(() => {
    if (!unsaved) return;
    const h = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener('beforeunload', h);
    return () => window.removeEventListener('beforeunload', h);
  }, [unsaved]);

  /** 確認の状況を取り直す（確認が要る様式・確認中のとき）。取れたものを返す */
  const loadConfirmation = async (): Promise<SubmissionConfirmation | null> => {
    try {
      const c = await submissionApi.confirmation(id);
      setConfirmation(c);
      return c;
    } catch {
      return null;
    }
  };
  useEffect(() => {
    if (hasConfirm) void loadConfirmation();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [hasConfirm, id, sub.version, sub.confirming]);

  // 確認する人の宣誓を見つけるため、人の id（v1 の /me。確認の personId と同じ uuid）を読む
  useEffect(() => {
    fetchOpenApiMe()
      .then((m) => setMe(m?.id ?? ''))
      .catch(() => {
        // 自分の宣誓が分からないと確認できない（「確認した」は押せないまま）
        if (hasConfirm) setError(TEXTS.submission.loadFailed);
      });
  }, [hasConfirm]);

  // 提出済みなら、最新の版の確認の記録を読む（失敗しても画面は止めない）
  useEffect(() => {
    if (!sub.submittedAt) return;
    let alive = true;
    const load = async () => {
      try {
        const list = await submissionApi.revisions(id);
        const last = list.reduce<(typeof list)[number] | null>(
          (m, r) => (m === null || r.number > m.number ? r : m),
          null,
        );
        if (alive) setRecords(last?.confirmations ?? []);
      } catch {
        // 記録が読めなくても、提出の画面は使える
      }
    };
    void load();
    return () => {
      alive = false;
    };
  }, [id, sub.submittedAt]);

  /** 様式が変わった（公開後の編集）。新しい様式を取り、消えた項目を知らせる。手元の値は、保存のときに新しい様式で外れる */
  const adoptForm = async (formVersionId: string) => {
    if (formVersionId === formRef.current.formVersionId) return;
    const f = await submissionApi.form(id);
    formRef.current = f;
    setForm(f);
    const removed = removedKeysOf(saver.getState().data, f);
    setNotice({
      title: TEXTS.submission.formUpdated,
      body: removed.length > 0 ? T.droppedFieldsNotice(removed.length) : undefined,
    });
  };

  // 団体で共有する下書き: ほかの人の保存を見る（10秒ごと・画面が見えているとき・フォーカスを戻したとき）
  useEffect(() => {
    let alive = true;
    let running = false;
    const tick = async () => {
      if (!alive || running || document.hidden) return;
      const { status } = saver.getState();
      if (status === 'saving') return;
      if (status === 'conflict') {
        // 前に相手の内容を取れなかったときは、ここで取り直す
        if (!conflictOpen.current) void onVersionConflict();
        return;
      }
      running = true;
      try {
        const latest = await submissionApi.get(id);
        // 取っている間に保存や確認の開始が済んでいたら、古い応答なので使わない
        if (!alive || latest.version < saver.getState().version) return;
        await adoptForm(latest.formVersionId);
        if (!alive || latest.version < saver.getState().version) return;
        setSub(latest);
        // 手元に送っていない変更がなければ、新しい版を入れる（あれば、次の保存で版の食い違いとして扱う）
        if (latest.version > saver.getState().version && !saver.unsaved) {
          saver.loadServer(latest.data, latest.version);
          setReloads((n) => n + 1);
        }
        if (hasConfirm || latest.confirming) await loadConfirmation();
      } catch {
        // 取れなかったら次の周期で取り直す
      } finally {
        running = false;
      }
    };
    const timer = setInterval(() => void tick(), POLL_MS);
    const onFocus = () => void tick();
    window.addEventListener('focus', onFocus);
    return () => {
      alive = false;
      clearInterval(timer);
      window.removeEventListener('focus', onFocus);
    };
    // 画面の値・様式の参照は ref と saver から読むので、提出が変わったときだけ作り直す
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [id, hasConfirm]);

  /**
   * 版が違った（ほかの端末や、ほかの人が保存した）ときの解決。
   * 相手が確認を始めていれば、確認中の表示にする。そうでなければ三方向のマージで取り込み、衝突した項目だけ選ばせる。
   */
  const onVersionConflict = async () => {
    if (resolving.current) return;
    resolving.current = true;
    try {
      await takeServerVersion();
    } finally {
      resolving.current = false;
    }
  };
  const takeServerVersion = async () => {
    setError('');
    let latest: Submission;
    try {
      latest = await submissionApi.get(id);
    } catch {
      setError(T.fetchLatestFailed);
      return;
    }
    await adoptForm(latest.formVersionId);
    setSub(latest);
    if (latest.confirming) {
      const lost = changedCount(saver.serverBase, saver.getState().data);
      saver.loadServer(latest.data, latest.version);
      setReloads((n) => n + 1);
      void loadConfirmation();
      setNotice({
        title: TEXTS.submission.confirmingStarted,
        body: lost > 0 ? TEXTS.submission.unsavedLost(lost) : undefined,
      });
      return;
    }
    const mine = saver.getState().data;
    const { merged, conflicts } = mergeDraft(saver.serverBase, mine, latest.data);
    if (conflicts.length === 0 && autoMerges.current < MAX_AUTO_MERGE) {
      autoMerges.current++;
      saver.resolve(merged, latest.data, latest.version);
      setReloads((n) => n + 1);
      setNotice({ title: TEXTS.submission.merged });
      return;
    }
    // 取り込めない項目だけを選ばせる（衝突がないのに繰り返したときは、食い違う全部を選ばせる）
    const keys =
      conflicts.length > 0
        ? keysOfUnits(conflicts, mine, latest.data)
        : differingKeys(mine, latest.data);
    const pick = (src: Record<string, unknown>) =>
      Object.fromEntries(keys.filter((k) => Object.hasOwn(src, k)).map((k) => [k, src[k]]));
    setConflict({ mine: pick(mine), server: pick(latest.data), keys, merged, latest });
  };
  useEffect(() => {
    if (state.status === 'conflict' && conflict === null) void onVersionConflict();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [state.status]);

  /** 選んだ内容を、相手の版の上に保存する（取り込めた項目は、そのまま） */
  const resolveConflict = (picked: Record<string, unknown>) => {
    if (!conflict) return;
    const final: Record<string, unknown> = { ...conflict.merged };
    for (const k of conflict.keys) delete final[k];
    Object.assign(final, picked);
    setSub(conflict.latest);
    saver.resolve(final, conflict.latest.data, conflict.latest.version);
    setConflict(null);
    setReloads((n) => n + 1);
  };
  /** 手元の変更を捨てて、相手の内容を読み込む */
  const discardToServer = () => {
    if (!conflict) return;
    setSub(conflict.latest);
    saver.loadServer(conflict.latest.data, conflict.latest.version);
    setConflict(null);
    setReloads((n) => n + 1);
  };

  /** 提出の前後に、保存を終える。保存できなければ false（理由は画面に出す） */
  const saveFirst = async (): Promise<boolean> => {
    const ok = await saver.flush();
    if (!ok) setError(T.saveFirstError);
    return ok;
  };

  /** 422 の項目を赤くし、最初の項目のあるページへ移る */
  const showFieldErrors = (e: ProblemError) => {
    const map: Record<string, string> = {};
    for (const f of e.fields) map[f.pointer] = fieldMessage(f.keyword);
    setErrors(map);
    setError(TEXTS.submission.invalidFields);
    const first = e.fields[0]?.pointer;
    if (first !== undefined) jumpTo(first);
  };

  /** 取り直し（版が違った・確認が変わったあと）。送っていない変更は残る */
  const refreshAll = async () => {
    await revalidator.revalidate();
    await loadConfirmation();
  };

  const submit = async () => {
    setError('');
    if (!(await saveFirst())) return;
    const go = await confirm({
      title: T.submitConfirmTitle,
      description: form.stageCount === 0 ? T.submitEditableNote : T.submitReviewStartNote,
      confirmLabel: TEXTS.common.submit,
    });
    if (!go) return;
    setBusy(true);
    try {
      const res = await submissionApi.submit(id, saver.getState().version);
      setSub((s) => ({
        ...res,
        draftUpdatedByName: res.draftUpdatedByName ?? s.draftUpdatedByName,
      }));
      setErrors({});
      saver.reset(res.data, res.version);
      setReloads((n) => n + 1);
      const list = await loadSubmissions(participationId).catch(() => []);
      const following = list.find(
        (s) => s.requirementId !== summary.requirementId && needsAction(s),
      );
      setNext(following ? { requirementId: following.requirementId, name: following.name } : null);
    } catch (e) {
      if (e instanceof ProblemError && e.status === 422) {
        showFieldErrors(e);
      } else if (e instanceof ProblemError && e.status === 412) {
        setError(T.submitConflictReloaded);
        await refreshAll();
      } else if (
        e instanceof ProblemError &&
        e.status === 409 &&
        e.problem === 'confirmation-required'
      ) {
        setError(T.confirmAllBeforeSubmit);
        await refreshAll();
      } else if (e instanceof ProblemError && e.status === 409 && e.problem === 'confirming') {
        setError(T.confirmAlreadyStarted);
        await refreshAll();
      } else {
        setError(e instanceof Error ? e.message : T.submitFailed);
      }
    } finally {
      setBusy(false);
    }
  };

  const withdraw = async () => {
    setError('');
    if (!(await saveFirst())) return;
    const go = await confirm({
      title: T.withdrawTitle,
      description: T.withdrawDesc,
      confirmLabel: T.withdrawConfirm,
      destructive: true,
    });
    if (!go) return;
    setBusy(true);
    try {
      const res = await submissionApi.withdraw(id, saver.getState().version);
      setSub((s) => ({
        ...res,
        draftUpdatedByName: res.draftUpdatedByName ?? s.draftUpdatedByName,
      }));
      saver.reset(res.data, res.version);
      setReloads((n) => n + 1);
      setNext(null);
    } catch {
      setError(T.withdrawFailed);
    } finally {
      setBusy(false);
    }
  };

  /** 確認を始める（書ける人。先に保存を終え、確認する人を見せてから始める） */
  const startConfirm = async () => {
    setError('');
    if (!(await saveFirst())) return;
    const people = confirmation?.confirmers ?? [];
    const go = await confirm({
      title: T.startConfirmTitle,
      description: (
        <span className="block space-y-2">
          <span className="block">{TEXTS.submission.lockedWhileConfirming}</span>
          <span className="block break-words">
            {T.confirmerListNote(
              people.length === 0
                ? T.notSetValue
                : people
                    .map(
                      (c) =>
                        `${c.name}${pledgeNoteOf(c) ? ` ${pledgeNoteOf(c)}` : ''}（${c.roles.map(confirmRoleLabel).join(T.confirmerRolesSeparator)}）`,
                    )
                    .join('、'),
            )}
          </span>
        </span>
      ),
      confirmLabel: TEXTS.submission.startConfirm,
    });
    if (!go) return;
    setBusy(true);
    try {
      const res = await submissionApi.startConfirmation(id, saver.getState().version);
      setSub((s) => ({
        ...res,
        draftUpdatedByName: res.draftUpdatedByName ?? s.draftUpdatedByName,
      }));
      saver.reset(res.data, res.version);
      await loadConfirmation();
    } catch (e) {
      if (e instanceof ProblemError && e.status === 422) {
        showFieldErrors(e);
      } else if (
        e instanceof ProblemError &&
        e.status === 409 &&
        e.problem === 'confirmer-missing'
      ) {
        const c = await loadConfirmation();
        const missing = (c?.missingRoles ?? []).map(confirmRoleLabel);
        setError(
          TEXTS.submission.rolesMissing(
            missing.length > 0 ? missing.join(T.confirmerRolesSeparator) : T.confirmerRoleLabel,
          ),
        );
      } else if (e instanceof ProblemError && e.status === 412) {
        setError(T.contentChangedElsewhere);
        await refreshAll();
      } else if (e instanceof ProblemError && e.status === 409 && e.problem === 'confirming') {
        setError(T.confirmAlreadyStarted);
        await refreshAll();
      } else {
        setError(e instanceof Error ? e.message : T.startConfirmFailed);
      }
    } finally {
      setBusy(false);
    }
  };

  /** 確認した（対象者本人だけ。確認は版を変えない）。同意した宣誓の文を送る */
  const confirmMine = async () => {
    setError('');
    setBusy(true);
    const pledges = myPledges.filter((_, i) => checks[i] === true);
    try {
      setConfirmation(await submissionApi.confirm(id, saver.getState().version, pledges));
    } catch (e) {
      if (e instanceof ProblemError && e.status === 403) setError(T.notConfirmerError);
      else if (e instanceof ProblemError && e.status === 412) {
        setError(T.submitConflictReloaded);
        await refreshAll();
      } else if (
        e instanceof ProblemError &&
        e.status === 409 &&
        e.problem === 'pledges-required'
      ) {
        setError(TEXTS.submission.pledgesChanged);
        setAgreed({ key: '', checked: [] });
        await refreshAll();
      } else setError(e instanceof Error ? e.message : T.confirmFailed);
    } finally {
      setBusy(false);
    }
  };

  /** 確認をやめて編集に戻す（確認の記録は消える） */
  const cancelConfirm = async () => {
    setError('');
    const go = await confirm({
      title: T.cancelConfirmTitle,
      description: T.cancelConfirmDesc,
      confirmLabel: T.cancelConfirmLabel,
      destructive: true,
    });
    if (!go) return;
    setBusy(true);
    try {
      const res = await submissionApi.cancelConfirmation(id, saver.getState().version);
      setSub((s) => ({
        ...res,
        draftUpdatedByName: res.draftUpdatedByName ?? s.draftUpdatedByName,
      }));
      saver.reset(res.data, res.version);
      await loadConfirmation();
    } catch (e) {
      if (e instanceof ProblemError && e.status === 412) {
        setError(T.submitConflictReloaded);
        await refreshAll();
      } else setError(T.cancelConfirmFailed);
    } finally {
      setBusy(false);
    }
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
    conflict: T.saveConflict,
  }[state.status];

  const closed = isClosed(form.dueAt);
  const rejectLate = closed && form.latePolicy === 'reject';
  const showBar = statusOk || confirming || sub.status === 'submitted';
  const complete = confirmation?.complete ?? false;
  const shared = form.respondentScope === 'participation';

  return (
    <Page width="wide">
      <PageHeader
        title={summary.name}
        back={{ to: `/orgs/${participationId}/submissions`, label: T.formsBackLabel }}
        badges={
          // スマホでは、印は下の1行（フォーム名の下）にまとめる
          <span className="hidden flex-wrap items-center gap-2 sm:flex">
            <StatusBadge tone={TONE[sub.status]}>{submissionStatusLabel(sub.status)}</StatusBadge>
            {sub.late && <StatusBadge tone="attention">{T.lateSubmissionBadge}</StatusBadge>}
            {confirming && <StatusBadge tone="progress">{T.confirmingBadge}</StatusBadge>}
          </span>
        }
        note={
          <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span className="sm:hidden">{submissionStatusLabel(sub.status)}・</span>
            {form.required ? TEXTS.common.required : T.optionalNote}
            <DueBadge dueAt={form.dueAt} />
            {shared && (
              <>
                <StatusBadge tone="progress">{TEXTS.submission.shareWithOrg}</StatusBadge>
                {sub.draftUpdatedByName && (
                  <span className="text-muted-foreground text-xs">
                    {TEXTS.submission.lastSavedBy} {sub.draftUpdatedByName} {mdhm(sub.updatedAt)}
                  </span>
                )}
              </>
            )}
          </span>
        }
      />

      {error && <ErrorAlert>{error}</ErrorAlert>}
      {notice && (
        <Notice title={notice.title}>
          {notice.body && <span className="block break-words">{notice.body}</span>}
        </Notice>
      )}
      {(sub.status === 'returned' || sub.status === 'rejected') && (
        <Notice
          kind="warning"
          title={sub.status === 'returned' ? T.returnedTitle : T.rejectedTitle}
        >
          <span className="block whitespace-pre-wrap break-words">{sub.reason || T.noReason}</span>
        </Notice>
      )}
      {next && (
        <Notice title={T.submittedTitle}>
          {T.nextFormLabel}{' '}
          <Link
            className="underline"
            to={`/orgs/${participationId}/submissions/${next.requirementId}`}
          >
            {next.name}
          </Link>
        </Notice>
      )}
      {form.stageCount === 0 && <Notice>{T.respondentRecordedNote}</Notice>}
      {sub.status === 'approved' && form.stageCount === 0 && editable && (
        <Notice>{T.editableUntilDeadlineNote}</Notice>
      )}
      {closed && editable && !rejectLate && (
        <Notice kind="warning">{T.lateSubmitAllowedNote}</Notice>
      )}
      {rejectLate && <Notice kind="warning">{T.pastDeadlineNote}</Notice>}
      {!form.canEdit && (
        <Notice>
          {confirming && (confirmation?.canConfirm ?? false)
            ? T.isConfirmerNote
            : TEXTS.submission.noEditPermission}
        </Notice>
      )}

      <div
        className={cn(
          'grid gap-8',
          commentable ? 'lg:grid-cols-[minmax(0,1fr)_20rem]' : 'max-w-3xl',
        )}
      >
        <FormContext.Provider value={ctx}>
          <div className="min-w-0 space-y-6">
            {fixMode && (
              <section aria-label={T.fixListTitle} className="space-y-3">
                <div className="space-y-1">
                  <h2 className="text-base font-bold">{T.fixListHeading(allRoots.length)}</h2>
                  <p className="text-muted-foreground text-sm">{T.fixRequestNote}</p>
                </div>
                <ul className="space-y-3">
                  {allRoots.map((c) => {
                    const spec = fields.find((f) => f.pointer === c.pointer);
                    return (
                      <li key={c.id} className="space-y-3 rounded-lg border px-4 py-3">
                        <div className="flex items-start justify-between gap-3">
                          <p className="min-w-0 font-bold break-words">{labelOf(c.pointer)}</p>
                          <span
                            className={cn(
                              'shrink-0 text-sm font-bold',
                              c.resolvedAt ? 'text-emerald-700' : 'text-amber-700',
                            )}
                          >
                            {c.resolvedAt ? T.fixedDone : T.fixNotYet}
                          </span>
                        </div>
                        <div className="flex items-start gap-2 rounded-md bg-amber-50 px-3 py-2 text-sm">
                          <span className="shrink-0 font-bold text-amber-800">
                            {T.reviewerSays}
                          </span>
                          <p className="min-w-0 break-words">{c.body}</p>
                        </div>
                        {spec && <FieldAt spec={spec} />}
                      </li>
                    );
                  })}
                </ul>
                {!showAll && (
                  <Button variant="outline" className="h-11" onClick={() => setShowAll(true)}>
                    {T.otherAnswersButton}
                  </Button>
                )}
              </section>
            )}
            {hasConfirm && (
              <ConfirmationPanel confirmation={confirmation} confirming={confirming} />
            )}
            {form.formKind === 'custom' ? (
              <JsonPayloadEditor
                key={`${sub.id}-${reloads}`}
                value={data}
                disabled={!ctx.editable}
                serverErrors={Object.entries(errors).map(([p, m]) => `${labelOf(p)}：${m}`)}
                onChange={(next) => saver.change(next)}
              />
            ) : showFullForm ? (
              <div ref={topRef} tabIndex={-1} className="outline-none">
                <FormPages
                  pages={pages}
                  index={pageIdx}
                  onIndex={goPage}
                  done={doneIds}
                  invalid={invalidIds}
                />
              </div>
            ) : null}
            {sub.submittedAt && (
              <Section title={TEXTS.submission.submittedContent} className="pt-2">
                <PdfButton submissionId={id} />
              </Section>
            )}
            {records.length > 0 && (
              <Section title={TEXTS.common.confirmationRecord} className="pt-2">
                <ConfirmationRecords confirmations={records} />
              </Section>
            )}
          </div>
        </FormContext.Provider>
        <aside
          id="comments"
          hidden={!commentable}
          className="min-w-0 lg:sticky lg:top-6 lg:self-start"
        >
          {sub.status === 'returned' && remarkTotal > 0 && (
            <div className="mb-4 space-y-2 rounded-lg border p-4">
              <p className="font-bold">
                {openRemarks && openRemarks > 0 ? T.remainingFixes(openRemarks) : T.allFixed}
              </p>
              <div
                role="progressbar"
                aria-valuemin={0}
                aria-valuemax={remarkTotal}
                aria-valuenow={remarkTotal - (openRemarks ?? 0)}
                className="bg-muted h-2 w-full overflow-hidden rounded-full"
              >
                <div
                  className="bg-primary h-full transition-all"
                  style={{ width: `${((remarkTotal - (openRemarks ?? 0)) / remarkTotal) * 100}%` }}
                />
              </div>
              <p className="text-muted-foreground text-sm">
                {openRemarks && openRemarks > 0
                  ? T.remainingFixesNote(openRemarks)
                  : T.allFixedNote}
              </p>
              {canSubmit && !hasConfirm && (
                <Button
                  className="h-11 w-full"
                  disabled={busy || state.status === 'saving' || remarksLeft}
                  onClick={() => void submit()}
                >
                  {T.resubmitButton}
                </Button>
              )}
              <div className="border-t pt-3">
                <p className="text-sm font-bold">{T.afterTitle}</p>
                <p className="text-muted-foreground text-sm">{T.afterNote}</p>
              </div>
            </div>
          )}
          <Button variant="outline" className="h-11 w-full" onClick={() => setRecordsOpen(true)}>
            {T.recordsButton}
          </Button>
        </aside>
      </div>

      <Sheet open={recordsOpen} onOpenChange={setRecordsOpen}>
        <SheetContent side="right" className="max-h-[85vh] overflow-y-auto">
          <SheetHeader>
            <SheetTitle>{T.recordsButton}</SheetTitle>
          </SheetHeader>
          <CommentsPanel
            submissionId={id}
            labelOf={labelOf}
            target={target}
            onClearTarget={() => setTarget(null)}
            onLoaded={setMarked}
            onCount={setOpenRemarks}
            onTotal={setRemarkTotal}
            onAllRoots={setAllRoots}
            onJump={jumpTo}
            // 団体は、指摘を直したら「直した」にする（直し終えたものだけが再提出の条件を満たす）
            onResolve={
              editable
                ? async (commentId) => {
                    await submissionApi.resolveComment(commentId);
                  }
                : undefined
            }
            resolveLabel={TEXTS.common.fixedMark}
          />
        </SheetContent>
      </Sheet>

      {myPledges.length > 0 && (
        <Section title={T.declarationTitle} className="max-w-3xl pt-2">
          <ul className="space-y-1">
            {myPledges.map((text, i) => (
              <li key={i} className="flex min-h-11 items-start gap-3 py-2.5">
                <Checkbox
                  id={`pledge-${i}`}
                  checked={checks[i] === true}
                  disabled={busy}
                  onCheckedChange={(v) => setCheck(i, v === true)}
                  className="mt-[3px]"
                />
                <Label
                  htmlFor={`pledge-${i}`}
                  className="min-w-0 flex-1 leading-relaxed font-normal whitespace-pre-wrap break-words"
                >
                  {text}
                </Label>
              </li>
            ))}
          </ul>
          {!allChecked && (
            <p className="text-muted-foreground text-sm">{TEXTS.submission.checkAllPledges}</p>
          )}
        </Section>
      )}

      {showBar && (
        <div
          className={cn(
            // 画面の下に付ける（fixed にすると、PC でサイドバーの下の項目を隠す）
            'bg-background/95 sticky z-30 -mx-4 border-t px-4 py-3 backdrop-blur print:hidden',
            'bottom-0',
          )}
        >
          <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3">
            <p
              role="status"
              aria-live="polite"
              className="flex flex-wrap items-center gap-2 text-sm"
            >
              {/* 直し終えていない指摘の数（再提出の前に出す） */}
              {sub.status === 'returned' && remarkTotal > 0 && remarksLeft && (
                <span className="font-bold">{T.fixRemainingCount(openRemarks ?? 0)}</span>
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
            <div className="flex w-full flex-wrap items-center justify-end gap-2 sm:w-auto">
              {sub.status === 'submitted' && (
                <Button
                  variant="outline"
                  className="h-11 flex-1 sm:flex-none"
                  disabled={busy}
                  onClick={() => void withdraw()}
                >
                  {T.withdrawConfirm}
                </Button>
              )}
              {confirming && confirmation?.canConfirm && (
                <Button
                  className="h-11 flex-1 sm:flex-none"
                  disabled={busy || !mine || !allChecked}
                  onClick={() => void confirmMine()}
                >
                  {TEXTS.submission.confirmed}
                </Button>
              )}
              {confirming && statusOk && (
                <Button
                  variant="outline"
                  className="h-11 flex-1 sm:flex-none"
                  disabled={busy}
                  onClick={() => void cancelConfirm()}
                >
                  {TEXTS.submission.stopConfirmEdit}
                </Button>
              )}
              {hasConfirm && !confirming && canSubmit && sub.status !== 'submitted' && (
                <Button
                  className="h-11 flex-1 sm:flex-none"
                  disabled={busy || state.status === 'saving'}
                  onClick={() => void startConfirm()}
                >
                  {TEXTS.submission.startConfirm}
                </Button>
              )}
              {/* 直すところがある返された提出は、下の帯の「再提出」で出す（直し終えるまで押せない） */}
              {sub.status === 'returned' && commentable && remarkTotal > 0 && canSubmit && (
                <Button
                  className="h-11 flex-1 sm:flex-none"
                  disabled={busy || state.status === 'saving' || remarksLeft}
                  onClick={() => void submit()}
                >
                  {T.resubmitButton}
                </Button>
              )}
              {!hasConfirm &&
                canSubmit &&
                sub.status !== 'submitted' &&
                !(commentable && sub.status === 'returned' && remarkTotal > 0) && (
                  <Button
                    className="h-11 flex-1 sm:flex-none"
                    disabled={busy || state.status === 'saving' || remarksLeft}
                    onClick={() => void submit()}
                  >
                    {sub.status === 'approved' ? T.fixAndSubmit : TEXTS.common.submit}
                  </Button>
                )}
              {hasConfirm && confirming && statusOk && (
                <span className="flex flex-wrap items-center justify-end gap-2">
                  {!complete && (
                    <span className="text-muted-foreground text-sm">
                      {TEXTS.submission.needAllConfirmed}
                    </span>
                  )}
                  <Button
                    className="h-11 flex-1 sm:flex-none"
                    disabled={busy || !complete || state.status === 'saving' || remarksLeft}
                    onClick={() => void submit()}
                  >
                    {TEXTS.common.submit}
                  </Button>
                </span>
              )}
            </div>
          </div>
        </div>
      )}

      <AlertDialog open={state.status === 'conflict' && conflict !== null}>
        <AlertDialogContent className="max-h-[90vh] overflow-y-auto">
          <AlertDialogHeader>
            <AlertDialogTitle>{TEXTS.submission.conflictTitle}</AlertDialogTitle>
            <AlertDialogDescription>{T.conflictResolveDesc}</AlertDialogDescription>
          </AlertDialogHeader>
          {conflict && (
            <>
              <ConflictPicker
                mine={conflict.mine}
                server={conflict.server}
                labelOf={labelOf}
                onResolve={resolveConflict}
              />
              <div className="flex justify-end">
                <Button variant="link" className="h-11" onClick={discardToServer}>
                  {TEXTS.submission.takeTheirs}
                </Button>
              </div>
            </>
          )}
        </AlertDialogContent>
      </AlertDialog>
    </Page>
  );
}
