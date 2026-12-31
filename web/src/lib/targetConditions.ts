/**
 * 対象の条件（SPEC-11 11-FR-10・SPEC-12）の、画面と API の形の変換。
 * 画面では「追加項目の key → 選んだ値」で持ち、API には [{key, values}] で送る。
 * 項目どうしは「かつ」、項目の中の値は「または」。
 */
import type { components } from '@/lib/api/schema';

export type TargetCondition = components['schemas']['TargetCondition'];
export type TargetField = components['schemas']['TargetField'];

/** 画面の持ち方（追加項目の key → 選んだ値） */
export type ConditionPicks = Record<string, string[]>;

/** API の条件を画面の持ち方に変える */
export function toPicks(conditions: TargetCondition[] | undefined): ConditionPicks {
  const out: ConditionPicks = {};
  for (const c of conditions ?? []) out[c.key] = [...c.values];
  return out;
}

/** 画面の持ち方を API の条件に変える（選んだ値のない項目は送らない。並びは項目の順） */
export function toConditions(fields: TargetField[], picks: ConditionPicks): TargetCondition[] {
  return fields
    .map((f) => ({ key: f.key, values: picks[f.key] ?? [] }))
    .filter((c) => c.values.length > 0);
}
