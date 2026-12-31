import type { Meta, StoryObj } from '@storybook/react-vite';
import { Input } from './input';
import { Label } from './label';

const meta = {
  title: 'Forms/Label',
  component: Label,
  args: { children: '氏名' },
  tags: ['autodocs'],
} satisfies Meta<typeof Label>;

export default meta;
type Story = StoryObj<typeof meta>;

/** 入力欄と組み合わせるときは、htmlFor で入力欄の id と結ぶ（Field の中では FieldLabel を使う） */
export const WithInput: Story = {
  render: (args) => (
    <div className="flex w-80 flex-col gap-2">
      <Label htmlFor="sample-name" {...args} />
      <Input id="sample-name" />
    </div>
  ),
};
