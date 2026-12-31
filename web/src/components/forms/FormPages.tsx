import type { ReactNode } from 'react';
import { Button, Stepper } from '@kosensai/ui';
import type { FormPage } from '@/lib/forms/sections';
import { FormFields } from './FormFields';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.formsFormPages;

/**
 * セクションごとのページ（SPEC-11 11-FR-80）。回答の画面とプレビューで同じ部品を使う。
 * 1ページだけなら、進捗と移動のボタンは出さない。最後のページの右には end（提出など）を置ける。
 */
export function FormPages({
  pages,
  index,
  onIndex,
  done,
  invalid,
  end,
}: {
  pages: FormPage[];
  index: number;
  onIndex: (index: number) => void;
  /** 必須を入れ終えたページの id */
  done?: ReadonlySet<string>;
  /** 直すところがあるページの id */
  invalid?: ReadonlySet<string>;
  end?: ReactNode;
}) {
  const at = Math.min(Math.max(index, 0), pages.length - 1);
  const page = pages[at];
  if (!page) return null;
  const name = (p: FormPage, i: number) => p.title || T.sectionTabName(i + 1);
  const many = pages.length > 1;
  return (
    <div className="space-y-6">
      {many && (
        <Stepper
          label={T.progressLabel}
          current={page.id}
          onSelect={(id) => onIndex(pages.findIndex((p) => p.id === id))}
          steps={pages.map((p, i) => ({
            id: p.id,
            label: name(p, i),
            done: done?.has(p.id),
            invalid: invalid?.has(p.id),
          }))}
        />
      )}
      {(many || page.title || page.description) && (
        <div className="space-y-1">
          <h2 className="text-lg font-bold break-words">{name(page, at)}</h2>
          {page.description && (
            <p className="text-muted-foreground text-sm break-words whitespace-pre-wrap">
              {page.description}
            </p>
          )}
        </div>
      )}
      <FormFields key={page.id} fields={page.fields} />
      {(many || end) && (
        <div className="flex flex-wrap justify-between gap-3">
          {many && at > 0 ? (
            <Button variant="outline" className="h-11" onClick={() => onIndex(at - 1)}>
              {TEXTS.common.back}
            </Button>
          ) : (
            <span />
          )}
          {at < pages.length - 1 ? (
            <Button className="h-11" onClick={() => onIndex(at + 1)}>
              {TEXTS.common.next}
            </Button>
          ) : (
            end
          )}
        </div>
      )}
    </div>
  );
}
