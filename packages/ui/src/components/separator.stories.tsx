import type { Meta, StoryObj } from '@storybook/react-vite';
import { Separator } from './separator';

const meta = {
  title: 'Layout/Separator',
  component: Separator,
  tags: ['autodocs'],
} satisfies Meta<typeof Separator>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Horizontal: Story = {
  render: () => (
    <div className="w-72">
      <p className="text-sm">午前の担当</p>
      <Separator className="my-3" />
      <p className="text-sm">午後の担当</p>
    </div>
  ),
};

export const Vertical: Story = {
  render: () => (
    <div className="flex h-6 items-center gap-3 text-sm">
      <span>受付</span>
      <Separator orientation="vertical" />
      <span>誘導</span>
      <Separator orientation="vertical" />
      <span>会計</span>
    </div>
  ),
};
