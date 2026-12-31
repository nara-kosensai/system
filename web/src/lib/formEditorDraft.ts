/**
 * フォームの作成・編集の画面で、保存していない編集をブラウザ（localStorage）に控える。
 * 次に開いたとき「続きから」か「新しく作成」（既存は「保存済みの内容から」）を選べるようにする。
 * 保存・公開・更新に成功したら消す。読めない・形が違う控えは捨てる。ストレージが使えなくても画面は止めない。
 */
import type {
  ConfirmPledge,
  FormType,
  RequirementForm,
  ReviewStageDraft,
  TargetCondition,
} from '@/lib/documentsAdmin';
import type { EditorSection, FormItem } from '@/lib/forms/items';

/** 控えの版。形を変えたら上げ、古い版の控えは読まない */
export const DRAFT_VERSION = 1;

export type DraftStep = 'basic' | 'schedule' | 'items';
const STEPS: DraftStep[] = ['basic', 'schedule', 'items'];

type Obj = Record<string, unknown>;
export type FormDraft = {
  v: typeof DRAFT_VERSION;
  /** 控えた時刻（ISO） */
  savedAt: string;
  /** 控えたときのサーバーの状態（新しいフォームは null）。違えば「その後、ほかの変更が保存されています」 */
  snapshot: string | null;
  form: RequirementForm;
  stages: ReviewStageDraft[];
  base: { schema: Obj; uiSchema: Obj };
  items: FormItem[];
  sections: EditorSection[];
  type: FormType;
  source: string;
  step: DraftStep;
};

/** 控えの鍵。人・年度・要件（新しいフォームは new）ごとに分ける */
export function draftKey(
  personId: string,
  editionId: string | null | undefined,
  requirementId?: string | null,
): string {
  return `kosensai-hr:form-editor:v${DRAFT_VERSION}:${personId}:${editionId ?? 'none'}:${requirementId ?? 'new'}`;
}

const isObj = (v: unknown): v is Obj => typeof v === 'object' && v !== null && !Array.isArray(v);
const isStr = (v: unknown): v is string => typeof v === 'string';
const isBool = (v: unknown): v is boolean => typeof v === 'boolean';
const isNum = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v);
const strs = (v: unknown): v is string[] => Array.isArray(v) && v.every(isStr);

/**
 * 宣誓と対象の条件は、その機能より前の控えにないので、無いものは [] として読む（捨てない。版は上げない）
 */
type StoredForm = Omit<RequirementForm, 'confirmPledges' | 'targetConditions'> & {
  confirmPledges?: ConfirmPledge[];
  targetConditions?: TargetCondition[];
};
type StoredDraft = Omit<FormDraft, 'form'> & { form: StoredForm };

const FORM_TEXT = [
  'name',
  'formVersionId',
  'opensAt',
  'dueAt',
  'latePolicy',
  'respondentScope',
] as const;
const FORM_LISTS = ['targetKinds', 'submitterRoles', 'confirmRoles', 'respondentRoles'] as const;
const FORM_BOOLS = ['required', 'resubmitFromReturnedStage'] as const;

const isPledges = (v: unknown): v is ConfirmPledge[] =>
  Array.isArray(v) && v.every((p) => isObj(p) && isStr(p.role) && strs(p.statements));

const isConditions = (v: unknown): v is TargetCondition[] =>
  Array.isArray(v) && v.every((c) => isObj(c) && isStr(c.key) && strs(c.values));

function isForm(v: unknown): v is StoredForm {
  if (!isObj(v)) return false;
  return (
    FORM_TEXT.every((k) => isStr(v[k])) &&
    FORM_LISTS.every((k) => strs(v[k])) &&
    FORM_BOOLS.every((k) => isBool(v[k])) &&
    (v.confirmPledges === undefined || isPledges(v.confirmPledges)) &&
    (v.targetConditions === undefined || isConditions(v.targetConditions))
  );
}

function isStage(v: unknown): v is ReviewStageDraft {
  return (
    isObj(v) &&
    isStr(v.role) &&
    isStr(v.passRule) &&
    (isNum(v.deadlineBusinessDays) || v.deadlineBusinessDays === '')
  );
}

const ITEM_TEXT = [
  'key',
  'type',
  'title',
  'description',
  'prefill',
  'templateFileId',
  'section',
] as const;
const ITEM_LISTS = ['options', 'columns', 'columnKeys', 'summary'] as const;
const ITEM_BOOLS = ['required', 'other', 'reviewerOnly'] as const;

function isItem(v: unknown): v is FormItem {
  if (!isObj(v)) return false;
  if (!ITEM_TEXT.every((k) => isStr(v[k])) || !ITEM_LISTS.every((k) => strs(v[k]))) return false;
  if (!ITEM_BOOLS.every((k) => isBool(v[k]))) return false;
  if (v.conditional !== undefined && !isBool(v.conditional)) return false;
  return v.base === undefined || isObj(v.base);
}

function isSection(v: unknown): v is EditorSection {
  return isObj(v) && isStr(v.id) && isStr(v.title) && isStr(v.description);
}

/** 控えの形を確かめる（読んだものが、今の画面の型に合うか。宣誓のない控えは通す） */
export function isFormDraft(v: unknown): v is StoredDraft {
  if (!isObj(v) || v.v !== DRAFT_VERSION) return false;
  if (!isStr(v.savedAt) || !(v.snapshot === null || isStr(v.snapshot))) return false;
  if (!isForm(v.form) || !Array.isArray(v.stages) || !v.stages.every(isStage)) return false;
  if (!isObj(v.base) || !isObj(v.base.schema) || !isObj(v.base.uiSchema)) return false;
  if (!Array.isArray(v.items) || !v.items.every(isItem)) return false;
  if (!Array.isArray(v.sections) || !v.sections.every(isSection)) return false;
  if (!isStr(v.type) || !isStr(v.source)) return false;
  return isStr(v.step) && (STEPS as string[]).includes(v.step);
}

/** 控えを読む。無い・壊れている・形が違うときは null（壊れた控えは捨てる） */
export function readDraft(key: string): FormDraft | null {
  try {
    const raw = globalThis.localStorage?.getItem(key);
    if (raw == null) return null;
    const v: unknown = JSON.parse(raw);
    if (isFormDraft(v))
      return {
        ...v,
        form: {
          ...v.form,
          confirmPledges: v.form.confirmPledges ?? [],
          targetConditions: v.form.targetConditions ?? [],
        },
      };
    clearDraft(key);
    return null;
  } catch {
    clearDraft(key);
    return null;
  }
}

/** 控えを書く。失敗（容量など）は false。画面は止めない */
export function writeDraft(key: string, draft: FormDraft): boolean {
  try {
    globalThis.localStorage?.setItem(key, JSON.stringify(draft));
    return true;
  } catch {
    return false;
  }
}

/** 控えを消す */
export function clearDraft(key: string): void {
  try {
    globalThis.localStorage?.removeItem(key);
  } catch {
    // 使えないストレージは、消せなくても困らない
  }
}
