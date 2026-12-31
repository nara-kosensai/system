import type { Meta, StoryObj } from '@storybook/react-vite';
import { EllipsisIcon, PencilIcon, XIcon } from 'lucide-react';
import { IconButton } from './icon-button';

const meta = {
  title: 'Actions/IconButton',
  component: IconButton,
  args: { 'aria-label': '編集', children: <PencilIcon />, variant: 'ghost' },
  tags: ['autodocs'],
} satisfies Meta<typeof IconButton>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

export const Variants: Story = {
  render: () => (
    <div className="flex items-center gap-3">
      <IconButton aria-label="編集" variant="outline">
        <PencilIcon />
      </IconButton>
      <IconButton aria-label="閉じる" variant="ghost">
        <XIcon />
      </IconButton>
      <IconButton aria-label="その他の操作" variant="secondary">
        <EllipsisIcon />
      </IconButton>
      <IconButton aria-label="編集（小）" size="icon-sm" variant="outline">
        <PencilIcon />
      </IconButton>
      <IconButton aria-label="閉じる（極小）" size="icon-xs" variant="ghost">
        <XIcon />
      </IconButton>
    </div>
  ),
};

export const Disabled: Story = {
  args: { disabled: true },
};
