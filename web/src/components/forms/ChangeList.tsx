import { useEffect, useState } from 'react';
import { cellTextOf } from '@/lib/reviewRequirement';
import { submissionApi, type Revision, type SubmissionChange } from '@/lib/submissions';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.formsChangeList;

const CHANGE_LABEL = {
  added: TEXTS.common.add,
  removed: TEXTS.common.delete,
  changed: TEXTS.common.change,
} as const;

export const valueText = (v: unknown): string => {
  if (v === undefined || v === null) return TEXTS.common.none;
  if (typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean') return String(v);
  return cellTextOf(v);
};

/** 最後の2版の添付の id（差分の値が添付のとき、番号ではなくファイル名を出すため） */
export function diffFileIds(revisions: Revision[]): Set<string> {
  const numbers = revisions.map((r) => r.number).sort((a, b) => b - a);
  const shown = new Set(numbers.slice(0, 2));
  return new Set(revisions.filter((r) => shown.has(r.number)).flatMap((r) => r.fileIds));
}

/** 添付の id の値を、ファイル名で出す（取れなければ「添付のファイル」） */
function FileName({ id }: { id: string }) {
  const [name, setName] = useState<string | null>(null);
  useEffect(() => {
    let alive = true;
    submissionApi.file(id).then(
      (f) => alive && setName(f.name),
      () => alive && setName(null),
    );
    return () => {
      alive = false;
    };
  }, [id]);
  return <>{name ?? T.attachedFileLabel}</>;
}

/** 前の版との違い（追加・削除・変更）。項目の名前は labelOf で出す。添付の値はファイル名で出す（11-FR-42） */
export function ChangeList({
  changes,
  labelOf,
  fileIds,
}: {
  changes: SubmissionChange[];
  labelOf: (pointer: string) => string;
  fileIds: ReadonlySet<string>;
}) {
  const show = (v: unknown) =>
    typeof v === 'string' && fileIds.has(v) ? <FileName id={v} /> : valueText(v);
  return (
    <ul className="divide-y rounded-lg border">
      {changes.map((c, i) => (
        <li key={`${c.pointer}-${i}`} className="space-y-1 px-3 py-2 text-sm">
          <span className="font-medium break-words">
            {labelOf(c.pointer)}（{CHANGE_LABEL[c.kind]}）
          </span>
          {c.kind !== 'added' && (
            <span className="text-muted-foreground block break-all">
              {T.beforePrefix} {show(c.old)}
            </span>
          )}
          {c.kind !== 'removed' && (
            <span className="block break-all">
              {T.afterPrefix} {show(c.new)}
            </span>
          )}
        </li>
      ))}
    </ul>
  );
}
