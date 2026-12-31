import type { Meta, StoryObj } from '@storybook/react-vite';
import { Spinner } from './spinner';

const meta = {
  title: 'Feedback/Spinner',
  component: Spinner,
  tags: ['autodocs'],
  args: { label: '読み込み中' },
} satisfies Meta<typeof Spinner>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

export const Large: Story = {
  args: { className: 'size-8' },
};

export const WithText: Story = {
  render: (args) => (
    <p className="flex items-center gap-2 text-sm text-text-3">
      <Spinner {...args} />
      担当の一覧を読み込んでいます
    </p>
  ),
};
