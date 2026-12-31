import * as React from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { Combobox, type ComboboxItem } from './combobox';

const meta = {
  title: 'Forms/Combobox',
  component: Combobox,
  tags: ['autodocs'],
} satisfies Meta<typeof Combobox>;

export default meta;
type Story = StoryObj<typeof meta>;

const people: ComboboxItem[] = [
  { value: '1', label: '田中 太郎', hint: '学籍番号 24A0001' },
  { value: '2', label: '佐藤 花子', hint: 'さとう はなこ' },
  { value: '3', label: '鈴木 一郎' },
];

function Demo() {
  const [query, setQuery] = React.useState('');
  const [picked, setPicked] = React.useState<string>('');
  const items = people.filter((p) => p.label.includes(query));
  return (
    <div className="flex w-72 flex-col gap-2">
      <Combobox
        label="担当者を探す"
        placeholder="名前で探す"
        items={items}
        query={query}
        onQueryChange={setQuery}
        onSelect={(item) => {
          setPicked(item.label);
          setQuery(item.label);
        }}
        emptyText="該当なし"
      />
      <p className="text-sm text-text-2">選んだ人: {picked || 'まだ'}</p>
    </div>
  );
}

export const Default: Story = {
  args: {
    label: '担当者を探す',
    items: people,
    query: '',
    onQueryChange: () => undefined,
    onSelect: () => undefined,
  },
  render: () => <Demo />,
};

export const Loading: Story = {
  args: {
    label: '担当者を探す',
    items: [],
    query: '田',
    onQueryChange: () => undefined,
    onSelect: () => undefined,
    loading: true,
  },
};
