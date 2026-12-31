// @vitest-environment jsdom
import { cleanup, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import type { SubmissionConfirmation } from '@/lib/submissions';
import { ConfirmationPanel } from './ConfirmationPanel';
import { TEXTS } from '@/lib/texts';

afterEach(cleanup);

const base: SubmissionConfirmation = {
  confirming: true,
  version: 4,
  startedAt: '2026-12-20T01:00:00Z',
  startedByName: '山田',
  confirmers: [
    {
      personId: 'a',
      name: '田中',
      roles: ['representative'],
      pledges: [],
      confirmedAt: '2026-12-20T02:00:00Z',
    },
    { personId: 'b', name: '鈴木', roles: ['cook'], pledges: [] },
    { personId: 'c', name: '佐藤', roles: ['supervising_teacher'], pledges: [] },
  ],
  missingRoles: [],
  canConfirm: false,
  complete: false,
};

describe('ConfirmationPanel', () => {
  it('確認中は、確認済みの人数と一人ずつの状態を出す', () => {
    render(<ConfirmationPanel confirmation={base} confirming />);
    expect(screen.getByText(TEXTS.submission.confirmedCount(3, 1))).toBeTruthy();
    expect(screen.getByText('田中')).toBeTruthy();
    // 人数の文にも同じ語が入るので、一人ずつの状態だけを、文頭の一致で数える
    expect(
      screen.getAllByText((text) => text.startsWith(`${TEXTS.common.confirmed} `)),
    ).toHaveLength(1);
    expect(screen.getAllByText(TEXTS.common.unconfirmed)).toHaveLength(2);
    expect(screen.getByText(`${TEXTS.submission.startedBy} 山田`, { exact: false })).toBeTruthy();
  });

  it('確認前は、誰が確認するかを短く出す（確認済みの表示はしない）', () => {
    render(<ConfirmationPanel confirmation={{ ...base, confirming: false }} confirming={false} />);
    expect(
      screen.getByText(
        TEXTS.submission.confirmersLine('田中（代表者）、鈴木（調理従事者）、佐藤（担当教員）'),
      ),
    ).toBeTruthy();
    expect(screen.queryByText(TEXTS.common.unconfirmed)).toBeNull();
  });

  it('人のいない役割は「が未登録です」と名前で出す', () => {
    render(
      <ConfirmationPanel
        confirmation={{ ...base, missingRoles: ['supervising_teacher'] }}
        confirming={false}
      />,
    );
    expect(screen.getByText(TEXTS.submission.rolesMissing('担当教員'))).toBeTruthy();
  });

  it('宣誓がある人は、名前の後ろに宣誓の数を出す', () => {
    render(
      <ConfirmationPanel
        confirmation={{
          ...base,
          confirmers: [{ ...base.confirmers[0]!, pledges: ['a', 'b'] }, base.confirmers[1]!],
        }}
        confirming
      />,
    );
    expect(screen.getByText(TEXTS.submission.pledgeCount(2))).toBeTruthy();
    expect(screen.getAllByText(TEXTS.submission.pledgeCount(2))).toHaveLength(1);
  });

  it('提出の前の確認の開始では、宣誓のある人に数を付ける', () => {
    render(
      <ConfirmationPanel
        confirmation={{
          ...base,
          confirming: false,
          confirmers: [{ ...base.confirmers[0]!, pledges: ['a', 'b'] }],
        }}
        confirming={false}
      />,
    );
    expect(
      screen.getByText(
        TEXTS.submission.confirmersLine(`田中 ${TEXTS.submission.pledgeCount(2)}（代表者）`),
      ),
    ).toBeTruthy();
  });

  it('確認の情報がなければ何も出さない', () => {
    const { container } = render(<ConfirmationPanel confirmation={null} confirming={false} />);
    expect(container.textContent).toBe('');
  });
});
