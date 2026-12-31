import { useState } from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { OtpInput } from './otp-input';

const meta = {
  title: 'Forms/OtpInput',
  component: OtpInput,
  args: { label: '登録コード', value: '', onChange: () => {} },
  tags: ['autodocs'],
} satisfies Meta<typeof OtpInput>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: function OtpInputStory(args) {
    const [value, setValue] = useState('');
    return <OtpInput {...args} value={value} onChange={setValue} />;
  },
};

export const Invalid: Story = {
  render: function OtpInputInvalidStory(args) {
    const [value, setValue] = useState('12');
    return <OtpInput {...args} value={value} onChange={setValue} invalid />;
  },
};

export const Disabled: Story = {
  args: { value: '482099', disabled: true },
};
