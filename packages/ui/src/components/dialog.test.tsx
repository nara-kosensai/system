// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Button } from './button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from './dialog';
import { Input } from './input';

function Sample() {
  return (
    <Dialog>
      <DialogTrigger render={<Button />}>担当を追加</DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>担当を追加</DialogTitle>
          <DialogDescription>名前を入力してください</DialogDescription>
        </DialogHeader>
        <Input aria-label="氏名" />
        <DialogFooter>
          <Button>追加</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

describe('Dialog', () => {
  it('開くと dialog が出て、見出しと説明で名前が付き、フォーカスは中へ移る', async () => {
    render(<Sample />);
    await userEvent.click(screen.getByRole('button', { name: '担当を追加' }));
    const dialog = await screen.findByRole('dialog', { name: '担当を追加' });
    expect(dialog).toHaveAccessibleDescription('名前を入力してください');
    await waitFor(() => expect(dialog.contains(document.activeElement)).toBe(true));
  });

  it('Esc で閉じ、閉じたあとはトリガーへフォーカスが戻る', async () => {
    render(<Sample />);
    const trigger = screen.getByRole('button', { name: '担当を追加' });
    await userEvent.click(trigger);
    await screen.findByRole('dialog');
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    await waitFor(() => expect(trigger).toHaveFocus());
  });

  it('「閉じる」ボタンで閉じる', async () => {
    render(<Sample />);
    await userEvent.click(screen.getByRole('button', { name: '担当を追加' }));
    await screen.findByRole('dialog');
    await userEvent.click(screen.getByRole('button', { name: '閉じる' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  });
});
