import * as React from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { Badge } from './badge';
import { Tag } from './badge';

const meta = {
  title: 'Data display/Badge',
  component: Badge,
  args: { children: '確定' },
  argTypes: {
    variant: {
      control: 'select',
      options: [
        'default',
        'secondary',
        'brand',
        'success',
        'warning',
        'destructive',
        'outline',
        'ghost',
        'link',
      ],
    },
  },
  tags: ['autodocs'],
} satisfies Meta<typeof Badge>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

export const Variants: Story = {
  render: () => (
    <div className="flex flex-wrap items-center gap-2">
      <Badge>確定</Badge>
      <Badge variant="secondary">未確定</Badge>
      <Badge variant="brand">本部</Badge>
      <Badge variant="success">完了</Badge>
      <Badge variant="warning">要確認</Badge>
      <Badge variant="destructive">欠員</Badge>
      <Badge variant="outline">一般</Badge>
      <Badge variant="ghost">補足</Badge>
      <Badge variant="link">詳細を見る</Badge>
    </div>
  ),
};

export const AsLink: Story = {
  render: () => (
    <Badge render={<a href="#detail" />} variant="brand">
      詳細へ
    </Badge>
  ),
};

/** 取り除けるタグ。取り除くボタンには「何を取り除くか」の名前を付ける */
export const RemovableTags: Story = {
  render: function RemovableTagsStory() {
    const [tags, setTags] = React.useState(['1年生', '模擬店', '午前']);
    return (
      <div className="flex flex-wrap gap-2">
        {tags.map((tag) => (
          <Tag
            key={tag}
            removeLabel={`${tag}の条件を取り除く`}
            onRemove={() => setTags((prev) => prev.filter((t) => t !== tag))}
          >
            {tag}
          </Tag>
        ))}
        {tags.length === 0 && <span className="text-sm text-text-3">条件はありません</span>}
      </div>
    );
  },
};
