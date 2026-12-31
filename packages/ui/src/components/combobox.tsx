import * as React from 'react';
import { cn, focusVisibleRing } from '../lib/cn';
import { Input } from './input';

export type ComboboxItem = { value: string; label: string; hint?: string };

export type ComboboxProps = {
  /** 入力欄の名前（ラベル） */
  label: string;
  /** 候補。検索は親が行う（onQueryChange で取り直して items を渡す） */
  items: ComboboxItem[];
  /** 入力中の文字 */
  query: string;
  onQueryChange: (query: string) => void;
  /** 選んだ項目 */
  onSelect: (item: ComboboxItem) => void;
  /** 取り直し中 */
  loading?: boolean;
  /** 候補がないときの文 */
  emptyText?: string;
  placeholder?: string;
  id?: string;
  className?: string;
};

/**
 * 入力しながら候補を絞り込んで選ぶ（ARIA の combobox と listbox）。
 * 検索は親が行う（候補を取り直すのは親の責任。ここは表示と操作だけ）。
 * キーボード: ↓↑ で候補を動かし、Enter で選ぶ、Escape で閉じる。
 */
export function Combobox({
  label,
  items,
  query,
  onQueryChange,
  onSelect,
  loading = false,
  emptyText = '見つかりません',
  placeholder,
  id,
  className,
}: ComboboxProps) {
  const reactId = React.useId();
  const listId = `${id ?? reactId}-list`;
  const [open, setOpen] = React.useState(false);
  const [active, setActive] = React.useState(-1);

  const choose = (item: ComboboxItem) => {
    onSelect(item);
    setOpen(false);
    setActive(-1);
  };

  const onKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      setOpen(true);
      setActive((i) => (items.length === 0 ? -1 : Math.min(i + 1, items.length - 1)));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setActive((i) => Math.max(i - 1, 0));
    } else if (e.key === 'Enter') {
      const item = items[active];
      if (open && item) {
        e.preventDefault();
        choose(item);
      }
    } else if (e.key === 'Escape') {
      setOpen(false);
      setActive(-1);
    }
  };

  const showList = open && (items.length > 0 || query.trim() !== '');
  const activeId = active >= 0 && items[active] ? `${listId}-${active}` : undefined;

  return (
    <div className={cn('relative', className)}>
      <Input
        id={id}
        role="combobox"
        aria-label={label}
        aria-expanded={showList}
        aria-controls={listId}
        aria-autocomplete="list"
        aria-activedescendant={activeId}
        autoComplete="off"
        placeholder={placeholder}
        value={query}
        onChange={(e) => {
          onQueryChange(e.target.value);
          setOpen(true);
          setActive(-1);
        }}
        onFocus={() => setOpen(true)}
        onBlur={() => setOpen(false)}
        onKeyDown={onKeyDown}
        className={cn(focusVisibleRing)}
      />
      {showList && (
        <ul
          id={listId}
          role="listbox"
          aria-label={label}
          className="absolute z-30 mt-1 max-h-64 w-full overflow-auto rounded-md border bg-background p-1 shadow-md"
          // 候補を押したときに、入力欄の blur より先に選ぶ
          onMouseDown={(e) => e.preventDefault()}
        >
          {loading && <li className="px-2 py-1.5 text-sm text-text-2">検索中…</li>}
          {!loading && items.length === 0 && (
            <li className="px-2 py-1.5 text-sm text-text-2">{emptyText}</li>
          )}
          {items.map((item, i) => (
            <li
              key={item.value}
              id={`${listId}-${i}`}
              role="option"
              aria-selected={i === active}
              onMouseEnter={() => setActive(i)}
              onClick={() => choose(item)}
              className={cn(
                'flex cursor-pointer flex-col rounded-sm px-2 py-1.5 text-sm',
                i === active && 'bg-accent text-accent-foreground',
              )}
            >
              <span>{item.label}</span>
              {item.hint && <span className="text-xs text-text-2">{item.hint}</span>}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
