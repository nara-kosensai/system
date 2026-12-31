import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@kosensai/ui';
import { GRADES } from '@/lib/grade';
import { TEXTS } from '@/lib/texts';

const ITEMS = [
  { value: '', label: TEXTS.grade.unset },
  ...GRADES.map((g) => ({ value: String(g), label: TEXTS.grade.option(g) })),
];

/** 学年の選択。未登録なら「未登録」と出す */
export function GradeSelect({
  id,
  value,
  onChange,
  disabled,
}: {
  id: string;
  value: number | null;
  onChange: (grade: number) => void;
  disabled?: boolean;
}) {
  return (
    <Select
      value={value === null ? '' : String(value)}
      onValueChange={(v) => v && onChange(Number(v))}
      items={ITEMS}
      disabled={disabled}
    >
      <SelectTrigger id={id} className="h-11 w-full sm:h-9">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {GRADES.map((g) => (
          <SelectItem key={g} value={String(g)}>
            {TEXTS.grade.option(g)}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
