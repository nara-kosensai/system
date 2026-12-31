import { createContext, useContext, type ReactNode } from 'react';
import type { Path } from '@/lib/forms/schema';
import type { SubmissionComment } from '@/lib/submissions';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.formsFormContext;

/** 様式の部品が共有する、画面の状態（値・編集できるか・エラー・コメント・添付の所在） */
export type FormCtx = {
  data: Record<string, unknown>;
  /** 回答者が書ける（false なら全部読み取り専用） */
  editable: boolean;
  /** 管理者の様式のプレビュー（値は画面の中だけ。添付のファイルは送らない） */
  preview?: boolean;
  /** 審査の画面の中か（添付の見本を出す） */
  reviewing?: boolean;
  /** 審査者が書ける（x-editableBy: reviewer の項目だけ。審査の画面の中で、審査中の間だけ true） */
  reviewerEditable?: boolean;
  setAt: (path: Path, value: unknown) => void;
  /** 422 の項目ごとの文（pointer → 文） */
  errors: Record<string, string>;
  /** コメントのある項目（差し戻しの強調に使う） */
  marked: ReadonlySet<string>;
  /** 項目ごとの未解決の指摘（根のコメント）。項目の下に出す */
  remarks?: Readonly<Record<string, readonly SubmissionComment[]>>;
  /** 審査の画面では、項目の名前と答えを1行に並べる */
  compact?: boolean;
  /** 再提出で変わった項目（直前の版との差分の、項目の位置） */
  changed?: ReadonlySet<string>;
  /** 強調の印の文字（差し戻しのとき「差し戻しのコメント」。既定は「コメントあり」。11-FR-41） */
  markLabel?: string;
  formVersionId: string;
  /** コメントの対象を選ぶ（なければコメントは出さない） */
  onComment?: (pointer: string, label: string) => void;
  /** 項目の下に出す入力（審査の下書き。その項目が選ばれているときだけ返す） */
  inlineDraft?: (pointer: string) => ReactNode;
};

export const FormContext = createContext<FormCtx | null>(null);

export function useForm(): FormCtx {
  const c = useContext(FormContext);
  if (!c) throw new Error(T.formContextMissing);
  return c;
}

/**
 * 項目へ移る要求（画面の外の項目も開く）。detail は JSON Pointer。表の行は、閉じていれば開いてから項目へ移る。
 * 422 のあとの移動とコメントの「項目へ」から出す。
 */
export const REVEAL_EVENT = 'kosensai:reveal';

/** 項目のページ内の目印（422 のあと、最初の項目へ移るのに使う） */
export const pointerAttr = (pointer: string) => ({ 'data-pointer': pointer || undefined });
