import type { Meta, StoryObj } from '@storybook/react-vite';
import { Button } from './button';
import { Field, FieldLabel } from './field';
import { Input } from './input';
import { Popover, PopoverContent, PopoverTrigger } from './popover';

const meta = {
  title: 'Overlays/Popover',
  component: Popover,
  tags: ['autodocs'],
} satisfies Meta<typeof Popover>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: () => (
    <Popover>
      <PopoverTrigger render={<Button variant="outline" />}>絞り込み</PopoverTrigger>
      <PopoverContent>
        <Field>
          <FieldLabel>担当者名</FieldLabel>
          <Input placeholder="名前の一部" />
        </Field>
      </PopoverContent>
    </Popover>
  ),
};
