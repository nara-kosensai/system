// @vitest-environment jsdom
import { cleanup, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { gradeApi } from '@/lib/grade';
import { TEXTS } from '@/lib/texts';
import { GradeCard } from './GradeCard';

const T = TEXTS.grade;
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

it('学年を選んで登録できる', async () => {
  const set = vi.spyOn(gradeApi, 'set').mockResolvedValue(undefined);
  render(<GradeCard initial={{ canRegister: true }} />);
  const save = screen.getByRole('button', { name: T.save });
  expect(save).toBeDisabled();
  await userEvent.click(screen.getByLabelText(T.title));
  await userEvent.click(await screen.findByRole('option', { name: T.option(4) }));
  await userEvent.click(save);
  await waitFor(() => expect(set).toHaveBeenCalledWith(4));
  await waitFor(() => expect(save).toBeDisabled());
});

it('登録できない人には出さない', () => {
  const { container } = render(<GradeCard initial={{ canRegister: false }} />);
  expect(container).toBeEmptyDOMElement();
});
