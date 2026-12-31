// @vitest-environment jsdom
import { TEXTS } from '@/lib/texts';
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { renderRoute } from '../test/renderRoute';
import { emptyUser, UserForm } from './UserForm';
import type { UserInput } from '../api';

const departments = [{ id: 1, name: '総務部' }];
const initial: UserInput = {
  ...emptyUser,
  email: 'a@example.test',
  name: '高実 太郎',
  roles: [
    { departmentId: 1, requiresAvailability: true, kind: 'general', position: null, unitId: null },
  ],
};

function show(save = vi.fn((u: UserInput) => Promise.resolve({ id: 1, ...u }))) {
  renderRoute('/admin/people/1', {
    path: '/admin/people/1',
    element: (
      <UserForm
        initial={initial}
        departments={departments}
        units={[]}
        onSaved={() => {}}
        onCancel={() => {}}
        save={save}
      />
    ),
    loaderData: {},
  });
  return save;
}

describe('ユーザーの所属（執行部・放送部と役職）', () => {
  it('執行部・放送部を付けて役職を入れ、保存すると所属として送る', async () => {
    const save = show();
    await screen.findByText(TEXTS.userForm.groupsNote);
    await userEvent.click(screen.getByRole('checkbox', { name: '執行部' }));
    await userEvent.type(
      screen.getByRole('textbox', { name: TEXTS.userForm.titleIn('執行部') }),
      '会長',
    );
    await userEvent.click(screen.getByRole('checkbox', { name: '放送部' }));
    await userEvent.type(
      screen.getByRole('textbox', { name: TEXTS.userForm.titleIn('放送部') }),
      ' 副部長 ',
    );
    await userEvent.click(screen.getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() => expect(save).toHaveBeenCalledTimes(1));
    expect(save.mock.calls[0]![0].groups).toEqual([
      { code: 'executive', title: '会長' },
      { code: 'broadcast', title: '副部長' },
    ]);
  });

  it('付けていない所属は、外すと送らない（高実は部門で決まるので含めない）', async () => {
    const save = show();
    await screen.findByText(TEXTS.userForm.groupsNote);
    expect(screen.queryByRole('textbox', { name: TEXTS.userForm.titleIn('執行部') })).toBeNull();
    await userEvent.click(screen.getByRole('checkbox', { name: '執行部' }));
    await userEvent.click(screen.getByRole('checkbox', { name: '執行部' }));
    await userEvent.click(screen.getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() => expect(save).toHaveBeenCalledTimes(1));
    expect(save.mock.calls[0]![0].groups).toEqual([]);
  });
});
