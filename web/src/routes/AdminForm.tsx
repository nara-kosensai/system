import { TEXTS } from '@/lib/texts';
import { useEffect, useMemo, useRef, useState } from 'react';
import { Link, useLoaderData, useLocation, useNavigate, useRevalidator } from 'react-router';
import { Button, Stepper, StatusBadge } from '@kosensai/ui';
import { useConfirm } from '@/components/ConfirmDialog';
import { ErrorAlert, Notice, Page, PageHeader } from '@/components/Page';
import {
  SCOPE_LABELS,
  emptyRequirementForm,
  pledgeCountOf,
  formApi,
  requirementApi,
  requirementBody,
  keepKnownStageRoles,
  requirementToForm,
  reviseErrorMessage,
  targetsLabel,
  templateFileIdsOf,
  toReviewStages,
  type AdminFiscalYear,
  type FormTemplateSummary,
  type FormType,
  type FormVersionDetail,
  type ReviewerRole,
  type ReviseResult,
  type Requirement,
  type RequirementForm,
  type ReviewStage,
  type ReviewStageDraft,
  type TargetField,
} from '@/lib/documentsAdmin';
import {
  DRAFT_VERSION,
  clearDraft,
  draftKey,
  readDraft,
  type FormDraft,
} from '@/lib/formEditorDraft';
import {
  buildForm,
  parseItems,
  sectionsOf,
  type EditorSection,
  type FormItem,
} from '@/lib/forms/items';
import { useAction } from '@/lib/useAction';
import { DraftDialog, ReviseDialog } from './adminform/dialogs';
import { confirmRoleName } from './adminform/StepSchedule';
import { StepBasics } from './adminform/StepBasics';
import { StepItems } from './adminform/StepItems';
import { StepSchedule } from './adminform/StepSchedule';
import { useFormDraft } from './adminform/useFormDraft';
import {
  BLANK,
  EMPTY,
  STEPS,
  basicErrors,
  emptySectionIds,
  scheduleErrors,
  stepIndex,
  stepInvalid,
  typeOfVersion,
  type Definition,
  type StepId,
} from './adminform/model';

const T = TEXTS.adminForm;

export type AdminFormData = {
  /** サインインしている人（控えの鍵に使う） */
  personId: string;
  edition: AdminFiscalYear | null;
  /** これまでに作った定義（新しく作るときの元と、専用画面の型の見分けに使う） */
  forms: FormTemplateSummary[];
  /** 審査の担当の一覧（段の選択肢。今の担当にない段は未選択に直す） */
  roles: ReviewerRole[];
  requirement: Requirement | null;
  version: FormVersionDetail | null;
  stages: ReviewStage[];
  /** 対象の条件に使える追加項目（年度の参加。取れなければ空） */
  targetFields: TargetField[];
};

const toDraft = (s: ReviewStage): ReviewStageDraft => ({
  role: s.role,
  passRule: s.passRule,
  deadlineBusinessDays: s.deadlineBusinessDays,
});

/** 画面の初めの状態（読んだ定義から）。控えとの比べ方も、ここで決める */
function initialState(data: AdminFormData) {
  const { requirement, version } = data;
  const form = requirement ? requirementToForm(requirement) : emptyRequirementForm();
  const stages = data.stages.map(toDraft);
  const base: Definition = version
    ? { schema: version.schema, uiSchema: version.uiSchema ?? {} }
    : EMPTY;
  const items = parseItems(base.schema, base.uiSchema);
  const sections = sectionsOf(base.uiSchema);
  return {
    form,
    stages,
    base,
    items,
    sections,
    type: typeOfVersion(data.forms, version?.id),
    snapshot: JSON.stringify([form, stages, buildForm(items, base, sections)]),
  };
}

/** 今のサーバーの状態の目印（控えを作った後に、ほかの変更が保存されたかを見る） */
const serverStamp = ({ requirement, version, stages }: AdminFormData) =>
  requirement ? JSON.stringify([requirement, version?.id ?? null, stages]) : null;

/** 控えの中身が、画面の初めの内容と同じか（同じなら、控えは要らない） */
const contentOfDraft = (d: FormDraft) =>
  JSON.stringify([
    d.form,
    d.stages,
    buildForm(d.items, { schema: d.base.schema, uiSchema: d.base.uiSchema }, d.sections),
  ]);

/**
 * フォームの作成と編集（SPEC-11 11-FR-05・10・11・13・70〜75）。3 段（基本情報・受付と確認・項目）で決める。
 * 公開すると、対象の団体に提出（未着手）を作り、受信箱に「やること」を出す。公開後は「更新」で変える（通知は選べる）。
 */
export function AdminForm() {
  const data = useLoaderData<AdminFormData>();
  // 別のフォームへ移ったら、画面の入力も作り直す
  return <FormScreen key={data.requirement?.id ?? 'new'} data={data} />;
}

function FormScreen({ data }: { data: AdminFormData }) {
  const { edition, forms, requirement, version } = data;
  const navigate = useNavigate();
  const location = useLocation();
  const revalidator = useRevalidator();
  const confirm = useConfirm();
  const { run, pending, error } = useAction();
  const published = requirement?.status === 'published';

  const [init] = useState(() => initialState(data));
  // 公開・更新のあとも画面は作り直さないので、読み直した内容から毎回求める
  const serverSnapshot = useMemo(() => serverStamp(data), [data]);
  // 公開した版の項目の名前（種類を変えず、新しい名前はこれと重ならないようにする）
  const original = useMemo(
    () =>
      new Set(
        published && version
          ? parseItems(version.schema, version.uiSchema ?? {}).map((i) => i.key)
          : [],
      ),
    [published, version],
  );
  const [form, setForm] = useState<RequirementForm>(init.form);
  const [stages, setStages] = useState<ReviewStageDraft[]>(init.stages);
  const [base, setBase] = useState<Definition>(init.base);
  const [items, setItems] = useState<FormItem[]>(init.items);
  const [sections, setSections] = useState<EditorSection[]>(init.sections);
  const [type, setType] = useState<FormType>(init.type);
  const [source, setSource] = useState(BLANK);
  const [jsonValid, setJsonValid] = useState(true);
  const [preview, setPreview] = useState<Record<string, unknown>>({});

  // 段の移動（送った場合のみ、その段の文を出す）
  const fromState = (location.state as { step?: unknown } | null)?.step;
  const [step, setStep] = useState<StepId>(
    typeof fromState === 'string' && STEPS.some((s) => s.id === fromState)
      ? (fromState as StepId)
      : 'basic',
  );
  const [visited, setVisited] = useState<Set<StepId>>(
    () => new Set(requirement ? STEPS.map((s) => s.id) : [step]),
  );
  const [checked, setChecked] = useState<Set<StepId>>(new Set());
  const [publishTried, setPublishTried] = useState(false);
  const [note, setNote] = useState('');
  const [revised, setRevised] = useState<ReviseResult | null>(null);
  const headingRef = useRef<HTMLHeadingElement>(null);
  const moved = useRef(false);

  const def = useMemo(() => buildForm(items, base, sections), [items, base, sections]);
  const snapshot = JSON.stringify([form, stages, def]);
  const [saved, setSaved] = useState(init.snapshot);
  const dirty = snapshot !== saved;
  // 作る途中で失敗したときに、作り直さずに続きから進めるための控え
  const made = useRef<{ versionId?: string; requirementId?: string }>({});

  // 保存していない編集の控え（人・年度・要件ごと）
  const storageKey = draftKey(data.personId, edition?.id, requirement?.id);
  const [offer, setOffer] = useState<FormDraft | null>(() => {
    const d = readDraft(storageKey);
    if (!d) return null;
    if (contentOfDraft(d) === init.snapshot) {
      clearDraft(storageKey);
      return null;
    }
    return d;
  });
  const drafts = useFormDraft({
    storageKey,
    stamp: snapshot,
    enabled: offer === null && jsonValid,
    dirty,
    build: () => ({
      v: DRAFT_VERSION,
      savedAt: new Date().toISOString(),
      snapshot: serverSnapshot,
      form,
      stages,
      base,
      items,
      sections,
      type,
      source,
      step,
    }),
  });

  const ctx = { form, stages, items, sections, jsonValid };
  const firstInvalid = (): StepId | null => STEPS.find((s) => stepInvalid(s.id, ctx))?.id ?? null;
  const sched = scheduleErrors(form, stages);
  const basicErr = checked.has('basic') ? basicErrors(form) : {};
  const scheduleErr = checked.has('schedule') ? { dueAt: sched.dueAt } : {};
  const emptyItems = items.length === 0 && type !== 'custom';
  const query = edition ? `?edition=${encodeURIComponent(edition.id)}` : '';

  const set = <K extends keyof RequirementForm>(key: K, value: RequirementForm[K]) =>
    setForm((f) => {
      const next = { ...f, [key]: value };
      // 構成員ごとの回答には、提出前の確認と宣誓を置かない
      if (key === 'respondentScope' && value === 'member') {
        next.confirmRoles = [];
        next.confirmPledges = [];
      }
      // 役割を外したら、その役割の宣誓も消す
      if (key === 'confirmRoles')
        next.confirmPledges = f.confirmPledges.filter((p) => next.confirmRoles.includes(p.role));
      return next;
    });

  const load = (d: Definition) => {
    setNote('');
    setBase(d);
    setItems(parseItems(d.schema, d.uiSchema));
    setSections(sectionsOf(d.uiSchema));
  };

  // 段が変わったら、見出しへ移す（最初の表示は除く）
  useEffect(() => {
    if (!moved.current) {
      moved.current = true;
      return;
    }
    headingRef.current?.focus();
  }, [step]);

  const goto = (id: StepId) => {
    setStep(id);
    setVisited((v) => new Set(v).add(id));
    setNote('');
  };
  /** 保存・公開・更新の前に、全部の段を確かめる（直すところのある最初の段へ移す） */
  const checkAll = (): StepId | null => {
    setChecked(new Set(STEPS.map((s) => s.id)));
    const bad = firstInvalid();
    if (bad) goto(bad);
    return bad;
  };
  const next = () => {
    setChecked((c) => new Set(c).add(step));
    if (stepInvalid(step, ctx)) return;
    const i = stepIndex(step);
    if (i < STEPS.length - 1) goto(STEPS[i + 1]!.id);
  };
  const prev = () => {
    const i = stepIndex(step);
    if (i > 0) goto(STEPS[i - 1]!.id);
  };

  const continueDraft = (d: FormDraft) => {
    setForm(d.form);
    setStages(keepKnownStageRoles(d.stages, data.roles));
    setBase(d.base);
    setItems(d.items);
    setSections(d.sections);
    setType(d.type);
    setSource(d.source);
    setVisited((v) => new Set(v).add(d.step));
    setStep(d.step);
    setOffer(null);
  };

  const pickSource = async (value: string) => {
    if (
      items.length > 0 &&
      !(await confirm({
        title: T.confirmSwapTitle,
        description: T.swapDescription,
        confirmLabel: T.swapAction,
      }))
    )
      return;
    if (value === BLANK) {
      load(EMPTY);
      setType('form');
      setSource(BLANK);
      return;
    }
    await run(() => formApi.version(value), {
      onSuccess: (v) => {
        load({ schema: v.schema, uiSchema: v.uiSchema ?? {} });
        setType(typeOfVersion(forms, value));
        setSource(value);
      },
    });
  };

  /** 項目の定義・設定・審査の段をまとめて保存する。保存した要件の id を返す */
  const persist = async (): Promise<string> => {
    let versionId = version && !version.published ? version.id : made.current.versionId;
    if (!versionId) {
      const kind =
        type === 'custom' ? 'custom' : templateFileIdsOf(def.schema).length ? 'file' : 'form';
      // 公開した版は変えられないので、複製した年度の定義などは新しい定義として持つ
      versionId = (await formApi.create(form.name.trim(), def.schema, kind)).versionId;
      made.current.versionId = versionId;
    }
    await formApi.saveDraft(versionId, def.schema, def.uiSchema);
    const body = requirementBody({ ...form, formVersionId: versionId });
    let id = requirement?.id ?? made.current.requirementId;
    if (id) await requirementApi.update(id, body);
    else {
      id = (await requirementApi.create(edition!.id, body)).id;
      made.current.requirementId = id;
    }
    await requirementApi.replaceStages(id, toReviewStages(stages));
    return id;
  };

  /** 保存に成功したあとの後始末（控えを消し、新しい要件の画面へ移る。段は保つ） */
  const afterSave = (id: string) => {
    drafts.stop();
    clearDraft(storageKey);
    setSaved(snapshot);
    if (!requirement)
      void navigate(`/admin/forms/${id}${query}`, { replace: true, state: { step } });
    else void revalidator.revalidate();
  };

  const save = async () => {
    if (checkAll() || !edition) return;
    const res = await run(persist, { success: T.saved });
    if (res.ok) afterSave(res.value);
  };

  const publish = async () => {
    setPublishTried(true);
    if (checkAll() || !edition) return;
    if (emptyItems) {
      goto('items');
      setNote(TEXTS.adminForm.needItems);
      return;
    }
    if (emptySectionIds(items, sections).length > 0) {
      goto('items');
      return;
    }
    const go = await confirm({
      title: T.confirmPublishTitle,
      description: T.publishDescription,
      content: (
        <ul className="list-disc space-y-1 pl-5 text-sm">
          <li>
            {TEXTS.adminForm.targetsLine(targetsLabel(form.targetKinds, form.targetConditions))}
          </li>
          <li>{TEXTS.adminForm.unitLine(SCOPE_LABELS[form.respondentScope])}</li>
          <li>{T.deadlineLine(form.dueAt ? form.dueAt.replace('T', ' ') : TEXTS.common.none)}</li>
          <li>
            {TEXTS.adminForm.confirmLine(
              form.confirmRoles.length === 0
                ? TEXTS.common.none
                : form.confirmRoles
                    .map((r) => {
                      const n = pledgeCountOf(form, r);
                      const role = confirmRoleName(r);
                      return n > 0 ? TEXTS.adminForm.roleWithPledges(role, n) : role;
                    })
                    .join(T.bulletDot),
            )}
          </li>
          <li>
            {TEXTS.adminForm.reviewLine(
              stages.length === 0 ? TEXTS.common.none : T.stageCountLine(stages.length),
            )}
          </li>
        </ul>
      ),
      confirmLabel: TEXTS.common.publish,
    });
    if (!go) return;
    const res = await run(
      async () => {
        const id = dirty || !requirement ? await persist() : requirement.id;
        await requirementApi.publish(id);
        return id;
      },
      { success: T.published2 },
    );
    if (res.ok) afterSave(res.value);
  };

  /** 公開後の更新の本文（dryRun は影響だけ見る） */
  const reviseBody = (notify: boolean, message: string, dryRun: boolean) => ({
    requirement: requirementBody({ ...form, formVersionId: requirement!.formVersionId }),
    baseFormVersionId: requirement!.formVersionId,
    schema: def.schema,
    uiSchema: def.uiSchema,
    notify,
    ...(message ? { message } : {}),
    dryRun,
  });

  /** 更新の確認を開く（影響を取る。サーバーの問題は短い文にして出す） */
  const startUpdate = async () => {
    if (checkAll()) return;
    await run(async () => {
      try {
        setRevised(await requirementApi.revise(requirement!.id, reviseBody(false, '', true)));
      } catch (e) {
        throw new Error(reviseErrorMessage(e), { cause: e });
      }
    });
  };

  const confirmUpdate = async (notify: boolean, message: string) => {
    const res = await run(
      async () => {
        try {
          await requirementApi.revise(requirement!.id, reviseBody(notify, message, false));
        } catch (e) {
          throw new Error(reviseErrorMessage(e), { cause: e });
        }
      },
      { success: T.updated },
    );
    if (!res.ok) return;
    setRevised(null);
    drafts.stop();
    clearDraft(storageKey);
    setSaved(snapshot);
    void revalidator.revalidate();
  };

  const stepsView = STEPS.map((s) => {
    const invalid = checked.has(s.id) && stepInvalid(s.id, ctx);
    return {
      id: s.id,
      label: s.label,
      invalid,
      done: visited.has(s.id) && !stepInvalid(s.id, ctx),
    };
  });
  const last = step === STEPS[STEPS.length - 1]!.id;
  const idx = stepIndex(step);
  const confirming = form.respondentScope === 'participation' && form.confirmRoles.length > 0;

  return (
    <Page wide>
      <PageHeader
        title={requirement?.name ?? T.createFormTitle}
        back={{ to: `/admin/forms${query}`, label: T.formsBackLabel }}
        badges={
          requirement &&
          (published ? (
            <StatusBadge tone="success">{T.published}</StatusBadge>
          ) : (
            <StatusBadge tone="pending">{T.draftBadge}</StatusBadge>
          ))
        }
        actions={
          published && (
            <Button asChild>
              <Link to={`/admin/forms/${requirement.id}/results`}>{TEXTS.adminForm.aggregate}</Link>
            </Button>
          )
        }
      />
      {!edition && (
        <ErrorAlert>
          {T.noEditionError}
          <Link to="/admin/editions" className="underline">
            {T.createEditionLink}
          </Link>
        </ErrorAlert>
      )}
      {published && <Notice>{TEXTS.adminForm.publishedNotice}</Notice>}

      <Stepper
        label={TEXTS.adminForm.progress}
        current={step}
        onSelect={(id) => goto(id as StepId)}
        steps={stepsView}
        className="mt-4"
      />

      <div className="mt-6 min-w-0">
        {step === 'basic' && (
          <StepBasics
            headingRef={headingRef}
            form={form}
            set={set}
            errors={basicErr}
            published={published}
            lockedKinds={requirement && published ? requirementToForm(requirement).targetKinds : []}
            targetFields={data.targetFields}
          />
        )}
        {step === 'schedule' && (
          <StepSchedule
            headingRef={headingRef}
            form={form}
            set={set}
            errors={scheduleErr}
            stages={stages}
            rows={sched.rows}
            pledgeRows={sched.pledges}
            published={published}
            roles={data.roles}
            query={query}
            onStages={setStages}
          />
        )}
        {step === 'items' && (
          <StepItems
            headingRef={headingRef}
            name={form.name}
            custom={type === 'custom'}
            published={published}
            items={items}
            sections={sections}
            onItems={(v) => {
              setItems(v);
              setNote('');
            }}
            onSections={setSections}
            showErrors={checked.has('items')}
            publishTried={publishTried}
            def={def}
            onDef={load}
            onValid={setJsonValid}
            formVersionId={version?.id ?? (source === BLANK ? '' : source)}
            confirming={confirming}
            preview={preview}
            onPreview={setPreview}
            original={original}
            source={
              !requirement && forms.some((t) => t.versions.length > 0)
                ? {
                    value: source,
                    pending,
                    onPick: (v) => void pickSource(v),
                    options: [
                      { value: BLANK, label: T.sourceNone },
                      ...forms.flatMap((t) =>
                        t.versions.map((v) => ({
                          value: v.id,
                          label: `${t.name}${t.versions.length > 1 ? T.versionLabel(v.number) : ''}`,
                        })),
                      ),
                    ],
                  }
                : undefined
            }
          />
        )}
      </div>

      {/* 画面の下に付ける（段の移動と保存）。fixed にすると、PC でサイドバーの下の項目を隠す */}
      <div className="bg-background/95 sticky -mx-4 border-t px-4 py-3 backdrop-blur print:hidden bottom-[calc(4rem+env(safe-area-inset-bottom))] z-30 lg:bottom-0">
        <div className="mx-auto max-w-6xl space-y-2">
          {error && <ErrorAlert>{error}</ErrorAlert>}
          {note && <ErrorAlert>{note}</ErrorAlert>}
          {!published && publishTried && !!firstInvalid() && (
            <ErrorAlert>{T.validationError}</ErrorAlert>
          )}
          <div className="flex flex-wrap items-center gap-2">
            <Button variant="outline" className="h-11" disabled={idx === 0} onClick={prev}>
              {TEXTS.common.back}
            </Button>
            {!last && (
              <Button variant="outline" className="h-11" onClick={next}>
                {TEXTS.common.next}
              </Button>
            )}
            <span className="text-muted-foreground mr-auto text-sm">
              {dirty && requirement ? T.unsavedChanges : ''}
            </span>
            {published ? (
              <Button
                className="h-11"
                disabled={pending || !dirty}
                onClick={() => void startUpdate()}
              >
                {TEXTS.common.update}
              </Button>
            ) : (
              <>
                <Button
                  variant="outline"
                  className="h-11"
                  disabled={pending || !edition || (!!requirement && !dirty)}
                  onClick={() => void save()}
                >
                  {TEXTS.adminForm.saveDraft}
                </Button>
                {last && (
                  <Button
                    className="h-11"
                    disabled={pending || !edition}
                    onClick={() => void publish()}
                  >
                    {TEXTS.common.publish}
                  </Button>
                )}
              </>
            )}
          </div>
        </div>
      </div>

      {offer && (
        <DraftDialog
          savedAt={offer.savedAt}
          serverChanged={!!requirement && offer.snapshot !== serverSnapshot}
          existing={!!requirement}
          onContinue={() => continueDraft(offer)}
          onFresh={() => {
            clearDraft(storageKey);
            setOffer(null);
          }}
        />
      )}
      {revised && (
        <ReviseDialog
          preview={revised}
          error={error}
          pending={pending}
          onClose={() => setRevised(null)}
          onConfirm={(notify, message) => void confirmUpdate(notify, message)}
        />
      )}
    </Page>
  );
}
