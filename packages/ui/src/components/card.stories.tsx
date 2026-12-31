import type { Meta, StoryObj } from '@storybook/react-vite';
import { Button } from './button';
import { Badge } from './badge';
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from './card';

const meta = {
  title: 'Data display/Card',
  component: Card,
  tags: ['autodocs'],
} satisfies Meta<typeof Card>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: () => (
    <Card className="w-96">
      <CardHeader>
        <CardTitle render={<h2 />}>第2体育館の担当</CardTitle>
        <CardDescription>受付・誘導のシフトを確認します</CardDescription>
      </CardHeader>
      <CardContent>
        <p className="text-sm leading-6">
          担当の時間帯は 9:00〜12:00 です。変更は前日までに連絡してください。
        </p>
      </CardContent>
      <CardFooter className="justify-end">
        <Button variant="outline">あとで</Button>
        <Button>確認した</Button>
      </CardFooter>
    </Card>
  ),
};

export const WithAction: Story = {
  render: () => (
    <Card className="w-96">
      <CardHeader>
        <CardTitle>模擬店 A</CardTitle>
        <CardDescription>2年 3組</CardDescription>
        <CardAction>
          <Badge variant="success">出店届け済み</Badge>
        </CardAction>
      </CardHeader>
      <CardContent>
        <p className="text-sm">担当者 3 人、受付は 10:00 開始。</p>
      </CardContent>
    </Card>
  ),
};

export const Minimal: Story = {
  render: () => (
    <Card className="w-80">
      <CardContent>
        <p className="text-sm">見出しのない、内容だけのカードです。</p>
      </CardContent>
    </Card>
  ),
};
