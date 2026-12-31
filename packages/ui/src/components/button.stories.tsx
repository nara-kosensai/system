import type { Meta, StoryObj } from '@storybook/react-vite';
import { PlusIcon, DownloadIcon, Trash2Icon } from 'lucide-react';
import { Button } from './button';

const meta = {
  title: 'Actions/Button',
  component: Button,
  args: { children: '保存する' },
  argTypes: {
    variant: {
      control: 'select',
      options: ['default', 'brand', 'secondary', 'outline', 'ghost', 'destructive', 'link'],
    },
    size: {
      control: 'select',
      options: ['default', 'xs', 'sm', 'lg', 'icon', 'icon-xs', 'icon-sm', 'icon-lg'],
    },
  },
  tags: ['autodocs'],
} satisfies Meta<typeof Button>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

export const Variants: Story = {
  render: () => (
    <div className="flex flex-wrap items-center gap-3">
      <Button>既定（primary）</Button>
      <Button variant="brand">ブランド</Button>
      <Button variant="secondary">副次</Button>
      <Button variant="outline">枠線</Button>
      <Button variant="ghost">ゴースト</Button>
      <Button variant="destructive">削除</Button>
      <Button variant="link">リンク風</Button>
    </div>
  ),
};

export const Sizes: Story = {
  render: () => (
    <div className="flex flex-wrap items-center gap-3">
      <Button size="xs">xs</Button>
      <Button size="sm">sm</Button>
      <Button size="default">default</Button>
      <Button size="lg">lg</Button>
      <Button size="icon" aria-label="追加">
        <PlusIcon />
      </Button>
      <Button size="icon-sm" variant="outline" aria-label="ダウンロード">
        <DownloadIcon />
      </Button>
    </div>
  ),
};

export const WithIcon: Story = {
  render: () => (
    <div className="flex flex-wrap gap-3">
      <Button>
        <PlusIcon /> 追加する
      </Button>
      <Button variant="destructive">
        <Trash2Icon /> 削除する
      </Button>
    </div>
  ),
};

export const Disabled: Story = {
  args: { disabled: true, children: '送信できません' },
};

/** 画面の移動は render でリンクにする。asChild でも同じ（既存の画面の書き方） */
export const AsLink: Story = {
  render: () => (
    <div className="flex flex-wrap gap-3">
      <Button render={<a href="#schedule" />}>日程を見る</Button>
      <Button asChild variant="outline">
        <a href="#schedule">日程を見る（asChild）</a>
      </Button>
    </div>
  ),
};

export const FullWidthOnMobile: Story = {
  render: () => (
    <div className="w-80">
      <Button className="w-full">横幅いっぱい（スマホで押しやすい）</Button>
    </div>
  ),
};
