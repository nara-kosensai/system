import * as React from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectSeparator,
  SelectTrigger,
  SelectValue,
} from './select';

const meta = {
  title: 'Forms/Select',
  component: Select,
  tags: ['autodocs'],
} satisfies Meta<typeof Select>;

export default meta;
type Story = StoryObj<typeof meta>;

const kinds = [
  { value: 'all', label: 'すべての操作' },
  { value: 'create', label: '作成' },
  { value: 'update', label: '変更' },
  { value: 'delete', label: '削除' },
];

export const Default: Story = {
  render: function DefaultStory() {
    const [value, setValue] = React.useState('all');
    return (
      <Select value={value} onValueChange={(v) => v && setValue(v)}>
        <SelectTrigger aria-label="操作の種類" className="w-56">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {kinds.map((k) => (
            <SelectItem key={k.value} value={k.value}>
              {k.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    );
  },
};

export const WithGroups: Story = {
  render: () => (
    <Select defaultValue="hall-a">
      <SelectTrigger aria-label="会場" className="w-64">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectGroup>
          <SelectLabel>体育館</SelectLabel>
          <SelectItem value="hall-a">第1体育館</SelectItem>
          <SelectItem value="hall-b">第2体育館</SelectItem>
        </SelectGroup>
        <SelectSeparator />
        <SelectGroup>
          <SelectLabel>校舎</SelectLabel>
          <SelectItem value="room-101">101 教室</SelectItem>
        </SelectGroup>
      </SelectContent>
    </Select>
  ),
};

export const SmallAndPlaceholder: Story = {
  render: () => (
    <div className="flex gap-3">
      <Select>
        <SelectTrigger size="sm" aria-label="表示期間" className="w-40">
          <SelectValue placeholder="期間を選ぶ" />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="day1">第1日</SelectItem>
          <SelectItem value="day2">第2日</SelectItem>
        </SelectContent>
      </Select>
    </div>
  ),
};

export const Disabled: Story = {
  render: () => (
    <Select defaultValue="x" disabled>
      <SelectTrigger aria-label="確定済み" className="w-56">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="x">確定済み</SelectItem>
      </SelectContent>
    </Select>
  ),
};
