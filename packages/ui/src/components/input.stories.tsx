import type { Meta, StoryObj } from '@storybook/react-vite';
import { SearchIcon } from 'lucide-react';
import { Field, FieldLabel } from './field';
import { Input } from './input';

const meta = {
  title: 'Forms/Input',
  component: Input,
  args: { placeholder: '名前を入力' },
  tags: ['autodocs'],
} satisfies Meta<typeof Input>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

export const WithLabel: Story = {
  render: () => (
    <Field className="w-80">
      <FieldLabel>学年・組</FieldLabel>
      <Input placeholder="例: 2年 3組" />
    </Field>
  ),
};

export const Search: Story = {
  render: () => (
    <div className="relative w-80">
      <SearchIcon
        aria-hidden
        className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-text-3"
      />
      <Input type="search" aria-label="担当を検索" placeholder="担当を検索" className="pl-9" />
    </div>
  ),
};

export const Disabled: Story = {
  args: { disabled: true, defaultValue: '確定済み' },
};

export const Invalid: Story = {
  args: { 'aria-invalid': true, defaultValue: '#' },
};
