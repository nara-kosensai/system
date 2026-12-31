import * as React from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { EllipsisIcon, PencilIcon, Trash2Icon, CopyIcon } from 'lucide-react';
import { Button } from './button';
import { IconButton } from './icon-button';
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from './dropdown-menu';

const meta = {
  title: 'Overlays/DropdownMenu',
  component: DropdownMenu,
  tags: ['autodocs'],
} satisfies Meta<typeof DropdownMenu>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: () => (
    <DropdownMenu>
      <DropdownMenuTrigger render={<IconButton aria-label="操作メニュー" variant="ghost" />}>
        <EllipsisIcon />
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        <DropdownMenuGroup>
          <DropdownMenuLabel>この担当</DropdownMenuLabel>
          <DropdownMenuItem>
            <PencilIcon aria-hidden /> 編集
          </DropdownMenuItem>
          <DropdownMenuItem>
            <CopyIcon aria-hidden /> 複製
          </DropdownMenuItem>
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuItem variant="destructive">
          <Trash2Icon aria-hidden /> 削除
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  ),
};

export const CheckAndRadio: Story = {
  render: function CheckAndRadioStory() {
    const [showAll, setShowAll] = React.useState(true);
    const [sort, setSort] = React.useState('time');
    return (
      <DropdownMenu>
        <DropdownMenuTrigger render={<Button variant="outline" />}>表示の設定</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuCheckboxItem checked={showAll} onCheckedChange={setShowAll}>
            終了した担当も表示
          </DropdownMenuCheckboxItem>
          <DropdownMenuSeparator />
          <DropdownMenuRadioGroup value={sort} onValueChange={setSort}>
            <DropdownMenuRadioItem value="time">時間順</DropdownMenuRadioItem>
            <DropdownMenuRadioItem value="name">名前順</DropdownMenuRadioItem>
          </DropdownMenuRadioGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    );
  },
};
