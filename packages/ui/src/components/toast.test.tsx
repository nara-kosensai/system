// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { render, screen, waitFor, act } from '@testing-library/react';
import { Toaster, toast } from './toast';

describe('toast', () => {
  it('toast() で通知が出て、ボタンで閉じられる', async () => {
    render(<Toaster />);
    act(() => {
      toast.success('登録しました', { description: '担当が追加されました', duration: 0 });
    });
    expect(await screen.findByText('登録しました')).toBeInTheDocument();
    expect(screen.getByText('担当が追加されました')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '閉じる' })).toBeInTheDocument();
  });

  it('操作つきの通知は、操作の文字を出す', async () => {
    render(<Toaster />);
    act(() => {
      toast('枠を変更しました', { action: { label: '元に戻す', onClick: () => {} }, duration: 0 });
    });
    await waitFor(() =>
      expect(screen.getByRole('button', { name: '元に戻す' })).toBeInTheDocument(),
    );
  });

  it('通知の領域は、下にある画面の操作をさえぎらない', async () => {
    render(<Toaster />);
    act(() => {
      toast('保存しました', { duration: 0 });
    });
    const item = (await screen.findByText('保存しました')).closest('[data-slot="toast"]')!;
    expect(item.className).toContain('pointer-events-auto');
    expect(item.parentElement!.className).toContain('pointer-events-none');
  });
});
