import type { Meta, StoryObj } from '@storybook/react-vite';
import { Badge } from './badge';
import {
  Table,
  TableBody,
  TableCaption,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from './table';

const rows = [
  { name: '山田 花子', role: '受付', time: '9:00〜12:00', status: '確定' },
  { name: '佐藤 健', role: '誘導', time: '10:00〜13:00', status: '未確定' },
  { name: '鈴木 さくら', role: '会計', time: '12:00〜15:00', status: '確定' },
];

const meta = {
  title: 'Data display/Table',
  component: Table,
  tags: ['autodocs'],
  args: { stack: false },
} satisfies Meta<typeof Table>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: () => (
    <Table>
      <TableCaption>担当の一覧（9月 第1日）</TableCaption>
      <TableHeader>
        <TableRow>
          <TableHead>氏名</TableHead>
          <TableHead>担当</TableHead>
          <TableHead>時間</TableHead>
          <TableHead>状態</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((r) => (
          <TableRow key={r.name}>
            <TableCell className="font-medium">{r.name}</TableCell>
            <TableCell>{r.role}</TableCell>
            <TableCell>{r.time}</TableCell>
            <TableCell>
              <Badge variant={r.status === '確定' ? 'success' : 'secondary'}>{r.status}</Badge>
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  ),
};

/** スマホ幅では、行ごとのカードに組み替える（data-label は見出し、data-primary は先頭の名前） */
export const StackOnMobile: Story = {
  args: { stack: true },
  render: (args) => (
    <Table {...args}>
      <TableHeader>
        <TableRow>
          <TableHead>氏名</TableHead>
          <TableHead>担当</TableHead>
          <TableHead>時間</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((r) => (
          <TableRow key={r.name}>
            <TableCell data-primary>{r.name}</TableCell>
            <TableCell data-label="担当">{r.role}</TableCell>
            <TableCell data-label="時間">{r.time}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  ),
};
