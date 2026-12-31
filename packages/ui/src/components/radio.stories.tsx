import type { Meta, StoryObj } from '@storybook/react-vite';
import { Label } from './label';
import { Radio, RadioGroup } from './radio';

const meta = {
  title: 'Forms/Radio',
  component: RadioGroup,
  tags: ['autodocs'],
} satisfies Meta<typeof RadioGroup>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: () => (
    <RadioGroup defaultValue="morning" aria-label="時間帯" className="gap-3">
      {[
        ['morning', '午前（9:00〜12:00）'],
        ['afternoon', '午後（13:00〜16:00）'],
        ['all', '一日'],
      ].map(([value, label]) => (
        <div key={value} className="flex items-center gap-2">
          <Radio value={value} id={`time-${value}`} />
          <Label htmlFor={`time-${value}`}>{label}</Label>
        </div>
      ))}
    </RadioGroup>
  ),
};

export const Disabled: Story = {
  render: () => (
    <RadioGroup defaultValue="a" disabled aria-label="確定済みの選択" className="gap-3">
      <div className="flex items-center gap-2">
        <Radio value="a" id="dis-a" />
        <Label htmlFor="dis-a">確定</Label>
      </div>
    </RadioGroup>
  ),
};
