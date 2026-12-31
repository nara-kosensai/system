import type { Meta, StoryObj } from '@storybook/react-vite';
import { Label } from './label';
import { Switch } from './switch';

const meta = {
  title: 'Forms/Switch',
  component: Switch,
  tags: ['autodocs'],
} satisfies Meta<typeof Switch>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: () => (
    <div className="flex items-center gap-3">
      <Switch id="notify" />
      <Label htmlFor="notify">変更を通知する</Label>
    </div>
  ),
};

export const On: Story = {
  render: () => (
    <div className="flex items-center gap-3">
      <Switch id="on" defaultChecked />
      <Label htmlFor="on">公開中</Label>
    </div>
  ),
};

export const Disabled: Story = {
  render: () => (
    <div className="flex items-center gap-3">
      <Switch id="off" disabled />
      <Label htmlFor="off">準備中（変更できません）</Label>
    </div>
  ),
};
