import type { Meta, StoryObj } from '@storybook/react-vite';
import { UsageBar } from './usage-bar';

const meta = {
  title: 'Feedback/UsageBar',
  component: UsageBar,
  tags: ['autodocs'],
  args: {
    total: 1000,
    segments: [
      { value: 600, tone: 'used' },
      { value: 200, tone: 'pending' },
    ],
  },
} satisfies Meta<typeof UsageBar>;

export default meta;
type Story = StoryObj<typeof meta>;

export const UsedAndPending: Story = {};
export const Empty: Story = { args: { total: 0, segments: [] } };
