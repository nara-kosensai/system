// @vitest-environment jsdom
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import type { RevisionConfirmation } from '@/lib/submissions';
import { TEXTS } from '@/lib/texts';
import { ConfirmationRecords } from './ConfirmationRecords';

afterEach(cleanup);

const record: RevisionConfirmation = {
  personId: 'a',
  name: '田中',
  roles: ['representative', 'cook'],
  confirmedAt: '2026-12-20T02:05:00Z',
  pledges: ['担当教員に説明しました。', '指示に従います。\n二行目です。'],
};

describe('ConfirmationRecords', () => {
  it('名前・役割・確認した時刻と、同意した宣誓の文を出す', () => {
    render(<ConfirmationRecords confirmations={[record]} />);
    expect(screen.getByText('田中')).toBeTruthy();
    expect(screen.getByText('代表者・調理従事者')).toBeTruthy();
    expect(screen.getByText(new RegExp(TEXTS.common.confirmedAt('12/20')))).toBeTruthy();
    expect(screen.getByText('担当教員に説明しました。')).toBeTruthy();
    // 改行は残す（whitespace-pre-wrap）
    expect(screen.getByText(/指示に従います。/).className).toContain('whitespace-pre-wrap');
  });

  it('宣誓がない確認は、名前と時刻だけ出す', () => {
    const { container } = render(
      <ConfirmationRecords confirmations={[{ ...record, pledges: [] }]} />,
    );
    expect(screen.getByText('田中')).toBeTruthy();
    expect(container.querySelectorAll('ul ul')).toHaveLength(0);
  });

  it('記録がなければ何も出さない', () => {
    const { container } = render(<ConfirmationRecords confirmations={[]} />);
    expect(container.textContent).toBe('');
  });
});
