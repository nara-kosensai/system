// @vitest-environment jsdom
import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { unusedApi } from '@/lib/inviteApi';
import { TEXTS } from '@/lib/texts';
import { renderRoute } from '@/test/renderRoute';
import { AdminUnusedPeople } from './AdminUnusedPeople';

const person = (id: string, sole = false) => ({
  personId: id,
  displayName: `人${id}`,
  email: `${id}@example.test`,
  affiliation: 'student' as const,
  belongs: ['総務部'],
  soleRepresentative: sole,
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe('コード未使用のユーザーの一括削除', () => {
  it('初めは誰も選ばず、確認の言葉を打つまで消せない。ただ一人の代表者は選べない', async () => {
    const del = vi
      .spyOn(unusedApi, 'delete')
      .mockResolvedValue({ deleted: 1, skipped: [{ personId: 'b', reason: 'has-records' }] });
    renderRoute('/admin/people/unused', {
      path: '/admin/people/unused',
      element: <AdminUnusedPeople />,
      loaderData: { people: [person('a'), person('b'), person('c', true)] },
    });
    const start = await screen.findByRole('button', { name: TEXTS.unusedPeople.delete });
    expect((start as HTMLButtonElement).disabled).toBe(true);

    fireEvent.click(screen.getByText(TEXTS.unusedPeople.selectAll(0, 2)));
    fireEvent.click(start);
    const go = await screen.findByRole('button', { name: TEXTS.unusedPeople.deleteCount(2) });
    expect((go as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(screen.getByLabelText(TEXTS.unusedPeople.phraseLabel), {
      target: { value: TEXTS.unusedPeople.phrase },
    });
    fireEvent.click(go);
    await waitFor(() => expect(del).toHaveBeenCalledWith(['a', 'b']));
    expect(await screen.findByText(TEXTS.unusedPeople.deleted(1))).toBeTruthy();
    expect(
      screen.getByText(new RegExp(`人b: ${TEXTS.unusedPeople.reason['has-records']}`)),
    ).toBeTruthy();
  });
});
