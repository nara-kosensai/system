import type { Meta, StoryObj } from '@storybook/react-vite';
import { Avatar, AvatarFallback, AvatarImage } from './avatar';

const meta = {
  title: 'Data display/Avatar',
  component: Avatar,
  tags: ['autodocs'],
} satisfies Meta<typeof Avatar>;

export default meta;
type Story = StoryObj<typeof meta>;

export const WithImage: Story = {
  render: () => (
    <Avatar>
      <AvatarImage src="https://placehold.co/80x80/png" alt="山田 花子" />
      <AvatarFallback>山田</AvatarFallback>
    </Avatar>
  ),
};

/** 画像が無い・読めないときは、名前の頭文字を出す */
export const Fallback: Story = {
  render: () => (
    <div className="flex items-center gap-3">
      <Avatar className="size-8">
        <AvatarFallback>佐藤</AvatarFallback>
      </Avatar>
      <Avatar>
        <AvatarFallback>鈴木</AvatarFallback>
      </Avatar>
      <Avatar className="size-12">
        <AvatarFallback>田中</AvatarFallback>
      </Avatar>
    </div>
  ),
};
