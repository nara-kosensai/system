import type { Meta, StoryObj } from '@storybook/react-vite';
import { useState } from 'react';
import { Stepper, type StepperStep } from './stepper';

const steps: StepperStep[] = [
  { id: 'basic', label: '基本情報', done: true },
  { id: 'period', label: '受付と確認' },
  { id: 'items', label: '項目' },
];

const meta = {
  title: 'Navigation/Stepper',
  component: Stepper,
  tags: ['autodocs'],
  args: { steps, current: 'period', label: '作成の進み具合' },
} satisfies Meta<typeof Stepper>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

function SelectableDemo() {
  const [current, setCurrent] = useState('period');
  return <Stepper steps={steps} current={current} onSelect={setCurrent} label="作成の進み具合" />;
}
export const Selectable: Story = { render: () => <SelectableDemo /> };

export const Invalid: Story = {
  args: {
    steps: [{ id: 'basic', label: '基本情報', invalid: true }, ...steps.slice(1)],
    current: 'items',
  },
};
