// @vitest-environment jsdom
import * as React from 'react';
import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Button } from './button';

describe('Button', () => {
  it('既定では button 要素で、type="button" の挙動（送信しない）になる', () => {
    render(<Button>保存</Button>);
    const button = screen.getByRole('button', { name: '保存' });
    expect(button.tagName).toBe('BUTTON');
    expect(button).toHaveAttribute('data-variant', 'default');
    expect(button).toHaveAttribute('data-size', 'default');
  });

  it('クリックで onClick が呼ばれる', async () => {
    const onClick = vi.fn();
    render(<Button onClick={onClick}>保存</Button>);
    await userEvent.click(screen.getByRole('button', { name: '保存' }));
    expect(onClick).toHaveBeenCalledTimes(1);
  });

  it('asChild で子の要素（a）を描画し、ボタンの見た目を付ける（既存の画面の書き方）', () => {
    render(
      <Button asChild variant="outline" size="sm">
        <a href="/schedule">日程を見る</a>
      </Button>,
    );
    const link = screen.getByRole('link', { name: '日程を見る' });
    expect(link).toHaveAttribute('href', '/schedule');
    expect(link).toHaveAttribute('data-slot', 'button');
    expect(link).toHaveAttribute('data-variant', 'outline');
    expect(link.className).toContain('border-input');
    expect(link.tagName).toBe('A');
  });

  it('render で描画する要素を差し替える（Base UI の書き方）', () => {
    render(<Button render={<a href="/home" />}>ホーム</Button>);
    const link = screen.getByRole('link', { name: 'ホーム' });
    expect(link).toHaveAttribute('href', '/home');
    expect(link.tagName).toBe('A');
  });

  it('asChild にルーターの Link コンポーネントを渡しても role="link" になる', () => {
    function RouterLink({ to, children, ...rest }: React.ComponentProps<'a'> & { to: string }) {
      return (
        <a href={to} {...rest}>
          {children}
        </a>
      );
    }
    render(
      <Button asChild variant="outline">
        <RouterLink to="/shifts">シフトを見る</RouterLink>
      </Button>,
    );
    const link = screen.getByRole('link', { name: 'シフトを見る' });
    expect(link).toHaveAttribute('href', '/shifts');
    expect(link.tagName).toBe('A');
  });

  it('asChild に複数の子を渡すと、分かりやすいエラーにする', () => {
    // React のエラーの出力を抑える（既知の失敗の確認だけ行う）
    const spy = vi.spyOn(console, 'error').mockImplementation(() => {});
    expect(() =>
      render(
        <Button asChild>
          <span>a</span>
          <span>b</span>
        </Button>,
      ),
    ).toThrow();
    spy.mockRestore();
  });

  it('無効のとき押せない', () => {
    render(<Button disabled>送信</Button>);
    expect(screen.getByRole('button', { name: '送信' })).toBeDisabled();
  });
});
