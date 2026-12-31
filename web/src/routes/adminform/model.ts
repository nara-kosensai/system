/**
 * フォームの作成・編集の画面の共通の型と、段ごとの検査（純粋な関数）。
 * 段は ① 基本情報 ② 受付と確認 ③ 項目。段ごとの文は、その段を「次へ」で確かめたとき・保存したときに出す。
 */
import {
  confirmPledgeErrors,
  requirementErrors,
  stagesErrors,
  type FormType,
  type RequirementForm,
  type ReviewStageDraft,
} from '@/lib/documentsAdmin';
import { itemErrors, type EditorSection, type FormItem } from '@/lib/forms/items';
import type { DraftStep } from '@/lib/formEditorDraft';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.adminformModel;

export type StepId = DraftStep;

export const STEPS: { id: StepId; label: string }[] = [
  { id: 'basic', label: T.stepsBasic },
  { id: 'schedule', label: T.stepsSchedule },
  { id: 'items', label: T.stepsItems },
];

export type Definition = { schema: Record<string, unknown>; uiSchema: Record<string, unknown> };
export const EMPTY: Definition = { schema: {}, uiSchema: {} };
/** 「空のフォーム」を表す選択の値 */
export const BLANK = '__blank__';

export const stepIndex = (step: StepId) => STEPS.findIndex((s) => s.id === step);

/** ① の文（名前・団体・役割）。キーごとの文（直すものだけ） */
export function basicErrors(form: RequirementForm): Partial<Record<keyof RequirementForm, string>> {
  const all = requirementErrors(form);
  const out: Partial<Record<keyof RequirementForm, string>> = {};
  if (all.name) out.name = all.name;
  if (all.targetKinds) out.targetKinds = all.targetKinds;
  if (all.submitterRoles) out.submitterRoles = all.submitterRoles;
  return out;
}

/** ② の文（締切の前後・審査の段・宣誓）。締切は dueAt、段ごとは rows、宣誓は役割の順と文の順で pledges */
export function scheduleErrors(
  form: RequirementForm,
  stages: ReviewStageDraft[],
): { dueAt?: string; rows: (string | null)[]; pledges: (string | null)[][]; valid: boolean } {
  const due = requirementErrors(form).dueAt;
  const st = stagesErrors(stages);
  const pledges = confirmPledgeErrors(form.confirmPledges);
  const pledgesValid = pledges.every((r) => r.every((e) => e === null));
  return {
    ...(due ? { dueAt: due } : {}),
    rows: st.rows,
    pledges,
    valid: !due && st.valid && pledgesValid,
  };
}

/** セクションの文（見出しが空・項目のないセクションは publish のときだけ） */
export function sectionTitleError(s: EditorSection): string | null {
  return s.title.trim() ? null : T.sectionTitleRequired;
}

/** 項目のない（publish で止める）セクションの id */
export function emptySectionIds(items: FormItem[], sections: EditorSection[]): string[] {
  return sections.filter((s) => !items.some((i) => i.section === s.id)).map((s) => s.id);
}

/** ③ の文が一つでもあるか（項目・セクションの見出し・JSON の形） */
export function itemsInvalid(
  items: FormItem[],
  sections: EditorSection[],
  jsonValid: boolean,
): boolean {
  return (
    !jsonValid ||
    items.some((i) => itemErrors(i).length > 0) ||
    sections.some((s) => sectionTitleError(s) !== null)
  );
}

/** 段が直すところを持つか（①②③の順。publish の確かめにも使う） */
export function stepInvalid(
  step: StepId,
  ctx: {
    form: RequirementForm;
    stages: ReviewStageDraft[];
    items: FormItem[];
    sections: EditorSection[];
    jsonValid: boolean;
  },
): boolean {
  if (step === 'basic') return Object.keys(basicErrors(ctx.form)).length > 0;
  if (step === 'schedule') return !scheduleErrors(ctx.form, ctx.stages).valid;
  return itemsInvalid(ctx.items, ctx.sections, ctx.jsonValid);
}

export const typeOfVersion = (
  forms: { type: FormType; versions: { id: string }[] }[],
  versionId?: string,
): FormType => forms.find((t) => t.versions.some((v) => v.id === versionId))?.type ?? 'form';
