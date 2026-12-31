import type { Meta, StoryObj } from '@storybook/react-vite';
import { Button } from './button';
import { Toaster, toast } from './toast';

const meta = {
  title: 'Feedback/Toast',
  component: Toaster,
  tags: ['autodocs'],
  decorators: [
    (Story) => (
      <>
        <Story />
      </>
    ),
  ],
} satisfies Meta<typeof Toaster>;

export default meta;
type Story = StoryObj<typeof meta>;

/** 画面に 1 つだけ <Toaster /> を置き、toast() で出す。ここでは押したときに出す */
export const Default: Story = {
  render: () => (
    <div className="flex flex-wrap gap-3">
      <Toaster />
      <Button onClick={() => toast('保存しました')}>通常</Button>
      <Button
        variant="outline"
        onClick={() => toast.success('登録しました', { description: '担当が追加されました' })}
      >
        成功
      </Button>
      <Button
        variant="outline"
        onClick={() =>
          toast.error('保存できませんでした', { description: '通信を確認してください' })
        }
      >
        エラー
      </Button>
      <Button variant="outline" onClick={() => toast.warning('未回答が 3 件あります')}>
        注意
      </Button>
      <Button variant="outline" onClick={() => toast.info('お知らせ')}>
        お知らせ
      </Button>
      <Button
        variant="outline"
        onClick={() =>
          toast('枠を 9:00〜12:00 に変更しました', {
            action: { label: '元に戻す', onClick: () => toast('元に戻しました') },
          })
        }
      >
        操作つき
      </Button>
    </div>
  ),
};
