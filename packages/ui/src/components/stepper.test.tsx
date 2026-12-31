// @vitest-environment jsdom
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { Stepper } from './stepper';

const steps = [
  { id: 'basic', label: '基本情報', done: true },
  { id: 'schedule', label: '受付と確認', invalid: true },
  { id: 'items', label: '項目' },
];

describe('Stepper（作成の進み具合）', () => {
  it('今の段の番号と名前を、読み上げられる形で出す', () => {
    render(<Stepper label="作成の進み具合" current="schedule" steps={steps} />);
    const bar = screen.getByRole('progressbar', { name: '作成の進み具合' });
    expect(bar).toHaveAttribute('aria-valuenow', '2');
    expect(bar).toHaveAttribute('aria-valuetext', '2 / 3 受付と確認');
    expect(screen.getByRole('navigation', { name: '作成の進み具合' })).toBeTruthy();
  });

  it('段を選ぶと、その id を渡す。直す段と済んだ段は印で分かる', async () => {
    const onSelect = vi.fn();
    render(<Stepper label="作成の進み具合" current="basic" steps={steps} onSelect={onSelect} />);
    await userEvent.click(screen.getByRole('button', { name: /受付と確認/ }));
    expect(onSelect).toHaveBeenCalledWith('schedule');
    expect(screen.getByRole('button', { name: /受付と確認/ }).textContent).toContain('入力に不足');
    expect(screen.getByRole('button', { name: /基本情報/ }).textContent).toContain('入力済み');
  });

  it('onSelect がなければ、段は押せない表示だけになる', () => {
    render(<Stepper label="作成の進み具合" current="items" steps={steps} />);
    expect(screen.queryByRole('button')).toBeNull();
  });
});
