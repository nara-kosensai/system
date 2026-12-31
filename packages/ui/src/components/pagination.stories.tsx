import * as React from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { Pagination } from './pagination';

const meta = {
  title: 'Navigation/Pagination',
  component: Pagination,
  tags: ['autodocs'],
  args: { page: 1, pageCount: 8, onPageChange: () => {} },
} satisfies Meta<typeof Pagination>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: function PaginationStory() {
    const [page, setPage] = React.useState(1);
    return <Pagination page={page} pageCount={8} onPageChange={setPage} />;
  },
};

export const LastPage: Story = {
  args: { page: 8, pageCount: 8 },
};
