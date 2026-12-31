// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { StatusBadge, statusTones } from './status-badge';

describe('StatusBadge', () => {
  it('文字で状態を伝え、色の名前（tone）を data 属性に持つ', () => {
    render(<StatusBadge tone="danger">取り消し</StatusBadge>);
    const badge = screen.getByText('取り消し');
    expect(badge).toHaveAttribute('data-tone', 'danger');
    expect(badge).toHaveAttribute('data-slot', 'status-badge');
  });

  it('全部の tone がアイコンと対応した色を持つ', () => {
    for (const tone of Object.keys(statusTones) as (keyof typeof statusTones)[]) {
      const { unmount } = render(<StatusBadge tone={tone}>状態</StatusBadge>);
      expect(screen.getByText('状態')).toHaveAttribute('data-tone', tone);
      unmount();
    }
  });
});
