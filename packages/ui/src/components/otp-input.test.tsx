// @vitest-environment jsdom
import { useState } from 'react';
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { OtpInput } from './otp-input';

function Controlled({ onComplete }: { onComplete?: (v: string) => void }) {
  const [value, setValue] = useState('');
  return <OtpInput label="登録コード" value={value} onChange={setValue} onComplete={onComplete} />;
}

describe('OtpInput', () => {
  it('1桁ずつ入力し、全部そろうと onComplete を呼ぶ', async () => {
    const onComplete = vi.fn();
    render(<Controlled onComplete={onComplete} />);
    const first = screen.getByRole('textbox', { name: '登録コード 1桁目' });
    expect(first).toHaveAttribute('autocomplete', 'one-time-code');
    await userEvent.type(first, '123456');
    expect(onComplete).toHaveBeenCalledWith('123456');
    expect(screen.getByRole('textbox', { name: '登録コード 6桁目' })).toHaveValue('6');
  });

  it('貼り付けで全部入り、数字以外は捨てる', () => {
    const onChange = vi.fn();
    render(<OtpInput label="登録コード" value="" onChange={onChange} />);
    const first = screen.getByRole('textbox', { name: '登録コード 1桁目' });
    fireEvent.paste(first, { clipboardData: { getData: () => ' 48-20 99 ' } });
    expect(onChange).toHaveBeenLastCalledWith('482099');
  });

  it('Backspace で今の欄を消す', () => {
    const onChange = vi.fn();
    render(<OtpInput label="登録コード" value="12" onChange={onChange} />);
    const second = screen.getByRole('textbox', { name: '登録コード 2桁目' });
    fireEvent.keyDown(second, { key: 'Backspace' });
    expect(onChange).toHaveBeenLastCalledWith('1');
  });

  it('無効のときは入力できない', () => {
    render(<OtpInput label="登録コード" value="" onChange={vi.fn()} disabled />);
    expect(screen.getByRole('textbox', { name: '登録コード 1桁目' })).toBeDisabled();
  });
});
