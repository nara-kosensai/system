import type { Meta, StoryObj } from '@storybook/react-vite';
import { Link } from './link';

const meta = {
  title: 'Actions/Link',
  component: Link,
  args: { href: '#', children: '運営マニュアルを開く' },
  tags: ['autodocs'],
} satisfies Meta<typeof Link>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

export const InSentence: Story = {
  render: () => (
    <p className="max-w-prose text-base leading-7">
      詳しい手順は<Link href="#manual">運営マニュアル</Link>
      にまとめています。わからないときは
      <Link href="https://example.org" target="_blank" rel="noreferrer">
        問い合わせ先
      </Link>
      へ。
    </p>
  ),
};
