import { useMemo, useState } from 'react';
import { Button } from '@kosensai/ui';
import { valueText } from './ChangeList';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.formsConflictPicker;

/** 食い違う項目（上の段の名前）。自分の内容と相手の内容で値が違うものだけを、並びの順に返す（11-FR-20） */
export function differingKeys(
  mine: Record<string, unknown>,
  server: Record<string, unknown>,
): string[] {
  const all = [...new Set([...Object.keys(mine), ...Object.keys(server)])];
  return all.filter((k) => JSON.stringify(mine[k]) !== JSON.stringify(server[k]));
}

export type ConflictChoice = 'mine' | 'server';

/**
 * 選んだ内容をそろえる。食い違う項目は選んだ側の値、そろっている項目は相手の内容のまま。
 * 自分の側に値がない項目（消した項目）は、結果から外す。
 */
export function mergeChoices(
  mine: Record<string, unknown>,
  server: Record<string, unknown>,
  choice: Record<string, ConflictChoice>,
): Record<string, unknown> {
  const out: Record<string, unknown> = { ...server };
  for (const k of differingKeys(mine, server)) {
    if ((choice[k] ?? 'mine') === 'server') continue;
    if (mine[k] === undefined) delete out[k];
    else out[k] = mine[k];
  }
  return out;
}

/**
 * 版が違ったとき（ほかの端末などで保存された）の選ばせ方（11-FR-20）。
 * 項目ごとに「自分の内容」か「相手の内容」を選び、そろえた内容を保存する。全部を相手にすれば、相手の内容を読むのと同じ。
 */
export function ConflictPicker({
  mine,
  server,
  labelOf,
  busy,
  onResolve,
}: {
  mine: Record<string, unknown>;
  server: Record<string, unknown>;
  labelOf: (pointer: string) => string;
  busy?: boolean;
  /** 選んだ内容で保存 */
  onResolve: (merged: Record<string, unknown>) => void;
}) {
  const keys = useMemo(() => differingKeys(mine, server), [mine, server]);
  const [choice, setChoice] = useState<Record<string, ConflictChoice>>({});
  const pick = (k: string, c: ConflictChoice) => setChoice((cur) => ({ ...cur, [k]: c }));
  return (
    <div className="space-y-4">
      {keys.length === 0 ? (
        <p className="text-muted-foreground text-sm">{T.noDiffSaveNote}</p>
      ) : (
        <ul className="divide-y rounded-lg border" aria-label={T.conflictingFieldsAria}>
          {keys.map((k) => {
            const mineOn = (choice[k] ?? 'mine') === 'mine';
            return (
              <li key={k} className="space-y-2 px-3 py-3 text-sm">
                <p className="font-medium break-words">{labelOf(`/${k}`)}</p>
                <div className="grid gap-2 sm:grid-cols-2">
                  <Button
                    type="button"
                    variant={mineOn ? 'default' : 'outline'}
                    aria-pressed={mineOn}
                    className="h-auto min-h-11 justify-start whitespace-normal text-left"
                    onClick={() => pick(k, 'mine')}
                  >
                    {T.mineValueOption(valueText(mine[k]))}
                  </Button>
                  <Button
                    type="button"
                    variant={mineOn ? 'outline' : 'default'}
                    aria-pressed={!mineOn}
                    className="h-auto min-h-11 justify-start whitespace-normal text-left"
                    onClick={() => pick(k, 'server')}
                  >
                    {TEXTS.conflictPicker.theirs} {valueText(server[k])}
                  </Button>
                </div>
              </li>
            );
          })}
        </ul>
      )}
      <div className="flex flex-col gap-2 sm:flex-row sm:justify-end">
        <Button
          type="button"
          className="h-11"
          disabled={busy}
          onClick={() => onResolve(mergeChoices(mine, server, choice))}
        >
          {TEXTS.conflictPicker.saveSelected}
        </Button>
      </div>
    </div>
  );
}
