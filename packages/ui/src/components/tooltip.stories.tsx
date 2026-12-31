import type { Meta, StoryObj } from '@storybook/react-vite';
import { HelpCircleIcon } from 'lucide-react';
import { IconButton } from './icon-button';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from './tooltip';

const meta = {
  title: 'Overlays/Tooltip',
  component: Tooltip,
  tags: ['autodocs'],
} satisfies Meta<typeof Tooltip>;

export default meta;
type Story = StoryObj<typeof meta>;

/** アイコンだけのボタンには、操作の名前を aria-label で付け、補足をツールチップで出す */
export const Default: Story = {
  render: () => (
    <TooltipProvider>
      <Tooltip>
        <TooltipTrigger render={<IconButton aria-label="この項目の説明" variant="ghost" />}>
          <HelpCircleIcon />
        </TooltipTrigger>
        <TooltipContent>担当の時間は、前日の 18:00 までに変更できます</TooltipContent>
      </Tooltip>
    </TooltipProvider>
  ),
};

export const Sides: Story = {
  render: () => (
    <TooltipProvider>
      <div className="flex items-center gap-8 p-16">
        {(['top', 'right', 'bottom', 'left'] as const).map((side) => (
          <Tooltip key={side}>
            <TooltipTrigger render={<IconButton aria-label={`${side} の説明`} variant="outline" />}>
              <HelpCircleIcon />
            </TooltipTrigger>
            <TooltipContent side={side}>{side} に出る</TooltipContent>
          </Tooltip>
        ))}
      </div>
    </TooltipProvider>
  ),
};
