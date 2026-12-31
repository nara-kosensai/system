import type { Meta, StoryObj } from '@storybook/react-vite';
import { PlusIcon } from 'lucide-react';
import { Button } from './button';
import { VisuallyHidden } from './visually-hidden';

const meta = {
  title: 'Foundations/VisuallyHidden',
  component: VisuallyHidden,
  tags: ['autodocs'],
  args: { children: '新しい担当を追加' },
} satisfies Meta<typeof VisuallyHidden>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

/** 見えている文字（＋）の意味を、読み上げにだけ補う */
export const ForIconButton: Story = {
  render: () => (
    <Button size="icon" variant="outline">
      <PlusIcon aria-hidden />
      <VisuallyHidden>新しい担当を追加</VisuallyHidden>
    </Button>
  ),
};
