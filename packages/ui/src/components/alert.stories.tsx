import type { Meta, StoryObj } from '@storybook/react-vite';
import { CircleCheckIcon, InfoIcon, OctagonAlertIcon, TriangleAlertIcon } from 'lucide-react';
import { Alert, AlertDescription, AlertTitle } from './alert';

const meta = {
  title: 'Feedback/Alert',
  component: Alert,
  tags: ['autodocs'],
  args: { variant: 'default' },
  argTypes: {
    variant: {
      control: 'select',
      options: ['default', 'info', 'success', 'warning', 'destructive'],
    },
  },
} satisfies Meta<typeof Alert>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: (args) => (
    <Alert {...args} className="w-[28rem]">
      <InfoIcon />
      <AlertTitle>シフトを更新しました</AlertTitle>
      <AlertDescription>
        <p>変更は全員に通知されます。</p>
      </AlertDescription>
    </Alert>
  ),
};

export const AllVariants: Story = {
  render: () => (
    <div className="flex w-[28rem] flex-col gap-3">
      <Alert variant="info" role="status">
        <InfoIcon />
        <AlertTitle>お知らせ</AlertTitle>
        <AlertDescription>
          <p>明日の打ち合わせは 13:00 に変更です。</p>
        </AlertDescription>
      </Alert>
      <Alert variant="success" role="status">
        <CircleCheckIcon />
        <AlertTitle>登録が完了しました</AlertTitle>
      </Alert>
      <Alert variant="warning">
        <TriangleAlertIcon />
        <AlertTitle>未回答が 3 件あります</AlertTitle>
        <AlertDescription>
          <p>締め切りは本日 18:00 です。</p>
        </AlertDescription>
      </Alert>
      <Alert variant="destructive">
        <OctagonAlertIcon />
        <AlertTitle>保存できませんでした</AlertTitle>
        <AlertDescription>
          <p>通信が切れています。電波の良いところで、もう一度お試しください。</p>
        </AlertDescription>
      </Alert>
    </div>
  ),
};
