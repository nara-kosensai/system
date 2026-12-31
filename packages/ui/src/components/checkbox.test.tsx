// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { Checkbox } from './checkbox';
import { Label } from './label';

describe('Checkbox', () => {
  it('ラベルを押すとオン・オフが切り替わる（ラベルもタップ領域）', async () => {
    const onCheckedChange = vi.fn();
    render(
      <div>
        <Checkbox id="agree" onCheckedChange={onCheckedChange} />
        <Label htmlFor="agree">注意事項を読みました</Label>
      </div>,
    );
    const box = screen.getByRole('checkbox', { name: '注意事項を読みました' });
    expect(box).toHaveAttribute('aria-checked', 'false');

    await userEvent.click(screen.getByText('注意事項を読みました'));
    expect(box).toHaveAttribute('aria-checked', 'true');
    expect(onCheckedChange).toHaveBeenLastCalledWith(true, expect.anything());
    expect(box).toHaveAttribute('data-checked');

    await userEvent.click(box);
    expect(box).toHaveAttribute('aria-checked', 'false');
  });

  it('無効のときは切り替わらない', async () => {
    render(
      <div>
        <Checkbox id="off" disabled />
        <Label htmlFor="off">変更不可</Label>
      </div>,
    );
    const box = screen.getByRole('checkbox', { name: '変更不可' });
    await userEvent.click(box);
    expect(box).toHaveAttribute('aria-checked', 'false');
  });
});
