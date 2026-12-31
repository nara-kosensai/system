// @vitest-environment jsdom
import * as React from 'react';
import { describe, expect, it } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from './select';

function Sample({ onValueChange }: { onValueChange?: (v: string) => void }) {
  const [value, setValue] = React.useState<string | null>('all');
  return (
    <Select
      value={value}
      onValueChange={(v) => {
        if (v) {
          setValue(v);
          onValueChange?.(v);
        }
      }}
    >
      <SelectTrigger aria-label="操作の種類">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="all">すべての操作</SelectItem>
        <SelectItem value="create">作成</SelectItem>
        <SelectItem value="delete">削除</SelectItem>
      </SelectContent>
    </Select>
  );
}

describe('Select', () => {
  it('現在の値を表示し、キーボードで開いて選ぶと値が変わる', async () => {
    const changed: string[] = [];
    render(<Sample onValueChange={(v) => changed.push(v)} />);
    const trigger = screen.getByRole('combobox', { name: '操作の種類' });
    expect(trigger).toHaveTextContent('すべての操作');

    trigger.focus();
    await userEvent.keyboard('{ArrowDown}');
    const listbox = await screen.findByRole('listbox');
    expect(listbox).toBeInTheDocument();

    await userEvent.keyboard('{ArrowDown}{Enter}');
    await waitFor(() => expect(screen.queryByRole('listbox')).not.toBeInTheDocument());
    expect(changed.length).toBeGreaterThan(0);
    expect(trigger).toHaveTextContent('作成');
  });

  it('マウスで開いて項目を押すと、選んだ値が表示される', async () => {
    render(<Sample />);
    await userEvent.click(screen.getByRole('combobox', { name: '操作の種類' }));
    const option = await screen.findByRole('option', { name: '削除' });
    await userEvent.click(option);
    await waitFor(() =>
      expect(screen.getByRole('combobox', { name: '操作の種類' })).toHaveTextContent('削除'),
    );
  });
});
