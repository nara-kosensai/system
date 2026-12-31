import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@kosensai/ui';
import type { AdminFiscalYear } from '@/lib/documentsAdmin';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.editionSelect;

/** 管理の画面の年度の選択（?edition= に持つ。今の年度が既定）。過去の年度は読み書きの画面で、そのまま開く */
export function EditionSelect({
  years,
  value,
  onChange,
}: {
  years: Pick<AdminFiscalYear, 'id' | 'number' | 'isCurrent'>[];
  value: string;
  onChange: (id: string) => void;
}) {
  return (
    <Select value={value} onValueChange={(v) => v && onChange(v)}>
      <SelectTrigger className="w-full sm:w-64" aria-label={T.editionSelectLabel}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {years.map((y) => (
          <SelectItem key={y.id} value={y.id}>
            {T.editionOption(y.number, y.isCurrent ? T.currentOptionSuffix : '')}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
