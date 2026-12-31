import * as React from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { Checkbox, CheckboxGroup } from './checkbox';
import { Label } from './label';

const meta = {
  title: 'Forms/Checkbox',
  component: Checkbox,
  tags: ['autodocs'],
} satisfies Meta<typeof Checkbox>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: () => (
    <div className="flex items-center gap-2">
      <Checkbox id="agree" />
      <Label htmlFor="agree">注意事項を読みました</Label>
    </div>
  ),
};

export const Checked: Story = {
  render: () => (
    <div className="flex items-center gap-2">
      <Checkbox id="checked" defaultChecked />
      <Label htmlFor="checked">出店届けを提出済み</Label>
    </div>
  ),
};

export const Indeterminate: Story = {
  render: () => (
    <div className="flex items-center gap-2">
      <Checkbox id="indeterminate" indeterminate />
      <Label htmlFor="indeterminate">一部の担当が確定</Label>
    </div>
  ),
};

export const Disabled: Story = {
  render: () => (
    <div className="flex items-center gap-2">
      <Checkbox id="disabled" disabled />
      <Label htmlFor="disabled">変更できません</Label>
    </div>
  ),
};

export const Group: Story = {
  render: function GroupStory() {
    const all = ['受付', '誘導', '会計'];
    const [value, setValue] = React.useState<string[]>(['受付']);
    const allChecked = value.length === all.length;
    return (
      <div className="flex flex-col gap-3">
        <div className="flex items-center gap-2">
          <Checkbox
            id="all"
            checked={allChecked}
            indeterminate={value.length > 0 && !allChecked}
            onCheckedChange={(checked) => setValue(checked ? all : [])}
          />
          <Label htmlFor="all">すべての役割</Label>
        </div>
        <CheckboxGroup value={value} onValueChange={setValue} className="ml-6">
          {all.map((name) => (
            <div key={name} className="flex items-center gap-2">
              <Checkbox id={`role-${name}`} value={name} />
              <Label htmlFor={`role-${name}`}>{name}</Label>
            </div>
          ))}
        </CheckboxGroup>
      </div>
    );
  },
};
