import type { Meta, StoryObj } from '@storybook/react-vite';
import { Field, FieldDescription, FieldLabel } from './field';
import { Textarea } from './textarea';

const meta = {
  title: 'Forms/Textarea',
  component: Textarea,
  args: { placeholder: '連絡事項を入力' },
  tags: ['autodocs'],
} satisfies Meta<typeof Textarea>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

export const WithField: Story = {
  render: () => (
    <Field className="w-96">
      <FieldLabel>当日の注意</FieldLabel>
      <Textarea placeholder="例: 雨の場合は体育館へ" />
      <FieldDescription>入力すると、高さが自動で広がります。</FieldDescription>
    </Field>
  ),
};

export const Disabled: Story = {
  args: { disabled: true, defaultValue: '確定した内容は変更できません。' },
};
