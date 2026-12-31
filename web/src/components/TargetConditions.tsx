import { Checkbox, Label } from '@kosensai/ui';
import type { ConditionPicks, TargetField } from '@/lib/targetConditions';

/**
 * 対象の条件の選び（追加項目の答えで絞る）。項目ごとに選択肢のチェックボックスを並べる。
 * 項目どうしは「かつ」、項目の中は「または」（サーバーと同じ）。fields は、対象の種類の項目だけを渡す。
 */
export function TargetConditions({
  fields,
  value,
  onChange,
  disabled,
}: {
  fields: TargetField[];
  value: ConditionPicks;
  onChange: (next: ConditionPicks) => void;
  disabled?: boolean;
}) {
  if (fields.length === 0) return null;
  const toggle = (key: string, optionValue: string, on: boolean) => {
    const cur = value[key] ?? [];
    const next = on
      ? [...cur.filter((v) => v !== optionValue), optionValue]
      : cur.filter((v) => v !== optionValue);
    onChange({ ...value, [key]: next });
  };
  return (
    <div className="space-y-4">
      {fields.map((f) => {
        const picked = value[f.key] ?? [];
        return (
          <fieldset key={f.key} className="space-y-2">
            <legend className="text-sm font-medium">{f.title}</legend>
            <ul className="divide-y rounded-md border">
              {f.options.map((o) => (
                <li key={o.value}>
                  <Label className="flex min-h-11 items-center gap-3 px-3 text-sm sm:min-h-9">
                    <Checkbox
                      disabled={disabled}
                      checked={picked.includes(o.value)}
                      onCheckedChange={(v) => toggle(f.key, o.value, v === true)}
                    />
                    <span className="min-w-0 flex-1 break-words">{o.label}</span>
                  </Label>
                </li>
              ))}
            </ul>
          </fieldset>
        );
      })}
    </div>
  );
}
