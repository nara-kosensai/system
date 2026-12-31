import type { Meta, StoryObj } from '@storybook/react-vite';
import { Button } from './button';
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from './sheet';

const meta = {
  title: 'Overlays/Sheet',
  component: Sheet,
  tags: ['autodocs'],
} satisfies Meta<typeof Sheet>;

export default meta;
type Story = StoryObj<typeof meta>;

function Demo({ side }: { side: 'right' | 'left' | 'top' | 'bottom' }) {
  return (
    <Sheet>
      <SheetTrigger render={<Button variant="outline" />}>{`${side} から開く`}</SheetTrigger>
      <SheetContent side={side}>
        <SheetHeader>
          <SheetTitle>担当の詳細</SheetTitle>
          <SheetDescription>山田 花子（受付）</SheetDescription>
        </SheetHeader>
        <p className="text-sm leading-6">
          9:00〜12:00 の受付です。遅れる場合は本部へ連絡してください。
        </p>
        <SheetFooter>
          <Button>閉じる</Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}

export const Right: Story = { render: () => <Demo side="right" /> };
export const Left: Story = { render: () => <Demo side="left" /> };
/** スマホでは下から出す（片手で届く範囲）が使いやすい */
export const Bottom: Story = { render: () => <Demo side="bottom" /> };
