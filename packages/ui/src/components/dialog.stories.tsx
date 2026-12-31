import type { Meta, StoryObj } from '@storybook/react-vite';
import { Button } from './button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
  DialogClose,
} from './dialog';
import { Field, FieldLabel } from './field';
import { Input } from './input';

const meta = {
  title: 'Overlays/Dialog',
  component: Dialog,
  tags: ['autodocs'],
} satisfies Meta<typeof Dialog>;

export default meta;
type Story = StoryObj<typeof meta>;

/** 開くと中へフォーカスが移り、Esc か「閉じる」で戻る。閉じたあとは開いたボタンへフォーカスが戻る */
export const Default: Story = {
  render: () => (
    <Dialog>
      <DialogTrigger render={<Button variant="outline" />}>担当を追加</DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>担当を追加</DialogTitle>
          <DialogDescription>追加する人の名前と役割を入力してください。</DialogDescription>
        </DialogHeader>
        <Field>
          <FieldLabel>氏名</FieldLabel>
          <Input placeholder="例: 山田 花子" />
        </Field>
        <DialogFooter>
          <DialogClose render={<Button variant="outline" />}>キャンセル</DialogClose>
          <Button>追加する</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  ),
};

export const Long: Story = {
  render: () => (
    <Dialog defaultOpen>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>利用規約</DialogTitle>
          <DialogDescription>スクロールして内容を確認してください。</DialogDescription>
        </DialogHeader>
        {Array.from({ length: 12 }, (_, i) => (
          <p key={i} className="text-sm leading-6">
            第{i + 1}条
            本システムの利用者は、奈良高専祭の運営に関する情報を、目的の範囲でのみ利用します。
          </p>
        ))}
      </DialogContent>
    </Dialog>
  ),
};
