// @vitest-environment jsdom
import * as React from 'react';
import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Combobox, type ComboboxItem } from './combobox';

const all: ComboboxItem[] = [
  { value: 'p1', label: '田中 太郎', hint: '学籍番号 24A0001' },
  { value: 'p2', label: '佐藤 花子' },
];

function Sample({ onPick }: { onPick: (item: ComboboxItem) => void }) {
  const [query, setQuery] = React.useState('');
  const items = all.filter((i) => i.label.includes(query));
  return (
    <Combobox
      label="担当者を探す"
      items={items}
      query={query}
      onQueryChange={setQuery}
      onSelect={onPick}
      emptyText="該当なし"
    />
  );
}

describe('Combobox', () => {
  it('入力で候補を絞り、キーボードで選ぶ', async () => {
    const picked: string[] = [];
    render(<Sample onPick={(i) => picked.push(i.value)} />);
    const input = screen.getByRole('combobox', { name: '担当者を探す' });
    await userEvent.click(input);
    expect(screen.getAllByRole('option')).toHaveLength(2);

    await userEvent.type(input, '佐藤');
    const options = screen.getAllByRole('option');
    expect(options).toHaveLength(1);
    expect(input).toHaveAttribute('aria-expanded', 'true');

    await userEvent.keyboard('{ArrowDown}{Enter}');
    expect(picked).toEqual(['p2']);
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument();
  });

  it('候補がないと文を出し、Escape で閉じる', async () => {
    render(<Sample onPick={() => undefined} />);
    const input = screen.getByRole('combobox', { name: '担当者を探す' });
    await userEvent.type(input, 'ない人');
    expect(screen.getByText('該当なし')).toBeInTheDocument();
    await userEvent.keyboard('{Escape}');
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument();
  });

  it('候補を押すと選ばれる（学籍番号の補足つき）', async () => {
    const picked: string[] = [];
    render(<Sample onPick={(i) => picked.push(i.value)} />);
    await userEvent.click(screen.getByRole('combobox', { name: '担当者を探す' }));
    expect(screen.getByText('学籍番号 24A0001')).toBeInTheDocument();
    await userEvent.click(screen.getByRole('option', { name: /田中 太郎/ }));
    expect(picked).toEqual(['p1']);
  });
});
