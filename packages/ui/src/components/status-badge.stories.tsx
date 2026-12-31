import type { Meta, StoryObj } from '@storybook/react-vite';
import { StatusBadge, statusTones } from './status-badge';

const meta = {
  title: 'Data display/StatusBadge',
  component: StatusBadge,
  args: { tone: 'progress', children: '調理中' },
  argTypes: { tone: { control: 'select', options: Object.keys(statusTones) } },
  tags: ['autodocs'],
} satisfies Meta<typeof StatusBadge>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

export const AllTones: Story = {
  render: () => (
    <div className="flex flex-wrap items-center gap-2">
      <StatusBadge tone="neutral">未着手</StatusBadge>
      <StatusBadge tone="progress">調理中</StatusBadge>
      <StatusBadge tone="pending">受付</StatusBadge>
      <StatusBadge tone="attention">遅れ</StatusBadge>
      <StatusBadge tone="success">できあがり</StatusBadge>
      <StatusBadge tone="danger">取り消し</StatusBadge>
    </div>
  ),
};
