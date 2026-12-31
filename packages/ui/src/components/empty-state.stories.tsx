import type { Meta, StoryObj } from '@storybook/react-vite';
import { InboxIcon } from 'lucide-react';
import { Button } from './button';
import { EmptyState } from './empty-state';

const meta = {
  title: 'Data display/EmptyState',
  component: EmptyState,
  tags: ['autodocs'],
  args: { title: 'まだ担当がありません', description: '担当を追加すると、ここに表示されます。' },
} satisfies Meta<typeof EmptyState>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  args: {
    icon: <InboxIcon />,
    action: <Button>担当を追加</Button>,
  },
};

export const TextOnly: Story = {};
